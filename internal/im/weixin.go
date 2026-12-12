package im

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/netproxy"

	"jagent/internal/logx"
)

// 微信 iLink Bot 的接入参数。数值与字段名来自 ZCode 的实际实现
// （packages/services/src/bots/providers/weixinProvider.ts），不是公开文档：
// iLink 目前没有对外文档，这些形状是从能跑通的客户端反推的。
const (
	weixinDefaultBaseURL = "https://ilinkai.weixin.qq.com"
	weixinBotPrefix      = "/ilink/bot"
	weixinChannelVersion = "2.0.0"
	// weixinPollTimeout 是 getupdates 的服务端等待上限。
	weixinPollTimeout = 90 * time.Second
	// weixinRequestTimeout 覆盖服务端等待与读体时间。
	weixinRequestTimeout = 120 * time.Second
	// weixinTextLimit 保守切分上限，微信客户端对超长文本表现不稳定。
	weixinTextLimit = 2000
	// 消息类型与状态常量，语义同 ZCode。
	weixinMessageTypeBot   = 2
	weixinMessageStateDone = 2
	weixinTextItemType     = 1
	weixinRetryDelay       = 5 * time.Second
	// weixinErrCodeSessionTimeout 是 iLink 的鉴权失效码，实测值。
	weixinErrCodeSessionTimeout = -14
)

// WeixinAdapter 是微信 iLink Bot 的适配器。
//
// 鉴权是扫码登录换来的 token，会过期；过期后 Start 返回错误，由运行时把
// 通道标为失败并提示重新扫码。
type WeixinAdapter struct {
	// Token 是扫码登录得到的 iLink bot token。
	Token string
	// SelfUserID 是机器人自己的 ilink 用户 id，发送时用作 from_user_id。
	SelfUserID string
	// AccountName 是通道显示名。
	AccountName string
	// Buf 是 getupdates 的增量游标（get_updates_buf）。
	Buf string
	// Client 是 HTTP 客户端；为零时按需构造带系统代理的客户端。
	Client *http.Client
	// BaseURL 覆盖 API 根地址；为空时用官方地址。
	BaseURL string
}

// Platform 实现 Adapter。
func (a *WeixinAdapter) Platform() Platform { return PlatformWeixin }

// Start 实现 Adapter：长轮询 getupdates，把文本消息推进 out。
//
// 游标（buf）语义照抄 ZCode：拿到新 buf 就记录，下一次请求带上它。微信靠
// 这个 buf 做增量，丢了会重复拉到旧消息。
func (a *WeixinAdapter) Start(ctx context.Context, out chan<- Inbound) error {
	if strings.TrimSpace(a.Token) == "" {
		return errors.New("微信 iLink 缺少登录 token，请先在设置里扫码登录")
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		payload, err := a.request(ctx, "/getupdates", map[string]any{
			"get_updates_buf": a.Buf,
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var apiErr *weixinAPIError
			if errors.As(err, &apiErr) && apiErr.AuthFailed() {
				// token 失效不能靠重试恢复，交给运行时提示重扫。
				return err
			}
			if !sleepContext(ctx, weixinRetryDelay) {
				return nil
			}
			continue
		}
		messages := weixinMessages(payload)
		// 每次轮询返回都记一条：没有这条日志时，「通道活着在等消息」与
		// 「轮询卡死了」在日志上完全一样，排查时无从下手。
		logx.Verbosef("im", "微信 %s 轮询返回 messages=%d buf=%q", a.AccountName, len(messages), a.Buf)
		for _, raw := range messages {
			if ctx.Err() != nil {
				return nil
			}
			msg := convertWeixinMessage(raw, a.AccountName)
			if msg == nil {
				continue
			}
			select {
			case out <- *msg:
			case <-ctx.Done():
				return nil
			}
		}
		if next := weixinNextBuf(payload); next != "" {
			a.Buf = next
		}
	}
}

// Send 实现 Adapter：调 sendmessage，正文放 item_list 的 text_item。
//
// context_token 必须原样带回，否则微信不知道回复的是哪条消息。换行统一成
// CRLF，ZCode 的注释指出不同客户端对 LF 的处理不一致。
func (a *WeixinAdapter) Send(ctx context.Context, msg Outbound) error {
	if strings.TrimSpace(a.Token) == "" {
		return errors.New("微信 iLink 缺少登录 token")
	}
	text := strings.TrimRight(msg.Text, "\n")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	for _, chunk := range splitByRunes(text, weixinTextLimit) {
		item := map[string]any{
			"from_user_id": a.SelfUserID,
			"to_user_id":   msg.ChatID,
			"client_id":    weixinClientID(),
			"message_type": weixinMessageTypeBot,
			// message_state=2 表示这条消息已完结，不是流式中间态。
			"message_state": weixinMessageStateDone,
			"item_list": []map[string]any{{
				"type":      weixinTextItemType,
				"text_item": map[string]any{"text": crlf(chunk)},
			}},
		}
		if msg.ContextToken != "" {
			item["context_token"] = msg.ContextToken
		}
		if _, err := a.request(ctx, "/sendmessage", map[string]any{"msg": item}); err != nil {
			return err
		}
	}
	return nil
}

// request 调一个 iLink bot 接口并返回解析后的 payload。
func (a *WeixinAdapter) request(ctx context.Context, path string, body map[string]any) (any, error) {
	reqCtx, cancel := context.WithTimeout(ctx, weixinRequestTimeout)
	defer cancel()
	// 所有请求体都带 base_info，ZCode 的实现里这是固定字段。
	wrapped := map[string]any{
		"base_info": map[string]any{"channel_version": weixinChannelVersion},
	}
	for k, v := range body {
		wrapped[k] = v
	}
	raw, err := json.Marshal(wrapped)
	if err != nil {
		return nil, fmt.Errorf("微信 %s 参数编码失败：%w", path, err)
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, a.baseURL()+weixinBotPrefix+path, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("微信 %s 请求构造失败：%w", path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("AuthorizationType", "ilink_bot_token")
	req.Header.Set("Authorization", "Bearer "+a.Token)
	req.Header.Set("X-WECHAT-UIN", weixinUIN())
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("微信 %s 请求失败：%w", path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("微信 %s 响应读取失败：%w", path, err)
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("微信 %s 响应不是合法 JSON：%w", path, err)
	}
	fields, _ := parsed.(map[string]any)
	if ret, ok := weixinNumber(parsed, "ret"); ok && ret != 0 {
		return nil, &weixinAPIError{Path: path, Ret: int(ret), Message: weixinString(fields, "errmsg")}
	}
	if code, ok := weixinNumber(parsed, "errcode"); ok && code != 0 {
		return nil, &weixinAPIError{Path: path, Code: int(code), Message: weixinString(fields, "errmsg")}
	}
	if resp.StatusCode >= 400 {
		return nil, &weixinAPIError{Path: path, Code: resp.StatusCode, Message: "HTTP " + strconv.Itoa(resp.StatusCode)}
	}
	return parsed, nil
}

// baseURL 返回 API 根地址。
func (a *WeixinAdapter) baseURL() string {
	if a.BaseURL != "" {
		return a.BaseURL
	}
	return weixinDefaultBaseURL
}

// httpClient 返回 HTTP 客户端，走系统代理。
func (a *WeixinAdapter) httpClient() *http.Client {
	if a.Client != nil {
		return a.Client
	}
	return &http.Client{Transport: netproxy.Transport()}
}

// weixinAPIError 是 iLink 返回的业务错误。
type weixinAPIError struct {
	Path    string
	Ret     int
	Code    int
	Message string
}

// AuthFailed 报告错误是否属于鉴权失效，这类错误重试没有意义。
func (e *weixinAPIError) AuthFailed() bool {
	// iLink 用 errcode = -14（session timeout）表示 token 无效或过期，这是实测
	// 到的真实取值。这类错误重试永远成功不了，必须让运行时停下并提示重新扫码，
	// 否则每 5 秒打一次错误日志、界面一直停在「连接中」。
	switch e.Code {
	case http.StatusUnauthorized, http.StatusForbidden, weixinErrCodeSessionTimeout:
		return true
	}
	return false
}

// Error 实现 error。不拼 token：token 在 Authorization 头里。
func (e *weixinAPIError) Error() string {
	msg := strings.TrimSpace(e.Message)
	if msg == "" {
		msg = fmt.Sprintf("ret=%d code=%d", e.Ret, e.Code)
	}
	return fmt.Sprintf("微信 %s 失败：%s", e.Path, msg)
}

// weixinMessages 从响应里取消息数组。iLink 把数据放在 data 里，兼容直接返回。
func weixinMessages(payload any) []map[string]any {
	container := unwrapWeixinData(payload)
	for _, key := range []string{"msgs", "messages", "updates", "items", "list"} {
		switch v := container[key].(type) {
		case []any:
			out := make([]map[string]any, 0, len(v))
			for _, item := range v {
				if m, ok := item.(map[string]any); ok {
					out = append(out, m)
				}
			}
			return out
		case map[string]any:
			return []map[string]any{v}
		}
	}
	return nil
}

// weixinNextBuf 取下一次的增量游标。字段名按 ZCode 的兼容顺序尝试。
func weixinNextBuf(payload any) string {
	container := unwrapWeixinData(payload)
	for _, key := range []string{"get_updates_buf", "buf", "next_buf", "nextBuf", "getUpdatesBuf"} {
		if s, ok := container[key].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// unwrapWeixinData 剥掉 iLink 的 data 外壳。
func unwrapWeixinData(payload any) map[string]any {
	if m, ok := payload.(map[string]any); ok {
		if inner, ok := m["data"].(map[string]any); ok {
			return inner
		}
		return m
	}
	return map[string]any{}
}

// convertWeixinMessage 把一条 iLink 消息规整成 Inbound。机器人自己发的
// （message_type=2）跳过。
func convertWeixinMessage(raw map[string]any, account string) *Inbound {
	inner := raw
	if m, ok := raw["msg"].(map[string]any); ok {
		inner = m
	} else if m, ok := raw["message"].(map[string]any); ok {
		inner = m
	}
	if weixinInt(inner, "message_type") == weixinMessageTypeBot {
		return nil
	}
	userID := firstString(inner, "from_user_id", "fromUserName", "from")
	if userID == "" {
		return nil
	}
	text := weixinText(inner)
	if text == "" {
		text = "[非文本消息]"
	}
	contextToken := firstString(raw, "context_token", "contextToken", "context")
	if contextToken == "" {
		contextToken = firstString(inner, "context_token")
	}
	return &Inbound{
		Platform:     PlatformWeixin,
		Account:      account,
		ChatID:       userID,
		UserID:       userID,
		UserName:     firstString(inner, "from_nickname", "nickname", "display_name"),
		Text:         text,
		MessageID:    firstString(inner, "msgid", "message_id"),
		ContextToken: contextToken,
		At:           time.Now(),
	}
}

// weixinText 从消息体里取正文，兼容 text_item 与直接给 text 两种形状。
func weixinText(msg map[string]any) string {
	if items, ok := msg["item_list"].([]any); ok {
		for _, item := range items {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if ti, ok := m["text_item"].(map[string]any); ok {
				if s := weixinString(ti, "text"); strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
	}
	for _, key := range []string{"text", "content"} {
		if s := weixinString(msg, key); strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// firstString 返回第一个非空字符串字段。
func firstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if s := weixinString(m, key); strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// weixinString 读一个字符串字段；数字字段被转成字符串，兼容 id 的两种形态。
func weixinString(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatInt(int64(v), 10)
	}
	return ""
}

// weixinInt 读一个整数字段。
func weixinInt(m map[string]any, key string) int {
	if n, ok := weixinNumber(m, key); ok {
		return int(n)
	}
	return 0
}

// weixinNumber 读一个数字字段。
func weixinNumber(payload any, key string) (float64, bool) {
	m, ok := payload.(map[string]any)
	if !ok {
		return 0, false
	}
	switch v := m[key].(type) {
	case float64:
		return v, true
	}
	return 0, false
}

// crlf 把换行统一成 CRLF。
func crlf(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// weixinClientID 生成一条消息的客户端 id，用于幂等。
func weixinClientID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "jagent-weixin-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return "jagent-weixin-" + base64.RawURLEncoding.EncodeToString(b[:])
}

// weixinUIN 生成 X-WECHAT-UIN 头。ZCode 用随机数的十进制串再 base64，
// 这里照抄同一形状。
func weixinUIN() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return base64.StdEncoding.EncodeToString([]byte("0"))
	}
	n := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	return base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(n), 10)))
}
