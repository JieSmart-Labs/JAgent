//go:build !visual

package app_test

import (
	"strings"
	"testing"

	"jagent/internal/app"

	"github.com/egoist/mygo/ui"
)

// subagentFixture 造一条带 task 卡片的助手消息，并给出卡片与子代理状态。
func subagentFixture(a *App, childID, name, desc string, status app.SubagentStatus) *ChatMessage {
	a.Chat.Add(chatUser, "帮我调研一下", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.SetWorkOpen(0, true)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "call_" + childID, Name: "task",
			Arguments: `{"description":"` + desc + `","prompt":"x","agent":"` + name + `"}`,
			Result:    "子代理 " + name + " 已启动。", Status: toolDone, StreamIndex: 0, ChildID: childID,
		}},
	}
	m.Aggregate()
	a.Subagents[childID] = &app.Subagent{ConvID: childID, Name: name, Task: desc, Status: status, Step: "正在读取 agent.go"}
	return m
}

// TestSubagentCardShowsNameTaskAndStep 验证消息里的子代理只占一行：身份、
// 任务标题与运行状态。实时步骤不铺在消息里，点这一行到右栏标签去看。
func TestSubagentCardShowsNameTaskAndStep(t *testing.T) {
	a, tt := newTester(t)
	subagentFixture(a, "child-1", "explore", "核对 agent 循环", app.SubagentRunning)
	tt.Frame()
	for _, want := range []string{"explore", "核对 agent 循环"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}
	// 过程不进消息：既没有实时步骤，也没有「查看过程」按钮。
	for _, gone := range []string{"正在读取 agent.go", "查看过程"} {
		if tt.HasText(gone) {
			t.Fatalf("%q should not be in the message: %q", gone, tt.Texts())
		}
	}
}

// TestSubagentCardShowsApprovalButtons 验证等待批准时卡片直接给出三个按钮。
func TestSubagentCardShowsApprovalButtons(t *testing.T) {
	a, tt := newTester(t)
	subagentFixture(a, "child-2", "general", "改名并跑测试", app.SubagentWaiting)
	a.Subagents["child-2"].Pending = &app.SubagentApproval{
		Round: 1, Index: 0, Tool: "bash", Risk: "执行命令", Detail: "运行 go test",
	}
	tt.Frame()
	for _, want := range []string{"等待批准", "允许一次", "总是允许", "拒绝", "运行 go test"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}
}

// TestSubagentLineWithoutState 验证没有运行状态时（重启后）这一行仍能画出
// 身份与任务，不编造进度，也不留转圈。
func TestSubagentLineWithoutState(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "调研", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.SetWorkOpen(0, true)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c1", Name: "task", Arguments: `{"description":"核对","prompt":"x","agent":"explore"}`,
			Result: "子代理 explore 已启动，结论会自动回来。", Status: toolDone, StreamIndex: 0, ChildID: "gone",
		}},
	}
	m.Aggregate()
	tt.Frame()
	for _, want := range []string{"explore", "核对"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("子代理运行中") {
		t.Fatalf("finished line must not show running spinner")
	}
	if tt.HasText("子代理 explore 已启动，结论会自动回来。") {
		t.Fatalf("result text should stay out of the message line: %q", tt.Texts())
	}
}

// TestSubagentOpensRailTab 验证点对话里的子代理行会在右栏开标签页，而不是
// 把主对话换成子代理页；主对话的输入卡始终在。
func TestSubagentOpensRailTab(t *testing.T) {
	a, tt := newTester(t)
	subagentFixture(a, "child-3", "explore", "核对循环", app.SubagentRunning)
	tt.Frame()

	click(t, tt, "explore")
	tt.Frame()

	if a.SubagentView != "" {
		t.Fatalf("不应切走主对话，SubagentView=%q", a.SubagentView)
	}
	if tab := a.ActiveRailTab(); tab == nil || tab.Kind != app.RailTabSubagent || tab.Sub != "child-3" {
		t.Fatalf("活动标签 = %+v，期望子代理标签 child-3", tab)
	}
	if !tt.HasText("消息输入") {
		t.Fatalf("主对话的输入卡应始终在：%q", tt.Texts())
	}
}

// TestReportCardRendersAsReport 验证子代理汇报画成汇报卡而不是用户气泡。
func TestReportCardRendersAsReport(t *testing.T) {
	a, tt := newTester(t)
	report := a.Chat.AddSourced(chatUser, "【子代理 explore 汇报】核对循环\n\n结论：在 runExchange。", chatDone, "agent")
	report.AgentName = "explore"
	report.AgentConvID = "child-1"
	tt.Frame()
	if !tt.HasText("子代理 · explore") {
		t.Fatalf("report header missing: %q", tt.Texts())
	}
	if !tt.HasText("查看过程") {
		t.Fatalf("report jump missing: %q", tt.Texts())
	}
}

// TestSidebarHidesSubagentConversations 验证子代理会话不出现在侧栏：它们
// 属于发起它们的会话，入口是输入卡上方的胶囊与对话里的 task 卡片。
func TestSidebarHidesSubagentConversations(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store := openTestStore(t)
	loose := storeThread(t, store, t.TempDir(), "散会话")
	child := NewConversation()
	child.ParentID = loose.ID
	child.AgentName = "explore"
	if err := store.AppendExchange(child,
		storeMessage(1, chatUser, "核对循环", chatDone),
		storeMessage(2, chatAssistant, "核对完了", chatDone)); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	a.ChatStore = store
	a.ProjectsDirty = true
	a.LoadProjects()
	if len(a.ChatConversations) != 1 || a.ChatConversations[0].ID != loose.ID {
		t.Fatalf("subagent leaked into the chat list: %+v", a.ChatConversations)
	}
	for _, group := range a.Projects {
		if len(group.Conversations) != 0 {
			t.Fatalf("subagent leaked into a project: %+v", group.Conversations)
		}
	}

	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	if !tt.HasText("散会话") {
		t.Fatalf("loose conversation missing: %q", tt.Texts())
	}
	if tt.HasText("核对循环") {
		t.Fatalf("subagent conversation shown in the sidebar: %q", tt.Texts())
	}
}

// TestManualAgentMention 验证输入框开头的 @名字 会直接启动子代理。
func TestManualAgentMention(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)
	a.Stream = fakeStream(nil, streamText, "查完了。")

	def, task, ok := a.ParseAgentMention("@explore 找出所有调用点")
	if !ok || def.Name != "explore" || task != "找出所有调用点" {
		t.Fatalf("parse = %q %q %v", def.Name, task, ok)
	}
	if started := a.StartAgentFromComposer(def, task); !started {
		t.Fatal("delegation not started")
	}
	// 普通 @path 与邮箱不应被当成委派。
	if _, _, ok := a.ParseAgentMention("@internal/app/x.go 看看"); ok {
		t.Fatal("file mention must not be a delegation")
	}
	if _, _, ok := a.ParseAgentMention("mail@example.com"); ok {
		t.Fatal("email must not be a delegation")
	}
}

// TestSubagentModelPreferenceRoundTrip 验证子代理模型的偏好按 ID 保存并能
// 读回；配置里没有这个模型时会回退成跟随当前。
func TestSubagentModelPreferenceRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, _ := newTester(t)
	useTestProvider(a)
	dir := t.TempDir()
	a.SettingsFile = dir + "/settings.json"

	a.SetSubagentModel("test", "test-model")
	got := ReadSettings(a.SettingsFile)
	if got.SubagentProvider != "test" || got.SubagentModel != "test-model" {
		t.Fatalf("saved = %+v", got)
	}

	// 配置里还有这个模型时保留，消失后回退成跟随当前。
	a2 := NewApp()
	a2.Providers = testProvider()
	if pid, mid := a2.ResolveSubagentModel(got.SubagentProvider, got.SubagentModel); mid != "test-model" || pid != "test" {
		t.Fatalf("resolve = %q %q", pid, mid)
	}
	a3 := NewApp()
	a3.Providers = []ProviderConfig{}
	if pid, mid := a3.ResolveSubagentModel("test", "test-model"); mid != "" || pid != "" {
		t.Fatalf("stale model should be cleared, got %q %q", pid, mid)
	}
}

// TestSubagentReportPersistsWhenParentClosed 验证父会话不在前台时，汇报仍然
// 写进数据库——否则用户切回去看不到结论，主模型的下一轮也会丢上下文。
func TestSubagentReportPersistsWhenParentClosed(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)
	a.Stream = fakeStream(nil, streamText, "结论：循环在 runExchange。")

	store, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a.ChatStore = store

	// 父会话先落库，然后切走（a.Chat 换成别的会话）。
	parent := NewConversation()
	parent.Workspace = a.WorkspaceRoot
	a.Chat = parent
	if err := store.AppendExchange(parent,
		&ChatMessage{Role: chatUser, Text: "开始", Status: chatDone, CreatedAt: 1},
		&ChatMessage{Role: chatAssistant, Text: "好", Status: chatDone, CreatedAt: 2}); err != nil {
		t.Fatal(err)
	}
	// 先让父会话成为当前会话，好让子代理记住 parent_id；随后立刻切走，
	// 模拟子代理运行期间用户去了别的会话。
	convID, _, _, err := a.SpawnSubagent(a.DefaultAgent(), "核对循环", "看看 agent 循环在哪")
	if err != nil {
		t.Fatal(err)
	}
	a.Chat = NewConversation()
	waitSubagent(t, a, convID)

	reloaded, err := store.ConversationByID(parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, m := range reloaded.Messages {
		if m.Source == "agent" && strings.Contains(m.Text, "结论：循环在 runExchange。") {
			found = true
		}
	}
	if !found {
		t.Fatalf("report not persisted to closed parent; messages=%d", len(reloaded.Messages))
	}
}
