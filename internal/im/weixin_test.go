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

// weixinServer 是假的 iLink 服务。
type weixinServer struct {
	mu       sync.Mutex
	requests []recordedWeixinRequest
	handler  func(path string, body map[string]any) (int, any)
	server   *httptest.Server
}

// recordedWeixinRequest 是一条被记录的 iLink 请求，含鉴权头。
type recordedWeixinRequest struct {
	Path     string
	Body     map[string]any
	Authz    string
	AuthType string
	UIN      string
}

// newWeixinServer 起一个假 iLink 服务。
func newWeixinServer(t *testing.T, handler func(string, map[string]any) (int, any)) *weixinServer {
	t.Helper()
	ws := &weixinServer{handler: handler}
	ws.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, weixinBotPrefix)
		authHeader := r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		ws.mu.Lock()
		ws.requests = append(ws.requests, recordedWeixinRequest{
			Path:     path,
			Body:     body,
			Authz:    authHeader,
			AuthType: r.Header.Get("AuthorizationType"),
			UIN:      r.Header.Get("X-WECHAT-UIN"),
		})
		ws.mu.Unlock()
		status, payload := ws.handler(path, body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(payload)
	}))
	t.Cleanup(ws.server.Close)
	return ws
}

// TestWeixinStartConvertsMessages 验证 getupdates 解析、跳过机器人消息、
// 推进游标。
func TestWeixinStartConvertsMessages(t *testing.T) {
	round := 0
	ws := newWeixinServer(t, func(path string, body map[string]any) (int, any) {
		if path != "/getupdates" {
			return 200, map[string]any{"ret": 0}
		}
		round++
		if round > 1 {
			return 200, map[string]any{"ret": 0, "data": map[string]any{"msgs": []any{}}}
		}
		return 200, map[string]any{"ret": 0, "data": map[string]any{
			"get_updates_buf": "BUF-2",
			"msgs": []any{
				map[string]any{
					"msgid":         "m1",
					"from_user_id":  "wxid_alice",
					"from_nickname": "爱丽丝",
					"context_token": "CTX-1",
					"item_list": []any{
						map[string]any{"type": 1, "text_item": map[string]any{"text": "帮我看看这个"}},
					},
				},
				map[string]any{
					"msgid":        "m2",
					"from_user_id": "bot_self",
					"message_type": 2,
					"item_list": []any{
						map[string]any{"type": 1, "text_item": map[string]any{"text": "机器人自己"}},
					},
				},
			},
		}}
	})

	adapter := &WeixinAdapter{Token: "WXTOKEN", SelfUserID: "bot_self", AccountName: "微信", BaseURL: ws.server.URL, Client: ws.server.Client()}
	out := make(chan Inbound, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = adapter.Start(ctx, out) }()

	select {
	case msg := <-out:
		if msg.Platform != PlatformWeixin {
			t.Fatalf("platform = %q", msg.Platform)
		}
		if msg.ChatID != "wxid_alice" || msg.UserID != "wxid_alice" {
			t.Fatalf("ids = %q/%q", msg.ChatID, msg.UserID)
		}
		if msg.UserName != "爱丽丝" {
			t.Fatalf("昵称 = %q", msg.UserName)
		}
		if msg.Text != "帮我看看这个" {
			t.Fatalf("正文 = %q", msg.Text)
		}
		if msg.ContextToken != "CTX-1" {
			t.Fatalf("context token = %q", msg.ContextToken)
		}
		if msg.MessageID != "m1" {
			t.Fatalf("message id = %q", msg.MessageID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("超时：没收到消息")
	}

	// 机器人自己那条必须被跳过。
	select {
	case msg := <-out:
		t.Fatalf("不该有第二条，收到 %+v", msg)
	case <-time.After(150 * time.Millisecond):
	}

	cancel()
	ws.mu.Lock()
	defer ws.mu.Unlock()
	// 至少两次 getupdates，第二次应带上第一轮拿到的游标。
	var bufs []any
	for _, req := range ws.requests {
		if req.Path == "/getupdates" {
			bufs = append(bufs, req.Body["get_updates_buf"])
		}
	}
	if len(bufs) < 2 {
		t.Fatalf("getupdates 次数 = %d", len(bufs))
	}
	if bufs[0] != "" {
		t.Fatalf("首次 buf 应为空，实际 %v", bufs[0])
	}
	if bufs[1] != "BUF-2" {
		t.Fatalf("第二次 buf = %v，期望 BUF-2", bufs[1])
	}
}

// TestWeixinAuthHeaders 验证请求带上 iLink 要求的三个头。
func TestWeixinAuthHeaders(t *testing.T) {
	ws := newWeixinServer(t, func(path string, body map[string]any) (int, any) {
		return 200, map[string]any{"ret": 0}
	})
	adapter := &WeixinAdapter{Token: "WXTOKEN", BaseURL: ws.server.URL, Client: ws.server.Client()}
	if err := adapter.Send(context.Background(), Outbound{ChatID: "wxid_a", Text: "hi", ContextToken: "CTX"}); err != nil {
		t.Fatalf("发送失败：%v", err)
	}

	ws.mu.Lock()
	defer ws.mu.Unlock()
	if len(ws.requests) != 1 {
		t.Fatalf("请求数 = %d", len(ws.requests))
	}
	req := ws.requests[0]
	if req.Authz != "Bearer WXTOKEN" {
		t.Fatalf("Authorization = %q", req.Authz)
	}
	if req.AuthType != "ilink_bot_token" {
		t.Fatalf("AuthorizationType = %q", req.AuthType)
	}
	if req.UIN == "" {
		t.Fatal("X-WECHAT-UIN 不能为空")
	}
}

// TestWeixinSendMessageShape 验证发送体形状：正文在 item_list 的 text_item，
// context_token 原样带回，换行转 CRLF。
func TestWeixinSendMessageShape(t *testing.T) {
	ws := newWeixinServer(t, func(path string, body map[string]any) (int, any) {
		return 200, map[string]any{"ret": 0}
	})
	adapter := &WeixinAdapter{Token: "T", SelfUserID: "bot_1", BaseURL: ws.server.URL, Client: ws.server.Client()}
	if err := adapter.Send(context.Background(), Outbound{
		ChatID:       "wxid_a",
		Text:         "第一行\n第二行",
		ContextToken: "CTX-9",
	}); err != nil {
		t.Fatalf("发送失败：%v", err)
	}

	ws.mu.Lock()
	defer ws.mu.Unlock()
	body := ws.requests[0].Body
	// base_info 必须存在。
	base, _ := body["base_info"].(map[string]any)
	if base == nil || base["channel_version"] != weixinChannelVersion {
		t.Fatalf("base_info = %+v", body["base_info"])
	}
	msg, _ := body["msg"].(map[string]any)
	if msg == nil {
		t.Fatal("缺少 msg")
	}
	if msg["to_user_id"] != "wxid_a" || msg["from_user_id"] != "bot_1" {
		t.Fatalf("from/to = %v/%v", msg["from_user_id"], msg["to_user_id"])
	}
	if msg["context_token"] != "CTX-9" {
		t.Fatalf("context_token = %v", msg["context_token"])
	}
	items, _ := msg["item_list"].([]any)
	if len(items) != 1 {
		t.Fatalf("item_list 长度 = %d", len(items))
	}
	item, _ := items[0].(map[string]any)
	textItem, _ := item["text_item"].(map[string]any)
	if textItem == nil {
		t.Fatal("缺少 text_item")
	}
	if got := textItem["text"]; got != "第一行\r\n第二行" {
		t.Fatalf("正文 = %q，期望 CRLF", got)
	}
}

// TestWeixinTokenExpiredStops 验证 token 失效时 Start 返回错误而不是无限重试。
func TestWeixinTokenExpiredStops(t *testing.T) {
	ws := newWeixinServer(t, func(path string, body map[string]any) (int, any) {
		return 401, map[string]any{"errcode": 401, "errmsg": "token expired"}
	})
	adapter := &WeixinAdapter{Token: "EXPIRED", BaseURL: ws.server.URL, Client: ws.server.Client()}
	err := adapter.Start(context.Background(), make(chan Inbound, 1))
	if err == nil {
		t.Fatal("token 失效应返回错误")
	}
	if !strings.Contains(err.Error(), "token expired") {
		t.Fatalf("错误未带平台原因：%v", err)
	}
}

// TestWeixinMissingToken 验证缺 token 直接报错。
func TestWeixinMissingToken(t *testing.T) {
	adapter := &WeixinAdapter{}
	if err := adapter.Start(context.Background(), make(chan Inbound, 1)); err == nil {
		t.Fatal("缺 token 应报错")
	}
}

// TestSplitByRunes 验证按 rune 切分不破坏多字节字符。
func TestSplitByRunes(t *testing.T) {
	text := strings.Repeat("汉", 10)
	chunks := splitByRunes(text, 4)
	if len(chunks) != 3 {
		t.Fatalf("片数 = %d", len(chunks))
	}
	var joined string
	for _, c := range chunks {
		if len([]rune(c)) > 4 {
			t.Fatalf("片超长：%q", c)
		}
		joined += c
	}
	if joined != text {
		t.Fatalf("拼回不一致：%q", joined)
	}
	// 单行短文本不分片。
	if got := splitByRunes("短", 4); len(got) != 1 {
		t.Fatalf("短文本被分片：%v", got)
	}
}
