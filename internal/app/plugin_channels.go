package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"jagent/internal/chat"
	"jagent/internal/logx"
	"jagent/internal/plugins"
	"jagent/internal/textutil"

	"github.com/egoist/mygo"
)

// 插件宿主通道的执行器。授权判定在 plugin_auth.go，这里只做「拿到授权之后
// 干什么」：读会话、写消息、发系统通知。所有入口都由 pluginRequestHandler
// 在插件读取协程里调用，因此不能直接碰视图状态：改会话一律经 onMain。

// 会话通道的读取上限。列表不返回正文；单条会话的正文按 8KB 截断并标注，
// 一次最多返回 200 条消息，避免插件把整库读走。
const (
	pluginSessionDefaultLimit = 50
	pluginSessionMaxLimit     = 200
	pluginMessageTextLimit    = 8 << 10
)

// pluginSessionSummary 是 sessions/list 的一条会话。
type pluginSessionSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt int64  `json:"updatedAt"`
	Archived  bool   `json:"archived"`
}

// pluginSessionMessage 是 sessions/read 的一条消息。只带角色、正文与时间：
// 思考正文、工具原始输出与图片都不给插件。
type pluginSessionMessage struct {
	Role      string `json:"role"`
	Text      string `json:"text"`
	CreatedAt int64  `json:"createdAt"`
	Truncated bool   `json:"truncated,omitempty"`
}

// pluginSessionDetail 是 sessions/read 的结果。
type pluginSessionDetail struct {
	ID        string                 `json:"id"`
	Title     string                 `json:"title"`
	UpdatedAt int64                  `json:"updatedAt"`
	Messages  []pluginSessionMessage `json:"messages"`
	// Metrics 是这条会话的用量与工作量摘要，只在被读的会话正是前台会话时
	// 才有值；读历史里的旧会话拿不到，缺省为空。
	Metrics *pluginSessionMetrics `json:"metrics,omitempty"`
}

// pluginSessionMetrics 是会话工作量的只读摘要，供插件在状态卡里显示进度。
// 全部取自现成数据：上下文比例复用 ContextPercent，token 来自助手消息上的
// Usage，轮数与工具数从 Parts 反推，不新增任何内存状态。
type pluginSessionMetrics struct {
	// ContextPercent 是下一次请求预计占模型窗口的百分比，取自 ContextPercent。
	ContextPercent int `json:"contextPercent"`
	// InputTokens 与 OutputTokens 是最后一条助手回复的用量，即本轮。
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
	// CacheHitPercent 是最后一条助手回复的缓存命中占比。
	CacheHitPercent int `json:"cacheHitPercent"`
	// Rounds 是本回合模型请求的轮数，取 Parts 里最大的 Round 加一。
	Rounds int `json:"rounds"`
	// ToolCalls 是本回合工具调用次数，数 Parts 里带 Tool 的 PartTool。
	ToolCalls int `json:"toolCalls"`
	// SessionInput 与 SessionOutput 是整条会话累计的用量。
	SessionInput  int `json:"sessionInput"`
	SessionOutput int `json:"sessionOutput"`
}

// pluginChannelMethods 是宿主接线的全部通道方法，供未知方法分支与测试共用。
var pluginChannelMethods = map[string]bool{
	"sessions/list":      true,
	"sessions/read":      true,
	"sessions/send":      true,
	"sessions/update":    true,
	"notifications/show": true,
	"models/list":        true,
	"models/get":         true,
}

// pluginModelEntry 是 models/list 与 models/get 返回的单条大模型元数据。
// 只包含标识、显示名与能力参数，绝不返回 API Key 或自定义凭据头。
type pluginModelEntry struct {
	Ref          string   `json:"ref"`
	ProviderID   string   `json:"providerId"`
	ProviderName string   `json:"providerName"`
	ModelID      string   `json:"modelId"`
	Name         string   `json:"name"`
	Protocol     string   `json:"protocol"`
	Context      int      `json:"context,omitempty"`
	Output       int      `json:"output,omitempty"`
	Efforts      []string `json:"efforts,omitempty"`
	IsDefault    bool     `json:"isDefault"`
}

// pluginUnsupportedMethods 是协议里出现过、但前期明确不做的会话操作。回
// 中文「暂不支持」而不是笼统的「未知方法」，让插件作者知道是范围外而不是
// 拼错了名字。
var pluginUnsupportedMethods = map[string]bool{
	"sessions/fork":       true,
	"sessions/interrupt":  true,
	"sessions/permission": true,
}

// pluginChannelGrant 返回一个通道方法需要的 grant。未接线的方法返回空串。
func pluginChannelGrant(method string) string {
	switch method {
	case "sessions/list", "sessions/read":
		return plugins.GrantSessionsRead
	case "sessions/send", "sessions/update":
		return plugins.GrantSessionsWrite
	case "notifications/show":
		return plugins.GrantNotifications
	}
	return ""
}

// handlePluginChannel 是插件请求的唯一入口：先判授权，再分发到具体通道。
// 返回的一律是可直接写进 JSON-RPC error.message 的中文原因，拒绝码在文案
// 开头的方括号里。
func (a *App) handlePluginChannel(ctx context.Context, p plugins.Plugin, method string, params json.RawMessage) (any, error) {
	if pluginUnsupportedMethods[method] {
		return nil, pluginUnsupportedError(method)
	}
	// models/* 是只读的宿主能力查询接口，不返回密钥或用户隐私，已信任运行中
	// 的插件可直接读取 JAgent 当前配置的大模型列表与默认模型。
	switch method {
	case "models/list":
		return a.pluginModelsList()
	case "models/get":
		return a.pluginModelsGet(params)
	}
	grant := pluginChannelGrant(method)
	if grant == "" {
		return nil, &pluginMethodError{method: method}
	}
	if err := a.authorizePluginChannel(ctx, p, grant); err != nil {
		return nil, err
	}
	switch method {
	case "sessions/list":
		return a.pluginSessionsList()
	case "sessions/read":
		return a.pluginSessionsRead(params)
	case "sessions/send":
		return a.pluginSessionsSend(p.Name, params)
	case "sessions/update":
		return a.pluginSessionsUpdate(p.Name, params)
	case "notifications/show":
		return a.pluginNotify(p.Name, params)
	}
	return nil, &pluginMethodError{method: method}
}

// pluginUnsupportedError 是前期范围外的会话操作的中文拒绝。它仍属「宿主不
// 支持」一类，因此用同一个 pluginMethodError 形态，只换文案。
func pluginUnsupportedError(method string) error {
	return &pluginChannelError{
		code:    "unsupported",
		message: "暂不支持：" + method + "（插件平台前期范围外）",
	}
}

// pluginSessionsList 返回未归档会话的摘要。读库放在主线程之外：SQLite 的
// 连接有内部闸门，插件请求本来就在后台协程上。不返回消息正文。
func (a *App) pluginSessionsList() (any, error) {
	if a.ChatStore == nil {
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "会话存储不可用，无法读取会话列表"}
	}
	list, err := a.ChatStore.ListConversations()
	if err != nil {
		logx.Warnf("plugin", "sessions/list: %s", logx.SafeError(err))
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "读取会话列表失败：" + err.Error()}
	}
	out := make([]pluginSessionSummary, 0, len(list))
	for _, item := range list {
		out = append(out, pluginSessionSummary{
			ID:        item.ID,
			Title:     item.Title,
			UpdatedAt: item.UpdatedAt,
			Archived:  item.Archived,
		})
	}
	return map[string]any{"sessions": out}, nil
}

// pluginSessionsRead 返回一条会话的标题与消息。limit 缺省 50、上限 200；
// 超出的正文截断到 8KB 并标 truncated。思考正文、工具输出与图片都不返回。
func (a *App) pluginSessionsRead(params json.RawMessage) (any, error) {
	var in struct {
		ID    string `json:"id"`
		Limit int    `json:"limit"`
	}
	if err := decodePluginParams(params, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, &pluginChannelError{code: "invalid_params", message: "sessions/read 需要会话 id"}
	}
	limit := in.Limit
	if limit <= 0 {
		limit = pluginSessionDefaultLimit
	}
	if limit > pluginSessionMaxLimit {
		limit = pluginSessionMaxLimit
	}
	if a.ChatStore == nil {
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "会话存储不可用，无法读取会话"}
	}
	conv, err := a.ChatStore.ConversationByID(id)
	if err != nil {
		logx.Warnf("plugin", "sessions/read %s: %s", id, logx.SafeError(err))
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "读取会话失败：" + err.Error()}
	}
	if conv == nil {
		return nil, &pluginChannelError{code: pluginCodeNotFound, message: "会话不存在：" + id}
	}
	// 只取最后 limit 条：插件通常想看最近的上下文，整库回传既慢又容易泄出
	// 无关内容。
	start := 0
	if len(conv.Messages) > limit {
		start = len(conv.Messages) - limit
	}
	msgs := make([]pluginSessionMessage, 0, len(conv.Messages)-start)
	for _, m := range conv.Messages[start:] {
		text, truncated := pluginMessageText(m)
		if text == "" {
			continue
		}
		msgs = append(msgs, pluginSessionMessage{
			Role:      string(m.Role),
			Text:      text,
			CreatedAt: m.CreatedAt,
			Truncated: truncated,
		})
	}
	return pluginSessionDetail{
		ID:        conv.ID,
		Title:     conv.Title,
		UpdatedAt: conv.UpdatedAt,
		Messages:  msgs,
		Metrics:   a.pluginSessionMetricsFor(id),
	}, nil
}

// pluginSessionMetricsFor 汇总一条会话的工作量摘要。只有当请求的会话正是
// 前台会话、且主线程在等待上限内响应时才给出指标：ContextPercent 依赖
// App 上的 LastRequestInput 与当前选中的模型，这两样都只对前台会话有意义，
// 读历史里的旧会话会给出一组对不上号的值，那不如不给。
//
// 已知局限：LastRequestInput 是挂在 App 上的全局字段，切换会话或模型后不会
// 清零，所以 ContextPercent 反映的是「最近一次真实请求」的输入占比，不保证
// 与当前选中的模型严格同源。状态卡把它标成「上下文占用」而不是精确配额。
func (a *App) pluginSessionMetricsFor(sessionID string) *pluginSessionMetrics {
	var metrics *pluginSessionMetrics
	a.onMainWithin(a.pluginMainWaitTime(), func() {
		if a.Chat == nil || a.Chat.ID != sessionID {
			return
		}
		metrics = buildSessionMetrics(a.Chat, a.ContextPercent())
	})
	return metrics
}

// buildSessionMetrics 从一条会话的内存消息算出用量摘要。只读，不改任何状态：
// 视图线程调用它拿快照。没有助手消息时 token 与轮数都为 0，交给调用方显示
// 「还没有用量记录」。
func buildSessionMetrics(conv *chat.Conversation, contextPercent int) *pluginSessionMetrics {
	m := &pluginSessionMetrics{ContextPercent: contextPercent}
	if conv == nil {
		return m
	}
	for _, msg := range conv.Messages {
		if msg.Role == chat.RoleAssistant {
			m.SessionInput += msg.Usage.TotalInput()
			m.SessionOutput += msg.Usage.OutputTokens
		}
	}
	// 本轮指标取最后一条助手消息：它就是这次回复。
	for i := len(conv.Messages) - 1; i >= 0; i-- {
		msg := conv.Messages[i]
		if msg.Role != chat.RoleAssistant {
			continue
		}
		m.InputTokens = msg.Usage.TotalInput()
		m.OutputTokens = msg.Usage.OutputTokens
		m.CacheHitPercent = msg.Usage.HitPercent()
		m.Rounds, m.ToolCalls = countRoundsAndTools(msg)
		break
	}
	return m
}

// countRoundsAndTools 从一条助手消息的片段反推轮数与工具调用次数。轮数是
// 出现过的最大 Round 加一（片段从 0 开始）；工具数数带调用的 PartTool，
// 每个工具调用恰好一个片段。没有片段时都是 0。
func countRoundsAndTools(msg *chat.Message) (rounds, tools int) {
	maxRound := -1
	for i := range msg.Parts {
		part := &msg.Parts[i]
		if part.Round > maxRound {
			maxRound = part.Round
		}
		if part.Kind == chat.PartTool && part.Tool != nil {
			tools++
		}
	}
	if maxRound < 0 {
		return 0, tools
	}
	return maxRound + 1, tools
}

// pluginMessageText 取一条消息的正文并截断到 8KB。只取用户与助手的正文，
// 本地提示（命令输出之类）不交给插件；思考与工具原文不在 Text 里。
func pluginMessageText(m *chat.Message) (string, bool) {
	if m.Role != chat.RoleUser && m.Role != chat.RoleAssistant {
		return "", false
	}
	text := strings.TrimSpace(m.Text)
	if text == "" {
		return "", false
	}
	if len(text) <= pluginMessageTextLimit {
		return text, false
	}
	return textutil.TruncateUTF8(text, pluginMessageTextLimit) + "\n…（正文过长，已截断）", true
}

// pluginMainWait 是通道等待主线程处理前台会话的上限。主线程可能正被 hook
// 调用同步阻塞（hook 接缝在主线程串行等插件应答），插件在处理 hook 期间反向
// 发 sessions/send 时，如果这里无条件同步等主线程，双方会互等到超时。超过
// 上限就降级为只写数据库。
const pluginMainWait = 2 * time.Second

// pluginSessionsSend 往一条会话写一条用户消息，来源标注为插件。会话在前台
// 时经主线程追加到 a.Chat 并落库，界面立刻可见；否则只写数据库，做法与
// 子代理汇报回灌一致。空文本报错。
//
// 主线程可能正被 hook 调用阻塞，因此不能无条件 onMainSync：等待
// pluginMainWait 仍等不到主线程就降级为只写数据库，消息在下次刷新或切会话
// 时可见。投递出去的回调用一个互斥量与「已放弃」标记协调，超时后回调即使
// 晚到也不会再写一遍，避免界面与数据库各存一条。
func (a *App) pluginSessionsSend(pluginName string, params json.RawMessage) (any, error) {
	var in struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	if err := decodePluginParams(params, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, &pluginChannelError{code: "invalid_params", message: "sessions/send 需要会话 id"}
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return nil, &pluginChannelError{code: "invalid_params", message: "sessions/send 的 text 不能为空"}
	}
	if a.ChatStore == nil {
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "会话存储不可用，无法写入消息"}
	}
	source := "plugin:" + pluginName

	// 前台写入的结果通过互斥量带出：回调可能晚到，不能让它与超时路径同时
	// 写同一组变量。
	var (
		mu        sync.Mutex
		outcome   pluginSendOutcome
		abandoned bool
	)
	ran := a.onMainWithin(a.pluginMainWaitTime(), func() {
		mu.Lock()
		defer mu.Unlock()
		if abandoned || a.Chat == nil || a.Chat.ID != id {
			return
		}
		outcome.live = true
		msg := a.Chat.AddSourced(ChatUser, text, ChatDone, source)
		if err := a.ChatStore.AppendMessage(a.Chat, msg); err != nil {
			outcome.err = err
			// 写库失败时把刚追加的消息撤下，避免界面出现一条没存住的
			// 消息，与重启后的历史不一致。
			if n := len(a.Chat.Messages); n > 0 && a.Chat.Messages[n-1] == msg {
				a.Chat.Messages = a.Chat.Messages[:n-1]
				a.Chat.NextKey--
			}
			return
		}
		outcome.messageID = msg.ID
		a.ProjectsDirty = true
	})
	mu.Lock()
	result := outcome
	if !result.live {
		// 回调没接管这次写入（要么本来就不在前台，要么主线程忙到超时）：
		// 打上放弃标记，让可能晚到的回调直接跳过。
		abandoned = true
	}
	mu.Unlock()
	if result.live {
		if result.err != nil {
			logx.Warnf("plugin", "sessions/send %s live write: %s", id, logx.SafeError(result.err))
			return nil, &pluginChannelError{code: pluginCodeHostError, message: "写入消息失败：" + result.err.Error()}
		}
		logx.Noticef("plugin", "%s sent a message to session %s (live)", pluginName, id)
		return map[string]any{"id": id, "messageId": result.messageID, "delivered": true}, nil
	}
	if !ran {
		logx.Warnf("plugin", "sessions/send %s: main thread busy, wrote to store only", id)
	}

	conv, err := a.ChatStore.ConversationByID(id)
	if err != nil {
		logx.Warnf("plugin", "sessions/send %s lookup: %s", id, logx.SafeError(err))
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "读取会话失败：" + err.Error()}
	}
	if conv == nil {
		return nil, &pluginChannelError{code: pluginCodeNotFound, message: "会话不存在：" + id}
	}
	msg := &ChatMessage{
		Role:      ChatUser,
		Text:      text,
		Status:    ChatDone,
		Source:    source,
		CreatedAt: time.Now().UnixMilli(),
	}
	shelf := &Conversation{ID: id}
	if err := a.ChatStore.AppendMessage(shelf, msg); err != nil {
		logx.Warnf("plugin", "sessions/send %s write: %s", id, logx.SafeError(err))
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "写入消息失败：" + err.Error()}
	}
	logx.Noticef("plugin", "%s sent a message to session %s (shelved)", pluginName, id)
	return map[string]any{"id": id, "messageId": msg.ID, "delivered": true}, nil
}

// pluginSendOutcome 是 sessions/send 前台写入的结果。live 为真表示消息已经
// 进入 a.Chat 并落库；err 非空表示进了内存但写库失败（内存里已撤回）。
// messageID 是落库后回填的消息主键，插件拿它去调用 sessions/update 原地改写。
type pluginSendOutcome struct {
	live      bool
	err       error
	messageID int64
}

// pluginSessionsUpdate 原地改写插件自己先前经 sessions/send 写入的一条消息，
// 用于两阶段进度：先写「正在生成」，完成后改成「已生成 + 结果」。
//
// 两条硬约束：
//  1. 只允许改自己写的消息。校验 Source 等于 "plugin:<插件名>"，别的插件或
//     用户自己写的消息一律拒绝，否则插件能篡改对话里任意一条发言。
//  2. 只改 Text。插件消息角色是 user，界面气泡与请求历史读的都是 Text，
//     改它两处立刻生效；不碰 Parts，避免与助手消息的分段渲染打架。
//
// 会话在前台时经主线程改内存并落库，界面立刻刷新；不在前台就只改数据库。
// 与 sessions/send 同样用等待上限降级，避免主线程被 hook 阻塞时互等。
func (a *App) pluginSessionsUpdate(pluginName string, params json.RawMessage) (any, error) {
	var in struct {
		ID        string `json:"id"`
		MessageID int64  `json:"messageId"`
		Text      string `json:"text"`
	}
	if err := decodePluginParams(params, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, &pluginChannelError{code: "invalid_params", message: "sessions/update 需要会话 id"}
	}
	if in.MessageID <= 0 {
		return nil, &pluginChannelError{code: "invalid_params", message: "sessions/update 需要 messageId"}
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return nil, &pluginChannelError{code: "invalid_params", message: "sessions/update 的 text 不能为空"}
	}
	if a.ChatStore == nil {
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "会话存储不可用，无法更新消息"}
	}
	source := "plugin:" + pluginName

	var (
		mu        sync.Mutex
		outcome   pluginUpdateOutcome
		abandoned bool
	)
	a.onMainWithin(a.pluginMainWaitTime(), func() {
		mu.Lock()
		defer mu.Unlock()
		if abandoned || a.Chat == nil || a.Chat.ID != id {
			return
		}
		msg := messageByID(a.Chat, in.MessageID)
		if msg == nil {
			outcome.missing = true
			return
		}
		outcome.live = true
		if msg.Source != source {
			outcome.forbidden = true
			return
		}
		applyPluginText(msg, text)
		if err := a.ChatStore.UpdateMessage(a.Chat.ID, msg); err != nil {
			outcome.err = err
		}
	})
	mu.Lock()
	result := outcome
	if !result.live {
		abandoned = true
	}
	mu.Unlock()

	switch {
	case result.forbidden:
		logx.Warnf("plugin", "%s tried to update message %d it does not own", pluginName, in.MessageID)
		return nil, &pluginChannelError{code: "not_owner", message: "只能更新这个插件自己写入的消息"}
	case result.live && result.err != nil:
		logx.Warnf("plugin", "sessions/update %s live write: %s", id, logx.SafeError(result.err))
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "更新消息失败：" + result.err.Error()}
	case result.live:
		logx.Verbosef("plugin", "%s updated message %d (live)", pluginName, in.MessageID)
		return map[string]any{"id": id, "messageId": in.MessageID, "updated": true}, nil
	case result.missing:
		return nil, &pluginChannelError{code: pluginCodeNotFound, message: "消息不存在：" + strconv.FormatInt(in.MessageID, 10)}
	}

	// 不在前台：读库、校验来源、写回。整条会话已在内存里，改一条再 Update。
	conv, err := a.ChatStore.ConversationByID(id)
	if err != nil {
		logx.Warnf("plugin", "sessions/update %s lookup: %s", id, logx.SafeError(err))
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "读取会话失败：" + err.Error()}
	}
	if conv == nil {
		return nil, &pluginChannelError{code: pluginCodeNotFound, message: "会话不存在：" + id}
	}
	msg := messageByID(conv, in.MessageID)
	if msg == nil {
		return nil, &pluginChannelError{code: pluginCodeNotFound, message: "消息不存在：" + strconv.FormatInt(in.MessageID, 10)}
	}
	if msg.Source != source {
		logx.Warnf("plugin", "%s tried to update message %d it does not own", pluginName, in.MessageID)
		return nil, &pluginChannelError{code: "not_owner", message: "只能更新这个插件自己写入的消息"}
	}
	applyPluginText(msg, text)
	if err := a.ChatStore.UpdateMessage(id, msg); err != nil {
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "更新消息失败：" + err.Error()}
	}
	logx.Verbosef("plugin", "%s updated message %d (shelved)", pluginName, in.MessageID)
	return map[string]any{"id": id, "messageId": in.MessageID, "updated": true}, nil
}

// pluginUpdateOutcome 是 sessions/update 前台分支的结果。live 表示消息在
// 前台会话里找到了；forbidden 表示找到了但来源不是本插件；missing 表示没有
// 这条消息（都在前台会话里判定）。
type pluginUpdateOutcome struct {
	live      bool
	err       error
	forbidden bool
	missing   bool
}

// applyPluginText 把插件消息的正文换成 text，并同步清空 Parts。
//
// 必须一起改：ConversationByID 读库时会对每条消息调 EnsureParts 与 Aggregate，
// 用 Parts 重建 Text。插件消息读回时 Parts 已从旧正文生成，只改 Text 不改
// Parts，下一次读库会把旧正文覆盖回来——改写看起来成功、重启后又变回原样。
// 清空 Parts 后，EnsureParts 会用新正文重建一个正文片段。
func applyPluginText(msg *chat.Message, text string) {
	msg.Text = text
	msg.Parts = nil
}

// messageByID 按数据库主键在一条会话里找消息；找不到返回 nil。用于通道改写，
// 视图侧的 messageByKey 按列表键查，两者不通用。
func messageByID(conv *chat.Conversation, id int64) *chat.Message {
	if conv == nil || id <= 0 {
		return nil
	}
	for _, m := range conv.Messages {
		if m.ID == id {
			return m
		}
	}
	return nil
}

// pluginMainWaitTime 返回等待主线程的上限；测试把它调小，模拟主线程被占住。
func (a *App) pluginMainWaitTime() time.Duration {
	if a.pluginMainTimeout > 0 {
		return a.pluginMainTimeout
	}
	return pluginMainWait
}

// onMainWithin 把 fn 投递到主线程执行，最多等 timeout；返回是否执行完成。
// 没有窗口时直接同步执行并返回 true，与 onMain 的降级一致。插件代替界面
// 投递（测试）时走 pluginMainSubmit。fn 的结果必须由调用方自己带出：这里
// 不返回 fn 的返回值，避免「投递成功但回调晚到」时读写同一变量竞争。
func (a *App) onMainWithin(timeout time.Duration, fn func()) bool {
	done := make(chan struct{})
	if a.pluginMainSubmit != nil {
		if !a.pluginMainSubmit(func() {
			defer close(done)
			fn()
		}) {
			return false
		}
		return waitWithin(done, timeout)
	}
	if a.Win == nil {
		fn()
		return true
	}
	a.Win.Update(func() {
		defer a.Guard("ui", "视图更新")()
		defer close(done)
		fn()
	})
	return waitWithin(done, timeout)
}

// waitWithin 等 done 关闭或超时；timeout 不大于零时退回 pluginMainWait。
func waitWithin(done <-chan struct{}, timeout time.Duration) bool {
	if timeout <= 0 {
		timeout = pluginMainWait
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

// pluginNotify 发一条系统通知。先过限流，再展示；无窗口时直接报错。系统
// 拒绝通知（含 mygo.ErrNotificationsDenied）不静默吞掉：回中文原因并 warn，
// 插件据此知道用户没在看通知。
//
// MyGo 的 Notification.ShowContext 内部把原生请求投递到主线程并等待结果，
// 因此在插件读取协程上调用不会阻塞界面，也不需要另包一层 onMain。
func (a *App) pluginNotify(pluginName string, params json.RawMessage) (any, error) {
	var in struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := decodePluginParams(params, &in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Title) == "" && strings.TrimSpace(in.Body) == "" {
		return nil, &pluginChannelError{code: "invalid_params", message: "notifications/show 需要 title 或 body"}
	}
	allowed, reason := a.notifyLimiter().Allow(pluginName, time.Now())
	if !allowed {
		logx.Infof("plugin", "%s notification throttled", pluginName)
		return nil, &pluginChannelError{code: pluginCodeNotifyThrottled, message: reason}
	}
	title, body := plugins.FormatNotification(pluginName, in.Title, in.Body)
	// ID 带时间戳，避免同一插件短时间内的通知互相顶掉；Group 固定为插件名，
	// 让系统把它们归到一个堆栈。
	id := fmt.Sprintf("plugin:%s:%d", pluginName, time.Now().UnixNano())
	showErr := a.showPluginNotification(pluginName, id, title, body)
	if showErr != nil {
		if errors.Is(showErr, mygo.ErrNotificationsDenied) {
			logx.Warnf("plugin", "%s notification denied by system", pluginName)
			return nil, &pluginChannelError{code: "notify_denied", message: "系统没有允许本应用显示通知，这条通知未发送"}
		}
		if errors.Is(showErr, errPluginNotifyNoWindow) {
			logx.Warnf("plugin", "%s notification dropped: no window", pluginName)
			return nil, &pluginChannelError{code: pluginCodeNoWindow, message: "宿主没有窗口，通知未发送"}
		}
		logx.Warnf("plugin", "%s notification show: %s", pluginName, logx.SafeError(showErr))
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "显示通知失败：" + showErr.Error()}
	}
	logx.Noticef("plugin", "%s notification shown", pluginName)
	return map[string]any{"shown": true, "id": id}, nil
}

// errPluginNotifyNoWindow 表示宿主没有窗口，通知无处展示。
var errPluginNotifyNoWindow = errors.New("宿主没有窗口")

// showPluginNotification 把通知交给系统。测试用 PluginNotifier 替代真实
// 通知；没有窗口时返回 errPluginNotifyNoWindow，让调用方把「未发送」如实
// 告诉插件。
func (a *App) showPluginNotification(plugin, id, title, body string) error {
	if a.PluginNotifier != nil {
		return a.PluginNotifier(plugin, id, title, body)
	}
	if a.Win == nil {
		return errPluginNotifyNoWindow
	}
	return mygo.NewNotification(mygo.NotificationOptions{
		ID:    id,
		Title: title,
		Body:  body,
		Group: plugin,
	}).Show()
}

// notifyLimiter 返回通知限流器，首次调用时构造。视图每帧重建，不能每帧 new。
func (a *App) notifyLimiter() *plugins.NotifyLimiter {
	a.pluginNotifyMu.Lock()
	defer a.pluginNotifyMu.Unlock()
	if a.pluginNotifyLimiter == nil {
		a.pluginNotifyLimiter = plugins.NewNotifyLimiter()
	}
	return a.pluginNotifyLimiter
}

// decodePluginParams 把插件请求参数解成结构体。允许 nil（等于空对象，随后
// 由各通道自己报缺字段），其他 JSON 错误统一成 invalid_params。
func decodePluginParams(params json.RawMessage, out any) error {
	if len(params) == 0 || string(params) == "null" {
		return nil
	}
	if err := json.Unmarshal(params, out); err != nil {
		return &pluginChannelError{code: "invalid_params", message: "参数不是合法 JSON：" + err.Error()}
	}
	return nil
}

// pluginModelsSnapshot 在主线程上采集当前已配置的全部大模型与当前默认模型。
// 提供商与模型索引只在主线程修改，采集放进 onMainWithin 保证读写不竞争。
func (a *App) pluginModelsSnapshot() (entries []pluginModelEntry, def *pluginModelEntry, ok bool) {
	entries = make([]pluginModelEntry, 0)
	ok = a.onMainWithin(a.pluginMainWaitTime(), func() {
		defProv, defModel, hasDef := a.selectedModel()
		for _, p := range a.Providers {
			pName := DisplayProviderName(p)
			for _, m := range p.Models {
				ref := PluginModelRef(p.ID, m.ID)
				if ref == "" {
					continue
				}
				isDef := hasDef && p.ID == defProv.ID && m.ID == defModel.ID
				var efforts []string
				if len(m.Efforts) > 0 {
					efforts = append([]string(nil), m.Efforts...)
				}
				entry := pluginModelEntry{
					Ref:          ref,
					ProviderID:   p.ID,
					ProviderName: pName,
					ModelID:      m.ID,
					Name:         DisplayModelName(m),
					Protocol:     p.Protocol,
					Context:      m.Context,
					Output:       m.Output,
					Efforts:      efforts,
					IsDefault:    isDef,
				}
				entries = append(entries, entry)
				if isDef && def == nil {
					copied := entry
					def = &copied
				}
			}
		}
	})
	return entries, def, ok
}

// pluginModelsList 返回 JAgent 当前配置的大模型列表与默认模型，供插件通过 API
// 读取而不直接解析 ~/.jagent/config.json。
func (a *App) pluginModelsList() (any, error) {
	entries, def, ok := a.pluginModelsSnapshot()
	if !ok {
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "读取模型列表超时，主线程正忙"}
	}
	return map[string]any{
		"default": def,
		"models":  entries,
	}, nil
}

// pluginModelsGet 按引用解析一款模型。ref 为空或 "default" 时返回当前默认模型
// 并标 followDefault=true；指定 ref 不存在时回退到默认模型并标 fallback=true。
func (a *App) pluginModelsGet(params json.RawMessage) (any, error) {
	var in struct {
		Ref string `json:"ref"`
	}
	if err := decodePluginParams(params, &in); err != nil {
		return nil, err
	}
	entries, def, ok := a.pluginModelsSnapshot()
	if !ok {
		return nil, &pluginChannelError{code: pluginCodeHostError, message: "读取模型信息超时，主线程正忙"}
	}
	ref := strings.TrimSpace(in.Ref)
	if ref == "" || strings.EqualFold(ref, "default") {
		return map[string]any{
			"followDefault": true,
			"model":         def,
		}, nil
	}
	if matched := findPluginModelEntry(entries, ref); matched != nil {
		return map[string]any{
			"followDefault": false,
			"model":         matched,
		}, nil
	}
	return map[string]any{
		"followDefault": false,
		"fallback":      true,
		"model":         def,
	}, nil
}

// findPluginModelEntry 按「providerID/modelID」、「providerID:modelID」或纯
// 「modelID」在快照里匹配模型，与 app.modelByRef 保持同一口径。
func findPluginModelEntry(entries []pluginModelEntry, ref string) *pluginModelEntry {
	for i := range entries {
		if entries[i].Ref == ref {
			copied := entries[i]
			return &copied
		}
	}
	var providerID, modelID string
	matchedSep := false
	for _, sep := range []string{"/", ":"} {
		if idx := strings.Index(ref, sep); idx > 0 {
			providerID = strings.TrimSpace(ref[:idx])
			modelID = strings.TrimSpace(ref[idx+1:])
			matchedSep = true
			break
		}
	}
	if !matchedSep {
		modelID = ref
	}
	for i := range entries {
		if providerID != "" && entries[i].ProviderID != providerID {
			continue
		}
		if entries[i].ModelID == modelID {
			copied := entries[i]
			return &copied
		}
	}
	return nil
}
