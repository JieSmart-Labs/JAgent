package app_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// emitToolCall writes one tool call's start and arguments as stream events.
func emitToolCall(emit func(StreamEvent), index int, id, name, arguments string) {
	emit(StreamEvent{Kind: streamToolStart, Index: index, ID: id, Name: name})
	emit(StreamEvent{Kind: streamToolArguments, Index: index, Text: arguments})
}

func TestAgentToolLoop(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	root := t.TempDir()
	a.WorkspaceRoot = root
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("文件内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.Permission = permissionFull
	rounds := 0
	var secondHistory []ChatMessage
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emitToolCall(emit, 0, "call_1", "read_file", `{"path":"hello.txt"}`)
			return nil
		}
		secondHistory = append([]ChatMessage(nil), req.History...)
		emit(StreamEvent{Kind: streamText, Text: "读到了文件内容。"})
		return nil
	}

	tt.Type("读一下 hello.txt")
	click(t, tt, "发送")
	tt.Frame()

	if rounds != 2 {
		t.Fatalf("rounds %d", rounds)
	}
	reply := a.Chat.Messages[1]
	if reply.Text != "读到了文件内容。" || reply.Status != chatDone {
		t.Fatalf("reply %+v", reply)
	}
	tool := reply.ToolPart(0, 0)
	if tool == nil {
		t.Fatalf("tool part missing: %+v", reply.Parts)
	}
	if tool.Status != toolDone || tool.IsError {
		t.Fatalf("tool %+v", tool)
	}
	if !strings.Contains(tool.Result, "文件内容") {
		t.Fatalf("tool result %q", tool.Result)
	}
	if !tt.HasText("读取") || !tt.HasText("hello.txt") {
		t.Fatalf("texts %q", tt.Texts())
	}
	// The second request carries the assistant call and its result.
	if len(secondHistory) != 2 {
		t.Fatalf("second history %+v", secondHistory)
	}
	if len(secondHistory[1].Parts) == 0 {
		t.Fatalf("assistant parts missing: %+v", secondHistory[1])
	}
}

func TestAgentApprovalDenied(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.Permission = permissionAsk
	a.ToolApprover = func(call *ToolCall, spec ToolSpec) bool { return false }
	rounds := 0
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emitToolCall(emit, 0, "call_1", "bash", `{"command":"rm -rf /tmp/nonexistent-jagent-test"}`)
			return nil
		}
		emit(StreamEvent{Kind: streamText, Text: "好的。"})
		return nil
	}

	tt.Type("删掉")
	click(t, tt, "发送")
	tt.Frame()

	reply := a.Chat.Messages[1]
	tool := reply.ToolPart(0, 0)
	if tool == nil || tool.Status != toolRejected {
		t.Fatalf("tool %+v", tool)
	}
	if !strings.Contains(tool.Result, "拒绝") {
		t.Fatalf("result %q", tool.Result)
	}
	if reply.Text != "好的。" {
		t.Fatalf("reply %q", reply.Text)
	}
}

func TestAgentAlwaysAllow(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.Permission = permissionAsk
	root := t.TempDir()
	a.WorkspaceRoot = root
	a.ToolAlways["bash:echo"] = true
	rounds := 0
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emitToolCall(emit, 0, "call_1", "bash", `{"command":"echo hi"}`)
			return nil
		}
		emit(StreamEvent{Kind: streamText, Text: "完成。"})
		return nil
	}

	tt.Type("打个招呼")
	click(t, tt, "发送")
	tt.Frame()

	tool := a.Chat.Messages[1].ToolPart(0, 0)
	if tool == nil || tool.Status != toolDone {
		t.Fatalf("tool %+v", tool)
	}
	if !strings.Contains(tool.Result, "hi") {
		t.Fatalf("result %q", tool.Result)
	}
}

func TestAgentPlanModeBlocksTools(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.Permission = permissionFull
	a.PlanMode = true
	root := t.TempDir()
	a.WorkspaceRoot = root
	var sawTools []ToolSpec
	rounds := 0
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			sawTools = append([]ToolSpec(nil), req.Tools...)
			// A provider that ignores the filtered list gets stopped by the
			// executor too.
			emitToolCall(emit, 0, "call_1", "write_file", `{"path":"x.txt","content":"x"}`)
			return nil
		}
		emit(StreamEvent{Kind: streamText, Text: "计划如下。"})
		return nil
	}

	tt.Type("改一下")
	click(t, tt, "发送")
	tt.Frame()

	for _, spec := range sawTools {
		if spec.Name == "write_file" || spec.Name == "bash" {
			t.Fatalf("plan mode offered %q", spec.Name)
		}
	}
	tool := a.Chat.Messages[1].ToolPart(0, 0)
	if tool == nil || tool.Status != toolError || !strings.Contains(tool.Result, "计划模式") {
		t.Fatalf("tool %+v", tool)
	}
	if _, err := os.Stat(filepath.Join(root, "x.txt")); err == nil {
		t.Fatal("plan mode wrote the file")
	}
}

func TestAgentToolErrorFeedsBack(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.Permission = permissionFull
	root := t.TempDir()
	a.WorkspaceRoot = root
	rounds := 0
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emitToolCall(emit, 0, "call_1", "read_file", `{"path":"missing.txt"}`)
			return nil
		}
		emit(StreamEvent{Kind: streamText, Text: "文件不存在。"})
		return nil
	}

	tt.Type("读缺失文件")
	click(t, tt, "发送")
	tt.Frame()

	tool := a.Chat.Messages[1].ToolPart(0, 0)
	if tool == nil || tool.Status != toolError || !tool.IsError {
		t.Fatalf("tool %+v", tool)
	}
	if !strings.Contains(tool.Result, "missing.txt") {
		t.Fatalf("result %q", tool.Result)
	}
}

func TestToolApprovalCard(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "跑个命令", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatStreaming)
	m.Parts = []ChatPart{{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "call_1", Name: "bash", Arguments: `{"command":"ls"}`,
		Status: toolAwaiting, Approval: "执行命令", StreamIndex: 0,
	}}}
	ch := make(chan ApprovalChoice, 1)
	a.PendingApprovals[toolApprovalKey(m.Key, 0, 0)] = ch
	tt.Frame()

	for _, want := range []string{"运行命令", "等待批准", "允许一次", "总是允许", "拒绝", "参数"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}
	click(t, tt, "允许一次")
	select {
	case choice := <-ch:
		if choice != approvalAllow {
			t.Fatalf("choice %v", choice)
		}
	default:
		t.Fatal("approval was not sent")
	}
	call := m.ToolPart(0, 0)
	if call == nil || call.Status != toolPending {
		t.Fatalf("call %+v", call)
	}
}

func TestToolCardResult(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "看看", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partText, Round: 0, Text: "我读一下。"},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "call_1", Name: "read_file", Arguments: `{"path":"README.md"}`,
			Result: "文件内容", Status: toolDone, StreamIndex: 0, Expanded: true,
		}},
	}
	m.Aggregate()
	tt.Frame()
	for _, want := range []string{"读取", "README.md", "参数", "结果", "文件内容"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}
}
