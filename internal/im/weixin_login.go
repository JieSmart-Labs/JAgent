package im

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/netproxy"
)

// 微信 iLink 的扫码登录。流程与字段形状来自 ZCode 的
// packages/services/src/bots/providers/weixinRegistration.ts：
//
//  1. GET /ilink/bot/get_bot_qrcode?bot_type=3 取二维码与码串；
//  2. GET /ilink/bot/get_qrcode_status?qrcode=<码串> 轮询扫码状态；
//  3. 状态为 success 时拿到 bot_token 与 bot_id，此后才能收发消息。
//
// iLink 没有公开文档，以上是从可运行客户端反推的。
const (
	// weixinLoginInterval 是两次轮询之间的间隔。
	weixinLoginInterval = 3 * time.Second
	// weixinLoginExpire 是二维码的默认有效期，服务端没给 expires_in 时用它。
	weixinLoginExpire = 120 * time.Second
	// weixinLoginPollTimeout 是单次状态轮询的超时。状态接口会挂起等手机确认，
	// 超时按「仍在等待」处理，不算失败。
	weixinLoginPollTimeout = 60 * time.Second
	// weixinBotType 是申请二维码时固定的机器人类型。
	weixinBotType = "3"
)

// QRLoginState 是扫码登录的阶段。
type QRLoginState string

const (
	// QRWaiting 表示二维码已生成，等待扫码。
	QRWaiting QRLoginState = "waiting"
	// QRScanned 表示已扫码，等待手机上确认。
	QRScanned QRLoginState = "scanned"
	// QRSuccess 表示登录成功，已拿到凭据。
	QRSuccess QRLoginState = "success"
	// QRExpired 表示二维码过期，需要重新获取。
	QRExpired QRLoginState = "expired"
	// QRFailed 表示登录失败。
	QRFailed QRLoginState = "failed"
)

// Label 返回阶段的中文说明。
func (s QRLoginState) Label() string {
	switch s {
	case QRWaiting:
		return "请用微信扫描二维码"
	case QRScanned:
		return "已扫码，请在手机上确认"
	case QRSuccess:
		return "登录成功"
	case QRExpired:
		return "二维码已过期，请重新获取"
	case QRFailed:
		return "登录失败"
	}
	return string(s)
}

// QRCode 是一次登录会话的二维码。
type QRCode struct {
	// Code 是二维码的码串，轮询状态时用它。
	Code string
	// Image 是二维码的图片内容。服务端通常给一个可以直接渲染的字符串
	// （URL 或 SVG/data URI），这里原样保留，由视图决定怎么画。
	Image string
	// ExpiresAt 是过期时间。
	ExpiresAt time.Time
}

// LoginResult 是登录成功后的凭据。
type LoginResult struct {
	// Token 是 iLink bot token，用于收发消息。
	Token string
	// BotID 是机器人自己的 ilink 用户 id，发送消息时用作 from_user_id。
	BotID string
	// State 是最终状态；成功时是 QRSuccess。
	State QRLoginState
	// Message 是失败或过期时的说明。
	Message string
	// RawStatus 是服务端返回的原始状态文本，用于排查「状态卡住」这类问题。
	// 不含凭据，可以安全记录。
	RawStatus string
}

// WeixinLogin 是微信扫码登录客户端。它只负责「拿码、问状态」，不保存任何东西：
// 凭据由上层写入 config.json。
type WeixinLogin struct {
	// BaseURL 覆盖 API 根地址；为空时用官方地址。
	BaseURL string
	// Client 是 HTTP 客户端；为零时按需构造带系统代理的客户端。
	Client *http.Client
}

// loginBaseURL 返回登录用的 API 根地址。
func (l *WeixinLogin) loginBaseURL() string {
	if l.BaseURL != "" {
		return l.BaseURL
	}
	return weixinDefaultBaseURL
}

// httpClient 返回 HTTP 客户端。
func (l *WeixinLogin) httpClient() *http.Client {
	if l.Client != nil {
		return l.Client
	}
	return &http.Client{Transport: netproxy.Transport()}
}

// Begin 申请一个二维码。调用方拿到 Code 后开始 Poll。
func (l *WeixinLogin) Begin(ctx context.Context) (QRCode, error) {
	payload, err := l.get(ctx, "/get_bot_qrcode?bot_type="+weixinBotType, 30*time.Second)
	if err != nil {
		return QRCode{}, err
	}
	code := firstString(payload, "qrcode", "qr_code")
	if code == "" {
		return QRCode{}, errors.New("微信登录没有返回二维码")
	}
	image := firstString(payload, "qrcode_img_content", "qrcode_url")
	if image == "" {
		image = code
	}
	expire := weixinLoginExpire
	if secs := weixinInt(payload, "expires_in"); secs > 0 {
		expire = time.Duration(secs) * time.Second
	}
	return QRCode{Code: code, Image: image, ExpiresAt: time.Now().Add(expire)}, nil
}

// Poll 问一次扫码状态。状态接口会挂起等待手机确认，超时按「仍在等待」返回
// 而不是错误：ZCode 的注释指出挂起是正常等待，误报成失败会让界面闪红。
func (l *WeixinLogin) Poll(ctx context.Context, code string) LoginResult {
	payload, err := l.get(ctx, "/get_qrcode_status?qrcode="+url.QueryEscape(code), weixinLoginPollTimeout)
	if err != nil {
		if ctx.Err() != nil {
			return LoginResult{State: QRFailed, Message: "已取消"}
		}
		// 超时是正常等待，继续轮询。
		if isTimeout(err) {
			return LoginResult{State: QRWaiting}
		}
		return LoginResult{State: QRFailed, Message: err.Error()}
	}
	state := normalizeQRStatus(payload)
	switch state {
	case QRSuccess:
		token := firstString(payload, "bot_token", "token")
		if token == "" {
			return LoginResult{State: QRFailed, Message: "登录成功但没有返回 bot_token"}
		}
		return LoginResult{
			State: QRSuccess,
			Token: token,
			BotID: firstString(payload, "ilink_bot_id", "bot_id"),
		}
	case QRExpired:
		return LoginResult{State: QRExpired, Message: "二维码已过期"}
	case QRFailed:
		msg := firstString(payload, "errmsg")
		if msg == "" {
			msg = "登录失败"
		}
		return LoginResult{State: QRFailed, Message: msg}
	default:
		return LoginResult{State: state, RawStatus: rawStatusText(payload)}
	}
}

// rawStatusText 取服务端返回的原始状态文本，供日志与排查使用。
func rawStatusText(payload map[string]any) string {
	for _, key := range []string{"status", "qrcode_status", "qr_status"} {
		switch v := payload[key].(type) {
		case string:
			return v
		case float64:
			return strconv.Itoa(int(v))
		}
	}
	return ""
}

// Wait 持续轮询直到成功、过期、失败或 ctx 结束，每拿到一个状态调一次 onState。
// onState 在调用方协程上执行，实现需自己保证线程安全。
//
// 节奏按长轮询处理：实测状态接口会挂起 30 秒以上等手机确认，因此正常情况下
// 请求本身就承担了等待，返回后立刻问下一次即可；只有快速返回（服务端立刻给
// 了 waiting）时才补一个间隔，避免空转打满请求。
func (l *WeixinLogin) Wait(ctx context.Context, code string, onState func(LoginResult)) LoginResult {
	for {
		if ctx.Err() != nil {
			result := LoginResult{State: QRFailed, Message: "已取消"}
			if onState != nil {
				onState(result)
			}
			return result
		}
		started := time.Now()
		result := l.Poll(ctx, code)
		if onState != nil {
			onState(result)
		}
		switch result.State {
		case QRSuccess, QRExpired, QRFailed:
			return result
		}
		// 服务端已经帮我们等过了，就不用再睡。
		if elapsed := time.Since(started); elapsed < weixinLoginInterval {
			if !sleepContext(ctx, weixinLoginInterval-elapsed) {
				return LoginResult{State: QRFailed, Message: "已取消"}
			}
		}
	}
}

// get 发一个 GET 请求并返回去掉 data 外壳的 JSON。
func (l *WeixinLogin) get(ctx context.Context, path string, timeout time.Duration) (map[string]any, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, l.loginBaseURL()+weixinBotPrefix+path, nil)
	if err != nil {
		return nil, fmt.Errorf("微信登录请求构造失败：%w", err)
	}
	resp, err := l.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("微信登录请求失败：%w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("微信登录响应读取失败：%w", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("微信登录响应不是合法 JSON：%w", err)
	}
	// 有 data 外壳就剥掉，与 ZCode 的 unwrapData 一致。
	if inner, ok := parsed["data"].(map[string]any); ok {
		return inner, nil
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("微信登录 HTTP %d", resp.StatusCode)
	}
	return parsed, nil
}

// normalizeQRStatus 把平台状态换成阶段。数字与字符串两种形态都认。
func normalizeQRStatus(payload map[string]any) QRLoginState {
	raw, ok := payload["status"]
	if !ok {
		raw, ok = payload["qrcode_status"]
	}
	if !ok {
		raw = payload["qr_status"]
	}
	switch v := raw.(type) {
	case float64:
		switch int(v) {
		case 0:
			return QRWaiting
		case 1:
			return QRScanned
		case 2:
			return QRSuccess
		case 3, 4:
			return QRExpired
		}
		return QRFailed
	case string:
		// 实测取值（2026-12-12 直连 ilinkai.weixin.qq.com）：等待扫码是 "wait"
		// 而不是文档里的 "pending"；过期是 "expired"。ZCode 也没列全，这里把
		// 常见写法都收进来，未知值按「仍在等待」处理而不是失败——把正常等待
		// 误判成失败会让界面闪红并停掉轮询。
		// 这里与 ZCode 的 normalizeQrStatus 严格对齐。曾把 confirm/confirmed 错放
		// 进 scanned，导致用户点完手机确认后状态永远停在「已扫码」、token 拿不到
		// （实测：手机已确认，服务端返回 confirmed，界面却一直 waiting）。
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "wait", "waiting", "pending", "wait_scan", "waitscan", "":
			return QRWaiting
		case "scan", "scanned", "scaned", "confirmed_wait", "wait_confirm", "waitconfirm":
			return QRScanned
		case "confirm", "confirmed", "authorized", "success", "ok", "done", "login", "logined":
			return QRSuccess
		case "expired", "expire", "timeout", "cancel", "cancelled", "canceled", "refuse", "refused":
			return QRExpired
		}
		// 未知字符串：不当失败。返回 waiting 让轮询继续，等下一个状态。
		return QRWaiting
	}
	return QRFailed
}

// isTimeout 报告错误是否为超时。用错误文本判断，避免把 net 包的具体类型
// 泄露到适配器层。
func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr interface{ Timeout() bool }
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	return false
}
