package im

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
)

// 飞书（含 Lark）自建应用机器人。
//
// 收消息走官方 SDK 的长连接（WebSocket），不需要公网地址；发消息走
// /open-apis/im/v1/messages 的 REST 接口。形状照 ZCode 的实现
// （packages/services/src/bots/providers/feishuProvider.ts）。
//
// 长连接由 SDK 自己维持与重连（WithAutoReconnect），本适配器只负责把事件
// 转成 Inbound。
const (
	// feishuDomainFeishu 是企业自建应用所在的飞书域名。
	feishuDomainFeishu = "feishu"
	// feishuDomainLark 是海外版 Lark 域名。
	feishuDomainLark = "lark"
	// feishuTextLimit 是单条纯文本的保守上限。
	feishuTextLimit = 4000
	// feishuSendTimeout 是发一条消息的超时。
	feishuSendTimeout = 30 * time.Second
)

// FeishuAdapter 是飞书自建应用机器人的适配器。
type FeishuAdapter struct {
	// AppID 与 AppSecret 来自飞书开放平台的自建应用。
	AppID     string
	AppSecret string
	// Domain 是 feishu 或 lark，默认 feishu。
	Domain string
	// AccountName 是通道显示名。
	AccountName string

	mu     sync.Mutex
	client *lark.Client
	ws     *larkws.Client
}

// Platform 实现 Adapter。
func (a *FeishuAdapter) Platform() Platform { return PlatformFeishu }

// Start 实现 Adapter：建长连接收消息，直到 ctx 结束。
//
// 消息事件在 SDK 的读协程上回调，因此先写入 out；out 由运行时读取。
// 只处理文本消息，其他类型用类型占位，与另外两个平台一致。
func (a *FeishuAdapter) Start(ctx context.Context, out chan<- Inbound) error {
	if strings.TrimSpace(a.AppID) == "" || strings.TrimSpace(a.AppSecret) == "" {
		return errors.New("飞书缺少 App ID 或 App Secret")
	}
	handler := dispatcher.NewEventDispatcher("", "")
	handler.OnP2MessageReceiveV1(func(_ context.Context, event *larkim.P2MessageReceiveV1) error {
		msg := convertFeishuEvent(event, a.AccountName)
		if msg == nil {
			return nil
		}
		select {
		case out <- *msg:
		case <-ctx.Done():
		}
		return nil
	})

	ws := larkws.NewClient(a.AppID, a.AppSecret, a.wsOptions(handler)...)
	a.mu.Lock()
	a.ws = ws
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.ws = nil
		a.mu.Unlock()
	}()

	// Start 阻塞到 ctx 结束或连接彻底失败；SDK 内部自动重连。
	err := ws.Start(ctx)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// wsOptions 组装长连接参数。
func (a *FeishuAdapter) wsOptions(handler *dispatcher.EventDispatcher) []larkws.ClientOption {
	opts := []larkws.ClientOption{
		larkws.WithEventHandler(handler),
		larkws.WithAutoReconnect(true),
		// SDK 的日志走 logx，避免它直接写 stdout 打乱应用输出。
		larkws.WithLogLevel(larkcore.LogLevelError),
	}
	if strings.EqualFold(a.Domain, feishuDomainLark) {
		opts = append(opts, larkws.WithDomain(lark.FeishuBaseUrl))
	}
	return opts
}

// Send 实现 Adapter：调 im/v1/messages 发文本。
//
// receive_id_type 按 id 前缀推断：oc_ 开头是群/会话 id，其余按 open_id。
// 与 ZCode 的 resolveFeishuReceiveIdType 同一规则。
func (a *FeishuAdapter) Send(ctx context.Context, msg Outbound) error {
	if strings.TrimSpace(a.AppID) == "" || strings.TrimSpace(a.AppSecret) == "" {
		return errors.New("飞书缺少 App ID 或 App Secret")
	}
	text := strings.TrimRight(msg.Text, "\n")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	client := a.larkClient()
	for _, chunk := range splitByRunes(text, feishuTextLimit) {
		// content 是「JSON 字符串里再套 JSON」：飞书要求 content 字段本身是
		// 一个序列化后的对象字符串。
		body, err := json.Marshal(map[string]string{"text": chunk})
		if err != nil {
			return fmt.Errorf("飞书消息内容编码失败：%w", err)
		}
		req := larkim.NewCreateMessageReqBuilder().
			ReceiveIdType(feishuReceiveIDType(msg.ChatID)).
			Body(larkim.NewCreateMessageReqBodyBuilder().
				ReceiveId(msg.ChatID).
				MsgType("text").
				Content(string(body)).
				Build()).
			Build()
		callCtx, cancel := context.WithTimeout(ctx, feishuSendTimeout)
		_, err = client.Im.V1.Message.Create(callCtx, req)
		cancel()
		if err != nil {
			return fmt.Errorf("飞书发送失败：%w", err)
		}
	}
	return nil
}

// larkClient 返回 REST 客户端。带 httpclient 复用系统代理。
func (a *FeishuAdapter) larkClient() *lark.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.client != nil {
		return a.client
	}
	a.client = lark.NewClient(a.AppID, a.AppSecret, a.clientOptions()...)
	return a.client
}

// clientOptions 组装 REST 客户端参数。
func (a *FeishuAdapter) clientOptions() []lark.ClientOptionFunc {
	opts := []lark.ClientOptionFunc{
		lark.WithLogLevel(larkcore.LogLevelError),
	}
	if strings.EqualFold(a.Domain, feishuDomainLark) {
		opts = append(opts, lark.WithOpenBaseUrl(lark.LarkBaseUrl))
	}
	return opts
}

// feishuReceiveIDType 按 id 前缀推断 receive_id_type。飞书接口收字符串，
// SDK 没有导出对应常量。
func feishuReceiveIDType(chatID string) string {
	if strings.HasPrefix(chatID, "oc_") {
		return "chat_id"
	}
	return "open_id"
}

// convertFeishuEvent 把一条飞书消息事件规整成 Inbound。
//
// 跳过机器人自己发的消息（sender_type != user）与空的非文本消息占位。
func convertFeishuEvent(event *larkim.P2MessageReceiveV1, account string) *Inbound {
	if event == nil || event.Event == nil || event.Event.Message == nil {
		return nil
	}
	msg := event.Event.Message
	// 只收用户发来的：机器人或应用发的消息回灌会形成死循环。
	if event.Event.Sender != nil && event.Event.Sender.SenderType != nil {
		if *event.Event.Sender.SenderType != "user" {
			return nil
		}
	}
	text := feishuMessageText(msg)
	if strings.TrimSpace(text) == "" {
		text = "[非文本消息]"
	}
	chatID := ""
	if msg.ChatId != nil {
		chatID = *msg.ChatId
	}
	userID := ""
	userName := ""
	if event.Event.Sender != nil {
		if event.Event.Sender.SenderId != nil && event.Event.Sender.SenderId.OpenId != nil {
			userID = *event.Event.Sender.SenderId.OpenId
		}
		if event.Event.Sender.SenderId != nil && event.Event.Sender.SenderId.UserId != nil && userID == "" {
			userID = *event.Event.Sender.SenderId.UserId
		}
	}
	messageID := ""
	if msg.MessageId != nil {
		messageID = *msg.MessageId
	}
	at := time.Now()
	if msg.CreateTime != nil {
		if ms, err := strconv.ParseInt(*msg.CreateTime, 10, 64); err == nil {
			at = time.UnixMilli(ms)
		}
	}
	return &Inbound{
		Platform:  PlatformFeishu,
		Account:   account,
		ChatID:    chatID,
		UserID:    userID,
		UserName:  userName,
		Text:      text,
		MessageID: messageID,
		At:        at,
	}
}

// feishuMessageText 从消息体里取正文。飞书文本消息的 content 是
// `{"text":"..."}` 的 JSON 字符串；富文本与表情包等只给一个类型占位。
func feishuMessageText(msg *larkim.EventMessage) string {
	if msg.Content == nil {
		return ""
	}
	var payload struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(*msg.Content), &payload); err == nil && strings.TrimSpace(payload.Text) != "" {
		return strings.TrimSpace(payload.Text)
	}
	return ""
}
