package app

// 这组测试补齐 agent.go 的未覆盖分支：循环的取消与上限、事件拼装、
// 工具执行前的各道校验、审批与结果写回。没有窗口时 onMain 直接在当前
// 线程执行，因此直接调用 runExchange 即可完成整轮，不需要事件循环。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// zzMoreChatEmitCall 写出一条工具调用的开始与参数。
func zzMoreChatEmitCall(emit func(StreamEvent), index int, id, name, args string) {
	emit(StreamEvent{Kind: StreamToolStart, Index: index, ID: id, Name: name})
	emit(StreamEvent{Kind: StreamToolArguments, Index: index, Text: args})
}

// TestChatAssembleToolCalls 检查循环自己的调用列表按流事件增长：
// 同一索引的第二次开始只补字段，参数累积，缺开始的参数自己开一条。
func TestChatAssembleToolCalls(t *testing.T) {
	var calls []*ToolCall
	calls = assembleToolCalls(calls, StreamEvent{Kind: StreamToolStart, Index: 0, ID: "c1", Name: "bash"})
	if len(calls) != 1 || calls[0].ID != "c1" || calls[0].Name != "bash" || calls[0].Status != ToolPending {
		t.Fatalf("start = %+v", calls)
	}
	calls = assembleToolCalls(calls, StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{"comm`})
	calls = assembleToolCalls(calls, StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `and":"ls"}`})
	if len(calls) != 1 || calls[0].Arguments != `{"command":"ls"}` {
		t.Fatalf("arguments = %+v", calls)
	}

	// 第二次开始只补空缺字段，不新建调用。
	calls = assembleToolCalls(calls, StreamEvent{Kind: StreamToolStart, Index: 0, ID: "c2", ItemID: "item-2", Name: "read_file"})
	if len(calls) != 1 {
		t.Fatalf("duplicate start made %d calls", len(calls))
	}
	if calls[0].ID != "c2" || calls[0].ItemID != "item-2" || calls[0].Name != "read_file" {
		t.Fatalf("fields not updated: %+v", calls[0])
	}
	// 空字段不覆盖已有值。
	calls = assembleToolCalls(calls, StreamEvent{Kind: StreamToolStart, Index: 0})
	if calls[0].ID != "c2" || calls[0].ItemID != "item-2" || calls[0].Name != "read_file" {
		t.Fatalf("blank start cleared fields: %+v", calls[0])
	}

	// 没有开始的参数事件自己开一条调用。
	calls = assembleToolCalls(calls, StreamEvent{Kind: StreamToolArguments, Index: 7, Text: `{"a":1}`})
	if len(calls) != 2 {
		t.Fatalf("orphan arguments = %+v", calls)
	}
	last := calls[1]
	if last.StreamIndex != 7 || last.Arguments != `{"a":1}` || last.Status != ToolPending {
		t.Fatalf("orphan call = %+v", last)
	}

	// 无关事件不改列表。
	if got := assembleToolCalls(calls, StreamEvent{Kind: StreamText, Text: "x"}); len(got) != 2 {
		t.Fatalf("text event changed calls: %+v", got)
	}
}

// TestChatApplyStreamEventParts 检查正文、思考、签名、redacted、
// 工具与原始条目各自落到消息的片段上，用量按块累加。
func TestChatApplyStreamEventParts(t *testing.T) {
	a := zzMoreChatApp(t)
	_, m := zzMoreChatStreaming(t, a)
	epoch := a.ChatEpoch

	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamText, Text: "甲"})
	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamText, Text: "乙"})
	if m.Text != "甲乙" || len(m.Parts) != 1 || m.Parts[0].Text != "甲乙" || m.Parts[0].Kind != PartText {
		t.Fatalf("text parts = %+v text %q", m.Parts, m.Text)
	}

	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamThinking, Text: "想"})
	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamSignature, Text: "sig-1"})
	thinking := m.LastPart(0, PartThinking)
	if thinking == nil || thinking.Text != "想" || thinking.Signature != "sig-1" {
		t.Fatalf("thinking part = %+v", thinking)
	}
	if m.Thinking != "想" {
		t.Fatalf("aggregate thinking = %q", m.Thinking)
	}

	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamRedacted, Text: "加密块"})
	var redacted *ChatPart
	for i := range m.Parts {
		if m.Parts[i].Redacted {
			redacted = &m.Parts[i]
		}
	}
	if redacted == nil || redacted.Kind != PartThinking || redacted.Text != "加密块" {
		t.Fatalf("redacted part = %+v", m.Parts)
	}

	// 工具开始、参数增量，以及在已有片段上补字段。
	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamToolStart, Index: 2, ID: "c1", Name: "bash"})
	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamToolArguments, Index: 2, Text: `{"command":"ls"}`})
	call := m.ToolPart(0, 2)
	if call == nil || call.ID != "c1" || call.Arguments != `{"command":"ls"}` {
		t.Fatalf("tool part = %+v", call)
	}
	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamToolStart, Index: 2, ItemID: "item-1", Name: "read_file"})
	call = m.ToolPart(0, 2)
	if call.ItemID != "item-1" || call.Name != "read_file" || call.ID != "c1" {
		t.Fatalf("tool start update = %+v", call)
	}
	// 没有开始的参数事件补一个片段。
	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamToolArguments, Index: 9, Text: `{}`})
	if orphan := m.ToolPart(0, 9); orphan == nil || orphan.Arguments != `{}` {
		t.Fatalf("orphan tool part = %+v", orphan)
	}

	raw := json.RawMessage(`{"type":"reasoning"}`)
	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamRawItem, Raw: raw})
	raw[len(raw)-1] = '?'
	found := false
	for _, part := range m.Parts {
		if part.Kind == PartRaw && string(part.Raw) == `{"type":"reasoning"}` {
			found = true
		}
	}
	if !found {
		t.Fatalf("raw item not copied: %+v", m.Parts)
	}

	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamUsage, Usage: UsageInfo{InputTokens: 10, OutputTokens: 2}})
	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamUsage, Usage: UsageInfo{InputTokens: 5}})
	if m.Usage.InputTokens != 15 || m.Usage.OutputTokens != 2 {
		t.Fatalf("usage = %+v", m.Usage)
	}
}

// TestChatApplyStreamEventGuards 检查回合已切换或消息不再流式时，
// 迟到的事件不写入任何片段。
func TestChatApplyStreamEventGuards(t *testing.T) {
	a := zzMoreChatApp(t)
	_, m := zzMoreChatStreaming(t, a)
	a.applyStreamEvent(a.ChatEpoch+1, m, 0, StreamEvent{Kind: StreamText, Text: "迟到"})
	if len(m.Parts) != 0 || m.Text != "" {
		t.Fatalf("stale epoch wrote parts: %+v", m.Parts)
	}
	m.Status = ChatDone
	a.applyStreamEvent(a.ChatEpoch, m, 0, StreamEvent{Kind: StreamText, Text: "迟到"})
	if len(m.Parts) != 0 || m.Text != "" {
		t.Fatalf("finished message wrote parts: %+v", m.Parts)
	}
}

// TestChatRunExchangeCanceled 检查已经取消的回合在进入请求前收尾为
// 停止，不调用提供商。
func TestChatRunExchangeCanceled(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	_, m := zzMoreChatStreaming(t, a)
	turn, ok := a.newTurn(nil, nil)
	if !ok {
		t.Fatal("turn context missing")
	}
	called := false
	a.Stream = func(context.Context, StreamRequest, func(StreamEvent)) error {
		called = true
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.runExchange(ctx, a.ChatEpoch, m, turn)
	if called {
		t.Fatal("provider called for a canceled turn")
	}
	if m.Status != ChatStopped {
		t.Fatalf("status = %q", m.Status)
	}
}

// TestChatRunExchangeCancelDuringTools 检查工具执行后回合被取消：
// 这一轮以停止收尾，而不是继续请求。
func TestChatRunExchangeCancelDuringTools(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	_, m := zzMoreChatStreaming(t, a)
	turn, ok := a.newTurn(nil, nil)
	if !ok {
		t.Fatal("turn context missing")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rounds := 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		rounds++
		zzMoreChatEmitCall(emit, 0, "c1", "zz_missing_tool", "{}")
		cancel()
		return nil
	}
	a.runExchange(ctx, a.ChatEpoch, m, turn)
	if rounds != 1 {
		t.Fatalf("rounds = %d, want 1", rounds)
	}
	if m.Status != ChatStopped {
		t.Fatalf("status = %q", m.Status)
	}
	tool := m.ToolPart(0, 0)
	if tool == nil || tool.Status != ToolError {
		t.Fatalf("tool = %+v", tool)
	}
}

// TestChatRunExchangeToolCallLimit 检查一次回合里超过调用上限时以
// 错误收尾，后续调用不再执行。
func TestChatRunExchangeToolCallLimit(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	_, m := zzMoreChatStreaming(t, a)
	turn, ok := a.newTurn(nil, nil)
	if !ok {
		t.Fatal("turn context missing")
	}
	const calls = maxToolCalls + 1
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		for i := 0; i < calls; i++ {
			zzMoreChatEmitCall(emit, i, "c", "zz_missing_tool", "{}")
		}
		return nil
	}
	a.runExchange(context.Background(), a.ChatEpoch, m, turn)
	if m.Status != ChatFailed || !strings.Contains(m.Error, "次数过多") {
		t.Fatalf("status = %q error = %q", m.Status, m.Error)
	}
	// 触限的那一张卡片被收尾为中断，不留下「运行中」的悬挂状态。
	if got := m.ToolPart(0, calls-1); got != nil && got.Status == ToolRunning {
		t.Fatalf("call past the limit left running: %+v", got)
	}
}

// TestChatRunExchangeRoundLimit 检查模型每轮都要求调用工具时，轮数
// 上限让回合停下来。
func TestChatRunExchangeRoundLimit(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	_, m := zzMoreChatStreaming(t, a)
	turn, ok := a.newTurn(nil, nil)
	if !ok {
		t.Fatal("turn context missing")
	}
	rounds := 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		rounds++
		zzMoreChatEmitCall(emit, 0, "c", "zz_missing_tool", "{}")
		return nil
	}
	a.runExchange(context.Background(), a.ChatEpoch, m, turn)
	if rounds != maxToolRounds {
		t.Fatalf("rounds = %d, want %d", rounds, maxToolRounds)
	}
	if m.Status != ChatFailed || !strings.Contains(m.Error, "轮数过多") {
		t.Fatalf("status = %q error = %q", m.Status, m.Error)
	}
}

// TestChatRunExchangeSkipsNamelessCalls 检查没有名字的调用被跳过，
// 空参数补成 {}，只有空调用时这一轮直接完成。
func TestChatRunExchangeSkipsNamelessCalls(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	_, m := zzMoreChatStreaming(t, a)
	turn, ok := a.newTurn(nil, nil)
	if !ok {
		t.Fatal("turn context missing")
	}
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		emit(StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{}`})
		emit(StreamEvent{Kind: StreamText, Text: "直接回答"})
		return nil
	}
	a.runExchange(context.Background(), a.ChatEpoch, m, turn)
	if m.Status != ChatDone || m.Text != "直接回答" {
		t.Fatalf("status = %q text = %q", m.Status, m.Text)
	}
	// 视图侧的片段仍会记下这段参数，但名称为空的调用不执行任何工具。
	for i := 0; ; i++ {
		part := m.ToolPart(0, i)
		if part == nil {
			break
		}
		if strings.Contains(part.Result, "未知工具") {
			t.Fatalf("nameless call was executed: %+v", part)
		}
	}
}

// zzMoreChatTurn 建一个带消息的回合上下文，供 executeToolCall 直接调用。
func zzMoreChatTurn(t *testing.T, a *App) turnContext {
	t.Helper()
	turn, ok := a.newTurn(nil, nil)
	if !ok {
		t.Fatal("turn context missing")
	}
	return turn
}

// TestChatExecuteToolCallUnknown 检查未知工具把错误写回卡片。
func TestChatExecuteToolCallUnknown(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "zz_missing_tool", Arguments: "{}", Status: ToolPending})
	turn := zzMoreChatTurn(t, a)
	call := &ToolCall{Name: "zz_missing_tool", Arguments: "{}", Status: ToolPending}
	a.executeToolCall(context.Background(), a.ChatEpoch, m.Key, 0, call, turn)
	part := m.ToolPart(0, 0)
	if part == nil || part.Status != ToolError || !strings.Contains(part.Result, "未知工具") {
		t.Fatalf("tool = %+v", part)
	}
}

// TestChatExecuteToolCallInvalidJSON 检查参数不是合法 JSON 时不执行
// 工具，只把错误写回。
func TestChatExecuteToolCallInvalidJSON(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "read_file", Arguments: "{bad", Status: ToolPending})
	turn := zzMoreChatTurn(t, a)
	turn.permission = PermissionFull
	call := &ToolCall{Name: "read_file", Arguments: "{bad", Status: ToolPending}
	a.executeToolCall(context.Background(), a.ChatEpoch, m.Key, 0, call, turn)
	part := m.ToolPart(0, 0)
	if part == nil || part.Status != ToolError || !strings.Contains(part.Result, "不是合法 JSON") {
		t.Fatalf("tool = %+v", part)
	}
}

// TestChatExecuteToolCallPlanMode 检查计划模式拦下会改动内容的工具。
func TestChatExecuteToolCallPlanMode(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "write_file", Status: ToolPending})
	turn := zzMoreChatTurn(t, a)
	turn.planMode = true
	turn.permission = PermissionFull
	call := &ToolCall{Name: "write_file", Arguments: `{"path":"x.txt","content":"x"}`, Status: ToolPending}
	a.executeToolCall(context.Background(), a.ChatEpoch, m.Key, 0, call, turn)
	part := m.ToolPart(0, 0)
	if part == nil || part.Status != ToolError || !strings.Contains(part.Result, "计划模式") {
		t.Fatalf("tool = %+v", part)
	}
}

// TestChatExecuteToolCallApproved 检查审批通过后工具真的执行，结果
// 以错误写入（路径不存在），而不是被拒绝。
func TestChatExecuteToolCallApproved(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	outside := "/zz-nonexistent-jagent-cover/secret.txt"
	args, err := json.Marshal(map[string]string{"path": outside})
	if err != nil {
		t.Fatal(err)
	}
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "read_file", Status: ToolPending})
	turn := zzMoreChatTurn(t, a)
	turn.permission = PermissionAsk
	asked := 0
	a.ToolApprover = func(call *ToolCall, spec ToolSpec) bool {
		asked++
		return true
	}
	call := &ToolCall{Name: "read_file", Arguments: string(args), Status: ToolPending}
	a.executeToolCall(context.Background(), a.ChatEpoch, m.Key, 0, call, turn)
	if asked != 1 {
		t.Fatalf("approver asked %d times", asked)
	}
	part := m.ToolPart(0, 0)
	if part == nil || part.Status == ToolRejected {
		t.Fatalf("tool = %+v", part)
	}
	if part.Status != ToolError || !strings.Contains(part.Result, "secret.txt") {
		t.Fatalf("tool result = %+v", part)
	}
}

// TestChatExecuteToolCallDeniedAfterCancel 检查回合已取消时拒绝不再
// 标记卡片：回合收尾会统一结算，重复写会造成状态抖动。
func TestChatExecuteToolCallDeniedAfterCancel(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	outside := "/zz-nonexistent-jagent-cover/secret.txt"
	args, err := json.Marshal(map[string]string{"path": outside})
	if err != nil {
		t.Fatal(err)
	}
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "read_file", Status: ToolPending})
	turn := zzMoreChatTurn(t, a)
	turn.permission = PermissionAsk
	a.ToolApprover = func(*ToolCall, ToolSpec) bool { return false }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	call := &ToolCall{Name: "read_file", Arguments: string(args), Status: ToolPending}
	a.executeToolCall(ctx, a.ChatEpoch, m.Key, 0, call, turn)
	part := m.ToolPart(0, 0)
	if part == nil {
		t.Fatal("tool part vanished")
	}
	if part.Status != ToolPending || part.Result != "" {
		t.Fatalf("canceled denial changed the card: %+v", part)
	}
}

// TestChatAskApprovalPaths 检查审批在没有窗口时直接拒绝，注入
// approver 时由它作答。
func TestChatAskApprovalPaths(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "bash", Status: ToolPending})
	spec, ok := a.ToolSpecNamed("bash")
	if !ok {
		t.Fatal("bash spec missing")
	}
	call := &ToolCall{Name: "bash", Arguments: `{"command":"echo hi"}`, Status: ToolPending}

	a.ToolApprover = nil
	a.Win = nil
	if a.askToolApproval(context.Background(), a.ChatEpoch, m.Key, 0, call, spec, RiskExec) {
		t.Fatal("approval without a window should be denied")
	}
	if part := m.ToolPart(0, 0); part == nil || part.Status != ToolPending {
		t.Fatalf("card changed without a window: %+v", part)
	}

	a.ToolApprover = func(got *ToolCall, gotSpec ToolSpec) bool {
		if got != call || gotSpec.Name != "bash" {
			t.Errorf("approver got %+v / %+v", got, gotSpec)
		}
		return true
	}
	if !a.askToolApproval(context.Background(), a.ChatEpoch, m.Key, 0, call, spec, RiskExec) {
		t.Fatal("injected approver should allow")
	}
}

// TestChatResolveApproval 检查答复通道满时不阻塞、仍清理登记，以及
// 找不到消息时只清登记。
func TestChatResolveApproval(t *testing.T) {
	a := zzMoreChatApp(t)
	key := ToolApprovalKey(7, 0, 3)
	a.PendingApprovals[key] = make(chan ApprovalChoice)
	a.ResolveToolApproval(7, 0, 3, ApprovalAllow)
	if _, exists := a.PendingApprovals[key]; exists {
		t.Fatal("full channel key not deleted")
	}

	// 找不到消息时不 panic，登记也已清掉。
	a.PendingApprovals[key] = make(chan ApprovalChoice, 1)
	a.ResolveToolApproval(7, 0, 3, ApprovalDeny)
	if _, exists := a.PendingApprovals[key]; exists {
		t.Fatal("key not deleted without a message")
	}
}

// TestChatResolveApprovalAppliesToCard 检查答复送达后卡片立刻收起：
// 状态回到待执行，登记与等待标记随之清掉。
func TestChatResolveApprovalAppliesToCard(t *testing.T) {
	a := zzMoreChatApp(t)
	m := zzMoreChatToolMessage(t, a, &ToolCall{
		Name: "bash", Arguments: `{"command":"ls"}`, Status: ToolAwaiting,
		Approval: RiskExec.Label(), StreamIndex: 0,
	})
	key := ToolApprovalKey(m.Key, 0, 0)
	ch := make(chan ApprovalChoice, 1)
	a.PendingApprovals[key] = ch

	a.ResolveToolApproval(m.Key, 0, 0, ApprovalAllow)

	select {
	case got := <-ch:
		if got != ApprovalAllow {
			t.Fatalf("choice = %v", got)
		}
	default:
		t.Fatal("choice was not sent")
	}
	if _, exists := a.PendingApprovals[key]; exists {
		t.Fatal("approval key not deleted")
	}
	call := m.ToolPart(0, 0)
	if call == nil || call.Status != ToolPending {
		t.Fatalf("card not reset: %+v", call)
	}
}

// TestChatToolStateHelpers 检查工具卡状态写回的早退与收尾：回合不符、
// 消息缺失、卡片缺失都不改动；空结果补成“（完成）”，子代理标识照抄。
func TestChatToolStateHelpers(t *testing.T) {
	a := zzMoreChatApp(t)
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "bash", Status: ToolRunning})
	call := m.ToolPart(0, 0)
	if call == nil {
		t.Fatal("tool part missing")
	}

	// 回合不符：不改卡片。
	a.updateTool(a.ChatEpoch+1, m.Key, 0, call, func(*ToolCall) { t.Fatal("ran for a stale epoch") })
	// 消息不存在：什么都不做。
	a.updateTool(a.ChatEpoch, 999, 0, call, func(*ToolCall) { t.Fatal("ran without a message") })
	// 卡片不存在：什么都不做。
	a.updateTool(a.ChatEpoch, m.Key, 5, call, func(*ToolCall) { t.Fatal("ran without a card") })

	a.setToolResult(a.ChatEpoch, m.Key, 0, call, ToolResult{ChildID: "child-1"})
	if call.Status != ToolDone || call.Result != "（完成）" || call.ChildID != "child-1" {
		t.Fatalf("result = %+v", call)
	}
	a.rejectTool(a.ChatEpoch, m.Key, 0, call)
	if call.Status != ToolRejected || !call.IsError {
		t.Fatalf("rejected = %+v", call)
	}
}

// TestChatMessageByKey 检查消息查找在会话缺失与未命中时返回 nil。
func TestChatMessageByKey(t *testing.T) {
	a := zzMoreChatApp(t)
	a.Chat = nil
	if got := a.messageByKey(1); got != nil {
		t.Fatalf("nil chat lookup = %+v", got)
	}
	a.Chat = NewConversation()
	m := a.Chat.Add(ChatAssistant, "", ChatDone)
	if got := a.messageByKey(m.Key); got != m {
		t.Fatalf("lookup = %+v", got)
	}
	if got := a.messageByKey(m.Key + 100); got != nil {
		t.Fatalf("missing key lookup = %+v", got)
	}
}

// TestChatStopToolCall 检查登记过的调用被取消，没登记的只忽略。
func TestChatStopToolCall(t *testing.T) {
	a := zzMoreChatApp(t)
	a.StopToolCall("missing-key")
	canceled := 0
	a.ToolCancels["7:0:0"] = func() { canceled++ }
	a.StopToolCall("7:0:0")
	if canceled != 1 {
		t.Fatalf("cancel calls = %d", canceled)
	}
}

// TestChatRunExchangeUsageAndError 检查一轮里的用量被累计到消息上，
// 以及提供商返回错误时回合按错误收尾、不再请求下一轮。
func TestChatRunExchangeUsageAndError(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	_, m := zzMoreChatStreaming(t, a)
	turn, ok := a.newTurn(nil, nil)
	if !ok {
		t.Fatal("turn context missing")
	}
	rounds := 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		rounds++
		emit(StreamEvent{Kind: StreamUsage, Usage: UsageInfo{InputTokens: 7, OutputTokens: 3}})
		emit(StreamEvent{Kind: StreamText, Text: "半截"})
		return errors.New("上游断开")
	}
	a.runExchange(context.Background(), a.ChatEpoch, m, turn)
	if rounds != 1 {
		t.Fatalf("rounds = %d, want 1", rounds)
	}
	if m.Status != ChatFailed || m.Error != "上游断开" {
		t.Fatalf("status = %q error = %q", m.Status, m.Error)
	}
	if m.Usage.InputTokens != 7 || m.Usage.OutputTokens != 3 {
		t.Fatalf("usage = %+v", m.Usage)
	}
}

// TestChatRunExchangeEmptyArguments 检查调用参数为空时补成 {} 再执行，
// 因此工具拿到的是合法 JSON。
func TestChatRunExchangeEmptyArguments(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	_, m := zzMoreChatStreaming(t, a)
	turn, ok := a.newTurn(nil, nil)
	if !ok {
		t.Fatal("turn context missing")
	}
	rounds := 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emit(StreamEvent{Kind: StreamToolStart, Index: 0, ID: "c1", Name: "list_dir"})
			return nil
		}
		emit(StreamEvent{Kind: StreamText, Text: "列完了"})
		return nil
	}
	a.runExchange(context.Background(), a.ChatEpoch, m, turn)
	tool := m.ToolPart(0, 0)
	if tool == nil || tool.IsError || tool.Status != ToolDone {
		t.Fatalf("tool = %+v", tool)
	}
	// 空工作区也能列出：调用拿到的是补好的 {}，没有报参数错误。
	if strings.Contains(tool.Result, "不是合法 JSON") || tool.Result == "" {
		t.Fatalf("list result = %q", tool.Result)
	}
}

// TestChatExecuteToolCallDenied 检查审批被拒且回合仍在运行时，卡片
// 标记为用户拒绝。
func TestChatExecuteToolCallDenied(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	outside := "/zz-nonexistent-jagent-cover/secret.txt"
	args, err := json.Marshal(map[string]string{"path": outside})
	if err != nil {
		t.Fatal(err)
	}
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "read_file", Status: ToolPending})
	turn := zzMoreChatTurn(t, a)
	turn.permission = PermissionAsk
	a.ToolApprover = func(*ToolCall, ToolSpec) bool { return false }
	call := &ToolCall{Name: "read_file", Arguments: string(args), Status: ToolPending}
	a.executeToolCall(context.Background(), a.ChatEpoch, m.Key, 0, call, turn)
	part := m.ToolPart(0, 0)
	if part == nil || part.Status != ToolRejected || !part.IsError {
		t.Fatalf("tool = %+v", part)
	}
	if !strings.Contains(part.Result, "拒绝") {
		t.Fatalf("result = %q", part.Result)
	}
}

// TestChatResolveApprovalUnknownKey 检查没有登记时答复被忽略。
func TestChatResolveApprovalUnknownKey(t *testing.T) {
	a := zzMoreChatApp(t)
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "bash", Status: ToolAwaiting, StreamIndex: 0})
	a.ResolveToolApproval(m.Key, 0, 0, ApprovalAllow)
	if len(a.PendingApprovals) != 0 {
		t.Fatalf("unknown resolve created entries: %+v", a.PendingApprovals)
	}
	call := m.ToolPart(0, 0)
	if call == nil || call.Status != ToolAwaiting {
		t.Fatalf("unknown resolve changed the card: %+v", call)
	}
}

// TestChatApplyToolStartUpdatesID 检查同一索引的第二次工具开始会
// 覆盖 ID，而不是新建片段。
func TestChatApplyToolStartUpdatesID(t *testing.T) {
	a := zzMoreChatApp(t)
	_, m := zzMoreChatStreaming(t, a)
	epoch := a.ChatEpoch
	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamToolStart, Index: 0, ID: "c1", Name: "bash"})
	a.applyStreamEvent(epoch, m, 0, StreamEvent{Kind: StreamToolStart, Index: 0, ID: "c2", ItemID: "item-2", Name: "read_file"})
	call := m.ToolPart(0, 0)
	if call == nil || call.ID != "c2" || call.ItemID != "item-2" || call.Name != "read_file" {
		t.Fatalf("tool = %+v", call)
	}
	if len(m.Parts) != 1 {
		t.Fatalf("parts = %d, want 1", len(m.Parts))
	}
}
