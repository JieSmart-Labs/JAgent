package im

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// telegramServer 是一个假的 Bot API 服务，记录收到的请求。
type telegramServer struct {
	mu       sync.Mutex
	requests []recordedRequest
	// handler 按方法名决定返回，nil 时返回空 result。
	handler func(method string, body map[string]any) (int, any)
	server  *httptest.Server
}

// recordedRequest 是一条被记录下来的请求。
type recordedRequest struct {
	Method string
	Body   map[string]any
}

// newTelegramServer 起一个假服务。token 出现在路径里，这里用固定串验证
// 请求确实带上了 token。
func newTelegramServer(t *testing.T, handler func(string, map[string]any) (int, any)) *telegramServer {
	t.Helper()
	ts := &telegramServer{handler: handler}
	ts.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 路径形如 /bot<token>/getUpdates。
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if len(parts) < 2 || !strings.HasPrefix(parts[0], "bot") {
			http.NotFound(w, r)
			return
		}
		method := parts[1]
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		ts.mu.Lock()
		ts.requests = append(ts.requests, recordedRequest{Method: method, Body: body})
		ts.mu.Unlock()
		status, payload := ts.handler(method, body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(payload)
	}))
	t.Cleanup(ts.server.Close)
	return ts
}

// baseURL 返回指向假服务的根地址。
func (ts *telegramServer) baseURL() string { return ts.server.URL + "/bot" }

// lastRequest 返回某方法最近一次请求。
func (ts *telegramServer) lastRequest(method string) (recordedRequest, bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for i := len(ts.requests) - 1; i >= 0; i-- {
		if ts.requests[i].Method == method {
			return ts.requests[i], true
		}
	}
	return recordedRequest{}, false
}

// TestTelegramStartConvertsMessages 验证长轮询把 update 规整成 Inbound，
// 并跳过机器人自己发的消息。
func TestTelegramStartConvertsMessages(t *testing.T) {
	served := false
	ts := newTelegramServer(t, func(method string, body map[string]any) (int, any) {
		if method != "getUpdates" {
			return 200, map[string]any{"ok": true, "result": map[string]any{}}
		}
		if served {
			return 200, map[string]any{"ok": true, "result": []any{}}
		}
		served = true
		return 200, map[string]any{"ok": true, "result": []any{
			map[string]any{
				"update_id": 100,
				"message": map[string]any{
					"message_id": 7,
					"from":       map[string]any{"id": 42, "first_name": "小明", "last_name": "张"},
					"chat":       map[string]any{"id": 42},
					"text":       "你好",
				},
			},
			map[string]any{
				"update_id": 101,
				"message": map[string]any{
					"message_id": 8,
					"from":       map[string]any{"id": 9, "is_bot": true},
					"chat":       map[string]any{"id": 9},
					"text":       "机器人自己",
				},
			},
		}}
	})

	adapter := &TelegramAdapter{Token: "TESTTOKEN", AccountName: "主 Bot", BaseURL: ts.baseURL(), Client: ts.server.Client()}
	out := make(chan Inbound, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = adapter.Start(ctx, out) }()

	select {
	case msg := <-out:
		if msg.Platform != PlatformTelegram {
			t.Fatalf("platform = %q", msg.Platform)
		}
		if msg.ChatID != "42" || msg.UserID != "42" {
			t.Fatalf("ids = %q/%q", msg.ChatID, msg.UserID)
		}
		if msg.UserName != "小明 张" {
			t.Fatalf("显示名 = %q", msg.UserName)
		}
		if msg.Text != "你好" {
			t.Fatalf("正文 = %q", msg.Text)
		}
		if msg.Account != "主 Bot" {
			t.Fatalf("account = %q", msg.Account)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("超时：没有收到消息")
	}

	// 机器人消息必须被跳过：下一次拿到的不能是它。
	select {
	case msg := <-out:
		t.Fatalf("不该有第二条消息，收到 %+v", msg)
	case <-time.After(150 * time.Millisecond):
	}
}

// TestTelegramOffsetAdvancesAfterDispatch 验证游标在处理之后推进，
// 且下一次请求带上新游标。
func TestTelegramOffsetAdvancesAfterDispatch(t *testing.T) {
	var (
		mu      sync.Mutex
		offsets []any
		round   int
	)
	ts := newTelegramServer(t, func(method string, body map[string]any) (int, any) {
		if method != "getUpdates" {
			return 200, map[string]any{"ok": true, "result": map[string]any{}}
		}
		mu.Lock()
		offsets = append(offsets, body["offset"])
		round++
		current := round
		mu.Unlock()
		if current > 2 {
			return 200, map[string]any{"ok": true, "result": []any{}}
		}
		return 200, map[string]any{"ok": true, "result": []any{
			map[string]any{
				"update_id": 200 + current,
				"message": map[string]any{
					"message_id": 1,
					"from":       map[string]any{"id": 5},
					"chat":       map[string]any{"id": 5},
					"text":       "消息",
				},
			},
		}}
	})

	adapter := &TelegramAdapter{Token: "T", AccountName: "a", BaseURL: ts.baseURL(), Client: ts.server.Client()}
	out := make(chan Inbound, 8)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = adapter.Start(ctx, out) }()

	for i := 0; i < 2; i++ {
		select {
		case <-out:
		case <-time.After(3 * time.Second):
			t.Fatal("超时：没收到消息")
		}
	}
	cancel()

	mu.Lock()
	defer mu.Unlock()
	if len(offsets) < 2 {
		t.Fatalf("请求次数 = %d", len(offsets))
	}
	// 第一次没有游标，第二次应带上第一轮 update_id+1。
	if offsets[0] != nil {
		t.Fatalf("首次请求不该带 offset，实际 %v", offsets[0])
	}
	if got, _ := offsets[1].(float64); got != 202 {
		t.Fatalf("第二次 offset = %v，期望 202", offsets[1])
	}
}

// TestTelegramSendSplitsLongText 验证超长正文被切分成多条 sendMessage，
// 且每条都不超过上限。
func TestTelegramSendSplitsLongText(t *testing.T) {
	ts := newTelegramServer(t, func(method string, body map[string]any) (int, any) {
		return 200, map[string]any{"ok": true, "result": map[string]any{}}
	})
	adapter := &TelegramAdapter{Token: "T", BaseURL: ts.baseURL(), Client: ts.server.Client()}

	long := strings.Repeat("字", telegramTextLimit+500)
	if err := adapter.Send(context.Background(), Outbound{ChatID: "42", Text: long}); err != nil {
		t.Fatalf("发送失败：%v", err)
	}

	ts.mu.Lock()
	defer ts.mu.Unlock()
	var sends []map[string]any
	for _, req := range ts.requests {
		if req.Method == "sendMessage" {
			sends = append(sends, req.Body)
		}
	}
	if len(sends) != 2 {
		t.Fatalf("sendMessage 次数 = %d，期望 2", len(sends))
	}
	first, _ := sends[0]["text"].(string)
	if n := len([]rune(first)); n > telegramTextLimit {
		t.Fatalf("第一片长度 = %d，超过上限 %d", n, telegramTextLimit)
	}
	if sends[0]["chat_id"] != "42" {
		t.Fatalf("chat_id = %v", sends[0]["chat_id"])
	}
}

// TestTelegramSendEmptySkipped 验证空正文不发请求。
func TestTelegramSendEmptySkipped(t *testing.T) {
	ts := newTelegramServer(t, func(method string, body map[string]any) (int, any) {
		return 200, map[string]any{"ok": true, "result": map[string]any{}}
	})
	adapter := &TelegramAdapter{Token: "T", BaseURL: ts.baseURL(), Client: ts.server.Client()}
	if err := adapter.Send(context.Background(), Outbound{ChatID: "42", Text: "   \n"}); err != nil {
		t.Fatalf("空正文不该报错：%v", err)
	}
	if _, ok := ts.lastRequest("sendMessage"); ok {
		t.Fatal("空正文不该发请求")
	}
}

// TestTelegramAPIErrorDoesNotLeakToken 验证错误文案不含 token。
func TestTelegramAPIErrorDoesNotLeakToken(t *testing.T) {
	const token = "SUPERSECRETTOKEN"
	ts := newTelegramServer(t, func(method string, body map[string]any) (int, any) {
		return 401, map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"}
	})
	adapter := &TelegramAdapter{Token: token, BaseURL: ts.baseURL(), Client: ts.server.Client()}
	err := adapter.Send(context.Background(), Outbound{ChatID: "1", Text: "hi"})
	if err == nil {
		t.Fatal("期望报错")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("错误文案泄露了 token：%v", err)
	}
	if !strings.Contains(err.Error(), "sendMessage") {
		t.Fatalf("错误文案应带方法名：%v", err)
	}
}

// TestTelegramMissingToken 验证缺 token 时 Start 返回错误而不是死循环。
func TestTelegramMissingToken(t *testing.T) {
	adapter := &TelegramAdapter{}
	err := adapter.Start(context.Background(), make(chan Inbound, 1))
	if err == nil {
		t.Fatal("缺 token 应报错")
	}
}
