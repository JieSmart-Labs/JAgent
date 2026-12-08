package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/netproxy"
)

// The Streamable HTTP transport speaks the 2025-11-25 revision: JSON-RPC
// messages as POSTs that answer with JSON or an SSE stream, an optional GET
// stream for server messages, a session id, and the negotiated protocol
// version on every request after initialize.

var errMCPSessionExpired = errors.New("MCP 会话已过期")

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

func newHTTPTransport(cfg mcpServerConfig, _ string, onNotify func(string, json.RawMessage), onRequest func(context.Context, string, json.RawMessage) (any, *jrpcError)) (*httpTransport, error) {
	endpoint := strings.TrimSpace(cfg.URL)
	if endpoint == "" {
		return nil, errors.New("HTTP 服务器缺少 URL")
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

func (t *httpTransport) SetVersion(version string) {
	t.mu.Lock()
	t.version = version
	t.mu.Unlock()
	t.listenOnce.Do(func() { go t.listen() })
}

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
	// A server may answer a notification with a stream; drain it.
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return nil
}

// post sends one request and reads its answer, whether JSON or SSE.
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
		return nil, nil, err
	}
	defer resp.Body.Close()
	t.captureSession(resp)
	if resp.StatusCode == http.StatusNotFound && t.session() != "" && wantID != "" {
		return nil, nil, errMCPSessionExpired
	}
	if resp.StatusCode == http.StatusAccepted {
		return nil, nil, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, nil, fmt.Errorf("MCP HTTP %s：%s", resp.Status, truncateRunes(strings.TrimSpace(string(data)), 300))
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "text/event-stream") {
		var result json.RawMessage
		var rpcErr *jrpcError
		matched := false
		err := readSSEWithID(resp.Body, func(event, id string, data []byte) error {
			if id != "" {
				t.setLastEventID(id)
			}
			stop, rerr := t.handleMessage(ctx, data, wantID, &result, &rpcErr)
			if rerr != nil {
				return rerr
			}
			if stop {
				matched = true
				return errStreamDone
			}
			return nil
		})
		if err != nil && !errors.Is(err, errStreamDone) {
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

// handleMessage routes one message read from a POST or GET stream. It
// reports whether the awaited response arrived.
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

// answer replies to a server request with a POSTed JSON-RPC response.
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
		log.Printf("mcp: %s answer %s: %v", t.name, message.Method, err)
		return
	}
	resp.Body.Close()
}

// listen opens the GET stream for server-initiated messages, resuming with
// Last-Event-ID after a disconnect. A server that answers 405 does not offer
// the stream, and the loop stops.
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
			err := readSSEWithID(resp.Body, func(event, id string, data []byte) error {
				if id != "" {
					t.setLastEventID(id)
				}
				_, rerr := t.handleMessage(t.ctx, data, "", new(json.RawMessage), new(*jrpcError))
				return rerr
			})
			resp.Body.Close()
			if err != nil && t.ctx.Err() == nil {
				log.Printf("mcp: %s event stream: %v", t.name, err)
			}
		default:
			resp.Body.Close()
		}
		if !sleepContext(t.ctx, time.Second) {
			return
		}
	}
}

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

func (t *httpTransport) setHeaders(req *http.Request) {
	for key, value := range t.headers {
		req.Header.Set(key, value)
	}
	req.Header.Set("User-Agent", "JAgent/"+appVersion())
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

func (t *httpTransport) captureSession(resp *http.Response) {
	if session := resp.Header.Get("Mcp-Session-Id"); session != "" {
		t.mu.Lock()
		t.sessionID = session
		t.mu.Unlock()
	}
}

func (t *httpTransport) session() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sessionID
}

func (t *httpTransport) setLastEventID(id string) {
	t.mu.Lock()
	t.lastEventID = id
	t.mu.Unlock()
}

func (t *httpTransport) lastEvent() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastEventID
}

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
