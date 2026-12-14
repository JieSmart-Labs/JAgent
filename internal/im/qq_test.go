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

	"github.com/gorilla/websocket"
)

// qqTestServer 是假的 QQ 开放平台：一个 REST 端加一个 WebSocket 网关。
type qqTestServer struct {
	mu       sync.Mutex
	posts    []qqRecordedPost
	tokenReq []map[string]string
	tokenRsp func() (int, any)
	// gatewayURL 是 /gateway/bot 返回的地址；为空时返回本地 ws 地址。
	gatewayURL string
	// ws 是网关本地的 WebSocket 服务。
	ws       *httptest.Server
	rest     *httptest.Server
	upgrader websocket.Upgrader
}

// qqRecordedPost 是一条被记录的发消息请求。
type qqRecordedPost struct {
	Path  string
	Body  map[string]any
	Authz string
}

// newQQTestServer 起假服务。onConn 在每条 WebSocket 连接建立后调用一次。
func newQQTestServer(t *testing.T, onConn func(*websocket.Conn)) *qqTestServer {
	t.Helper()
	s := &qqTestServer{
		upgrader: websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }},
	}
	s.ws = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := s.upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		if onConn != nil {
			onConn(conn)
			return
		}
		// 没有人接管时，读到对端关闭为止。
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(s.ws.Close)

	s.rest = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case qqTokenPath:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			s.mu.Lock()
			s.tokenReq = append(s.tokenReq, body)
			rsp := s.tokenRsp
			s.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if rsp != nil {
				status, payload := rsp()
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(payload)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "test-token",
				"expires_in":   "7200",
			})
		case qqGatewayPath:
			s.mu.Lock()
			url := s.gatewayURL
			s.mu.Unlock()
			if url == "" {
				url = "ws" + strings.TrimPrefix(s.ws.URL, "http")
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"url": url})
		default:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			s.mu.Lock()
			s.posts = append(s.posts, qqRecordedPost{
				Path:  r.URL.Path,
				Body:  body,
				Authz: r.Header.Get("Authorization"),
			})
			s.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":        "ROBOT1.0_reply",
				"timestamp": "2026-07-21T10:30:00+08:00",
			})
		}
	}))
	t.Cleanup(s.rest.Close)
	return s
}

// recordedPosts 返回当前记录到的发消息请求。
func (s *qqTestServer) recordedPosts() []qqRecordedPost {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]qqRecordedPost, len(s.posts))
	copy(out, s.posts)
	return out
}

// newAdapter 构造一个指向假服务的适配器。
func (s *qqTestServer) newAdapter() *QQAdapter {
	return &QQAdapter{
		AppID:       "app-1",
		AppSecret:   "secret-1",
		AccountName: "QQ 主号",
		Client:      s.rest.Client(),
		BaseURL:     s.rest.URL,
		GatewayURL:  "ws" + strings.TrimPrefix(s.ws.URL, "http"),
	}
}

// writeJSON 往连接写一帧。
func writeJSON(t *testing.T, conn *websocket.Conn, v any) {
	t.Helper()
	if err := conn.WriteJSON(v); err != nil {
		t.Errorf("写 JSON 失败：%v", err)
	}
}

// TestQQConvertC2CMessage 验证单聊消息的字段映射与 ChatID 场景前缀。
func TestQQConvertC2CMessage(t *testing.T) {
	data := &qqMessageData{
		ID:          "msg-1",
		Content:     "  你好  ",
		MessageType: 0,
		Timestamp:   "2026-07-21T10:00:00+08:00",
		Author: &qqAuthor{
			ID:         "A1B2",
			UserOpenID: "user-open-1",
			Username:   "小明",
		},
	}
	msg := convertQQMessage("C2C_MESSAGE_CREATE", data, "QQ 主号")
	if msg == nil {
		t.Fatal("应解析出消息")
	}
	if msg.Platform != PlatformQQ {
		t.Fatalf("platform = %q", msg.Platform)
	}
	if msg.Text != "你好" {
		t.Fatalf("正文 = %q", msg.Text)
	}
	if msg.ChatID != "user:user-open-1" {
		t.Fatalf("chat = %q", msg.ChatID)
	}
	if msg.UserID != "user-open-1" {
		t.Fatalf("user = %q", msg.UserID)
	}
	if msg.UserName != "小明" {
		t.Fatalf("用户名 = %q", msg.UserName)
	}
	if msg.MessageID != "msg-1" {
		t.Fatalf("消息 id = %q", msg.MessageID)
	}
	if msg.Account != "QQ 主号" {
		t.Fatalf("account = %q", msg.Account)
	}
	if want := time.Date(2026, 7, 21, 2, 0, 0, 0, time.UTC); !msg.At.Equal(want) {
		t.Fatalf("时间 = %v，期望 %v", msg.At, want)
	}
}

// TestQQConvertGroupMessage 验证群 @ 消息用 group_openid 与 member_openid。
func TestQQConvertGroupMessage(t *testing.T) {
	data := &qqMessageData{
		ID:          "msg-2",
		Content:     " /今日天气 ",
		GroupOpenID: "group-open-1",
		MessageType: 0,
		Author: &qqAuthor{
			ID:             "A2",
			MemberOpenID:   "member-open-1",
			MemberNickname: "小红",
			Username:       "hong",
		},
	}
	msg := convertQQMessage("GROUP_AT_MESSAGE_CREATE", data, "QQ 主号")
	if msg == nil {
		t.Fatal("应解析出消息")
	}
	if msg.ChatID != "group:group-open-1" {
		t.Fatalf("chat = %q", msg.ChatID)
	}
	if msg.UserID != "member-open-1" {
		t.Fatalf("user = %q", msg.UserID)
	}
	if msg.UserName != "小红" {
		t.Fatalf("用户名应优先群昵称，实际 %q", msg.UserName)
	}
}

// TestQQSkipsBotAuthor 验证机器人自己的消息被跳过。
func TestQQSkipsBotAuthor(t *testing.T) {
	data := &qqMessageData{
		Content: "我是机器人",
		Author:  &qqAuthor{Bot: true, UserOpenID: "bot"},
	}
	if got := convertQQMessage("C2C_MESSAGE_CREATE", data, "a"); got != nil {
		t.Fatalf("机器人消息应跳过，实际 %+v", got)
	}
}

// TestQQGroupWithoutGroupOpenID 验证群消息缺 group_openid 时不产出。
func TestQQGroupWithoutGroupOpenID(t *testing.T) {
	data := &qqMessageData{Content: "x", Author: &qqAuthor{MemberOpenID: "m"}}
	if got := convertQQMessage("GROUP_AT_MESSAGE_CREATE", data, "a"); got != nil {
		t.Fatalf("缺 group_openid 应跳过，实际 %+v", got)
	}
}

// TestQQNonTextPlaceholder 验证非文本消息用占位说明。
func TestQQNonTextPlaceholder(t *testing.T) {
	cases := []struct {
		name string
		data qqMessageData
		want string
	}{
		{"图片", qqMessageData{Attachments: []qqAttachment{{ContentType: "image/jpeg"}}}, "[图片]"},
		{"语音", qqMessageData{Attachments: []qqAttachment{{ContentType: "voice"}}}, "[语音]"},
		{"文件", qqMessageData{Attachments: []qqAttachment{{ContentType: "file"}}}, "[文件]"},
		{"卡片", qqMessageData{MessageType: 3}, "[非文本消息]"},
		{"空正文", qqMessageData{}, "[非文本消息]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := tc.data
			data.Author = &qqAuthor{UserOpenID: "u"}
			msg := convertQQMessage("C2C_MESSAGE_CREATE", &data, "a")
			if msg == nil {
				t.Fatal("应产出占位")
			}
			if msg.Text != tc.want {
				t.Fatalf("占位 = %q，期望 %q", msg.Text, tc.want)
			}
		})
	}
}

// TestQQChatIDRoundTrip 验证 ChatID 的场景前缀能拼能拆。
func TestQQChatIDRoundTrip(t *testing.T) {
	cases := []struct {
		kind qqChatKind
		id   string
		want string
	}{
		{qqChatKindGroup, "g1", "group:g1"},
		{qqChatKindUser, "u1", "user:u1"},
	}
	for _, tc := range cases {
		got := qqChatIDOf(tc.kind, tc.id)
		if got != tc.want {
			t.Fatalf("qqChatIDOf = %q，期望 %q", got, tc.want)
		}
		kind, id, err := parseQQChatID(got)
		if err != nil {
			t.Fatalf("parseQQChatID(%q) 报错：%v", got, err)
		}
		if kind != tc.kind || id != tc.id {
			t.Fatalf("拆回 (%v, %q)，期望 (%v, %q)", kind, id, tc.kind, tc.id)
		}
	}
}

// TestQQParseChatIDRejectsBadInput 验证没有场景前缀或空 id 时报错而不是猜。
func TestQQParseChatIDRejectsBadInput(t *testing.T) {
	for _, chatID := range []string{"", "g1", "group:", "user:"} {
		if _, _, err := parseQQChatID(chatID); err == nil {
			t.Errorf("parseQQChatID(%q) 应报错", chatID)
		}
	}
}

// TestQQMissingCredentials 验证缺凭证时 Start/Send 都报错。
func TestQQMissingCredentials(t *testing.T) {
	adapter := &QQAdapter{}
	if err := adapter.Start(context.Background(), make(chan Inbound, 1)); err == nil {
		t.Fatal("缺凭证 Start 应报错")
	}
	if err := adapter.Send(context.Background(), Outbound{ChatID: "user:u", Text: "x"}); err == nil {
		t.Fatal("缺凭证 Send 应报错")
	}
}

// TestQQEmptySend 验证空正文不发请求。
func TestQQEmptySend(t *testing.T) {
	s := newQQTestServer(t, nil)
	adapter := s.newAdapter()
	if err := adapter.Send(context.Background(), Outbound{ChatID: "user:u1", Text: "  \n"}); err != nil {
		t.Fatalf("空正文不该报错：%v", err)
	}
	if got := s.recordedPosts(); len(got) != 0 {
		t.Fatalf("空正文不该发请求，实际 %d 条", len(got))
	}
}

// TestQQSendRoutesByChatPrefix 验证群聊与单聊走不同路径，且带鉴权头。
func TestQQSendRoutesByChatPrefix(t *testing.T) {
	s := newQQTestServer(t, nil)
	adapter := s.newAdapter()

	if err := adapter.Send(context.Background(), Outbound{ChatID: "group:g1", Text: "群消息", ReplyTo: "msg-1"}); err != nil {
		t.Fatalf("群消息发送失败：%v", err)
	}
	if err := adapter.Send(context.Background(), Outbound{ChatID: "user:u1", Text: "私聊"}); err != nil {
		t.Fatalf("私聊发送失败：%v", err)
	}

	posts := s.recordedPosts()
	if len(posts) != 2 {
		t.Fatalf("请求数 = %d，期望 2", len(posts))
	}
	if posts[0].Path != "/v2/groups/g1/messages" {
		t.Fatalf("群消息路径 = %q", posts[0].Path)
	}
	if posts[1].Path != "/v2/users/u1/messages" {
		t.Fatalf("私聊路径 = %q", posts[1].Path)
	}
	if posts[0].Body["content"] != "群消息" {
		t.Fatalf("正文 = %v", posts[0].Body["content"])
	}
	if posts[0].Body["msg_id"] != "msg-1" {
		t.Fatalf("被动回复应带 msg_id，实际 %v", posts[0].Body["msg_id"])
	}
	if _, ok := posts[1].Body["msg_id"]; ok {
		t.Fatalf("主动消息不该带 msg_id")
	}
	if posts[0].Authz != "QQBot test-token" {
		t.Fatalf("鉴权头 = %q", posts[0].Authz)
	}
}

// TestQQSendSplitsLongText 验证超长正文分成多条，msg_seq 递增。
func TestQQSendSplitsLongText(t *testing.T) {
	s := newQQTestServer(t, nil)
	adapter := s.newAdapter()
	long := strings.Repeat("字", qqTextLimit+10)
	if err := adapter.Send(context.Background(), Outbound{ChatID: "user:u1", Text: long, ReplyTo: "m"}); err != nil {
		t.Fatalf("发送失败：%v", err)
	}
	posts := s.recordedPosts()
	if len(posts) != 2 {
		t.Fatalf("分片数 = %d，期望 2", len(posts))
	}
	if posts[0].Body["msg_seq"] != float64(1) || posts[1].Body["msg_seq"] != float64(2) {
		t.Fatalf("msg_seq 应递增，实际 %v / %v", posts[0].Body["msg_seq"], posts[1].Body["msg_seq"])
	}
}

// TestQQSendBusinessError 验证 err_code 非零时报错，且错误不带 token。
func TestQQSendBusinessError(t *testing.T) {
	s := newQQTestServer(t, nil)
	s.rest.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == qqTokenPath {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "test-token", "expires_in": "7200"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		// 官方明确：业务失败也可能 HTTP 200，只看 err_code。
		_ = json.NewEncoder(w).Encode(map[string]any{
			"err_code": 40054005,
			"message":  "消息被去重",
			"trace_id": "t",
		})
	})
	adapter := s.newAdapter()
	err := adapter.Send(context.Background(), Outbound{ChatID: "user:u1", Text: "x"})
	if err == nil {
		t.Fatal("err_code 非零应报错")
	}
	if !strings.Contains(err.Error(), "40054005") {
		t.Fatalf("错误应带错误码：%v", err)
	}
	if strings.Contains(err.Error(), "test-token") || strings.Contains(err.Error(), "secret-1") {
		t.Fatalf("错误文案泄露了凭据：%v", err)
	}
}

// TestQQTokenErrorIsFatal 验证换 token 的业务错误被识别为不可恢复，且不泄露密钥。
func TestQQTokenErrorIsFatal(t *testing.T) {
	s := newQQTestServer(t, func(conn *websocket.Conn) {
		writeJSON(t, conn, map[string]any{"op": qqOpHello, "d": map[string]any{"heartbeat_interval": 30000}})
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})
	s.tokenRsp = func() (int, any) {
		return http.StatusOK, map[string]any{"code": 100016, "message": "invalid appid or secret"}
	}
	adapter := s.newAdapter()
	err := adapter.Start(context.Background(), make(chan Inbound, 1))
	if err == nil {
		t.Fatal("凭据错误应返回错误")
	}
	if !isFatal(err) {
		t.Fatalf("应识别为致命错误，实际 %v", err)
	}
	if strings.Contains(err.Error(), "secret-1") {
		t.Fatalf("错误文案泄露了 AppSecret：%v", err)
	}
	if !strings.Contains(err.Error(), "100016") {
		t.Fatalf("错误应带错误码：%v", err)
	}
}

// isFatal 判断错误链里是否有 qqFatalError。
func isFatal(err error) bool {
	for err != nil {
		if _, ok := err.(*qqFatalError); ok {
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// TestQQTokenTTLParsesBothShapes 验证 expires_in 的字符串与数字两种形态。
func TestQQTokenTTLParsesBothShapes(t *testing.T) {
	cases := map[string]time.Duration{
		`"7200"`:  7200 * time.Second,
		`7200`:    7200 * time.Second,
		``:        2 * time.Hour,
		`"bogus"`: 2 * time.Hour,
		`0`:       2 * time.Hour,
	}
	for raw, want := range cases {
		got := qqTokenTTL(json.RawMessage(raw))
		if got != want {
			t.Errorf("qqTokenTTL(%q) = %s，期望 %s", raw, got, want)
		}
	}
}

// TestQQPlatform 验证平台标识与显示名。
func TestQQPlatform(t *testing.T) {
	adapter := &QQAdapter{}
	if adapter.Platform() != PlatformQQ {
		t.Fatalf("platform = %q", adapter.Platform())
	}
	if PlatformQQ.Label() != "QQ" {
		t.Fatalf("label = %q", PlatformQQ.Label())
	}
	if !PlatformQQ.Valid() {
		t.Fatal("PlatformQQ 应 Valid")
	}
}

// TestQQStartHandshake 验证 Hello → Identify → READY → 一条群消息的完整链路，
// 并确认游标在消息交给上层之后才推进。
func TestQQStartHandshake(t *testing.T) {
	received := make(chan Inbound, 4)
	var identify struct {
		Op int `json:"op"`
		D  struct {
			Token   string `json:"token"`
			Intents int    `json:"intents"`
			Shard   []int  `json:"shard"`
		} `json:"d"`
	}
	s := newQQTestServer(t, func(conn *websocket.Conn) {
		writeJSON(t, conn, map[string]any{"op": qqOpHello, "d": map[string]any{"heartbeat_interval": 30000}})
		var raw []byte
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("读 Identify 失败：%v", err)
			return
		}
		if err := json.Unmarshal(raw, &identify); err != nil {
			t.Errorf("Identify 不是合法 JSON：%v", err)
			return
		}
		writeJSON(t, conn, map[string]any{
			"op": qqOpDispatch, "s": 1, "t": "READY",
			"d": map[string]any{"session_id": "sess-1", "user": map[string]any{"id": "bot"}},
		})
		writeJSON(t, conn, map[string]any{
			"op": qqOpDispatch, "s": 2, "t": "GROUP_AT_MESSAGE_CREATE",
			"d": map[string]any{
				"id":           "msg-9",
				"content":      "hi",
				"group_openid": "g1",
				"message_type": 0,
				"author":       map[string]any{"member_openid": "m1", "member_nickname": "小明", "bot": false},
			},
		})
		// 保持连接，避免适配器把「服务端关闭」当成断线而重连。
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})

	adapter := s.newAdapter()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() { _ = adapter.Start(ctx, received) }()

	select {
	case msg := <-received:
		if msg.Text != "hi" || msg.ChatID != "group:g1" {
			t.Fatalf("收到 %+v", msg)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("未收到消息")
	}

	// Identify 的内容是协议契约，必须逐项对上。
	if identify.Op != qqOpIdentify {
		t.Fatalf("op = %d，期望 %d", identify.Op, qqOpIdentify)
	}
	if identify.D.Token != "QQBot test-token" {
		t.Fatalf("Identify token = %q", identify.D.Token)
	}
	if identify.D.Intents != qqIntentGroupAndC2C {
		t.Fatalf("intents = %d，期望 %d", identify.D.Intents, qqIntentGroupAndC2C)
	}
	if len(identify.D.Shard) != 2 || identify.D.Shard[0] != 0 || identify.D.Shard[1] != 1 {
		t.Fatalf("shard = %v", identify.D.Shard)
	}

	// 游标在消息交给上层之后才推进。
	deadline := time.Now().Add(2 * time.Second)
	for {
		if seq, ok := adapter.seq(); ok && seq == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("游标未推进到 2")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if sessionID, _ := adapter.cursor(); sessionID != "sess-1" {
		t.Fatalf("会话 id = %q", sessionID)
	}
}

// TestQQHeartbeatCarriesSeq 验证心跳带最近的 s；还没收到过事件时为 null。
func TestQQHeartbeatCarriesSeq(t *testing.T) {
	heartbeats := make(chan map[string]any, 4)
	s := newQQTestServer(t, func(conn *websocket.Conn) {
		writeJSON(t, conn, map[string]any{"op": qqOpHello, "d": map[string]any{"heartbeat_interval": 40}})
		_, _, _ = conn.ReadMessage() // Identify
		writeJSON(t, conn, map[string]any{"op": qqOpDispatch, "s": 7, "t": "READY", "d": map[string]any{"session_id": "s"}})
		for {
			var payload map[string]any
			if err := conn.ReadJSON(&payload); err != nil {
				return
			}
			if payload["op"] == float64(qqOpHeartbeat) {
				heartbeats <- payload
			}
		}
	})
	adapter := s.newAdapter()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() { _ = adapter.Start(ctx, make(chan Inbound, 4)) }()

	select {
	case hb := <-heartbeats:
		if hb["d"] != float64(7) {
			t.Fatalf("心跳 d = %v，期望 7", hb["d"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("未收到心跳")
	}
}

// TestQQGatewayRequiresURL 验证网关响应缺 url 时报错而不是用空地址拨号。
func TestQQGatewayRequiresURL(t *testing.T) {
	s := newQQTestServer(t, nil)
	s.rest.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case qqTokenPath:
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": "7200"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	})
	adapter := s.newAdapter()
	adapter.GatewayURL = ""
	_, err := adapter.fetchGateway(context.Background())
	if err == nil || !strings.Contains(err.Error(), "url") {
		t.Fatalf("缺 url 应报错，实际 %v", err)
	}
}

// TestQQFatalCloseCode 验证机器人被封禁的关闭码被判为致命错误。
func TestQQFatalCloseCode(t *testing.T) {
	s := newQQTestServer(t, func(conn *websocket.Conn) {
		writeJSON(t, conn, map[string]any{"op": qqOpHello, "d": map[string]any{"heartbeat_interval": 30000}})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(qqCloseBotBanned, "banned"))
	})
	adapter := s.newAdapter()
	err := adapter.Start(context.Background(), make(chan Inbound, 1))
	if err == nil || !isFatal(err) {
		t.Fatalf("封禁应返回致命错误，实际 %v", err)
	}
}

// TestQQResumeAfterReconnect 验证已持久化会话时首轮连接就走 Resume 而不是
// Identify，并带上原样的 session_id 与 seq。
func TestQQResumeAfterReconnect(t *testing.T) {
	resumed := make(chan map[string]any, 4)
	s := newQQTestServer(t, func(conn *websocket.Conn) {
		writeJSON(t, conn, map[string]any{"op": qqOpHello, "d": map[string]any{"heartbeat_interval": 30000}})
		var payload map[string]any
		if err := conn.ReadJSON(&payload); err != nil {
			return
		}
		resumed <- payload
		// 保持连接，等待测试结束被取消。
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})
	adapter := s.newAdapter()
	seq := int64(5)
	adapter.setCursor("sess-r", &seq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() { _ = adapter.Start(ctx, make(chan Inbound, 4)) }()

	select {
	case payload := <-resumed:
		if payload["op"] != float64(qqOpResume) {
			t.Fatalf("op = %v，期望 Resume(%d)", payload["op"], qqOpResume)
		}
		d, _ := payload["d"].(map[string]any)
		if d["session_id"] != "sess-r" {
			t.Fatalf("resume session = %v", d["session_id"])
		}
		if d["seq"] != float64(5) {
			t.Fatalf("resume seq = %v", d["seq"])
		}
		if d["token"] != "QQBot test-token" {
			t.Fatalf("resume token = %v", d["token"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("重连未走 Resume")
	}
}

// TestQQErrorMessages 逐个验证错误文案：带错误码、标明来源、不含凭据。
func TestQQErrorMessages(t *testing.T) {
	withCode := (&qqAPIError{Method: "/v2/users/u/messages", Status: 200, Code: 40054007, Message: "消息长度超限"}).Error()
	if !strings.Contains(withCode, "err_code=40054007") || !strings.Contains(withCode, "消息长度超限") {
		t.Fatalf("带错误码的文案不对：%q", withCode)
	}
	withStatus := (&qqAPIError{Method: "/v2/groups/g/messages", Status: 403, Message: "forbidden"}).Error()
	if !strings.Contains(withStatus, "HTTP 403") {
		t.Fatalf("无错误码时应带 HTTP 状态：%q", withStatus)
	}
	for _, msg := range []string{withCode, withStatus} {
		if strings.Contains(msg, "QQBot ") || strings.Contains(msg, "secret-1") {
			t.Fatalf("错误文案泄露凭据：%q", msg)
		}
	}
}

// TestQQErrMessage 验证从错误响应里取文案的三种分支。
func TestQQErrMessage(t *testing.T) {
	if got := qqErrMessage([]byte(`{"err_code":40054005,"message":"消息被去重"}`)); got != "消息被去重" {
		t.Fatalf("有 message 时取 message，实际 %q", got)
	}
	if got := qqErrMessage([]byte(`{"err_code":40054016}`)); !strings.Contains(got, "40054016") {
		t.Fatalf("无 message 时应有错误码，实际 %q", got)
	}
	if got := qqErrMessage([]byte(`not json`)); got == "" {
		t.Fatal("不可解析时应给出非空说明")
	}
}

// TestQQInvalidSessionResetsCursor 验证会话失效时清掉恢复游标，下一轮重新
// Identify 而不是无限 Resume 一个失效会话。
func TestQQInvalidSessionResetsCursor(t *testing.T) {
	s := newQQTestServer(t, func(conn *websocket.Conn) {
		writeJSON(t, conn, map[string]any{"op": qqOpHello, "d": map[string]any{"heartbeat_interval": 30000}})
		_, _, _ = conn.ReadMessage()
		writeJSON(t, conn, map[string]any{"op": qqOpInvalidSession, "d": true})
		// 保持连接，让适配器读到 InvalidSession 后自己返回并重连。
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})
	adapter := s.newAdapter()
	seq := int64(9)
	adapter.setCursor("sess-old", &seq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() { _ = adapter.Start(ctx, make(chan Inbound, 1)) }()

	deadline := time.Now().Add(2 * time.Second)
	for {
		if sessionID, _ := adapter.cursor(); sessionID == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("会话失效后游标未被清空")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestQQGatewayRejectsToken 验证网关返回 401 时报错并清掉缓存的 token。
func TestQQGatewayRejectsToken(t *testing.T) {
	s := newQQTestServer(t, nil)
	s.rest.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == qqTokenPath {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "stale", "expires_in": "7200"})
			return
		}
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	})
	adapter := s.newAdapter()
	_, err := adapter.fetchGateway(context.Background())
	if err == nil || !strings.Contains(err.Error(), "鉴权失败") {
		t.Fatalf("401 应报鉴权失败，实际 %v", err)
	}
	if adapter.token != "" {
		t.Fatalf("401 后应清掉缓存 token，实际 %q", adapter.token)
	}
}

// TestQQDispatchUnknownEventAdvancesCursor 验证不关心的事件也推进游标，
// 且不会阻塞后续消息。
func TestQQDispatchUnknownEventAdvancesCursor(t *testing.T) {
	adapter := &QQAdapter{AccountName: "a"}
	out := make(chan Inbound, 1)
	if handled := adapter.dispatch(context.Background(), qqWSPayload{Op: qqOpDispatch, T: "GROUP_ADD_ROBOT"}, out); !handled {
		t.Fatal("不关心的事件应标记为可推进")
	}
	if len(out) != 0 {
		t.Fatal("不关心的事件不该产出消息")
	}
}

// TestQQDispatchMalformedMessageAdvancesCursor 验证解析失败的消息不会卡住游标。
func TestQQDispatchMalformedMessageAdvancesCursor(t *testing.T) {
	adapter := &QQAdapter{AccountName: "a"}
	out := make(chan Inbound, 1)
	payload := qqWSPayload{Op: qqOpDispatch, T: "C2C_MESSAGE_CREATE", D: json.RawMessage(`"not an object"`)}
	if handled := adapter.dispatch(context.Background(), payload, out); !handled {
		t.Fatal("解析失败的消息也应推进游标，否则后续事件永远处理不了")
	}
}

// TestQQDispatchStopsOnContextCancel 验证 ctx 结束时消息未交给上层、游标不推进。
func TestQQDispatchStopsOnContextCancel(t *testing.T) {
	adapter := &QQAdapter{AccountName: "a"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	blocked := make(chan Inbound) // 无缓冲且无人读，写会阻塞
	payload := qqWSPayload{
		Op: qqOpDispatch, T: "C2C_MESSAGE_CREATE",
		D: json.RawMessage(`{"id":"m","content":"hi","author":{"user_openid":"u"}}`),
	}
	if handled := adapter.dispatch(ctx, payload, blocked); handled {
		t.Fatal("ctx 结束时不应标记为可推进")
	}
}

// TestQQDefaults 验证空 BaseURL/Client 时的默认值。
func TestQQDefaults(t *testing.T) {
	adapter := &QQAdapter{}
	if got := adapter.apiBase(); got != qqAPIBase {
		t.Fatalf("默认 BaseURL = %q，期望 %q", got, qqAPIBase)
	}
	if adapter.httpClient() == nil {
		t.Fatal("默认 HTTP 客户端不应为 nil")
	}
}

// TestQQTokenResponseNotJSON 验证 token 响应不可解析时报错而不是当作成功。
func TestQQTokenResponseNotJSON(t *testing.T) {
	s := newQQTestServer(t, nil)
	s.rest.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not json"))
	})
	adapter := s.newAdapter()
	if _, err := adapter.ensureToken(context.Background()); err == nil {
		t.Fatal("不可解析的 token 响应应报错")
	}
}

// TestQQPassiveReplyChunkCap 验证被动回复不超过平台次数上限，且末片带截断说明。
func TestQQPassiveReplyChunkCap(t *testing.T) {
	s := newQQTestServer(t, nil)
	adapter := s.newAdapter()
	// 造出明显超过上限的正文：qqMaxReplyChunks 片都装不下。
	long := strings.Repeat("字", qqTextLimit*qqMaxReplyChunks+qqTextLimit)
	if err := adapter.Send(context.Background(), Outbound{ChatID: "user:u1", Text: long, ReplyTo: "m"}); err != nil {
		t.Fatalf("发送失败：%v", err)
	}
	posts := s.recordedPosts()
	if len(posts) != qqMaxReplyChunks {
		t.Fatalf("分片数 = %d，期望 %d（被动回复上限）", len(posts), qqMaxReplyChunks)
	}
	last := posts[len(posts)-1].Body["content"].(string)
	if !strings.Contains(last, "已截断") {
		t.Fatalf("末片应带截断说明，实际 %q", last)
	}
}

// TestQQActiveMessageNotChunkCapped 验证主动消息不受被动回复次数限制。
func TestQQActiveMessageNotChunkCapped(t *testing.T) {
	s := newQQTestServer(t, nil)
	adapter := s.newAdapter()
	long := strings.Repeat("字", qqTextLimit*qqMaxReplyChunks+qqTextLimit)
	if err := adapter.Send(context.Background(), Outbound{ChatID: "user:u1", Text: long}); err != nil {
		t.Fatalf("发送失败：%v", err)
	}
	if got := len(s.recordedPosts()); got <= qqMaxReplyChunks {
		t.Fatalf("主动消息不该被次数上限截断，实际 %d 片", got)
	}
}
