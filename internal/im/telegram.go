package im

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/netproxy"
)

// Telegram Bot API 的接入参数。取值来自官方文档 core.telegram.org/bots/api：
// getUpdates 的 timeout 是长轮询等待秒数，limit 上限 100，sendMessage 的
// 正文上限 4096 字符（entities 解析后）。
const (
	telegramAPIBase = "https://api.telegram.org/bot"
	// telegramPollWait 是服务端长轮询等待秒数。
	telegramPollWait = 25
	// telegramRequestTimeout 是单次请求的总超时。必须明显大于服务端的
	// telegramPollWait，并留出读取响应体的时间；否则半开连接会让循环卡死。
	telegramRequestTimeout = 60 * time.Second
	// telegramTextLimit 是单条消息正文上限。留一点余量，避免正好卡在 4096
	// 边界时因不可见字符超限。
	telegramTextLimit = 4000
	// telegramRetryDelay 是普通失败后的重试间隔。
	telegramRetryDelay = 5 * time.Second
	// telegramConflictDelay 是收到 409 时的重试间隔。409 表示同一 token 被
	// 另一个轮询客户端占用，短间隔重试没有意义。
	telegramConflictDelay = 10 * time.Second
)

// telegramUpdate 是 getUpdates 返回数组里的一项，只取用到的字段。
type telegramUpdate struct {
	UpdateID int64            `json:"update_id"`
	Message  *telegramMessage `json:"message"`
}

// telegramMessage 是一条 Telegram 消息，只取文本与发送者。
type telegramMessage struct {
	MessageID int64         `json:"message_id"`
	From      *telegramUser `json:"from"`
	Chat      telegramChat  `json:"chat"`
	Text      string        `json:"text"`
	Caption   string        `json:"caption"`
}

// telegramUser 是消息发送者。
type telegramUser struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	UserName  string `json:"username"`
	IsBot     bool   `json:"is_bot"`
}

// telegramChat 是消息所在会话。
type telegramChat struct {
	ID int64 `json:"id"`
}

// telegramEnvelope 是 Bot API 的统一响应外壳。
type telegramEnvelope struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
	ErrorCode   int             `json:"error_code"`
}

// TelegramAdapter 是 Telegram Bot API 的适配器。
//
// token 在 Bot API 里位于 URL 路径（/bot<token>/method），logx.SafeURL 只会
// 清 query 里的敏感键，遮不住路径中的 token，因此本文件所有错误文案都只带
// 方法名，不拼完整 URL。
type TelegramAdapter struct {
	// Token 是 BotFather 给的 bot token。
	Token string
	// AccountName 是通道显示名，写进 Inbound.Account。
	AccountName string
	// Offset 是已确认的 update 游标，持久化由运行时通过 OffsetStore 负责。
	Offset *int64
	// Client 是 HTTP 客户端；为零时按需构造带系统代理的客户端。
	Client *http.Client
	// BaseURL 覆盖 API 根地址，测试用它指向 httptest 服务；为空时用官方地址。
	BaseURL string
}

// Platform 实现 Adapter。
func (a *TelegramAdapter) Platform() Platform { return PlatformTelegram }

// Start 实现 Adapter：长轮询 getUpdates，把文本消息推进 out，直到 ctx 结束。
//
// 游标语义照抄 ZCode：只有一条 update 处理完（已写入 out）才推进 offset。
// 先推进后处理会让处理失败的 update 被永久跳过。
func (a *TelegramAdapter) Start(ctx context.Context, out chan<- Inbound) error {
	if strings.TrimSpace(a.Token) == "" {
		return errors.New("Telegram 缺少 bot token")
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		updates, err := a.getUpdates(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			// 可恢复错误：退避后重试，不向上抛。
			delay := telegramRetryDelay
			var apiErr *telegramAPIError
			if errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict {
				delay = telegramConflictDelay
			}
			if !sleepContext(ctx, delay) {
				return nil
			}
			continue
		}
		for _, update := range updates {
			if ctx.Err() != nil {
				return nil
			}
			msg := convertTelegramUpdate(update, a.AccountName)
			if msg != nil {
				select {
				case out <- *msg:
				case <-ctx.Done():
					return nil
				}
			}
			// 处理成功后才推进游标。
			next := update.UpdateID + 1
			if update.UpdateID != 0 {
				a.Offset = &next
			}
		}
	}
}

// Send 实现 Adapter：调 sendMessage。超长正文按 telegramTextLimit 切分，
// 依次发出，避免触发 4096 字符上限。
func (a *TelegramAdapter) Send(ctx context.Context, msg Outbound) error {
	if strings.TrimSpace(a.Token) == "" {
		return errors.New("Telegram 缺少 bot token")
	}
	text := strings.TrimRight(msg.Text, "\n")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	for _, chunk := range splitByRunes(text, telegramTextLimit) {
		if err := a.sendMessage(ctx, msg.ChatID, chunk); err != nil {
			return err
		}
	}
	return nil
}

// sendMessage 发一条不分片的文本。
func (a *TelegramAdapter) sendMessage(ctx context.Context, chatID, text string) error {
	body := map[string]any{
		"chat_id":                  chatID,
		"text":                     text,
		"disable_web_page_preview": true,
	}
	return a.call(ctx, "sendMessage", body, nil)
}

// getUpdates 拉一批更新。offset 为零时不带该参数，让服务端从头开始。
func (a *TelegramAdapter) getUpdates(ctx context.Context) ([]telegramUpdate, error) {
	payload := map[string]any{
		"timeout":         telegramPollWait,
		"allowed_updates": []string{"message"},
	}
	if a.Offset != nil {
		payload["offset"] = *a.Offset
	}
	var updates []telegramUpdate
	if err := a.call(ctx, "getUpdates", payload, &updates); err != nil {
		return nil, err
	}
	return updates, nil
}

// call 调一个 Bot API 方法并解出 result。method 只用于拼接路径与错误文案，
// 不含 token。
func (a *TelegramAdapter) call(ctx context.Context, method string, payload, out any) error {
	reqCtx, cancel := context.WithTimeout(ctx, telegramRequestTimeout)
	defer cancel()
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("Telegram %s 参数编码失败：%w", method, err)
	}
	url := a.baseURL() + a.Token + "/" + method
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("Telegram %s 请求构造失败：%w", method, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("Telegram %s 请求失败：%w", method, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("Telegram %s 响应读取失败：%w", method, err)
	}
	var env telegramEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("Telegram %s 响应不是合法 JSON：%w", method, err)
	}
	if !env.OK {
		desc := strings.TrimSpace(env.Description)
		if desc == "" {
			desc = "status " + strconv.Itoa(resp.StatusCode)
		}
		return &telegramAPIError{Method: method, Status: resp.StatusCode, Description: desc}
	}
	if out != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf("Telegram %s 结果解析失败：%w", method, err)
		}
	}
	return nil
}

// baseURL 返回 API 根地址。
func (a *TelegramAdapter) baseURL() string {
	if a.BaseURL != "" {
		return a.BaseURL
	}
	return telegramAPIBase
}

// httpClient 返回 HTTP 客户端，走系统代理。
func (a *TelegramAdapter) httpClient() *http.Client {
	if a.Client != nil {
		return a.Client
	}
	return &http.Client{Transport: netproxy.Transport()}
}

// telegramAPIError 是 Bot API 返回的业务错误。
type telegramAPIError struct {
	Method      string
	Status      int
	Description string
}

// Error 实现 error。不带 token：token 在 URL 路径里。
func (e *telegramAPIError) Error() string {
	return fmt.Sprintf("Telegram %s 失败（HTTP %d）：%s", e.Method, e.Status, e.Description)
}

// convertTelegramUpdate 把一条 update 规整成 Inbound。非文本、机器人自己发的
// 消息返回 nil。只有图片/文件时用类型说明占位，让上层知道收到过内容。
func convertTelegramUpdate(update telegramUpdate, account string) *Inbound {
	msg := update.Message
	if msg == nil || msg.From == nil || msg.From.IsBot {
		return nil
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		text = strings.TrimSpace(msg.Caption)
	}
	if text == "" {
		text = "[非文本消息]"
	}
	return &Inbound{
		Platform:  PlatformTelegram,
		Account:   account,
		ChatID:    strconv.FormatInt(msg.Chat.ID, 10),
		UserID:    strconv.FormatInt(msg.From.ID, 10),
		UserName:  telegramDisplayName(msg.From),
		Text:      text,
		MessageID: strconv.FormatInt(msg.MessageID, 10),
		At:        time.Now(),
	}
}

// telegramDisplayName 拼出发送者显示名，优先「名 姓」，其次用户名。
func telegramDisplayName(u *telegramUser) string {
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if name != "" {
		return name
	}
	return strings.TrimSpace(u.UserName)
}

// splitByRunes 按 rune 数把文本切成不超过 limit 的若干段。尽量在换行处断开，
// 找不到换行就硬切，保证不破坏 UTF-8。
func splitByRunes(text string, limit int) []string {
	if limit <= 0 {
		return []string{text}
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return []string{text}
	}
	var chunks []string
	for len(runes) > 0 {
		if len(runes) <= limit {
			chunks = append(chunks, string(runes))
			break
		}
		cut := limit
		// 在切点之前找一个换行，避免把一句话劈开。
		for i := limit - 1; i > limit/2; i-- {
			if runes[i] == '\n' {
				cut = i + 1
				break
			}
		}
		chunks = append(chunks, string(runes[:cut]))
		runes = runes[cut:]
	}
	return chunks
}

// sleepContext 等 d 或 ctx 结束；ctx 先结束返回 false。
func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
