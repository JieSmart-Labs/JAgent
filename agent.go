package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"jagent/internal/logx"

	"github.com/egoist/mygo"
)

// agent 循环在工具轮之后继续询问模型，但受以下上限约束，避免持续调用
// 工具的模型无限运行。
const (
	maxToolRounds = 25
	maxToolCalls  = 60
)

// approvalChoice 是用户对工具卡的答复。
type approvalChoice int

const (
	approvalDeny approvalChoice = iota
	approvalAllow
	approvalAlways
)

// turnContext 保存一轮在主线程上确定下来的全部内容：询问哪个模型、允许
// 什么，以及发送时根据当时状态构建的提示词与工具列表。循环不读取实时
// 的界面状态。
type turnContext struct {
	provider   providerConfig
	model      modelConfig
	level      int
	permission int
	planMode   bool
	system     string
	tools      []toolSpec
	// conversationID 标识本轮所在会话，让重复请求进入同一个提示词缓存。
	conversationID string
	// skills 是本轮的技能快照，避免轮次中途切换工作区时与技能工具竞争。
	skills []skill
}

// newTurn 捕获本轮的设置；没有配置提供商时返回 false。
func (a *app) newTurn(namedSkills []string) (turnContext, bool) {
	provider, model, ok := a.selectedModel()
	if !ok {
		return turnContext{}, false
	}
	return turnContext{
		provider:       provider,
		model:          model,
		level:          a.level,
		permission:     a.permission,
		planMode:       a.planMode,
		system:         a.systemPrompt(a.permission, a.planMode, namedSkills),
		tools:          a.toolSpecs(a.planMode),
		conversationID: a.chat.ID,
		skills:         append([]skill(nil), a.skills...),
	}, true
}

// runExchange 驱动一轮助手回合：流式输出一轮回复、执行其中的工具调用、
// 回传结果，直到模型不再调用工具作答。
func (a *app) runExchange(ctx context.Context, epoch int, msg *chatMessage, turn turnContext) {
	logx.Eventf("agent", "turn start conversation=%s provider=%s model=%s level=%d permission=%d plan=%v tools=%d",
		turn.conversationID, displayProviderName(turn.provider), turn.model.ID, turn.level, turn.permission, turn.planMode, len(turn.tools))
	totalCalls := 0
	for round := 0; round < maxToolRounds; round++ {
		if ctx.Err() != nil {
			a.finishOnMain(epoch, msg, ctx.Err())
			return
		}
		req := streamRequest{
			Provider: turn.provider,
			Model:    turn.model,
			Level:    turn.level,
			System:   turn.system,
			History:  a.historyOnMain(msg),
			Tools:    turn.tools,
			CacheKey: turn.conversationID,
		}
		logx.Eventf("agent", "round %d start history=%d tools=%d", round, len(req.History), len(req.Tools))
		var calls []*toolCall
		roundStart := time.Now()
		deltas, textDeltas := 0, 0
		var firstText time.Duration
		err := a.stream(ctx, req, func(ev streamEvent) {
			switch ev.Kind {
			case streamText, streamThinking:
				deltas++
				if ev.Kind == streamText {
					textDeltas++
					if textDeltas == 1 {
						firstText = time.Since(roundStart)
					}
				}
			}
			a.applyStreamEvent(epoch, msg, round, ev)
			calls = assembleToolCalls(calls, ev)
		})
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
		pending := make([]*toolCall, 0, len(calls))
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
func (a *app) finishOnMain(epoch int, msg *chatMessage, err error) {
	a.onMain(func() { a.endStream(epoch, msg, err) })
}

// barrier 等待投递到视图线程的工作执行完毕，使下一轮历史能看到所有部分。
func (a *app) barrier() {
	if a.win == nil {
		return
	}
	mygo.RunOnMain(func() {})
}

// historyOnMain 在不与视图竞争的前提下构建请求历史。
func (a *app) historyOnMain(msg *chatMessage) []chatMessage {
	var history []chatMessage
	a.onMainSync(func() { history = a.requestHistory(msg) })
	return history
}

// assembleToolCalls 根据流事件增长循环自己维护的本轮调用列表。这个切片
// 归循环所有，视图另有自己的副本。
func assembleToolCalls(calls []*toolCall, ev streamEvent) []*toolCall {
	switch ev.Kind {
	case streamToolStart:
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
		calls = append(calls, &toolCall{
			ID:          ev.ID,
			ItemID:      ev.ItemID,
			Name:        ev.Name,
			Status:      toolPending,
			StreamIndex: ev.Index,
		})
	case streamToolArguments:
		for _, call := range calls {
			if call.StreamIndex == ev.Index {
				call.Arguments += ev.Text
				return calls
			}
		}
		calls = append(calls, &toolCall{
			Status:      toolPending,
			StreamIndex: ev.Index,
			Arguments:   ev.Text,
		})
	}
	return calls
}

// applyStreamEvent 在视图线程上增长消息的各部分，并在内容到达时写入
// 数据库。
func (a *app) applyStreamEvent(epoch int, m *chatMessage, round int, ev streamEvent) {
	a.onMain(func() {
		if epoch != a.chatEpoch || m.Status != chatStreaming {
			return
		}
		switch ev.Kind {
		case streamText:
			part := m.LastPart(round, partText)
			if part == nil {
				part = m.AppendPart(chatPart{Kind: partText, Round: round})
			}
			part.Text += ev.Text
			m.Text += ev.Text
		case streamThinking:
			part := m.LastPart(round, partThinking)
			if part == nil {
				part = m.AppendPart(chatPart{Kind: partThinking, Round: round})
			}
			part.Text += ev.Text
			m.Thinking += ev.Text
		case streamSignature:
			for i := len(m.Parts) - 1; i >= 0; i-- {
				part := &m.Parts[i]
				if part.Round == round && part.Kind == partThinking {
					part.Signature = ev.Text
					break
				}
			}
		case streamRedacted:
			m.AppendPart(chatPart{Kind: partThinking, Round: round, Redacted: true, Text: ev.Text})
		case streamToolStart:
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
				m.AppendPart(chatPart{Kind: partTool, Round: round, Tool: &toolCall{
					ID:          ev.ID,
					ItemID:      ev.ItemID,
					Name:        ev.Name,
					Status:      toolPending,
					StreamIndex: ev.Index,
				}})
			}
		case streamToolArguments:
			if call := m.ToolPart(round, ev.Index); call != nil {
				call.Arguments += ev.Text
			} else {
				m.AppendPart(chatPart{Kind: partTool, Round: round, Tool: &toolCall{
					Status:      toolPending,
					StreamIndex: ev.Index,
					Arguments:   ev.Text,
				}})
			}
		case streamRawItem:
			m.AppendPart(chatPart{Kind: partRaw, Round: round, Raw: append(json.RawMessage(nil), ev.Raw...)})
		case streamUsage:
			// 每个工具轮各自报告用量；消息保留的是整个回合的累计值。
			m.Usage = m.Usage.Add(ev.Usage)
		}
		a.persistMessage(m)
	})
}

// executeToolCall 审批、执行并记录一次调用。
func (a *app) executeToolCall(ctx context.Context, epoch, msgKey, round int, call *toolCall, turn turnContext) {
	spec, ok := a.toolSpecNamed(call.Name)
	if !ok {
		logx.Warnf("tool", "unknown tool %q", call.Name)
		a.setToolResult(epoch, msgKey, round, call, toolResult{Text: "未知工具：" + call.Name, IsError: true})
		return
	}
	if turn.planMode && spec.Mutating {
		logx.Eventf("tool", "%s blocked by plan mode", call.Name)
		a.setToolResult(epoch, msgKey, round, call, toolResult{
			Text:    "当前是计划模式，不执行会修改内容或运行命令的工具。请先给出计划。",
			IsError: true,
		})
		return
	}
	if !json.Valid([]byte(toolArguments(call))) {
		logx.Warnf("tool", "%s arguments are not valid JSON", call.Name)
		a.setToolResult(epoch, msgKey, round, call, toolResult{Text: "工具参数不是合法 JSON：" + call.Arguments, IsError: true})
		return
	}
	risk := a.toolRiskOf(call, spec)
	key := approvalKey(call)
	if needsApproval(turn.permission, risk, spec, call) && !a.toolAlwaysAllowed(key) {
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
	a.updateTool(epoch, msgKey, round, call, func(t *toolCall) { t.Status = toolRunning })
	res := a.executeTool(ctx, call, turn.skills)
	a.setToolResult(epoch, msgKey, round, call, res)
}

// askToolApproval 暂停回合，直到用户点击工具卡按钮或回合被停止。没有
// 窗口时无人可问，因此拒绝；测试通过注入 toolApprover 作答。
func (a *app) askToolApproval(ctx context.Context, epoch, msgKey, round int, call *toolCall, spec toolSpec, risk toolRisk) bool {
	if a.toolApprover != nil {
		return a.toolApprover(call, spec)
	}
	if a.win == nil {
		return false
	}
	channelKey := toolApprovalKey(msgKey, round, call.StreamIndex)
	ch := make(chan approvalChoice, 1)
	a.onMain(func() {
		if epoch != a.chatEpoch {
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
		part.Status = toolAwaiting
		part.Approval = risk.Label()
		a.pendingApprovals[channelKey] = ch
		a.persistMessage(m)
	})
	select {
	case choice := <-ch:
		a.onMainSync(func() { delete(a.pendingApprovals, channelKey) })
		if choice == approvalAlways {
			a.onMainSync(func() { a.toolAlways[approvalKey(call)] = true })
		}
		return choice != approvalDeny
	case <-ctx.Done():
		a.onMainSync(func() { delete(a.pendingApprovals, channelKey) })
		return false
	}
}

// resolveToolApproval 是工具卡的答复，由视图线程发送。
func (a *app) resolveToolApproval(msgKey, round, index int, choice approvalChoice) {
	channelKey := toolApprovalKey(msgKey, round, index)
	ch, ok := a.pendingApprovals[channelKey]
	if !ok {
		return
	}
	select {
	case ch <- choice:
	default:
	}
	delete(a.pendingApprovals, channelKey)
	// 先移除按钮；真实状态由循环汇报。
	if m := a.messageByKey(msgKey); m != nil {
		if call := m.ToolPart(round, index); call != nil {
			call.Status = toolPending
			a.chatList.HoldPlace()
			a.persistMessage(m)
		}
	}
}

// toolApprovalKey 为循环与视图之间的同一张待答复工具卡命名。
func toolApprovalKey(msgKey, round, index int) string {
	return fmt.Sprintf("%d:%d:%d", msgKey, round, index)
}

// toolAlwaysAllowed 在视图线程上读取会话的始终允许列表。
func (a *app) toolAlwaysAllowed(key string) bool {
	var allowed bool
	a.onMainSync(func() { allowed = a.toolAlways[key] })
	return allowed
}

// updateTool 在视图线程上修改一张工具卡对应的调用。
func (a *app) updateTool(epoch, msgKey, round int, call *toolCall, fn func(*toolCall)) {
	a.onMain(func() {
		if epoch != a.chatEpoch {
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
func (a *app) setToolResult(epoch, msgKey, round int, call *toolCall, res toolResult) {
	a.updateTool(epoch, msgKey, round, call, func(t *toolCall) {
		t.Status = toolDone
		t.IsError = res.IsError
		if res.IsError {
			t.Status = toolError
		}
		t.Result = res.Text
		if t.Result == "" {
			t.Result = "（完成）"
		}
	})
}

// rejectTool 标记用户拒绝的调用。
func (a *app) rejectTool(epoch, msgKey, round int, call *toolCall) {
	logx.Eventf("tool", "%s rejected by user", call.Name)
	a.updateTool(epoch, msgKey, round, call, func(t *toolCall) {
		t.Status = toolRejected
		t.IsError = true
		t.Result = "用户拒绝了这个工具调用。"
	})
}

// messageByKey 按列表键查找消息，仅限视图线程调用。
func (a *app) messageByKey(key int) *chatMessage {
	if a.chat == nil {
		return nil
	}
	for _, m := range a.chat.Messages {
		if m.Key == key {
			return m
		}
	}
	return nil
}
