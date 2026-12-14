// Package im 把消息通道（Telegram、飞书、微信 iLink、QQ）接成一套统一接口：
// 平台适配器只管「收一条文本、发一条文本」，游标持久化、重连退避与状态上报由
// 通道运行时负责。
//
// 形状参考 zai-org/ZCode 的 packages/services/src/bots 三层（统一类型 / 平台适配器 /
// 通道运行时），本包不依赖 internal/app 与 UI，可以单独测试。
package im

import (
	"context"
	"time"
)

// Platform 标识一个消息平台。取值与配置里的 kind 一致。
type Platform string

const (
	// PlatformTelegram 是 Telegram Bot API，长轮询收消息。
	PlatformTelegram Platform = "telegram"
	// PlatformWeixin 是微信 iLink Bot，长轮询收消息。
	PlatformWeixin Platform = "weixin"
	// PlatformFeishu 是飞书（含 Lark），长连接收消息。
	PlatformFeishu Platform = "feishu"
	// PlatformQQ 是 QQ 机器人开放平台，WebSocket 网关收消息。
	PlatformQQ Platform = "qq"
)

// Label 返回平台的中文显示名。
func (p Platform) Label() string {
	switch p {
	case PlatformTelegram:
		return "Telegram"
	case PlatformWeixin:
		return "微信"
	case PlatformFeishu:
		return "飞书"
	case PlatformQQ:
		return "QQ"
	}
	return string(p)
}

// Valid 报告平台取值是否受支持。
func (p Platform) Valid() bool {
	switch p {
	case PlatformTelegram, PlatformWeixin, PlatformFeishu, PlatformQQ:
		return true
	}
	return false
}

// Inbound 是一条收到的用户消息。适配器只负责把平台消息规整成这个形状，
// 「它属于哪条会话、要不要触发回合」由上层决定。
type Inbound struct {
	// Platform 是消息来源平台。
	Platform Platform
	// Account 是通道配置里的显示名，用来区分同一平台下的多个账号。
	Account string
	// ChatID 是平台侧的会话标识：私聊通常是用户 id，群聊是群 id。回复按它送回。
	ChatID string
	// UserID 是发送者在平台侧的唯一标识。
	UserID string
	// UserName 是发送者显示名，可能为空。
	UserName string
	// Text 是消息正文。非文本消息由适配器规整成一句说明（如「[图片]」），
	// 不让上层去理解平台消息类型。
	Text string
	// MessageID 是平台侧消息 id，用于去重与引用回复，可能为空。
	MessageID string
	// ContextToken 是回复时必须回带的会话令牌（微信 iLink 用）。
	ContextToken string
	// At 是收到时间。
	At time.Time
}

// Outbound 是一条要发出去的回复。
type Outbound struct {
	// ChatID 是目标会话，取自触发它的 Inbound。
	ChatID string
	// Text 是正文。适配器负责按平台上限切分与转义。
	Text string
	// ContextToken 是触发消息上的会话令牌，微信回复需要原样带回。
	ContextToken string
	// ReplyTo 是要引用回复的平台消息 id，可空。
	ReplyTo string
}

// Adapter 是一个平台的最小实现：启动收消息循环，把消息推进 out；按需发消息。
//
// Start 必须阻塞到 ctx 结束或发生不可恢复的致命错误；可恢复的错误（网络抖动、
// 平台限流）由适配器自己退避重试，不向上抛，否则运行时会把整条通道判为失败。
// Start 返回非 nil 时表示这条通道已无法继续，运行时据此更新状态并停止重试。
type Adapter interface {
	// Platform 返回适配器对应的平台。
	Platform() Platform
	// Start 开始收消息，直到 ctx 结束。收到的每条消息写入 out；out 由运行时
	// 负责读取，适配器不得关闭它。
	Start(ctx context.Context, out chan<- Inbound) error
	// Send 发一条回复。实现需尊重 ctx 的取消。
	Send(ctx context.Context, msg Outbound) error
}

// State 是一条通道的运行状态，用于设置页展示。
type State string

const (
	// StateUnconfigured 表示缺少必填配置，还没有尝试连接。
	StateUnconfigured State = "unconfigured"
	// StateConnecting 表示正在建立连接或首次拉取。
	StateConnecting State = "connecting"
	// StateReady 表示连接正常，正在收消息。
	StateReady State = "ready"
	// StateFailed 表示连接失败，运行时会退避重试。
	StateFailed State = "failed"
	// StateStopped 表示通道被停用或已关闭。
	StateStopped State = "stopped"
)

// Label 返回状态的中文显示名。
func (s State) Label() string {
	switch s {
	case StateUnconfigured:
		return "未配置"
	case StateConnecting:
		return "连接中…"
	case StateReady:
		return "已连接"
	case StateFailed:
		return "连接失败"
	case StateStopped:
		return "已停止"
	}
	return string(s)
}

// Status 是一条通道的运行状态快照。Error 只在 StateFailed 时有值，
// 内容已经过脱敏，可直接展示。
type Status struct {
	// Account 是通道配置里的显示名。
	Account string
	// Platform 是平台。
	Platform Platform
	// State 是当前状态。
	State State
	// Error 是失败原因，已脱敏；其他状态为空。
	Error string
	// LastInboundAt 是最近一次收到消息的时间，零值表示还没收到过。
	LastInboundAt time.Time
	// LastOutboundAt 是最近一次成功发出回复的时间。
	LastOutboundAt time.Time
}
