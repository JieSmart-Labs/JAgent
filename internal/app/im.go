package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"jagent/internal/chat"
	"jagent/internal/im"
	"jagent/internal/logx"
	"jagent/internal/prompt"
	"jagent/internal/textutil"
)

// 消息通道的回合桥。
//
// 设计要点（与前台回合刻意隔离）：
//   - 每条（通道, 聊天）一条独立会话，跑在后台协程里，**不碰** a.Chat、a.Busy
//     与 a.ChatEpoch。前台回合的这三个字段是单槽的，IM 挤进去会和用户桌面
//     操作互抢；子代理循环已经证明「独立会话 + 只经 store 落库」这条路可行。
//   - 工具集默认只读：无窗口时审批本就拒绝，与其让模型反复撞墙，不如一开始
//     就不下发会写盘、跑命令的工具。
//   - 同一聊天串行（一次只跑一个回合），不同聊天之间并发。

const (
	// imReplyLimit 是回复正文的保守上限，超出按平台切分由适配器负责，这里
	// 先做一层总长度保护，避免把整库内容推给聊天窗口。
	imReplyLimit = 32 << 10
	// imTurnTimeout 是单条 IM 消息触发的回合上限。
	imTurnTimeout = 5 * time.Minute
	// imHistoryLimit 是带给模型的最近消息条数。
	imHistoryLimit = 40
)

// imBridge 把通道收到的消息变成回合，并把助手回复发回对应聊天。
type imBridge struct {
	app *App
	// locks 按「通道/聊天」串行化回合。
	locks sync.Map // map[string]*sync.Mutex
}

// newIMBridge 构造桥接器。
func newIMBridge(a *App) *imBridge {
	return &imBridge{app: a}
}

// lockFor 返回某个聊天的互斥锁，保证同一聊天不并发跑回合。
func (b *imBridge) lockFor(key string) *sync.Mutex {
	actual, _ := b.locks.LoadOrStore(key, &sync.Mutex{})
	return actual.(*sync.Mutex)
}

// handle 处理一条入站消息：写消息、跑回合、把回复发回去。
//
// 跑在通道的收件协程上，因此必须自己开协程，不能阻塞收件循环。
func (b *imBridge) handle(in im.Inbound) {
	if b.app.ChatStore == nil {
		logx.Warnf("im", "%s 收到消息但会话存储不可用，已丢弃", in.Account)
		return
	}
	key := string(in.Platform) + "/" + in.Account + "/" + in.ChatID
	mu := b.lockFor(key)
	go func() {
		mu.Lock()
		defer mu.Unlock()
		defer b.app.Guard("im", "消息通道回合")()
		b.runTurn(in)
	}()
}

// runTurn 是真正的回合：建会话、跑模型循环、发回复。
//
// 会话按「通道 + 聊天」稳定复用：用 ChatStore 里存过的会话 id 找回上次的
// 那条，找不到就新建。这样同一个微信/Telegram 聊天能接着上次的上下文。
//
// 它跑在后台协程里，因此只把「读主线程状态」的那一小段放到视图线程上执行
// （见下面的 onMainSync）：会话准备要读工作区并改 ProjectsDirty，newTurn 要
// 读模型、权限、计划模式、技能与提示词。模型循环本身留在后台，不能占着
// 视图线程。
func (b *imBridge) runTurn(in im.Inbound) {
	a := b.app
	var (
		conv  *Conversation
		turn  turnContext
		tools []ToolSpec
		ok    bool
		err   error
	)
	a.onMainSync(func() {
		conv, err = b.conversationFor(in)
		if err != nil {
			return
		}
		turn, ok = a.imTurn(conv.ID)
		if !ok {
			return
		}
		tools = turn.tools
	})
	if err != nil {
		logx.Warnf("im", "%s 准备会话失败：%s", in.Account, logx.SafeError(err))
		b.reply(in, "暂时无法开始处理："+err.Error())
		return
	}
	if !ok {
		logx.Warnf("im", "%s 没有可用的模型提供商", in.Account)
		b.reply(in, "还没有配置模型提供商，无法回复。")
		return
	}
	turn.planMode = true

	// 写用户消息并落库。来源标成 im:<platform>：既能进模型历史（不是 plugin:
	// 前缀），又能在界面上与本人输入区分。
	source := "im:" + string(in.Platform)
	user := conv.Add(ChatUser, in.Text, ChatDone)
	user.Source = source
	if err := a.storeAppendMessage(conv, user); err != nil {
		logx.Warnf("im", "%s 写入用户消息失败：%s", in.Account, logx.SafeError(err))
		b.reply(in, "消息没能保存，请稍后再试。")
		return
	}
	assistant := conv.Add(ChatAssistant, "", ChatStreaming)
	if err := a.storeAppendMessage(conv, assistant); err != nil {
		logx.Warnf("im", "%s 写入回复占位失败：%s", in.Account, logx.SafeError(err))
		b.reply(in, "消息没能保存，请稍后再试。")
		return
	}

	logx.Noticef("im", "%s 开始回合 conversation=%s chat=%s", in.Account, conv.ID, in.ChatID)
	ctx, cancel := context.WithTimeout(context.Background(), imTurnTimeout)
	// 登记取消函数：应用退出时统一掐断在跑的回合，避免收尾阶段还有协程
	// 在写数据库。
	a.registerIMTurn(conv.ID, cancel)
	defer a.unregisterIMTurn(conv.ID)
	defer cancel()
	b.runExchange(ctx, conv, assistant, turn, tools)

	reply := strings.TrimSpace(assistant.Text)
	if reply == "" {
		if assistant.Status == ChatFailed {
			reply = "出错了：" + strings.TrimSpace(assistant.Error)
		} else {
			reply = "（没有产生文字回复）"
		}
	}
	b.reply(in, reply)
}

// runExchange 是单条 IM 会话的回合循环：请求模型、执行工具、收尾。
//
// 与前台 runExchange 的关键差异：全程只操作传进来的 conv 与 assistant，
// 不读 a.Chat，也不改 a.Busy/ChatEpoch。工具集由调用方在主线程上取好传进
// 来，这里不再读注册表或工作区。
func (b *imBridge) runExchange(ctx context.Context, conv *Conversation, assistant *ChatMessage, turn turnContext, tools []ToolSpec) {
	a := b.app
	totalCalls := 0
	for round := 0; ; round++ {
		if ctx.Err() != nil {
			finishIMMessage(assistant, ctx.Err())
			a.persistSubagent(conv, assistant)
			return
		}
		if round >= maxToolRounds {
			finishIMMessage(assistant, errors.New("回合轮数过多，已停止"))
			a.persistSubagent(conv, assistant)
			return
		}
		req := StreamRequest{
			Provider: turn.provider,
			Model:    turn.model,
			Level:    turn.level,
			System:   turn.system,
			History:  imHistory(conv, assistant),
			Tools:    tools,
			CacheKey: conv.ID,
		}
		var calls []*ToolCall
		err := a.Stream(ctx, req, func(ev StreamEvent) {
			applySubagentEvent(assistant, round, ev)
			calls = assembleToolCalls(calls, ev)
			// 每块增量顺手落库，手机上能边生成边看到进度。
			a.persistSubagent(conv, assistant)
		})
		if err != nil {
			finishIMMessage(assistant, err)
			a.persistSubagent(conv, assistant)
			return
		}
		pending := make([]*ToolCall, 0, len(calls))
		for _, call := range calls {
			if strings.TrimSpace(call.Name) == "" {
				continue
			}
			if strings.TrimSpace(call.Arguments) == "" {
				call.Arguments = "{}"
			}
			pending = append(pending, call)
		}
		if len(pending) == 0 {
			finishIMMessage(assistant, nil)
			a.persistSubagent(conv, assistant)
			return
		}
		for _, call := range pending {
			totalCalls++
			if totalCalls > maxToolCalls {
				finishIMMessage(assistant, errors.New("工具调用次数过多，已停止"))
				a.persistSubagent(conv, assistant)
				return
			}
			b.execTool(ctx, conv, assistant, round, call, tools, turn.skills)
			if ctx.Err() != nil {
				finishIMMessage(assistant, ctx.Err())
				a.persistSubagent(conv, assistant)
				return
			}
		}
		assistant.Aggregate()
		a.persistSubagent(conv, assistant)
	}
}

// imAllowedTools 是 IM 通道允许的显式只读白名单（剔除 task/agent/fetch/session/session_list/todo_write）。
var imAllowedTools = map[string]bool{
	"read_file": true,
	"list_dir":  true,
	"glob":      true,
	"grep":      true,
	"skill":     true,
}

// imTurn 为外部 IM 通道构造独立的只读回合快照：固定 PermissionAsk、planMode=true、
// Agents=nil，避免复用桌面状态导致系统提示与实际只读权限失配。
func (a *App) imTurn(convID string) (turnContext, bool) {
	provider, model, ok := a.selectedModel()
	if !ok {
		return turnContext{}, false
	}
	system := prompt.Build(prompt.Input{
		Workspace:    a.WorkspaceRoot,
		Permission:   PermissionAsk,
		PlanMode:     true,
		Instructions: a.Instructions,
		Skills:       a.Skills,
		Agents:       nil,
		ChannelNote:  "当前对话来自外部即时消息（IM）通道：本通道严格只读，不可修改文件、不可运行命令、不可访问网络、不可委派子代理，也不可读取其它桌面会话。",
		DisplayPath:  a.ToolDisplayPath,
	})
	return turnContext{
		provider:       provider,
		model:          model,
		level:          a.Level,
		permission:     PermissionAsk,
		planMode:       true,
		system:         system,
		tools:          a.imToolSpecs(true),
		conversationID: convID,
		skills:         append([]Skill(nil), a.Skills...),
	}, true
}

// imToolSpecs 返回消息通道可用的工具集：显式只读白名单，不改动磁盘、不执行命令、
// 不访问网络、不委派子代理、不读取桌面历史会话。
func (a *App) imToolSpecs(planMode bool) []ToolSpec {
	all := a.toolSpecs(true)
	out := make([]ToolSpec, 0, len(imAllowedTools))
	for _, spec := range all {
		if !imAllowedTools[spec.Name] {
			continue
		}
		out = append(out, spec)
	}
	return out
}

// needsApprovalForIM 报告某个风险类别在消息通道里是否一律拒绝。
// 仅放行工作区内只读（RiskRead），其余（含网络访问、工作区外读取、写入、命令、插件）一律拒绝。
func needsApprovalForIM(risk ToolRisk) bool {
	return risk != RiskRead
}

// execTool 执行一次工具调用。只读集合里没有需要审批的工具，但仍做一次
// 审批判定：万一将来放进危险工具或越界路径，这里会拒绝而不是静默执行。
func (b *imBridge) execTool(ctx context.Context, conv *Conversation, m *ChatMessage, round int, call *ToolCall, specs []ToolSpec, skills []Skill) {
	a := b.app
	spec, ok := specNamed(specs, call.Name)
	if !ok {
		a.setSubagentCallResult(conv, m, round, call, ToolResult{Text: "这个通道不允许调用工具：" + call.Name, IsError: true})
		return
	}
	risk := a.ToolRiskOf(call, spec)
	if needsApprovalForIM(risk) {
		a.setSubagentCallResult(conv, m, round, call, ToolResult{
			Text:    "这个操作需要在桌面端确认，通道里不会自动执行。",
			IsError: true,
		})
		return
	}
	a.setSubagentCallStatus(conv, m, round, call, ToolRunning, "")
	res := a.executeToolIn(ctx, call, specs, skills)
	a.setSubagentCallResult(conv, m, round, call, res)
}

// conversationFor 找到或创建这个（通道, 聊天）对应的会话。
//
// 复用规则：会话标题里带上通道与聊天标识，重建时按它找回。这样应用重启后
// 仍能接上之前那段对话，而不是每次从零开始。
func (b *imBridge) conversationFor(in im.Inbound) (*Conversation, error) {
	a := b.app
	title := imConversationTitle(in)
	if a.ChatStore != nil {
		list, err := a.ChatStore.ListConversations()
		if err != nil {
			return nil, err
		}
		for _, item := range list {
			if imTitleMatchesInbound(item.Title, in) {
				conv, err := a.ChatStore.ConversationByID(item.ID)
				if err != nil {
					return nil, err
				}
				if conv != nil {
					return conv, nil
				}
			}
		}
	}
	conv := NewConversation()
	conv.Title = title
	conv.Workspace = a.WorkspaceRoot
	// 只读档位：即便当前桌面是「完全访问」，IM 会话也按询问档起步。
	conv.Permission = PermissionAsk
	if a.ChatStore != nil {
		if err := a.ChatStore.CreateConversation(conv); err != nil {
			return nil, err
		}
	}
	a.ProjectsDirty = true
	return conv, nil
}

// imConversationTitle 生成会话标题，绑定不可伪造的 (Platform, Account, ChatID)。
func imConversationTitle(in im.Inbound) string {
	name := strings.TrimSpace(in.UserName)
	chatID := strings.TrimSpace(in.ChatID)
	if name == "" || name == chatID {
		return fmt.Sprintf("%s · %s · [%s]", in.Platform.Label(), in.Account, chatID)
	}
	return fmt.Sprintf("%s · %s · %s [%s]", in.Platform.Label(), in.Account, name, chatID)
}

// imTitleMatchesInbound 按 (Platform, Account, ChatID) 匹配既有会话，防止昵称碰撞串话；
// 对升级前尚未带 `[ChatID]` 后缀的历史会话标题，仅在无后缀时回退匹配旧格式以兼容迁移。
func imTitleMatchesInbound(title string, in im.Inbound) bool {
	prefix := fmt.Sprintf("%s · %s · ", in.Platform.Label(), in.Account)
	if !strings.HasPrefix(title, prefix) {
		return false
	}
	rest := strings.TrimPrefix(title, prefix)
	chatID := strings.TrimSpace(in.ChatID)
	if strings.HasSuffix(rest, "]") && strings.Contains(rest, "[") {
		return strings.HasSuffix(rest, "["+chatID+"]")
	}
	name := strings.TrimSpace(in.UserName)
	return rest == chatID || (name != "" && rest == name)
}

// reply 把回复发回聊天。发送失败只记日志：回合结果已经落库，界面可见。
func (b *imBridge) reply(in im.Inbound, text string) {
	a := b.app
	if a.IM == nil {
		return
	}
	adapter := a.IM.Adapter(in.Account)
	if adapter == nil {
		logx.Warnf("im", "%s 没有可用适配器，回复未发出", in.Account)
		return
	}
	if len(text) > imReplyLimit {
		text = textutil.TruncateUTF8(text, imReplyLimit) + "\n…（回复过长，已截断）"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := adapter.Send(ctx, im.Outbound{
		ChatID:       in.ChatID,
		Text:         text,
		ContextToken: in.ContextToken,
		ReplyTo:      in.MessageID,
	}); err != nil {
		logx.Warnf("im", "%s 发送回复失败：%s", in.Account, logx.SafeError(err))
		return
	}
	a.IM.NoteOutbound(in.Account, time.Now())
}

// finishIMMessage 给 IM 回合的助手消息收尾。与 EndStream 同语义，但只作用
// 于传进来的那条消息，不碰全局流状态。
func finishIMMessage(m *ChatMessage, err error) {
	switch {
	case err == nil:
		m.Status = ChatDone
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		m.Status = ChatStopped
	default:
		m.Status = ChatFailed
		m.Error = err.Error()
	}
	m.Aggregate()
}

// imHistory 把会话里的消息转成请求历史：保留当前正在累积工具结果的 active 消息，
// 跳过失败与 plugin:* 进度消息，截断后确保首条为 RoleUser（兼容 Anthropic）。
func imHistory(conv *Conversation, active ...*ChatMessage) []ChatMessage {
	if conv == nil {
		return nil
	}
	var current *ChatMessage
	if len(active) > 0 {
		current = active[0]
	}
	out := make([]ChatMessage, 0, len(conv.Messages))
	for _, m := range conv.Messages {
		if m == nil || (m.Role != chat.RoleUser && m.Role != chat.RoleAssistant) {
			continue
		}
		if m.Status == ChatFailed || strings.HasPrefix(m.Source, "plugin:") {
			continue
		}
		if m.Status == ChatStreaming {
			if m != current || len(m.Parts) == 0 {
				continue
			}
		}
		if strings.TrimSpace(m.Text) == "" && len(m.Parts) == 0 {
			continue
		}
		out = append(out, chatCloneMessage(m))
	}
	if len(out) > imHistoryLimit {
		out = out[len(out)-imHistoryLimit:]
	}
	for len(out) > 0 && out[0].Role != chat.RoleUser {
		out = out[1:]
	}
	return out
}

// registerIMTurn 登记一个在跑的 IM 回合的取消函数。
func (a *App) registerIMTurn(convID string, cancel context.CancelFunc) {
	a.imTurnMu.Lock()
	defer a.imTurnMu.Unlock()
	if a.imTurnCancels == nil {
		a.imTurnCancels = make(map[string]context.CancelFunc)
	}
	a.imTurnCancels[convID] = cancel
}

// unregisterIMTurn 摘掉已结束回合的取消函数。
func (a *App) unregisterIMTurn(convID string) {
	a.imTurnMu.Lock()
	defer a.imTurnMu.Unlock()
	delete(a.imTurnCancels, convID)
}

// cancelIMTurns 取消全部在跑的 IM 回合。由 Shutdown 调用。
func (a *App) cancelIMTurns() {
	a.imTurnMu.Lock()
	defer a.imTurnMu.Unlock()
	for id, cancel := range a.imTurnCancels {
		cancel()
		delete(a.imTurnCancels, id)
	}
}
