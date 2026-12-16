package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"jagent/internal/logx"
	"jagent/internal/plugins"

	"github.com/egoist/mygo"
)

// agent 循环在工具轮之后继续询问模型，但受以下上限约束，避免持续调用
// 工具的模型无限运行。
const (
	maxToolRounds = 100
	maxToolCalls  = 160
)

// ApprovalChoice 是用户对工具卡的答复。
type ApprovalChoice int

const (
	ApprovalDeny ApprovalChoice = iota
	ApprovalAllow
	ApprovalAlways
)

// turnContext 保存一轮在主线程上确定下来的全部内容：询问哪个模型、允许
// 什么，以及发送时根据当时状态构建的提示词与工具列表。循环不读取实时
// 的界面状态。
type turnContext struct {
	provider   ProviderConfig
	model      ModelConfig
	level      int
	permission int
	planMode   bool
	system     string
	tools      []ToolSpec
	// conversationID 标识本轮所在会话，让重复请求进入同一个提示词缓存。
	conversationID string
	// skills 是本轮的技能快照，避免轮次中途切换工作区时与技能工具竞争。
	skills []Skill
}

type turnSnapshotKey struct{}

type turnSnapshot struct {
	planMode       bool
	permission     int
	conversationID string
	epoch          int
	msgKey         int
	round          int
}

func withTurnSnapshot(ctx context.Context, turn turnContext, epoch, msgKey, round int) context.Context {
	return context.WithValue(ctx, turnSnapshotKey{}, turnSnapshot{
		planMode:       turn.planMode,
		permission:     turn.permission,
		conversationID: turn.conversationID,
		epoch:          epoch,
		msgKey:         msgKey,
		round:          round,
	})
}

func turnSnapshotFrom(ctx context.Context) (turnSnapshot, bool) {
	if ctx == nil {
		return turnSnapshot{}, false
	}
	snap, ok := ctx.Value(turnSnapshotKey{}).(turnSnapshot)
	return snap, ok
}

// newTurn 捕获本轮的设置；没有配置提供商时返回 false。refs 是这一轮草稿
// 里被 # 引用的会话，为 nil 时系统提示不带引用段。
func (a *App) newTurn(namedSkills []string, refs []SessionRef) (turnContext, bool) {
	provider, model, ok := a.selectedModel()
	if !ok {
		return turnContext{}, false
	}
	return turnContext{
		provider:       provider,
		model:          model,
		level:          a.Level,
		permission:     a.Permission,
		planMode:       a.PlanMode,
		system:         a.systemPromptWith(a.Permission, a.PlanMode, namedSkills, refs),
		tools:          a.toolSpecs(a.PlanMode),
		conversationID: a.Chat.ID,
		skills:         append([]Skill(nil), a.Skills...),
	}, true
}

// runExchange 驱动一轮助手回合：流式输出一轮回复、执行其中的工具调用、
// 回传结果，直到模型不再调用工具作答。
//
// SessionStart 在第一个请求之前触发一次；Stop 在模型不再调用工具、即将收尾
// 时触发，插件可以要求再跑一轮，最多 hookStopContinueLimit 次。
func (a *App) runExchange(ctx context.Context, epoch int, msg *ChatMessage, turn turnContext) {
	logx.Eventf("agent", "turn start conversation=%s provider=%s model=%s level=%d permission=%d plan=%v tools=%d",
		turn.conversationID, DisplayProviderName(turn.provider), turn.model.ID, turn.level, turn.permission, turn.planMode, len(turn.tools))
	// SessionStart 只能观察，不能阻断这一轮；拒绝决策在这里没有意义。
	if outcome := a.runHooks(ctx, plugins.HookSessionStart, plugins.HookDecisionAllow, a.sessionHookPayload(turn.conversationID)); outcome.Decision == plugins.HookDecisionDeny {
		logx.Verbosef("plugin", "SessionStart deny ignored: session start cannot be blocked")
	}
	totalCalls := 0
	stopContinues := 0
	for round := 0; round < maxToolRounds; round++ {
		if ctx.Err() != nil {
			a.finishOnMain(epoch, msg, ctx.Err())
			return
		}
		req := StreamRequest{
			Provider: turn.provider,
			Model:    turn.model,
			Level:    turn.level,
			System:   turn.system,
			History:  a.historyOnMain(msg),
			Tools:    turn.tools,
			CacheKey: turn.conversationID,
		}
		logx.Eventf("agent", "round %d start history=%d tools=%d", round, len(req.History), len(req.Tools))
		var calls []*ToolCall
		roundStart := time.Now()
		deltas, textDeltas := 0, 0
		var firstText time.Duration
		// roundUsage 只累计本轮：回合总量留在消息上，缓存的命中判断要看
		// 单轮，否则同一前缀的重复请求会把第一轮的全新输入摊匀。
		var roundUsage UsageInfo
		// 通话开着时把本轮的正文按完整句朗读：每轮新建一段后台优先级播报进度，
		// 流式期间只送完整句，轮末 FinishSpeakWork 冲出最后一段尾巴。
		var speechBuf strings.Builder
		workSpeech := a.NewWorkSpeech()
		err := a.Stream(ctx, req, func(ev StreamEvent) {
			switch ev.Kind {
			case StreamText, StreamThinking:
				deltas++
				if ev.Kind == StreamText {
					textDeltas++
					if textDeltas == 1 {
						firstText = time.Since(roundStart)
					}
				}
			case StreamUsage:
				roundUsage = roundUsage.Add(ev.Usage)
			}
			if ev.Kind == StreamText {
				speechBuf.WriteString(ev.Text)
				a.SpeakWork(workSpeech, speechBuf.String())
			}
			a.applyStreamEvent(epoch, msg, round, ev)
			calls = assembleToolCalls(calls, ev)
		})
		a.FinishSpeakWork(workSpeech)
		a.barrier()
		if deltas > 0 {
			// 这里测的是提供商的节奏而非视图的节奏：上游有缓冲时，会表现为
			// 首个文本增量迟到，随后突增。
			logx.Debugf("chat", "round %d deltas=%d text=%d first_text=%v stream_end=%v",
				round, deltas, textDeltas, firstText.Round(time.Millisecond), time.Since(roundStart).Round(time.Millisecond))
		}
		if err != nil {
			a.finishOnMain(epoch, msg, err)
			return
		}
		// 成功的一轮才计入缓存观察，失败或中止的轮次没有完整用量。
		logRound(round, turn.provider.Protocol, roundUsage)
		a.observeCache(turn.provider.Protocol, turn.provider.ID, turn.model.ID, roundUsage)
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
			if outcome := a.runHooks(ctx, plugins.HookStop, plugins.HookDecisionAllow, a.sessionHookPayload(turn.conversationID)); outcome.Continue {
				if stopContinues < hookStopContinueLimit {
					stopContinues++
					logx.Noticef("plugin", "Stop hook requested another round (%d/%d)", stopContinues, hookStopContinueLimit)
					continue
				}
				logx.Warnf("plugin", "Stop hook continued %d times, further continue requests ignored", hookStopContinueLimit)
			}
			a.finishOnMain(epoch, msg, nil)
			return
		}
		for _, call := range pending {
			totalCalls++
			if totalCalls > maxToolCalls {
				logx.Warnf("agent", "tool call limit reached calls=%d", totalCalls)
				a.finishOnMain(epoch, msg, errors.New("工具调用次数过多，已停止。"))
				return
			}
			a.executeToolCall(ctx, epoch, msg.Key, round, call, turn)
			if ctx.Err() != nil {
				a.finishOnMain(epoch, msg, ctx.Err())
				return
			}
		}
	}
	logx.Warnf("agent", "tool round limit reached rounds=%d", maxToolRounds)
	a.finishOnMain(epoch, msg, errors.New("工具调用轮数过多，已停止。"))
}

// finishOnMain 在视图线程上收尾这条消息。
func (a *App) finishOnMain(epoch int, msg *ChatMessage, err error) {
	a.onMain(func() { a.EndStream(epoch, msg, err) })
}

// barrier 等待投递到视图线程的工作执行完毕，使下一轮历史能看到所有部分。
func (a *App) barrier() {
	if a.Win == nil {
		return
	}
	mygo.RunOnMain(func() {})
}

// historyOnMain 在不与视图竞争的前提下构建请求历史。
func (a *App) historyOnMain(msg *ChatMessage) []ChatMessage {
	var history []ChatMessage
	a.onMainSync(func() { history = a.RequestHistory(msg) })
	return history
}

// assembleToolCalls 根据流事件增长循环自己维护的本轮调用列表。这个切片
// 归循环所有，视图另有自己的副本。
func assembleToolCalls(calls []*ToolCall, ev StreamEvent) []*ToolCall {
	switch ev.Kind {
	case StreamToolStart:
		for _, call := range calls {
			if call.StreamIndex != ev.Index {
				continue
			}
			if ev.ID != "" {
				call.ID = ev.ID
			}
			if ev.ItemID != "" {
				call.ItemID = ev.ItemID
			}
			if ev.Name != "" {
				call.Name = ev.Name
			}
			return calls
		}
		calls = append(calls, &ToolCall{
			ID:          ev.ID,
			ItemID:      ev.ItemID,
			Name:        ev.Name,
			Status:      ToolPending,
			StreamIndex: ev.Index,
		})
	case StreamToolArguments:
		for _, call := range calls {
			if call.StreamIndex == ev.Index {
				call.Arguments += ev.Text
				return calls
			}
		}
		calls = append(calls, &ToolCall{
			Status:      ToolPending,
			StreamIndex: ev.Index,
			Arguments:   ev.Text,
		})
	}
	return calls
}

// applyStreamEvent 在视图线程上增长消息的各部分，并在内容到达时写入
// 数据库。
func (a *App) applyStreamEvent(epoch int, m *ChatMessage, round int, ev StreamEvent) {
	a.onMain(func() {
		if epoch != a.ChatEpoch || m.Status != ChatStreaming {
			return
		}
		switch ev.Kind {
		case StreamText:
			part := m.LastPart(round, PartText)
			if part == nil {
				part = m.AppendPart(ChatPart{Kind: PartText, Round: round})
			}
			part.Text += ev.Text
			m.Text += ev.Text
			m.AddStreamText(ev.Text)
		case StreamThinking:
			part := m.LastPart(round, PartThinking)
			if part == nil {
				part = m.AppendPart(ChatPart{Kind: PartThinking, Round: round})
			}
			part.Text += ev.Text
			m.Thinking += ev.Text
		case StreamSignature:
			for i := len(m.Parts) - 1; i >= 0; i-- {
				part := &m.Parts[i]
				if part.Round == round && part.Kind == PartThinking {
					part.Signature = ev.Text
					break
				}
			}
		case StreamRedacted:
			m.AppendPart(ChatPart{Kind: PartThinking, Round: round, Redacted: true, Text: ev.Text})
		case StreamToolStart:
			if call := m.ToolPart(round, ev.Index); call != nil {
				if ev.ID != "" {
					call.ID = ev.ID
				}
				if ev.ItemID != "" {
					call.ItemID = ev.ItemID
				}
				if ev.Name != "" {
					call.Name = ev.Name
				}
			} else {
				m.AppendPart(ChatPart{Kind: PartTool, Round: round, Tool: &ToolCall{
					ID:          ev.ID,
					ItemID:      ev.ItemID,
					Name:        ev.Name,
					Status:      ToolPending,
					StreamIndex: ev.Index,
				}})
			}
		case StreamToolArguments:
			if call := m.ToolPart(round, ev.Index); call != nil {
				call.Arguments += ev.Text
			} else {
				m.AppendPart(ChatPart{Kind: PartTool, Round: round, Tool: &ToolCall{
					Status:      ToolPending,
					StreamIndex: ev.Index,
					Arguments:   ev.Text,
				}})
			}
		case StreamRawItem:
			m.AppendPart(ChatPart{Kind: PartRaw, Round: round, Raw: append(json.RawMessage(nil), ev.Raw...)})
		case StreamUsage:
			// 每个工具轮各自报告用量；消息保留的是整个回合的累计值。
			m.Usage = m.Usage.Add(ev.Usage)
		}
		a.persistMessage(m)
	})
}

// executeToolCall 审批、执行并记录一次调用。
func (a *App) executeToolCall(ctx context.Context, epoch, msgKey, round int, call *ToolCall, turn turnContext) {
	spec, ok := a.ToolSpecNamed(call.Name)
	if !ok {
		logx.Warnf("tool", "unknown tool %q", call.Name)
		a.setToolResult(epoch, msgKey, round, call, ToolResult{Text: "未知工具：" + call.Name, IsError: true})
		return
	}
	if turn.planMode && spec.Mutating {
		logx.Eventf("tool", "%s blocked by plan mode", call.Name)
		a.setToolResult(epoch, msgKey, round, call, ToolResult{
			Text:    "当前是计划模式，不执行会修改内容或运行命令的工具。请先给出计划。",
			IsError: true,
		})
		return
	}
	if !json.Valid([]byte(ToolArguments(call))) {
		logx.Warnf("tool", "%s arguments are not valid JSON", call.Name)
		a.setToolResult(epoch, msgKey, round, call, ToolResult{Text: "工具参数不是合法 JSON：" + call.Arguments, IsError: true})
		return
	}
	risk := a.ToolRiskOf(call, spec)
	needs := a.requiresApproval(turn.permission, risk, spec, call)
	// PreToolUse 在审批判定之前跑：初始决策是「本来要不要问」，插件只能把
	// 它往 ask / deny 收紧，不能把需要审批的调用改成免审批。
	if outcome := a.runHooks(ctx, plugins.HookPreToolUse, hookInitialDecision(needs), a.toolHookPayload(call, "")); outcome.Decision != plugins.HookDecisionAllow {
		if outcome.Decision == plugins.HookDecisionDeny {
			logx.Noticef("plugin", "%s denied by PreToolUse hook", call.Name)
			a.rejectToolByPlugin(epoch, msgKey, round, call, outcome.Text)
			return
		}
		if !needs {
			logx.Noticef("tool", "%s escalated to ask by PreToolUse hook", call.Name)
		}
		needs = true
	}
	if needs {
		// PermissionRequest 在即将询问用户之前跑。用户此刻本来就会被问，因此
		// 只有 deny 有意义：插件替用户直接拒绝；allow / ask 都不改变流程。
		if outcome := a.runHooks(ctx, plugins.HookPermissionRequest, plugins.HookDecisionAllow, a.toolHookPayload(call, "")); outcome.Decision == plugins.HookDecisionDeny {
			logx.Noticef("plugin", "%s permission denied by PermissionRequest hook", call.Name)
			a.rejectToolByPlugin(epoch, msgKey, round, call, outcome.Text)
			return
		}
		logx.Noticef("tool", "%s asks approval risk=%s", call.Name, risk.Label())
		approved := a.askToolApproval(ctx, epoch, msgKey, round, call, spec, risk)
		if approved {
			logx.Eventf("tool", "%s approved risk=%s", call.Name, risk.Label())
		} else {
			logx.Eventf("tool", "%s denied risk=%s", call.Name, risk.Label())
		}
		if !approved {
			if ctx.Err() != nil {
				return
			}
			a.rejectTool(epoch, msgKey, round, call)
			return
		}
	}
	a.updateTool(epoch, msgKey, round, call, func(t *ToolCall) { t.Status = ToolRunning })
	// 给这次调用一条自己的取消通道：胶囊里可以只停这一条命令，而不
	// 结束整个回合。回合被停止时父 ctx 也会连带取消它。
	callCtx, cancel := context.WithCancel(ctx)
	stopKey := ToolApprovalKey(msgKey, round, call.StreamIndex)
	a.onMain(func() { a.ToolCancels[stopKey] = cancel })
	defer func() {
		a.onMain(func() { delete(a.ToolCancels, stopKey) })
		cancel()
	}()
	res := a.executeTool(withTurnSnapshot(callCtx, turn, epoch, msgKey, round), call, turn.skills)
	// PostToolUse / PostToolUseFailure 在写回结果之前跑：插件给出的文本替换
	// 结果正文，IsError 保持不变。这两个事件不能阻断已经发生的调用，因此
	// deny / ask 只记日志，不改状态。成功与失败用不同载荷键（result / error），
	// 插件不必再靠事件名猜这次调用成没成。
	postEvent := plugins.HookPostToolUse
	postPayload := a.toolHookResultPayload(call, res.Text)
	if res.IsError {
		postEvent = plugins.HookPostToolUseFailure
		postPayload = a.toolHookPayload(call, res.Text)
	}
	outcome := a.runHooks(ctx, postEvent, plugins.HookDecisionAllow, postPayload)
	if outcome.Decision != plugins.HookDecisionAllow {
		logx.Warnf("plugin", "%s %s decision %s ignored: only text can be rewritten", call.Name, postEvent, outcome.Decision)
	}
	if outcome.Text != "" {
		// 插件给的是外部输入，同样走工具结果上限，不能让它绕过 32KB 约定。
		res.Text = TruncateToolText(outcome.Text)
	}
	a.setToolResult(epoch, msgKey, round, call, res)
}

// StopToolCall 取消一条正在运行的工具调用。键与工具卡相同；找不到时什么
// 也不做，因为调用可能刚好已经结束。
func (a *App) StopToolCall(key string) {
	cancel := a.ToolCancels[key]
	if cancel == nil {
		return
	}
	logx.Noticef("tool", "stop requested key=%s", key)
	cancel()
}

// askToolApproval 暂停回合，直到用户点击工具卡按钮或回合被停止。没有
// 窗口时无人可问，因此拒绝；测试通过注入 toolApprover 作答。
func (a *App) askToolApproval(ctx context.Context, epoch, msgKey, round int, call *ToolCall, spec ToolSpec, risk ToolRisk) bool {
	if a.ToolApprover != nil {
		return a.ToolApprover(call, spec)
	}
	if a.Win == nil {
		return false
	}
	channelKey := ToolApprovalKey(msgKey, round, call.StreamIndex)
	ch := make(chan ApprovalChoice, 1)
	a.onMain(func() {
		if epoch != a.ChatEpoch {
			return
		}
		m := a.messageByKey(msgKey)
		if m == nil {
			return
		}
		part := m.ToolPart(round, call.StreamIndex)
		if part == nil {
			return
		}
		part.Status = ToolAwaiting
		part.Approval = risk.Label()
		a.PendingApprovals[channelKey] = ch
		a.persistMessage(m)
	})
	select {
	case choice := <-ch:
		a.onMainSync(func() { delete(a.PendingApprovals, channelKey) })
		if choice == ApprovalAlways {
			a.onMainSync(func() { a.ToolAlways[ApprovalKey(call)] = true })
		}
		return choice != ApprovalDeny
	case <-ctx.Done():
		a.onMainSync(func() { delete(a.PendingApprovals, channelKey) })
		return false
	}
}

// ResolveToolApproval 是工具卡的答复，由视图线程发送。
func (a *App) ResolveToolApproval(msgKey, round, index int, choice ApprovalChoice) {
	channelKey := ToolApprovalKey(msgKey, round, index)
	ch, ok := a.PendingApprovals[channelKey]
	if !ok {
		return
	}
	select {
	case ch <- choice:
	default:
	}
	delete(a.PendingApprovals, channelKey)
	// 先移除按钮；真实状态由循环汇报。
	if m := a.messageByKey(msgKey); m != nil {
		if call := m.ToolPart(round, index); call != nil {
			call.Status = ToolPending
			a.ChatList.HoldPlace()
			a.persistMessage(m)
		}
	}
}

// ToolApprovalKey 为循环与视图之间的同一张待答复工具卡命名。
func ToolApprovalKey(msgKey, round, index int) string {
	return fmt.Sprintf("%d:%d:%d", msgKey, round, index)
}

// toolAlwaysAllowed 在视图线程上读取会话的始终允许列表。
func (a *App) toolAlwaysAllowed(key string) bool {
	var allowed bool
	a.onMainSync(func() { allowed = a.ToolAlways[key] })
	return allowed
}

// updateTool 在视图线程上修改一张工具卡对应的调用。
func (a *App) updateTool(epoch, msgKey, round int, call *ToolCall, fn func(*ToolCall)) {
	a.onMain(func() {
		if epoch != a.ChatEpoch {
			return
		}
		m := a.messageByKey(msgKey)
		if m == nil {
			return
		}
		part := m.ToolPart(round, call.StreamIndex)
		if part == nil {
			return
		}
		fn(part)
		a.persistMessage(m)
	})
}

// setToolResult 用工具返回的结果收尾一张工具卡。
func (a *App) setToolResult(epoch, msgKey, round int, call *ToolCall, res ToolResult) {
	a.updateTool(epoch, msgKey, round, call, func(t *ToolCall) {
		t.Status = ToolDone
		t.IsError = res.IsError
		if res.IsError {
			t.Status = ToolError
		}
		t.Result = res.Text
		if t.Result == "" {
			t.Result = "（完成）"
		}
		t.DiffOld, t.DiffNew = res.DiffOld, res.DiffNew
		t.TimedOut = res.TimedOut
		if res.ChildID != "" {
			t.ChildID = res.ChildID
		}
	})
}

// rejectTool 标记用户拒绝的调用。
func (a *App) rejectTool(epoch, msgKey, round int, call *ToolCall) {
	logx.Eventf("tool", "%s rejected by user", call.Name)
	a.updateTool(epoch, msgKey, round, call, func(t *ToolCall) {
		t.Status = ToolRejected
		t.IsError = true
		t.Result = "用户拒绝了这个工具调用。"
	})
}

// rejectToolByPlugin 把插件拒绝的调用写成一条错误结果交回模型，文案说明是
// 插件拒绝；插件的说明为空时给一句通用中文。
func (a *App) rejectToolByPlugin(epoch, msgKey, round int, call *ToolCall, reason string) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "插件拒绝了这个工具调用。"
	} else {
		reason = "插件拒绝了这个工具调用：" + reason
	}
	logx.Eventf("tool", "%s rejected by plugin hook", call.Name)
	a.setToolResult(epoch, msgKey, round, call, ToolResult{Text: reason, IsError: true})
}

// messageByKey 按列表键查找消息，仅限视图线程调用。
func (a *App) messageByKey(key int) *ChatMessage {
	if a.Chat == nil {
		return nil
	}
	for _, m := range a.Chat.Messages {
		if m.Key == key {
			return m
		}
	}
	return nil
}
