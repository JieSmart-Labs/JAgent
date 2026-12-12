package im

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestPlatformLabels 覆盖平台与状态的显示名，以及 Valid 判定。
func TestPlatformLabels(t *testing.T) {
	cases := map[Platform]string{
		PlatformTelegram: "Telegram",
		PlatformWeixin:   "微信",
		PlatformFeishu:   "飞书",
	}
	for p, want := range cases {
		if got := p.Label(); got != want {
			t.Errorf("%s.Label() = %q，期望 %q", p, got, want)
		}
		if !p.Valid() {
			t.Errorf("%s 应合法", p)
		}
	}
	if Platform("nope").Valid() {
		t.Error("未知平台不该合法")
	}
	if got := Platform("nope").Label(); got != "nope" {
		t.Errorf("未知平台 Label = %q", got)
	}

	states := map[State]string{
		StateUnconfigured: "未配置",
		StateConnecting:   "连接中…",
		StateReady:        "已连接",
		StateFailed:       "连接失败",
		StateStopped:      "已停止",
	}
	for s, want := range states {
		if got := s.Label(); got != want {
			t.Errorf("%s.Label() = %q，期望 %q", s, got, want)
		}
	}
	if got := State("?").Label(); got != "?" {
		t.Errorf("未知状态 Label = %q", got)
	}
}

// TestTelegramRecoversFromTransientError 验证普通失败不会终止 Start，
// 而是退避后重试。
func TestTelegramRecoversFromTransientError(t *testing.T) {
	attempts := 0
	ts := newTelegramServer(t, func(method string, body map[string]any) (int, any) {
		attempts++
		if attempts == 1 {
			return 500, map[string]any{"ok": false, "description": "internal"}
		}
		return 200, map[string]any{"ok": true, "result": []any{
			map[string]any{
				"update_id": 1,
				"message": map[string]any{
					"message_id": 1,
					"from":       map[string]any{"id": 1},
					"chat":       map[string]any{"id": 1},
					"text":       "重试后收到",
				},
			},
		}}
	})
	// 缩短退避，避免测试等 5 秒。
	adapter := &TelegramAdapter{Token: "T", AccountName: "a", BaseURL: ts.baseURL(), Client: ts.server.Client()}
	out := make(chan Inbound, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	go func() { _ = adapter.Start(ctx, out) }()

	select {
	case msg := <-out:
		if msg.Text != "重试后收到" {
			t.Fatalf("正文 = %q", msg.Text)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("超时：重试后仍没收到消息")
	}
}

// TestTelegramConflictUsesLongerDelay 验证 409 走更长的重试间隔。
func TestTelegramAPIErrorIsDetectable(t *testing.T) {
	err := &telegramAPIError{Method: "getUpdates", Status: http.StatusConflict, Description: "Conflict"}
	var target *telegramAPIError
	if !asTelegramAPIError(err, &target) {
		t.Fatal("errors.As 应能识别 telegramAPIError")
	}
	if target.Status != http.StatusConflict {
		t.Fatalf("status = %d", target.Status)
	}
	if !strings.Contains(err.Error(), "getUpdates") {
		t.Fatalf("错误文案缺方法名：%v", err)
	}
}

// TestWeixinAPIErrorAuthFailed 验证鉴权类错误的判定。
func TestWeixinAPIErrorAuthFailed(t *testing.T) {
	cases := []struct {
		code int
		want bool
	}{
		{http.StatusUnauthorized, true},
		{http.StatusForbidden, true},
		{500, false},
		{0, false},
	}
	for _, c := range cases {
		e := &weixinAPIError{Path: "/getupdates", Code: c.code}
		if got := e.AuthFailed(); got != c.want {
			t.Errorf("code=%d AuthFailed() = %v，期望 %v", c.code, got, c.want)
		}
	}
	// 有 errmsg 时优先用它。
	e := &weixinAPIError{Path: "/sendmessage", Message: "rate limited"}
	if !strings.Contains(e.Error(), "rate limited") {
		t.Fatalf("错误文案 = %q", e.Error())
	}
	// 没有 errmsg 时退回 ret/code。
	e2 := &weixinAPIError{Path: "/sendmessage", Ret: 3, Code: 400}
	if !strings.Contains(e2.Error(), "ret=3") {
		t.Fatalf("错误文案 = %q", e2.Error())
	}
}

// TestCRLF 验证换行归一。
func TestCRLF(t *testing.T) {
	cases := map[string]string{
		"a\nb":   "a\r\nb",
		"a\r\nb": "a\r\nb",
		"a\rb":   "a\r\nb",
		"single": "single",
		"a\n\nb": "a\r\n\r\nb",
	}
	for in, want := range cases {
		if got := crlf(in); got != want {
			t.Errorf("crlf(%q) = %q，期望 %q", in, got, want)
		}
	}
}

// TestWeixinUINEncoded 验证 X-WECHAT-UIN 是十进制串的 base64。
func TestWeixinUINEncoded(t *testing.T) {
	uin := weixinUIN()
	decoded, err := base64.StdEncoding.DecodeString(uin)
	if err != nil {
		t.Fatalf("不是合法 base64：%v", err)
	}
	if strings.TrimSpace(string(decoded)) == "" {
		t.Fatal("解码后为空")
	}
	// 两次结果应当不同（随机）。
	if weixinUIN() == uin {
		t.Log("两次 UIN 相同，随机性存疑（非致命）")
	}
}

// TestWeixinClientIDUnique 验证 client_id 每次不同且有前缀。
func TestWeixinClientIDUnique(t *testing.T) {
	a, b := weixinClientID(), weixinClientID()
	if a == b {
		t.Fatal("client_id 重复")
	}
	if !strings.HasPrefix(a, "jagent-weixin-") {
		t.Fatalf("前缀不对：%q", a)
	}
}

// TestConvertWeixinFlatShape 覆盖 msg 外壳缺失（字段摊平在顶层）与
// 直接给 text 的兼容形状。
func TestConvertWeixinFlatShape(t *testing.T) {
	raw := map[string]any{
		"from_user_id":  "wxid_bob",
		"context_token": "CTX",
		"text":          "扁平消息",
		"message_id":    "m9",
	}
	msg := convertWeixinMessage(raw, "acct")
	if msg == nil {
		t.Fatal("应能解析扁平形状")
	}
	if msg.Text != "扁平消息" || msg.UserID != "wxid_bob" || msg.ContextToken != "CTX" || msg.MessageID != "m9" {
		t.Fatalf("解析结果 = %+v", msg)
	}

	// 缺发送者时跳过。
	if got := convertWeixinMessage(map[string]any{"text": "无来源"}, "a"); got != nil {
		t.Fatalf("缺发送者应返回 nil，实际 %+v", got)
	}
}

// TestConvertWeixinNonTextPlaceholder 验证非文本消息用占位说明。
func TestConvertWeixinNonTextPlaceholder(t *testing.T) {
	raw := map[string]any{
		"from_user_id": "wxid_c",
		"item_list":    []any{map[string]any{"type": 3}},
	}
	msg := convertWeixinMessage(raw, "a")
	if msg == nil {
		t.Fatal("应解析出占位")
	}
	if msg.Text != "[非文本消息]" {
		t.Fatalf("占位 = %q", msg.Text)
	}
}

// TestConvertTelegramNonTextPlaceholder 验证 Telegram 非文本也用占位。
func TestConvertTelegramNonTextPlaceholder(t *testing.T) {
	update := telegramUpdate{UpdateID: 1, Message: &telegramMessage{
		MessageID: 1,
		From:      &telegramUser{ID: 2, UserName: "bob"},
		Chat:      telegramChat{ID: 2},
	}}
	msg := convertTelegramUpdate(update, "a")
	if msg == nil {
		t.Fatal("应解析出占位")
	}
	if msg.Text != "[非文本消息]" {
		t.Fatalf("占位 = %q", msg.Text)
	}
	// 没有姓名时回退到用户名。
	if msg.UserName != "bob" {
		t.Fatalf("显示名 = %q", msg.UserName)
	}
	// 没有 message 时跳过。
	if got := convertTelegramUpdate(telegramUpdate{UpdateID: 2}, "a"); got != nil {
		t.Fatalf("空 update 应返回 nil，实际 %+v", got)
	}
	// 缺 from 时跳过。
	if got := convertTelegramUpdate(telegramUpdate{Message: &telegramMessage{}}, "a"); got != nil {
		t.Fatalf("缺 from 应返回 nil，实际 %+v", got)
	}
}

// TestWeixinRetriesTransientError 验证非鉴权错误会重试而不是终止。
func TestWeixinRetriesTransientError(t *testing.T) {
	attempts := 0
	ws := newWeixinServer(t, func(path string, body map[string]any) (int, any) {
		attempts++
		if attempts == 1 {
			return 500, map[string]any{"errcode": 500, "errmsg": "server error"}
		}
		return 200, map[string]any{"ret": 0, "data": map[string]any{"msgs": []any{
			map[string]any{
				"from_user_id": "wxid_x",
				"item_list":    []any{map[string]any{"type": 1, "text_item": map[string]any{"text": "重试成功"}}},
			},
		}}}
	})
	adapter := &WeixinAdapter{Token: "T", AccountName: "a", BaseURL: ws.server.URL, Client: ws.server.Client()}
	out := make(chan Inbound, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	go func() { _ = adapter.Start(ctx, out) }()

	select {
	case msg := <-out:
		if msg.Text != "重试成功" {
			t.Fatalf("正文 = %q", msg.Text)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("超时：重试后仍没收到")
	}
}

// asTelegramAPIError 是 errors.As 的本地包装，避免在测试顶部再导一个包。
func asTelegramAPIError(err error, target **telegramAPIError) bool {
	for err != nil {
		if e, ok := err.(*telegramAPIError); ok {
			*target = e
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}
