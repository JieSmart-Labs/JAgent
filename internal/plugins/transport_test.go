package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// fakePlugin 是测试用的协议对端：它在一侧管道上按行收发 JSON-RPC。
// 读端由一个常驻 goroutine 驱动，把原始行投进 channel，这样宿主的写不会
// 因为测试还没来得及读而阻塞（net.Pipe 是同步管道）。
type fakePlugin struct {
	t    *testing.T
	conn net.Conn
	next chan string
}

// newFakeTransport 起一对内存管道，返回宿主侧传输与对端。对端可以按方法
// 注册应答函数；返回后测试自己驱动对端。
func newFakeTransport(t *testing.T, onNotify notifyHandler) (*Transport, *fakePlugin) {
	t.Helper()
	host, peer := net.Pipe()
	t.Cleanup(func() {
		host.Close()
		peer.Close()
	})
	tr := newStreamTransport("fake", host, onNotify, nil)
	t.Cleanup(func() { tr.Close() })
	fake := &fakePlugin{t: t, conn: peer, next: make(chan string, 64)}
	go func() {
		scanner := bufio.NewScanner(peer)
		scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for scanner.Scan() {
			fake.next <- scanner.Text()
		}
		close(fake.next)
	}()
	return tr, fake
}

// readLine 读对端发来的一行原文；超时即失败，避免测试挂死。
func (f *fakePlugin) readLine() string {
	f.t.Helper()
	select {
	case line, ok := <-f.next:
		if !ok {
			f.t.Fatal("对端连接已关闭")
		}
		return line
	case <-time.After(3 * time.Second):
		f.t.Fatal("等待对端消息超时")
		return ""
	}
}

// read 读对端发来的一条消息。
func (f *fakePlugin) read() rpcMessage {
	f.t.Helper()
	line := f.readLine()
	var msg rpcMessage
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		f.t.Fatalf("对端读到非 JSON：%v，原文 %q", err, line)
	}
	return msg
}

// write 向宿主写一条消息。
func (f *fakePlugin) write(v any) {
	f.t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.conn.Write(append(body, '\n')); err != nil {
		f.t.Fatalf("写入对端：%v", err)
	}
}

// writeRaw 原样向宿主写一行文本。
func (f *fakePlugin) writeRaw(line string) {
	f.t.Helper()
	if _, err := f.conn.Write([]byte(line + "\n")); err != nil {
		f.t.Fatalf("写入对端：%v", err)
	}
}

func TestTransportRequestResponse(t *testing.T) {
	tr, peer := newFakeTransport(t, nil)
	done := make(chan error, 1)
	var got struct {
		Value string `json:"value"`
	}
	go func() {
		done <- tr.Request(context.Background(), "tools/list", nil, &got)
	}()

	req := peer.read()
	if req.Method != "tools/list" || req.JSONRPC != "2.0" || len(req.ID) == 0 {
		t.Fatalf("请求 %+v", req)
	}
	peer.write(map[string]any{
		"jsonrpc": "2.0",
		"id":      req.ID,
		"result":  map[string]any{"value": "ok"},
	})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("请求没有返回")
	}
	if got.Value != "ok" {
		t.Fatalf("结果 %+v", got)
	}
	if n := tr.pendingCount(); n != 0 {
		t.Fatalf("响应后仍有 %d 个待答请求", n)
	}
}

func TestTransportErrorResponse(t *testing.T) {
	tr, peer := newFakeTransport(t, nil)
	done := make(chan error, 1)
	go func() { done <- tr.Request(context.Background(), "boom", nil, nil) }()
	req := peer.read()
	peer.write(map[string]any{
		"jsonrpc": "2.0",
		"id":      req.ID,
		"error":   map[string]any{"code": -32000, "message": "坏了"},
	})
	err := <-done
	var rpcErr *rpcError
	if !errors.As(err, &rpcErr) || rpcErr.Code != -32000 || rpcErr.Error() != "坏了" {
		t.Fatalf("错误 %v", err)
	}
}

func TestTransportCancelSendsCancellation(t *testing.T) {
	tr, peer := newFakeTransport(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- tr.Request(ctx, "tools/call", map[string]any{"name": "slow"}, nil) }()

	req := peer.read()
	if req.Method != "tools/call" {
		t.Fatalf("请求 %+v", req)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("取消后应返回 context.Canceled，实际 %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("取消后请求没有立刻返回")
	}
	if n := tr.pendingCount(); n != 0 {
		t.Fatalf("取消后待答表泄漏 %d 条", n)
	}

	// 宿主发来的取消通知应该带着被取消的 id。
	notice := peer.read()
	if notice.Method != "notifications/cancelled" {
		t.Fatalf("应发出取消通知，实际 %+v", notice)
	}
	var params struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if err := json.Unmarshal(notice.Params, &params); err != nil {
		t.Fatal(err)
	}
	if rpcIDKey(params.RequestID) != rpcIDKey(req.ID) {
		t.Fatalf("取消通知的 requestId %s，请求 id %s", params.RequestID, req.ID)
	}
}

func TestTransportNotify(t *testing.T) {
	got := make(chan rpcMessage, 4)
	tr, peer := newFakeTransport(t, func(method string, params json.RawMessage) {
		got <- rpcMessage{Method: method, Params: params}
	})
	if err := tr.Notify(context.Background(), "lifecycle/deactivate", nil); err != nil {
		t.Fatal(err)
	}
	msg := peer.read()
	if msg.Method != "lifecycle/deactivate" || len(msg.ID) != 0 {
		t.Fatalf("通知 %+v", msg)
	}

	// 插件发来的通知要交给回调。
	peer.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/tools/list_changed"})
	select {
	case msg := <-got:
		if msg.Method != "notifications/tools/list_changed" {
			t.Fatalf("通知 %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("回调没收到插件通知")
	}
}

func TestTransportAnswersPluginRequest(t *testing.T) {
	host, peer := net.Pipe()
	defer host.Close()
	defer peer.Close()
	tr := newStreamTransport("fake", host, nil, func(_ context.Context, method string, params json.RawMessage) (any, *rpcError) {
		if method != "sessions/list" {
			return nil, &rpcError{Code: -32601, Message: "不支持"}
		}
		return map[string]any{"sessions": []string{"a"}}, nil
	})
	defer tr.Close()
	peer.Write([]byte(`{"jsonrpc":"2.0","id":7,"method":"sessions/list"}` + "\n"))
	scanner := bufio.NewScanner(peer)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	if !scanner.Scan() {
		t.Fatal("没有收到宿主应答")
	}
	var answer struct {
		ID     json.RawMessage `json:"id"`
		Result struct {
			Sessions []string `json:"sessions"`
		} `json:"result"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	if rpcIDKey(answer.ID) != "7" || len(answer.Result.Sessions) != 1 {
		t.Fatalf("应答 %+v", answer)
	}
}

func TestTransportClosesPendingOnEOF(t *testing.T) {
	tr, peer := newFakeTransport(t, nil)
	done := make(chan error, 1)
	go func() { done <- tr.Request(context.Background(), "never", nil, nil) }()
	_ = peer.read()
	// 对端断开后，等待中的请求应立即失败而不是等到超时。
	peer.conn.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("对端关闭后应返回错误")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("对端关闭后请求仍挂起")
	}
	if tr.Err() == nil {
		t.Fatal("连接错误应被记录")
	}
	select {
	case <-tr.Done():
	default:
		t.Fatal("Done 应已关闭")
	}
}

func TestTransportIgnoresGarbageAndUnknownResponses(t *testing.T) {
	tr, peer := newFakeTransport(t, nil)
	peer.write(map[string]any{"jsonrpc": "2.0", "id": 99, "result": map[string]any{}})
	peer.writeRaw("not json")
	peer.write(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"value": "ok"}})

	done := make(chan error, 1)
	var out struct {
		Value string `json:"value"`
	}
	go func() { done <- tr.Request(context.Background(), "probe", nil, &out) }()
	req := peer.read()
	peer.write(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"value": "ok"}})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// 非 JSON 行与未知 id 只是被忽略，连接仍然可用。
	if err := tr.Notify(context.Background(), "ping", nil); err != nil {
		t.Fatal(err)
	}
	if msg := peer.read(); msg.Method != "ping" {
		t.Fatalf("连接应仍可用，读到 %+v", msg)
	}
}

func TestTransportRequestAfterClose(t *testing.T) {
	tr, _ := newFakeTransport(t, nil)
	if err := tr.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tr.Notify(context.Background(), "x", nil); err == nil {
		t.Fatal("关闭后写入应报错")
	}
	err := tr.Request(context.Background(), "x", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "关闭") {
		t.Fatalf("关闭后请求应报错，实际 %v", err)
	}
}

func TestRPCIDKey(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{`1`, "1"},
		{`1.0`, "1"},
		{`"abc"`, "abc"},
		{`7`, "7"},
	}
	for _, tc := range cases {
		if got := rpcIDKey(json.RawMessage(tc.raw)); got != tc.want {
			t.Errorf("rpcIDKey(%s) = %q，期望 %q", tc.raw, got, tc.want)
		}
	}
}

func TestTransportNotifyHandlerPanicFailsPending(t *testing.T) {
	// 通知回调里 panic 会打断读取循环；守卫必须让等待中的请求失败，而不是
	// 挂到超时。
	tr, peer := newFakeTransport(t, func(string, json.RawMessage) {
		panic("回调故意崩溃")
	})
	done := make(chan error, 1)
	go func() { done <- tr.Request(context.Background(), "wait", nil, nil) }()
	_ = peer.read()
	peer.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/tools/list_changed"})
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("读取循环崩溃后请求应失败")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("读取循环崩溃后请求仍挂起")
	}
	if n := tr.pendingCount(); n != 0 {
		t.Fatalf("待答表泄漏 %d 条", n)
	}
}

func TestLogStderrRespectsSwitch(t *testing.T) {
	tr := &Transport{name: "demo", done: make(chan struct{})}
	// 开关关闭时 stderr 只被读掉，不写日志；打开后走 debug 日志。这里断言
	// 的是两条路径都不 panic、不阻塞。
	t.Setenv("JAGENT_LOG_MCP_STDERR", "")
	tr.logStderr(strings.NewReader("secret-looking output\n"))
	t.Setenv("JAGENT_LOG_MCP_STDERR", "1")
	tr.logStderr(strings.NewReader("debug line\n"))
}

func TestRPCIDKeyFallback(t *testing.T) {
	if got := rpcIDKey(json.RawMessage(`true`)); got != "true" {
		t.Fatalf("布尔 id 应原样返回，实际 %q", got)
	}
	if got := rpcIDKey(json.RawMessage(`{bad`)); got != "{bad" {
		t.Fatalf("非法 JSON 应原样返回，实际 %q", got)
	}
	if got := rpcIDKey(nil); got != "" {
		t.Fatalf("空 id 应返回空串，实际 %q", got)
	}
}
