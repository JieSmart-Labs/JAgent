package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// The agent loop keeps asking the model after a tool round, up to these
// limits, so a model that keeps calling tools cannot run forever.
const (
	maxToolRounds = 25
	maxToolCalls  = 60
)

// approvalChoice is what the user answers to a tool card.
type approvalChoice int

const (
	approvalDeny approvalChoice = iota
	approvalAllow
	approvalAlways
)

// turnContext is everything a turn decides on the main thread: which model
// to ask, what to allow, and the prompt and tool list built from the state
// at send time. The loop never reads live UI state.
type turnContext struct {
	provider   providerConfig
	model      modelConfig
	level      int
	permission int
	planMode   bool
	system     string
	tools      []toolSpec
	// conversationID names the turn's conversation, so repeated requests
	// route to the same prompt cache.
	conversationID string
	// skills is the turn's snapshot, so a workspace change mid-turn cannot
	// race the skill tool.
	skills []skill
}

// newTurn captures the turn's settings. It reports false when no provider
// is configured.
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

// runExchange drives one assistant turn: stream a round, run its tool
// calls, send the results back, until the model answers without tools.
func (a *app) runExchange(ctx context.Context, epoch int, msg *chatMessage, turn turnContext) {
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
			// The provider's pacing, not the view's: a buffered upstream
			// shows up here as a late first text delta and a burst.
			log.Printf("chat: round %d deltas=%d text=%d first_text=%v stream_end=%v",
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
	a.finishOnMain(epoch, msg, errors.New("工具调用轮数过多，已停止。"))
}

// finishOnMain settles the message on the view's thread.
func (a *app) finishOnMain(epoch int, msg *chatMessage, err error) {
	a.onMain(func() { a.endStream(epoch, msg, err) })
}

// barrier waits until work posted to the view's thread has run, so the next
// round's history sees every part.
func (a *app) barrier() {
	if a.win == nil {
		return
	}
	mygo.RunOnMain(func() {})
}

// historyOnMain builds the request history without racing the view.
func (a *app) historyOnMain(msg *chatMessage) []chatMessage {
	var history []chatMessage
	a.onMainSync(func() { history = a.requestHistory(msg) })
	return history
}

// assembleToolCalls grows the loop's own view of a round's calls from the
// stream events. The loop owns this slice; the view keeps its own copy.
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

// applyStreamEvent grows the message's parts on the view's thread and
// writes them to the database as they come.
func (a *app) applyStreamEvent(epoch int, m *chatMessage, round int, ev streamEvent) {
	a.onMain(func() {
		if epoch != a.chatEpoch || m.Status != chatStreaming {
			return
		}
		switch ev.Kind {
		case streamText:
			part := m.lastPart(round, partText)
			if part == nil {
				part = m.appendPart(chatPart{Kind: partText, Round: round})
			}
			part.Text += ev.Text
			m.Text += ev.Text
		case streamThinking:
			part := m.lastPart(round, partThinking)
			if part == nil {
				part = m.appendPart(chatPart{Kind: partThinking, Round: round})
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
			m.appendPart(chatPart{Kind: partThinking, Round: round, Redacted: true, Text: ev.Text})
		case streamToolStart:
			if call := m.toolPart(round, ev.Index); call != nil {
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
				m.appendPart(chatPart{Kind: partTool, Round: round, Tool: &toolCall{
					ID:          ev.ID,
					ItemID:      ev.ItemID,
					Name:        ev.Name,
					Status:      toolPending,
					StreamIndex: ev.Index,
				}})
			}
		case streamToolArguments:
			if call := m.toolPart(round, ev.Index); call != nil {
				call.Arguments += ev.Text
			} else {
				m.appendPart(chatPart{Kind: partTool, Round: round, Tool: &toolCall{
					Status:      toolPending,
					StreamIndex: ev.Index,
					Arguments:   ev.Text,
				}})
			}
		case streamRawItem:
			m.appendPart(chatPart{Kind: partRaw, Round: round, Raw: append(json.RawMessage(nil), ev.Raw...)})
		case streamUsage:
			// Each tool round reports its own usage; the turn's totals
			// are what the message keeps.
			m.Usage = m.Usage.add(ev.Usage)
		}
		a.persistMessage(m)
	})
}

// executeToolCall approves, runs and records one call.
func (a *app) executeToolCall(ctx context.Context, epoch, msgKey, round int, call *toolCall, turn turnContext) {
	spec, ok := a.toolSpecNamed(call.Name)
	if !ok {
		a.setToolResult(epoch, msgKey, round, call, toolResult{Text: "未知工具：" + call.Name, IsError: true})
		return
	}
	if turn.planMode && spec.Mutating {
		a.setToolResult(epoch, msgKey, round, call, toolResult{
			Text:    "当前是计划模式，不执行会修改内容或运行命令的工具。请先给出计划。",
			IsError: true,
		})
		return
	}
	if !json.Valid([]byte(toolArguments(call))) {
		a.setToolResult(epoch, msgKey, round, call, toolResult{Text: "工具参数不是合法 JSON：" + call.Arguments, IsError: true})
		return
	}
	risk := a.toolRiskOf(call, spec)
	key := approvalKey(call)
	if needsApproval(turn.permission, risk, spec, call) && !a.toolAlwaysAllowed(key) {
		log.Printf("tool: %s asks approval risk=%s", call.Name, risk.label())
		if !a.askToolApproval(ctx, epoch, msgKey, round, call, spec, risk) {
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

// askToolApproval pauses the turn until the card's buttons answer or the
// turn is stopped. Without a window there is no one to ask, so it denies;
// tests inject toolApprover.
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
		part := m.toolPart(round, call.StreamIndex)
		if part == nil {
			return
		}
		part.Status = toolAwaiting
		part.Approval = risk.label()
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

// resolveToolApproval is the card's answer, sent from the view's thread.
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
	// Take the buttons away now; the loop reports the real state.
	if m := a.messageByKey(msgKey); m != nil {
		if call := m.toolPart(round, index); call != nil {
			call.Status = toolPending
			a.chatList.HoldPlace()
			a.persistMessage(m)
		}
	}
}

// toolApprovalKey names one card's pending answer across the loop and the
// view.
func toolApprovalKey(msgKey, round, index int) string {
	return fmt.Sprintf("%d:%d:%d", msgKey, round, index)
}

// toolAlwaysAllowed reads the session allowlist on the view's thread.
func (a *app) toolAlwaysAllowed(key string) bool {
	var allowed bool
	a.onMainSync(func() { allowed = a.toolAlways[key] })
	return allowed
}

// updateTool changes one card's call on the view's thread.
func (a *app) updateTool(epoch, msgKey, round int, call *toolCall, fn func(*toolCall)) {
	a.onMain(func() {
		if epoch != a.chatEpoch {
			return
		}
		m := a.messageByKey(msgKey)
		if m == nil {
			return
		}
		part := m.toolPart(round, call.StreamIndex)
		if part == nil {
			return
		}
		fn(part)
		a.persistMessage(m)
	})
}

// setToolResult settles one card with what the tool returned.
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

// rejectTool marks a call the user refused.
func (a *app) rejectTool(epoch, msgKey, round int, call *toolCall) {
	a.updateTool(epoch, msgKey, round, call, func(t *toolCall) {
		t.Status = toolRejected
		t.IsError = true
		t.Result = "用户拒绝了这个工具调用。"
	})
}

// messageByKey finds a message by its list key. View thread only.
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
