package im

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newLoginServer 起一个假的 iLink 登录服务。
func newLoginServer(t *testing.T, handler func(path string, query map[string]string) (int, any)) *WeixinLogin {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, weixinBotPrefix)
		query := map[string]string{}
		for k := range r.URL.Query() {
			query[k] = r.URL.Query().Get(k)
		}
		status, payload := handler(path, query)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if err := jsonEncode(w, payload); err != nil {
			t.Errorf("编码响应失败：%v", err)
		}
	}))
	t.Cleanup(srv.Close)
	return &WeixinLogin{BaseURL: srv.URL, Client: srv.Client()}
}

// TestWeixinLoginBegin 验证取二维码：形状与实测一致（qrcode + qrcode_img_content 是 URL）。
func TestWeixinLoginBegin(t *testing.T) {
	login := newLoginServer(t, func(path string, query map[string]string) (int, any) {
		if path != "/get_bot_qrcode" {
			t.Errorf("路径 = %q", path)
		}
		if query["bot_type"] != "3" {
			t.Errorf("bot_type = %q", query["bot_type"])
		}
		return 200, map[string]any{
			"qrcode":             "abc123",
			"qrcode_img_content": "https://liteapp.weixin.qq.com/q/EXAMPLE?qrcode=abc123&bot_type=3",
			"ret":                0,
		}
	})
	code, err := login.Begin(context.Background())
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if code.Code != "abc123" {
		t.Fatalf("码串 = %q", code.Code)
	}
	if !strings.HasPrefix(code.Image, "https://liteapp.weixin.qq.com/") {
		t.Fatalf("二维码内容 = %q", code.Image)
	}
	if time.Until(code.ExpiresAt) <= 0 {
		t.Fatal("过期时间应在将来")
	}
}

// TestWeixinLoginPollSuccess 验证登录成功时带回 token 与 bot id。
func TestWeixinLoginPollSuccess(t *testing.T) {
	login := newLoginServer(t, func(path string, query map[string]string) (int, any) {
		if query["qrcode"] != "abc123" {
			t.Errorf("qrcode = %q", query["qrcode"])
		}
		return 200, map[string]any{
			"status":       2,
			"bot_token":    "BOT-TOKEN-XYZ",
			"ilink_bot_id": "ilink_bot_42",
		}
	})
	result := login.Poll(context.Background(), "abc123")
	if result.State != QRSuccess {
		t.Fatalf("状态 = %q", result.State)
	}
	if result.Token != "BOT-TOKEN-XYZ" {
		t.Fatalf("token = %q", result.Token)
	}
	if result.BotID != "ilink_bot_42" {
		t.Fatalf("bot id = %q", result.BotID)
	}
}

// TestWeixinLoginPollStates 覆盖各阶段的数字与字符串两种状态形态。
func TestWeixinLoginPollStates(t *testing.T) {
	cases := []struct {
		payload any
		want    QRLoginState
	}{
		{map[string]any{"status": float64(0)}, QRWaiting},
		{map[string]any{"status": float64(1)}, QRScanned},
		{map[string]any{"status": float64(3)}, QRExpired},
		{map[string]any{"status": "pending"}, QRWaiting},
		{map[string]any{"status": "scanned"}, QRScanned},
		{map[string]any{"status": "expired"}, QRExpired},
		{map[string]any{"qrcode_status": "waiting"}, QRWaiting},
		// 实测值（2026-12-12 直连 iLink）：等待扫码是 "wait" 不是 "pending"。
		{map[string]any{"status": "wait"}, QRWaiting},
		{map[string]any{"status": "expired"}, QRExpired},
		{map[string]any{"status": "success", "bot_token": "T"}, QRSuccess},
		// 未知值不能判成失败，否则正常等待会让界面闪红并停轮询。
		{map[string]any{"status": "some_new_state"}, QRWaiting},
		// 手机点确认后服务端给 confirm/confirmed，必须算成功。曾把它们错放进
		// scanned，导致用户点完确认状态永远不前进、token 拿不到。
		{map[string]any{"status": "confirm", "bot_token": "T"}, QRSuccess},
		{map[string]any{"status": "confirmed", "bot_token": "T"}, QRSuccess},
		{map[string]any{"status": "authorized", "bot_token": "T"}, QRSuccess},
		// 扫码后、确认前的等待态。
		{map[string]any{"status": "confirmed_wait"}, QRScanned},
	}
	for _, c := range cases {
		login := newLoginServer(t, func(string, map[string]string) (int, any) { return 200, c.payload })
		if got := login.Poll(context.Background(), "x").State; got != c.want {
			t.Errorf("payload %+v → %q，期望 %q", c.payload, got, c.want)
		}
	}
}

// TestWeixinLoginPollTimeoutIsWaiting 验证状态接口超时按「仍在等待」处理，
// 不误报成失败（ZCode 专门注释了这个坑）。
func TestWeixinLoginPollTimeoutIsWaiting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 拖到客户端超时。
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()
	login := &WeixinLogin{BaseURL: srv.URL, Client: &http.Client{Timeout: 300 * time.Millisecond}}
	result := login.Poll(context.Background(), "x")
	if result.State != QRWaiting {
		t.Fatalf("超时状态 = %q，期望 waiting", result.State)
	}
}

// TestWeixinLoginSuccessWithoutToken 验证成功却没给 token 时如实报错。
func TestWeixinLoginSuccessWithoutToken(t *testing.T) {
	login := newLoginServer(t, func(string, map[string]string) (int, any) {
		return 200, map[string]any{"status": 2}
	})
	result := login.Poll(context.Background(), "x")
	if result.State != QRFailed {
		t.Fatalf("状态 = %q", result.State)
	}
	if !strings.Contains(result.Message, "bot_token") {
		t.Fatalf("原因 = %q", result.Message)
	}
}

// TestWeixinLoginWaitStopsOnExpired 验证 Wait 在过期时停止而不是一直轮询。
func TestWeixinLoginWaitStopsOnExpired(t *testing.T) {
	polls := 0
	login := newLoginServer(t, func(string, map[string]string) (int, any) {
		polls++
		return 200, map[string]any{"status": 3}
	})
	result := login.Wait(context.Background(), "x", nil)
	if result.State != QRExpired {
		t.Fatalf("状态 = %q", result.State)
	}
	if polls != 1 {
		t.Fatalf("轮询次数 = %d，过期应立即停止", polls)
	}
}

// TestWeixinLoginWaitReportsStates 验证 Wait 把每个状态都回调出去。
func TestWeixinLoginWaitReportsStates(t *testing.T) {
	step := 0
	login := newLoginServer(t, func(string, map[string]string) (int, any) {
		step++
		switch step {
		case 1:
			return 200, map[string]any{"status": 0}
		case 2:
			return 200, map[string]any{"status": 1}
		default:
			return 200, map[string]any{"status": 2, "bot_token": "T"}
		}
	})
	var seen []QRLoginState
	result := login.Wait(context.Background(), "x", func(r LoginResult) {
		seen = append(seen, r.State)
	})
	if result.State != QRSuccess {
		t.Fatalf("最终状态 = %q", result.State)
	}
	if len(seen) < 3 {
		t.Fatalf("回调次数 = %d，期望至少 3", len(seen))
	}
	if seen[0] != QRWaiting || seen[1] != QRScanned {
		t.Fatalf("回调序列 = %v", seen)
	}
}

// TestWeixinLoginQRStateLabels 覆盖阶段的中文说明。
func TestWeixinLoginQRStateLabels(t *testing.T) {
	cases := map[QRLoginState]string{
		QRWaiting: "请用微信扫描二维码",
		QRScanned: "已扫码，请在手机上确认",
		QRSuccess: "登录成功",
		QRExpired: "二维码已过期，请重新获取",
		QRFailed:  "登录失败",
	}
	for s, want := range cases {
		if got := s.Label(); got != want {
			t.Errorf("%s.Label() = %q，期望 %q", s, got, want)
		}
	}
}

// TestWeixinLoginRealWireShape 用实测的真实响应形状跑一遍，防止回归。
//
// 2026-12-12 直连 ilinkai.weixin.qq.com 观察到的两种响应：
//
//	{"ret":0,"status":"wait"}     —— 等待扫码（此前被误判成 failed）
//	{"ret":0,"status":"expired"}  —— 过期
func TestWeixinLoginRealWireShape(t *testing.T) {
	cases := []struct {
		name    string
		payload map[string]any
		want    QRLoginState
	}{
		{"wait", map[string]any{"ret": 0, "status": "wait"}, QRWaiting},
		{"expired", map[string]any{"ret": 0, "status": "expired"}, QRExpired},
		{
			"success",
			map[string]any{"ret": 0, "status": "success", "bot_token": "BT", "ilink_bot_id": "IB"},
			QRSuccess,
		},
	}
	for _, c := range cases {
		login := newLoginServer(t, func(string, map[string]string) (int, any) { return 200, c.payload })
		result := login.Poll(context.Background(), "x")
		if result.State != c.want {
			t.Errorf("%s: 状态 = %q，期望 %q", c.name, result.State, c.want)
		}
	}
}
