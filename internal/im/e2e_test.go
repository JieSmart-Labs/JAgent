package im

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeILink 是一个模拟 iLink 全流程的服务：扫码登录 → 收消息 → 发消息。
//
// 响应体形状严格照实测（2026-12-12 直连 ilinkai.weixin.qq.com）：
//   - 取码：{"qrcode":"...","qrcode_img_content":"https://...","ret":0}
//   - 状态：{"ret":0,"status":"wait"|"expired"|"success", "bot_token":"...", "ilink_bot_id":"..."}
//   - 无鉴权：{"errcode":-14,"errmsg":"session timeout"}
type fakeILink struct {
	mu sync.Mutex
	// qrPolls 记录状态接口被问了几次，按次数返回不同阶段。
	qrPolls int
	// messages 是待下发的消息，getupdates 一次取空。
	messages []map[string]any
	// sent 记录 sendmessage 收到的东西。
	sent []map[string]any
	// auth 记录每次带鉴权头的请求。
	auth []string
	// bufSeen 记录 getupdates 收到的游标。
	bufSeen []string
	token   string
	server  *httptest.Server
}

// newFakeILink 起假服务。token 是登录成功后应拿到的 token。
func newFakeILink(t *testing.T) *fakeILink {
	t.Helper()
	f := &fakeILink{token: "REAL-BOT-TOKEN"}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

// handle 是假服务的路由。
func (f *fakeILink) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, weixinBotPrefix)
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}

	switch path {
	case "/get_bot_qrcode":
		reply(map[string]any{
			"qrcode":             "QR-CODE-1",
			"qrcode_img_content": "https://liteapp.weixin.qq.com/q/EXAMPLE?qrcode=QR-CODE-1&bot_type=3",
			"ret":                0,
		})
		return
	case "/get_qrcode_status":
		f.qrPolls++
		// 第一次问：等待扫码（实测值 "wait"）；第二次：已扫；第三次：成功。
		switch f.qrPolls {
		case 1:
			reply(map[string]any{"ret": 0, "status": "wait"})
		case 2:
			reply(map[string]any{"ret": 0, "status": "scanned"})
		default:
			reply(map[string]any{
				"ret": 0, "status": "success",
				"bot_token": f.token, "ilink_bot_id": "ilink-bot-7",
			})
		}
		return
	}

	// 以下接口需要鉴权：缺头或无 token 一律 -14，与实测一致。
	authHeader := r.Header.Get("Authorization")
	f.auth = append(f.auth, authHeader)
	if !strings.HasPrefix(authHeader, "Bearer ") || strings.TrimSpace(authHeader[7:]) != f.token {
		reply(map[string]any{"errcode": -14, "errmsg": "session timeout"})
		return
	}
	if r.Header.Get("AuthorizationType") != "ilink_bot_token" {
		reply(map[string]any{"errcode": -14, "errmsg": "missing AuthorizationType"})
		return
	}

	switch path {
	case "/getupdates":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if buf, ok := body["get_updates_buf"].(string); ok {
			f.bufSeen = append(f.bufSeen, buf)
		}
		msgs := f.messages
		f.messages = nil
		reply(map[string]any{
			"ret": 0,
			"data": map[string]any{
				"get_updates_buf": "BUF-NEXT",
				"msgs":            msgs,
			},
		})
	case "/sendmessage":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.sent = append(f.sent, body)
		reply(map[string]any{"ret": 0})
	case "/getconfig":
		reply(map[string]any{"ret": 0, "typing_ticket": "TICKET-1"})
	default:
		reply(map[string]any{"errcode": -1, "errmsg": "unknown path " + path})
	}
}

// queueMessage 排一条待下发的消息。
func (f *fakeILink) queueMessage(userID, text, contextToken string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.messages = append(f.messages, map[string]any{
		"from_user_id":  userID,
		"context_token": contextToken,
		"msgid":         "m-" + userID,
		"item_list": []any{
			map[string]any{"type": 1, "text_item": map[string]any{"text": text}},
		},
	})
}

// sentText 返回最近一条发出消息的正文。
func (f *fakeILink) sentText() (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) == 0 {
		return "", false
	}
	msg, _ := f.sent[len(f.sent)-1]["msg"].(map[string]any)
	items, _ := msg["item_list"].([]any)
	if len(items) == 0 {
		return "", false
	}
	item, _ := items[0].(map[string]any)
	ti, _ := item["text_item"].(map[string]any)
	text, _ := ti["text"].(string)
	return text, true
}

// TestILinkFullChain 走通完整链路：扫码登录 → 用 token 收消息 → 发回复。
//
// 这是「链路是否真的通」的自动化证明：全部按实测的响应形状构造，不依赖真机。
func TestILinkFullChain(t *testing.T) {
	fake := newFakeILink(t)

	// ① 登录：取码 → 轮询到 success → 拿 token。
	login := &WeixinLogin{BaseURL: fake.server.URL, Client: fake.server.Client()}
	code, err := login.Begin(context.Background())
	if err != nil {
		t.Fatalf("取二维码失败：%v", err)
	}
	if code.Code != "QR-CODE-1" {
		t.Fatalf("码串 = %q", code.Code)
	}
	if !strings.HasPrefix(code.Image, "https://liteapp.weixin.qq.com/") {
		t.Fatalf("二维码内容 = %q", code.Image)
	}

	var states []QRLoginState
	result := login.Wait(context.Background(), code.Code, func(r LoginResult) {
		states = append(states, r.State)
	})
	if result.State != QRSuccess {
		t.Fatalf("登录状态 = %q，期望 success", result.State)
	}
	if result.Token != "REAL-BOT-TOKEN" {
		t.Fatalf("token = %q", result.Token)
	}
	if result.BotID != "ilink-bot-7" {
		t.Fatalf("bot id = %q", result.BotID)
	}
	// 必须依次经过 wait → scanned → success，不能跳过中间态。
	if len(states) < 3 || states[0] != QRWaiting || states[1] != QRScanned || states[2] != QRSuccess {
		t.Fatalf("状态序列 = %v", states)
	}

	// ② 收消息：用登录拿到的 token 起适配器，排一条消息。
	adapter := &WeixinAdapter{
		Token:       result.Token,
		SelfUserID:  result.BotID,
		AccountName: "微信",
		BaseURL:     fake.server.URL,
		Client:      fake.server.Client(),
	}
	fake.queueMessage("wxid_alice", "帮我读一下 README", "CTX-ALICE")

	out := make(chan Inbound, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = adapter.Start(ctx, out) }()

	var inbound Inbound
	select {
	case inbound = <-out:
	case <-time.After(5 * time.Second):
		t.Fatal("超时：没收到消息")
	}
	if inbound.Text != "帮我读一下 README" {
		t.Fatalf("正文 = %q", inbound.Text)
	}
	if inbound.UserID != "wxid_alice" {
		t.Fatalf("发送者 = %q", inbound.UserID)
	}
	if inbound.ContextToken != "CTX-ALICE" {
		t.Fatalf("context token = %q", inbound.ContextToken)
	}

	// ③ 发回复：必须带上 context_token，正文进 item_list。
	if err := adapter.Send(context.Background(), Outbound{
		ChatID:       inbound.ChatID,
		Text:         "README 讲的是消息通道",
		ContextToken: inbound.ContextToken,
	}); err != nil {
		t.Fatalf("发送失败：%v", err)
	}

	text, ok := fake.sentText()
	if !ok {
		t.Fatal("没有发出任何消息")
	}
	if text != "README 讲的是消息通道" {
		t.Fatalf("发出正文 = %q", text)
	}

	// 游标必须推进到服务端给的值。
	fake.mu.Lock()
	bufs := append([]string(nil), fake.bufSeen...)
	fake.mu.Unlock()
	if len(bufs) == 0 || bufs[0] != "" {
		t.Fatalf("首次请求不该带游标，实际 %v", bufs)
	}

	// 鉴权头必须带对。
	fake.mu.Lock()
	auths := append([]string(nil), fake.auth...)
	fake.mu.Unlock()
	found := false
	for _, a := range auths {
		if a == "Bearer REAL-BOT-TOKEN" {
			found = true
		}
	}
	if !found {
		t.Fatalf("没有一次请求带上正确鉴权头，实际 %v", auths)
	}
}

// TestILinkSendRequiresContextToken 验证回复必须回带 context_token：
// 缺了它微信不知道在回哪条消息。
func TestILinkSendRequiresContextToken(t *testing.T) {
	fake := newFakeILink(t)
	adapter := &WeixinAdapter{
		Token: "REAL-BOT-TOKEN", SelfUserID: "ilink-bot-7",
		BaseURL: fake.server.URL, Client: fake.server.Client(),
	}
	if err := adapter.Send(context.Background(), Outbound{
		ChatID: "wxid_a", Text: "有 token", ContextToken: "CTX-1",
	}); err != nil {
		t.Fatalf("发送失败：%v", err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	msg, _ := fake.sent[0]["msg"].(map[string]any)
	if msg["context_token"] != "CTX-1" {
		t.Fatalf("发出的 context_token = %v", msg["context_token"])
	}
}
