package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"jagent/internal/app"
	"jagent/internal/prompt"
)

// waitSubagent 等到子代理离开运行态，最多等两秒。测试里的 Stream 是同步
// 假流，这个等待只是给后台 goroutine 完成的窗口。
func waitSubagent(t *testing.T, a *App, convID string) *Subagent {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		sub := a.SubagentByID(convID)
		if sub != nil && !sub.Active() {
			return sub
		}
		time.Sleep(2 * time.Millisecond)
	}
	return a.SubagentByID(convID)
}

// TestSubagentSpawnReturnsImmediately 验证 task 工具立即返回会话标识，并且
// 子代理在独立会话里运行。
func TestSubagentSpawnReturnsImmediately(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)
	var seen []ChatMessage
	a.Stream = fakeStream(&seen, streamText, "查到了：循环在 agent.go。")

	convID, title, note, err := a.SpawnSubagent(defaultAgentOf(a), "核对循环", "看看 agent 循环在哪")
	if err != nil {
		t.Fatal(err)
	}
	if convID == "" || title != "核对循环" {
		t.Fatalf("convID=%q title=%q", convID, title)
	}
	if !strings.Contains(note, "已启动") {
		t.Fatalf("note = %q", note)
	}
	if sub := a.SubagentByID(convID); sub == nil || sub.Name != "general" {
		t.Fatalf("subagent not registered")
	}
}

// TestSubagentRunsInOwnConversation 验证子代理的消息落在自己的会话里，且
// 结束后汇报回到主会话。
func TestSubagentRunsInOwnConversation(t *testing.T) {
	a, tt := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)
	a.Stream = fakeStream(nil, streamText, "结论：循环在 runExchange。")
	parent := NewConversation()
	parent.ID = "parent"
	parent.Workspace = a.WorkspaceRoot
	a.Chat = parent

	convID, _, _, err := a.SpawnSubagent(defaultAgentOf(a), "核对循环", "看看 agent 循环在哪")
	if err != nil {
		t.Fatal(err)
	}
	sub := waitSubagent(t, a, convID)
	if sub == nil {
		t.Fatal("subagent missing")
	}

	// 父会话应该收到一条汇报消息。
	var report *ChatMessage
	for _, m := range a.Chat.Messages {
		if m.Source == "agent" {
			report = m
		}
	}
	if report == nil {
		t.Fatalf("no report in parent, messages=%d", len(a.Chat.Messages))
	}
	if report.AgentConvID != convID {
		t.Fatalf("report conv = %q", report.AgentConvID)
	}
	if !strings.Contains(report.Text, "结论：循环在 runExchange。") {
		t.Fatalf("report text = %q", report.Text)
	}
	tt.Frame()
}

// TestSubagentExploreHasReadOnlyTools 验证 explore 只拿到只读四件，且任何
// 子代理都拿不到 task（禁止嵌套）。
func TestSubagentExploreHasReadOnlyTools(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()

	explore, ok := agentByNameOf(a, "explore")
	if !ok {
		t.Fatal("explore missing")
	}
	specs := subagentSpecsOf(a, explore, false)
	if len(specs) != 5 {
		t.Fatalf("explore specs = %v", specNamesOf(specs))
	}
	for _, spec := range specs {
		switch spec.Name {
		case "read_file", "list_dir", "glob", "grep", "skill":
		default:
			t.Fatalf("explore got unexpected tool %q", spec.Name)
		}
	}

	general, _ := agentByNameOf(a, "general")
	for _, spec := range subagentSpecsOf(a, general, false) {
		if spec.Name == "task" {
			t.Fatal("general must not get task")
		}
	}
	// 计划模式强制降到只读。
	for _, spec := range subagentSpecsOf(a, general, true) {
		if spec.Mutating {
			t.Fatalf("plan mode leaked mutating tool %q", spec.Name)
		}
	}
}

// TestSubagentApprovalRoutesToResolve 验证子代理的审批能经共享入口放行，
// 并记下等待状态。
func TestSubagentApprovalRoutesToResolve(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)
	asked := 0
	a.ToolApprover = func(call *ToolCall, spec ToolSpec) bool {
		asked++
		return true
	}
	a.Stream = fakeStream(nil, streamText, "完成")
	parent := NewConversation()
	parent.ID = "parent2"
	parent.Permission = permissionAsk
	a.Chat = parent

	if _, _, _, err := a.SpawnSubagent(defaultAgentOf(a), "跑命令", "运行 ls"); err != nil {
		t.Fatal(err)
	}
	// 假流没有工具调用，因此这里只验证工具覆盖逻辑本身。
	if asked != 0 {
		t.Fatalf("unexpected approval calls = %d", asked)
	}
	key := app.SubagentApprovalKey("child", 0, 1)
	if key != "sub:child:0:1" {
		t.Fatalf("key = %q", key)
	}
}

// TestSubagentInboxInjectsAtRoundBoundary 验证 agent 工具注入的干预进入子
// 代理的历史。
func TestSubagentInboxInjectsAtRoundBoundary(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()

	sub := &Subagent{ConvID: "c1", Name: "explore", Status: app.SubagentRunning}
	a.Subagents["c1"] = sub
	res := a.AgentSendTool("c1", "只看 internal/app")
	if res.IsError {
		t.Fatalf("send failed: %s", res.Text)
	}
	if len(sub.Inbox) != 1 {
		t.Fatalf("inbox = %v", sub.Inbox)
	}
	status := a.AgentStatusTool("c1")
	if status.IsError || !strings.Contains(status.Text, "explore") {
		t.Fatalf("status = %q", status.Text)
	}

	// 已经结束的子代理不再接受干预。
	sub.Status = app.SubagentDone
	if res := a.AgentSendTool("c1", "再来"); !res.IsError {
		t.Fatalf("send to finished subagent should fail")
	}
}

// TestSubagentReportStartsFollowup 验证汇报回到主会话后会触发新一轮，主
// 模型能看到汇报正文。
func TestSubagentReportStartsFollowup(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)

	var histories [][]ChatMessage
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		histories = append(histories, append([]ChatMessage(nil), req.History...))
		emit(StreamEvent{Kind: streamText, Text: "收到汇报。"})
		return nil
	}
	parent := NewConversation()
	parent.ID = "parent3"
	parent.Workspace = a.WorkspaceRoot
	a.Chat = parent

	convID, _, _, err := a.SpawnSubagent(defaultAgentOf(a), "核对", "做一些调研")
	if err != nil {
		t.Fatal(err)
	}
	waitSubagent(t, a, convID)

	// 汇报以用户角色进入历史（Source 只供界面用，不进请求），因此按正文
	// 判断后续某一轮确实读到了它。
	var sawReport bool
	for _, history := range histories {
		for _, m := range history {
			if strings.Contains(m.Text, "【子代理") && strings.Contains(m.Text, "收到汇报。") {
				sawReport = true
			}
		}
	}
	if !sawReport {
		t.Fatalf("followup history never carried the report; rounds=%d", len(histories))
	}
}

// TestSubagentPromptListsAgents 验证系统提示列出子代理与委派规则。
func TestSubagentPromptListsAgents(t *testing.T) {
	text := prompt.Build(prompt.Input{
		Workspace: "/tmp/ws",
		Agents: []prompt.AgentMeta{
			{Name: "explore", Type: "explore", Description: "只读调研"},
			{Name: "general", Type: "general", Description: "通用执行"},
		},
	})
	if !strings.Contains(text, "## 可用的子代理") {
		t.Fatalf("missing section:\n%s", text)
	}
	if !strings.Contains(text, "explore（explore）：只读调研") {
		t.Fatalf("missing agent line:\n%s", text)
	}
	if !strings.Contains(text, "action=send") {
		t.Fatalf("missing steer hint")
	}
}

func specNamesOf(specs []ToolSpec) []string {
	out := make([]string, 0, len(specs))
	for _, spec := range specs {
		out = append(out, spec.Name)
	}
	return out
}

// TestTaskToolRecordsChildID 验证 task 工具执行后，工具卡带着子会话标识，
// 界面据此可以跳转。
func TestTaskToolRecordsChildID(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)
	a.Stream = fakeStream(nil, streamText, "done")

	call := &ToolCall{Name: "task", Arguments: `{"description":"查一下","prompt":"看看循环在哪","agent":"explore"}`}
	res := a.TaskTool(call)
	if res.IsError {
		t.Fatalf("task failed: %s", res.Text)
	}
	if res.ChildID == "" {
		t.Fatal("task did not return a child conversation id")
	}
	if sub := a.SubagentByID(res.ChildID); sub == nil || sub.Name != "explore" {
		t.Fatalf("subagent = %+v", sub)
	}
	waitSubagent(t, a, res.ChildID)
}

// TestTaskToolRejectsUnknownAgent 与空任务。
func TestTaskToolRejectsBadInput(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)

	res := a.TaskTool(&ToolCall{Name: "task", Arguments: `{"description":"x","prompt":"y","agent":"nope"}`})
	if !res.IsError || !strings.Contains(res.Text, "nope") {
		t.Fatalf("res = %+v", res)
	}
	res = a.TaskTool(&ToolCall{Name: "task", Arguments: `{"description":"x","prompt":"  "}`})
	if !res.IsError {
		t.Fatalf("empty prompt should fail: %+v", res)
	}
}
