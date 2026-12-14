package im

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newRegServer 起一个模拟飞书应用注册的服务。
func newRegServer(t *testing.T, handler func(form map[string]string) (int, any)) *FeishuRegistration {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("方法 = %s", r.Method)
		}
		// 必须是表单。传 JSON 会得到误导性的 auth method 错误，这里直接断言。
		if ct := r.Header.Get("Content-Type"); !strings.Contains(ct, "application/x-www-form-urlencoded") {
			t.Errorf("Content-Type = %q，必须是表单", ct)
		}
		_ = r.ParseForm()
		form := map[string]string{}
		for k := range r.PostForm {
			form[k] = r.PostForm.Get(k)
		}
		status, payload := handler(form)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = jsonEncode(w, payload)
	}))
	t.Cleanup(srv.Close)
	return &FeishuRegistration{BaseURL: srv.URL, Client: srv.Client()}
}

// TestFeishuRegistrationBegin 验证 begin 的请求参数与实测返回形状。
//
// 真实返回（2026-12-12 实测）：
//
//	{"device_code":"...","user_code":"PPM2-YE3Y",
//	 "verification_uri":"https://open.feishu.cn/page/launcher",
//	 "verification_uri_complete":"https://open.feishu.cn/page/launcher?user_code=PPM2-YE3Y",
//	 "expires_in":3600,"interval":5}
func TestFeishuRegistrationBegin(t *testing.T) {
	reg := newRegServer(t, func(form map[string]string) (int, any) {
		if form["action"] != "begin" {
			t.Errorf("action = %q", form["action"])
		}
		if form["archetype"] != "PersonalAgent" {
			t.Errorf("archetype = %q", form["archetype"])
		}
		if form["auth_method"] != "client_secret" {
			t.Errorf("auth_method = %q", form["auth_method"])
		}
		if form["request_user_info"] != "open_id" {
			t.Errorf("request_user_info = %q", form["request_user_info"])
		}
		return 200, map[string]any{
			"device_code":               "DEV-CODE-1",
			"user_code":                 "PPM2-YE3Y",
			"verification_uri":          "https://open.feishu.cn/page/launcher",
			"verification_uri_complete": "https://open.feishu.cn/page/launcher?user_code=PPM2-YE3Y",
			"expires_in":                3600,
			"interval":                  5,
		}
	})
	code, err := reg.Begin(context.Background())
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if code.DeviceCode != "DEV-CODE-1" {
		t.Fatalf("device code = %q", code.DeviceCode)
	}
	if code.UserCode != "PPM2-YE3Y" {
		t.Fatalf("user code = %q", code.UserCode)
	}
	if !strings.Contains(code.URL, "user_code=PPM2-YE3Y") {
		t.Fatalf("创建页地址 = %q", code.URL)
	}
	if code.Interval != 5*time.Second {
		t.Fatalf("间隔 = %v", code.Interval)
	}
	if time.Until(code.ExpiresAt) <= 0 {
		t.Fatal("过期时间应在将来")
	}
}

// TestFeishuRegistrationPollSuccess 验证拿到凭据时判成功。
func TestFeishuRegistrationPollSuccess(t *testing.T) {
	reg := newRegServer(t, func(form map[string]string) (int, any) {
		if form["action"] != "poll" || form["device_code"] != "DEV-1" {
			t.Errorf("轮询参数 = %+v", form)
		}
		return 200, map[string]any{
			"app_id": "cli_abc", "app_secret": "SECRET-XYZ", "open_id": "ou_creator",
		}
	})
	result := reg.Poll(context.Background(), "DEV-1")
	if result.State != FeishuQRSuccess {
		t.Fatalf("状态 = %q", result.State)
	}
	if result.Credentials.AppID != "cli_abc" || result.Credentials.AppSecret != "SECRET-XYZ" {
		t.Fatalf("凭据 = %+v", result.Credentials)
	}
	if result.Credentials.UserID != "ou_creator" {
		t.Fatalf("创建者 = %q", result.Credentials.UserID)
	}
}

// TestFeishuRegistrationPollStates 覆盖各中间态与终止态。
func TestFeishuRegistrationPollStates(t *testing.T) {
	cases := []struct {
		payload map[string]any
		want    FeishuQRLoginState
		slow    bool
	}{
		{map[string]any{"error": "authorization_pending"}, FeishuQRWaiting, false},
		{map[string]any{"error": "slow_down"}, FeishuQRWaiting, true},
		{map[string]any{"error": "access_denied"}, FeishuQRDenied, false},
		{map[string]any{"error": "expired_token"}, FeishuQRExpired, false},
		{map[string]any{}, FeishuQRWaiting, false},
	}
	for _, c := range cases {
		reg := newRegServer(t, func(map[string]string) (int, any) { return 200, c.payload })
		got := reg.Poll(context.Background(), "D")
		if got.State != c.want {
			t.Errorf("payload %+v → %q，期望 %q", c.payload, got.State, c.want)
		}
		if got.SlowDown != c.slow {
			t.Errorf("payload %+v SlowDown = %v", c.payload, got.SlowDown)
		}
	}
}

// TestFeishuRegistrationMissingFields 验证缺设备码时如实报错。
func TestFeishuRegistrationMissingFields(t *testing.T) {
	reg := newRegServer(t, func(map[string]string) (int, any) {
		return 200, map[string]any{"user_code": "X"}
	})
	if _, err := reg.Begin(context.Background()); err == nil {
		t.Fatal("缺设备码应报错")
	}
}

// TestFeishuRegistrationWaitStops 验证 Wait 在终止态停止。
func TestFeishuRegistrationWaitStops(t *testing.T) {
	polls := 0
	reg := newRegServer(t, func(map[string]string) (int, any) {
		polls++
		return 200, map[string]any{"error": "expired_token"}
	})
	code := FeishuQRCode{DeviceCode: "D", Interval: 10 * time.Millisecond}
	result := reg.Wait(context.Background(), code, nil)
	if result.State != FeishuQRExpired {
		t.Fatalf("状态 = %q", result.State)
	}
	if polls != 1 {
		t.Fatalf("轮询次数 = %d，终止态应立刻停", polls)
	}
}

// TestFeishuRegistrationWaitReportsStates 验证每个状态都回调。
func TestFeishuRegistrationWaitReportsStates(t *testing.T) {
	step := 0
	reg := newRegServer(t, func(map[string]string) (int, any) {
		step++
		if step == 1 {
			return 200, map[string]any{"error": "authorization_pending"}
		}
		return 200, map[string]any{"app_id": "cli_x", "app_secret": "s"}
	})
	code := FeishuQRCode{DeviceCode: "D", Interval: 10 * time.Millisecond}
	var seen []FeishuQRLoginState
	result := reg.Wait(context.Background(), code, func(r PollResult) {
		seen = append(seen, r.State)
	})
	if result.State != FeishuQRSuccess {
		t.Fatalf("最终 = %q", result.State)
	}
	if len(seen) < 2 || seen[0] != FeishuQRWaiting {
		t.Fatalf("回调序列 = %v", seen)
	}
}

// TestFeishuQRStateLabels 覆盖阶段中文说明。
func TestFeishuQRStateLabels(t *testing.T) {
	for _, s := range []FeishuQRLoginState{
		FeishuQRWaiting, FeishuQRSuccess, FeishuQRDenied, FeishuQRExpired, FeishuQRFailed,
	} {
		if s.Label() == string(s) {
			t.Errorf("%s 缺少中文说明", s)
		}
	}
}
