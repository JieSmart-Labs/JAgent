package im

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/netproxy"
)

// 飞书自建应用的扫码创建（设备码流程）。
//
// 协议来自飞书官方 Go SDK 的 scene/registration 包
// （github.com/larksuite/oapi-sdk-go 的 scene/registration/registration.go），
// 实测可用（2026-12-12）：
//
//	POST https://accounts.feishu.cn/oauth/v1/app/registration
//	  Content-Type: application/x-www-form-urlencoded
//	  begin: action=begin&archetype=PersonalAgent&auth_method=client_secret&request_user_info=open_id
//	  poll:  action=poll&device_code=<device_code>
//
// begin 返回 device_code、user_code 与 verification_uri_complete；把后者转成
// 二维码给用户扫，用户在飞书里确认后 poll 会返回应用凭据。
//
// 注意：参数是表单而不是 JSON。用 JSON 会得到
// 「The app registration request auth method is unsupported.」这种误导性的错误。
const (
	// feishuRegistrationEndpoint 是应用注册的固定路径。
	feishuRegistrationEndpoint = "/oauth/v1/app/registration"
	// feishuAccountsHost 是国内版飞书的账号域名。
	feishuAccountsHost = "https://accounts.feishu.cn"
	// feishuAccountsHostLark 是海外版 Lark 的账号域名。
	feishuAccountsHostLark = "https://accounts.larksuite.com"
	// feishuRegistrationDefaultInterval 是服务端没给 interval 时的轮询间隔。
	feishuRegistrationDefaultInterval = 5 * time.Second
	// feishuRegistrationSlowDown 是服务端要求 slow_down 时额外增加的间隔。
	feishuRegistrationSlowDown = 5 * time.Second
	// feishuRegistrationTimeout 是单次请求的超时。
	feishuRegistrationTimeout = 30 * time.Second
)

// FeishuQRLoginState 是飞书扫码创建应用的阶段。
type FeishuQRLoginState string

const (
	// FeishuQRWaiting 表示二维码已生成，等待用户扫码确认。
	FeishuQRWaiting FeishuQRLoginState = "waiting"
	// FeishuQRSuccess 表示创建成功，已拿到应用凭据。
	FeishuQRSuccess FeishuQRLoginState = "success"
	// FeishuQRDenied 表示用户在页面上拒绝。
	FeishuQRDenied FeishuQRLoginState = "denied"
	// FeishuQRExpired 表示设备码过期。
	FeishuQRExpired FeishuQRLoginState = "expired"
	// FeishuQRFailed 表示其他失败。
	FeishuQRFailed FeishuQRLoginState = "failed"
)

// Label 返回阶段的中文说明。
func (s FeishuQRLoginState) Label() string {
	switch s {
	case FeishuQRWaiting:
		return "请用飞书扫码并在页面上确认创建"
	case FeishuQRSuccess:
		return "创建成功"
	case FeishuQRDenied:
		return "已取消"
	case FeishuQRExpired:
		return "二维码已过期，请重新获取"
	case FeishuQRFailed:
		return "创建失败"
	}
	return string(s)
}

// FeishuQRCode 是一次应用创建会话的二维码信息。
type FeishuQRCode struct {
	// DeviceCode 是轮询用的设备码，不要展示给用户。
	DeviceCode string
	// UserCode 是页面上显示的短码。
	UserCode string
	// URL 是创建页地址，转成二维码给用户扫。
	URL string
	// Interval 是服务端要求的轮询间隔。
	Interval time.Duration
	// ExpiresAt 是设备码过期时间。
	ExpiresAt time.Time
}

// FeishuAppCredentials 是创建成功后拿到的应用凭据。
type FeishuAppCredentials struct {
	AppID     string
	AppSecret string
	// UserID 是创建者的 open_id。
	UserID string
}

// FeishuRegistration 是飞书扫码创建应用的客户端。
type FeishuRegistration struct {
	// Domain 是 feishu 或 lark，默认 feishu。
	Domain string
	// BaseURL 覆盖账号域名，测试用它指向 httptest 服务。
	BaseURL string
	// Client 是 HTTP 客户端；为零时按需构造带系统代理的客户端。
	Client *http.Client
}

// accountsHost 返回账号域名。
func (r *FeishuRegistration) accountsHost() string {
	if r.BaseURL != "" {
		return r.BaseURL
	}
	if strings.EqualFold(r.Domain, feishuDomainLark) {
		return feishuAccountsHostLark
	}
	return feishuAccountsHost
}

// httpClient 返回 HTTP 客户端。
func (r *FeishuRegistration) httpClient() *http.Client {
	if r.Client != nil {
		return r.Client
	}
	return &http.Client{Transport: netproxy.Transport()}
}

// Begin 开始一次应用创建，返回可扫码的地址。
func (r *FeishuRegistration) Begin(ctx context.Context) (FeishuQRCode, error) {
	form := url.Values{
		"action":            {"begin"},
		"archetype":         {"PersonalAgent"},
		"auth_method":       {"client_secret"},
		"request_user_info": {"open_id"},
	}
	payload, err := r.post(ctx, form)
	if err != nil {
		return FeishuQRCode{}, err
	}
	deviceCode := firstString(payload, "device_code")
	complete := firstString(payload, "verification_uri_complete")
	if deviceCode == "" || complete == "" {
		return FeishuQRCode{}, errors.New("飞书创建应用没有返回设备码或创建页地址")
	}
	interval := feishuRegistrationDefaultInterval
	if secs := weixinInt(payload, "interval"); secs > 0 {
		interval = time.Duration(secs) * time.Second
	}
	expires := 2 * time.Hour
	if secs := weixinInt(payload, "expires_in"); secs > 0 {
		expires = time.Duration(secs) * time.Second
	}
	return FeishuQRCode{
		DeviceCode: deviceCode,
		UserCode:   firstString(payload, "user_code"),
		URL:        complete,
		Interval:   interval,
		ExpiresAt:  time.Now().Add(expires),
	}, nil
}

// PollResult 是一次轮询的结果。
type PollResult struct {
	// State 是阶段；Waiting 表示还没完成。
	State FeishuQRLoginState
	// Credentials 只在 Success 时有值。
	Credentials FeishuAppCredentials
	// Message 是失败或拒绝时的说明。
	Message string
	// SlowDown 表示服务端要求放慢轮询。
	SlowDown bool
}

// Poll 问一次创建状态。
func (r *FeishuRegistration) Poll(ctx context.Context, deviceCode string) PollResult {
	payload, err := r.post(ctx, url.Values{
		"action":      {"poll"},
		"device_code": {deviceCode},
	})
	if err != nil {
		if ctx.Err() != nil {
			return PollResult{State: FeishuQRFailed, Message: "已取消"}
		}
		return PollResult{State: FeishuQRFailed, Message: err.Error()}
	}
	// 服务端用 error 字段表达中间态与终止态。
	switch code := firstString(payload, "error"); code {
	case "":
		// 没有错误：看是否已给凭据。
		appID := firstString(payload, "app_id", "client_id")
		secret := firstString(payload, "app_secret", "client_secret")
		if appID != "" && secret != "" {
			return PollResult{
				State: FeishuQRSuccess,
				Credentials: FeishuAppCredentials{
					AppID:     appID,
					AppSecret: secret,
					UserID:    firstString(payload, "open_id", "user_id"),
				},
			}
		}
		// 既没错误也没凭据：继续等。
		return PollResult{State: FeishuQRWaiting}
	case "authorization_pending":
		return PollResult{State: FeishuQRWaiting}
	case "slow_down":
		return PollResult{State: FeishuQRWaiting, SlowDown: true}
	case "access_denied":
		return PollResult{State: FeishuQRDenied, Message: "你在页面上取消了创建"}
	case "expired_token":
		return PollResult{State: FeishuQRExpired, Message: "创建页已过期"}
	default:
		msg := firstString(payload, "error_description")
		if msg == "" {
			msg = code
		}
		return PollResult{State: FeishuQRFailed, Message: msg}
	}
}

// Wait 持续轮询直到成功、拒绝、过期或 ctx 结束。
func (r *FeishuRegistration) Wait(ctx context.Context, code FeishuQRCode, onState func(PollResult)) PollResult {
	interval := code.Interval
	if interval <= 0 {
		interval = feishuRegistrationDefaultInterval
	}
	for {
		if ctx.Err() != nil {
			return PollResult{State: FeishuQRFailed, Message: "已取消"}
		}
		result := r.Poll(ctx, code.DeviceCode)
		if onState != nil {
			onState(result)
		}
		switch result.State {
		case FeishuQRSuccess, FeishuQRDenied, FeishuQRExpired, FeishuQRFailed:
			return result
		}
		wait := interval
		if result.SlowDown {
			wait += feishuRegistrationSlowDown
		}
		if !sleepContext(ctx, wait) {
			return PollResult{State: FeishuQRFailed, Message: "已取消"}
		}
	}
}

// post 发一次表单请求并解析 JSON 响应。
func (r *FeishuRegistration) post(ctx context.Context, form url.Values) (map[string]any, error) {
	reqCtx, cancel := context.WithTimeout(ctx, feishuRegistrationTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost,
		r.accountsHost()+feishuRegistrationEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("飞书创建应用请求构造失败：%w", err)
	}
	// 必须是表单：传 JSON 会得到误导性的 auth method 错误。
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := r.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("飞书创建应用请求失败：%w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("飞书创建应用响应读取失败：%w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, errors.New("飞书创建应用返回空响应")
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("飞书创建应用响应不是合法 JSON：%w", err)
	}
	return payload, nil
}
