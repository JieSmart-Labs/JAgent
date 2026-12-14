package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"jagent/internal/config"
	"jagent/internal/logx"
	"jagent/internal/sse"
	"jagent/internal/textutil"
	"jagent/internal/version"

	"github.com/egoist/mygo/netproxy"
)

// Streamable HTTP 传输遵循 2025-11-25 修订版：JSON-RPC 消息以 POST 发送，
// 响应为 JSON 或 SSE 流；可用 GET 流接收服务器消息；可携带会话 ID；并在
// initialize 之后的每个请求上带协商出的协议版本。

// errMCPSessionExpired 表示服务器已丢弃当前 HTTP 会话。
var errMCPSessionExpired = errors.New("MCP 会话已过期")

// httpTransport 是 Streamable HTTP 传输，维护会话 ID、协议版本和最后
// 事件 ID。
type httpTransport struct {
	name     string
	endpoint string
	client   *http.Client
	headers  map[string]string

	mu          sync.Mutex
	sessionID   string
	version     string
	lastEventID string

	nextID int64

	onNotify  func(method string, params json.RawMessage)
	onRequest func(ctx context.Context, method string, params json.RawMessage) (any, *jrpcError)

	ctx        context.Context
	cancel     context.CancelFunc
	listenOnce sync.Once
	closeOnce  sync.Once
}

// newHTTPTransport 校验 URL 并创建传输；空 URL 或非 http(s) 地址会报错。
func newHTTPTransport(cfg config.MCPServer, _ string, onNotify func(string, json.RawMessage), onRequest func(context.Context, string, json.RawMessage) (any, *jrpcError)) (*httpTransport, error) {
	endpoint := strings.TrimSpace(cfg.URL)
	if endpoint == "" {
		return nil, errors.New("HTTP 服务器缺少 url")
	}
	lower := strings.ToLower(endpoint)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return nil, errors.New("MCP URL 需要 http:// 或 https://")
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &httpTransport{
		name:      cfg.Name,
		endpoint:  endpoint,
		client:    &http.Client{Transport: netproxy.Transport()},
		headers:   cfg.Headers,
		onNotify:  onNotify,
		onRequest: onRequest,
		ctx:       ctx,
		cancel:    cancel,
	}, nil
}

// SetVersion 记录协商出的协议版本，并首次启动 GET 流。
func (t *httpTransport) SetVersion(version string) {
	t.mu.Lock()
	t.version = version
	t.mu.Unlock()
	t.listenOnce.Do(func() {
		go func() {
			// 订阅流崩掉只影响服务器主动推送；下次重连由 listen 自己的循环负责，
			// 这里仅保证 panic 不留成进程退出。
			defer func() {
				if r := recover(); r != nil {
					logx.Panicf("mcp", "HTTP 订阅流", r)
				}
			}()
			t.listen()
		}()
	})
}

// Request 发送一次 JSON-RPC 请求，并解码结果。
func (t *httpTransport) Request(ctx context.Context, method string, params any, out any) error {
	id := atomic.AddInt64(&t.nextID, 1)
	key := strconv.FormatInt(id, 10)
	message := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		message["params"] = params
	}
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	result, rpcErr, err := t.post(ctx, body, key)
	if err != nil {
		return err
	}
	if rpcErr != nil {
		return rpcErr
	}
	if out != nil && len(result) > 0 {
		if err := json.Unmarshal(result, out); err != nil {
			return fmt.Errorf("解析 MCP 响应：%w", err)
		}
	}
	return nil
}

// Notify 发送通知；服务器以 202 表示接收，其他 2xx 响应会被读完。
func (t *httpTransport) Notify(ctx context.Context, method string, params any) error {
	message := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		message["params"] = params
	}
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	t.setHeaders(req)
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	t.captureSession(resp)
	if resp.StatusCode == http.StatusAccepted {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("MCP HTTP %s", resp.Status)
	}
	// 服务器可能用流回应通知；把它读完。
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return nil
}

// post 发送一个请求并读取应答，JSON 或 SSE 均可。
func (t *httpTransport) post(ctx context.Context, body []byte, wantID string) (json.RawMessage, *jrpcError, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	t.setHeaders(req)
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		logx.Warnf("mcp", "%s POST %s: %s", t.name, logx.SafeURL(t.endpoint), logx.SafeError(err))
		return nil, nil, err
	}
	defer resp.Body.Close()
	logx.Verbosef("mcp", "%s POST %s -> %s", t.name, logx.SafeURL(t.endpoint), resp.Status)
	t.captureSession(resp)
	if resp.StatusCode == http.StatusNotFound && t.session() != "" && wantID != "" {
		return nil, nil, errMCPSessionExpired
	}
	if resp.StatusCode == http.StatusAccepted {
		return nil, nil, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		logx.Warnf("mcp", "%s POST %s -> %s: %s", t.name, logx.SafeURL(t.endpoint), resp.Status, logx.SafeText(string(data), 300))
		return nil, nil, fmt.Errorf("MCP HTTP %s：%s", resp.Status, textutil.TruncateRunes(strings.TrimSpace(string(data)), 300))
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "text/event-stream") {
		var result json.RawMessage
		var rpcErr *jrpcError
		matched := false
		err := sse.ReadWithID(resp.Body, func(event, id string, data []byte) error {
			if id != "" {
				t.setLastEventID(id)
			}
			stop, rerr := t.handleMessage(ctx, data, wantID, &result, &rpcErr)
			if rerr != nil {
				return rerr
			}
			if stop {
				matched = true
				return sse.ErrStreamDone
			}
			return nil
		})
		if err != nil && !errors.Is(err, sse.ErrStreamDone) {
			return nil, nil, err
		}
		if !matched {
			return nil, nil, fmt.Errorf("MCP 响应缺失：%s", wantID)
		}
		return result, rpcErr, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, nil, err
	}
	var result json.RawMessage
	var rpcErr *jrpcError
	stop, err := t.handleMessage(ctx, data, wantID, &result, &rpcErr)
	if err != nil {
		return nil, nil, err
	}
	if !stop {
		return nil, nil, fmt.Errorf("MCP 响应与请求 %s 不匹配", wantID)
	}
	return result, rpcErr, nil
}

// handleMessage 处理从 POST 或 GET 流读到的一条消息，并报告是否等到了
// 目标响应。
func (t *httpTransport) handleMessage(ctx context.Context, data []byte, wantID string, result *json.RawMessage, rpcErr **jrpcError) (bool, error) {
	var message jrpcIncoming
	if err := json.Unmarshal(data, &message); err != nil {
		return false, fmt.Errorf("解析 MCP 消息：%w", err)
	}
	switch {
	case message.Method == "" && len(message.ID) > 0:
		if wantID != "" && rpcIDKey(message.ID) == wantID {
			*result = message.Result
			*rpcErr = message.Error
			return true, nil
		}
	case message.Method != "" && len(message.ID) > 0:
		t.answer(ctx, message)
	case message.Method != "":
		if t.onNotify != nil {
			t.onNotify(message.Method, message.Params)
		}
	}
	return false, nil
}

// answer 用 POST 的 JSON-RPC 响应回复服务器请求。
func (t *httpTransport) answer(ctx context.Context, message jrpcIncoming) {
	replyCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var result any
	var rpcErr *jrpcError
	if t.onRequest != nil {
		result, rpcErr = t.onRequest(replyCtx, message.Method, message.Params)
	} else {
		rpcErr = &jrpcError{Code: -32601, Message: "不支持 " + message.Method}
	}
	response := map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(message.ID)}
	if rpcErr != nil {
		response["error"] = rpcErr
	} else {
		response["result"] = result
	}
	body, err := json.Marshal(response)
	if err != nil {
		return
	}
	req, err := http.NewRequestWithContext(replyCtx, http.MethodPost, t.endpoint, bytes.NewReader(body))
	if err != nil {
		return
	}
	t.setHeaders(req)
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		logx.Warnf("mcp", "%s answer %s: %v", t.name, message.Method, logx.SafeError(err))
		return
	}
	resp.Body.Close()
}

// listen 打开 GET 流接收服务器主动消息，断线后用 Last-Event-ID 续读。
// 服务器返回 405 或 404 表示不提供该流，循环随之停止。
func (t *httpTransport) listen() {
	for {
		if t.ctx.Err() != nil {
			return
		}
		req, err := http.NewRequestWithContext(t.ctx, http.MethodGet, t.endpoint, nil)
		if err != nil {
			return
		}
		t.setHeaders(req)
		req.Header.Set("Accept", "text/event-stream")
		if last := t.lastEvent(); last != "" {
			req.Header.Set("Last-Event-ID", last)
		}
		resp, err := t.client.Do(req)
		if err != nil {
			if !sleepContext(t.ctx, time.Second) {
				return
			}
			continue
		}
		switch resp.StatusCode {
		case http.StatusMethodNotAllowed, http.StatusNotFound:
			resp.Body.Close()
			return
		case http.StatusOK:
			err := sse.ReadWithID(resp.Body, func(event, id string, data []byte) error {
				if id != "" {
					t.setLastEventID(id)
				}
				_, rerr := t.handleMessage(t.ctx, data, "", new(json.RawMessage), new(*jrpcError))
				return rerr
			})
			resp.Body.Close()
			if err != nil && t.ctx.Err() == nil {
				logx.Warnf("mcp", "%s event stream: %v", t.name, logx.SafeError(err))
			}
		default:
			resp.Body.Close()
		}
		if !sleepContext(t.ctx, time.Second) {
			return
		}
	}
}

// sleepContext 等待 d 或 context 结束；context 先结束时返回 false。
func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// setHeaders 写入自定义头、User-Agent、协议版本和会话 ID。
func (t *httpTransport) setHeaders(req *http.Request) {
	for key, value := range t.headers {
		req.Header.Set(key, value)
	}
	req.Header.Set("User-Agent", "JAgent/"+version.Number)
	t.mu.Lock()
	version := t.version
	session := t.sessionID
	t.mu.Unlock()
	if version != "" {
		req.Header.Set("MCP-Protocol-Version", version)
	}
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
}

// captureSession 记录响应里的新会话 ID。
func (t *httpTransport) captureSession(resp *http.Response) {
	if session := resp.Header.Get("Mcp-Session-Id"); session != "" {
		t.mu.Lock()
		t.sessionID = session
		t.mu.Unlock()
	}
}

// session 返回当前会话 ID。
func (t *httpTransport) session() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sessionID
}

// setLastEventID 记录最近的事件 ID，用于断线续读。
func (t *httpTransport) setLastEventID(id string) {
	t.mu.Lock()
	t.lastEventID = id
	t.mu.Unlock()
}

// lastEvent 返回最近的事件 ID。
func (t *httpTransport) lastEvent() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastEventID
}

// Close 取消监听，并在有会话时向服务器发送 DELETE 结束会话。总是返回 nil。
func (t *httpTransport) Close() error {
	t.closeOnce.Do(func() {
		session := t.session()
		t.cancel()
		if session != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodDelete, t.endpoint, nil)
			if err == nil {
				t.setHeaders(req)
				if resp, err := t.client.Do(req); err == nil {
					resp.Body.Close()
				}
			}
		}
	})
	return nil
}
