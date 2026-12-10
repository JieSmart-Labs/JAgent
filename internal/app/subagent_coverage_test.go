package app_test

// 这组测试从导出 API 侧覆盖子代理：SpawnSubagent 的拒绝路径、无父会话时
// 的启动、计划模式启动、手动点名委派，以及 agent 工具的 status/send 分支。

import (
	"fmt"
	"strings"
	"testing"

	"jagent/internal/app"
)

// TestZzCoverSpawnSubagentRejects 覆盖启动前的各类拒绝：空任务、并发上限、
// 无模型、建会话失败。
func TestZzCoverSpawnSubagentRejects(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)
	def := defaultAgentOf(a)

	if _, _, _, err := a.SpawnSubagent(def, "标题", "   "); err == nil || !strings.Contains(err.Error(), "需要 prompt") {
		t.Fatalf("empty task err = %v", err)
	}

	// 已有四个在跑的子代理时拒绝第五个。
	a.Subagents = map[string]*Subagent{}
	for i := 0; i < 4; i++ {
		id := fmt.Sprintf("zz-cover-%d", i)
		a.Subagents[id] = &Subagent{ConvID: id, Status: app.SubagentStarting}
	}
	if _, _, _, err := a.SpawnSubagent(def, "标题", "任务"); err == nil || !strings.Contains(err.Error(), "同时运行") {
		t.Fatalf("running limit err = %v", err)
	}
	a.Subagents = map[string]*Subagent{}

	// 没有提供商也没有子代理模型。
	a.Providers = nil
	if _, _, _, err := a.SpawnSubagent(def, "标题", "任务"); err == nil || !strings.Contains(err.Error(), "没有可用的模型提供商") {
		t.Fatalf("no provider err = %v", err)
	}

	// 数据库写不进去时启动失败。
	useTestProvider(a)
	st, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	a.ChatStore = st
	if _, _, _, err := a.SpawnSubagent(def, "标题", "任务"); err == nil {
		t.Fatal("closed store should fail conversation creation")
	}
	a.ChatStore = nil
}

// TestZzCoverSpawnSubagentWithoutParent 覆盖当前会话为空、或当前会话本身就是
// 子代理时不回灌汇报。
func TestZzCoverSpawnSubagentWithoutParent(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)
	a.Stream = fakeStream(nil, streamText, "完成")
	st, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	a.ChatStore = st

	// 没有当前会话：子会话没有 ParentID。
	a.Chat = nil
	convID, _, _, err := a.SpawnSubagent(defaultAgentOf(a), "", "看看循环")
	if err != nil {
		t.Fatal(err)
	}
	sub := waitSubagent(t, a, convID)
	if sub == nil || sub.Status != app.SubagentDone {
		t.Fatalf("subagent = %+v", sub)
	}
	stored, err := st.ConversationByID(convID)
	if err != nil || stored == nil {
		t.Fatalf("load child: %v", err)
	}
	if stored.ParentID != "" {
		t.Fatalf("parent id = %q", stored.ParentID)
	}

	// 当前会话本身是子代理：同样不回灌。
	outer := NewConversation()
	outer.ID = "zz-cover-outer"
	outer.ParentID = "zz-cover-grandparent"
	a.Chat = outer
	convID2, _, _, err := a.SpawnSubagent(defaultAgentOf(a), "子任务", "再查一次")
	if err != nil {
		t.Fatal(err)
	}
	waitSubagent(t, a, convID2)
	stored2, err := st.ConversationByID(convID2)
	if err != nil || stored2 == nil {
		t.Fatalf("load child2: %v", err)
	}
	if stored2.ParentID != "" {
		t.Fatalf("nested parent id = %q", stored2.ParentID)
	}
}

// TestZzCoverSpawnSubagentPlanMode 覆盖计划模式下启动：子代理只拿只读工具，
// 仍能跑完并回灌。
func TestZzCoverSpawnSubagentPlanMode(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	useTestProvider(a)
	a.PlanMode = true
	a.Stream = fakeStream(nil, streamText, "计划调研完成")
	st, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	a.ChatStore = st
	parent := NewConversation()
	parent.ID = "zz-cover-plan-parent"
	parent.Workspace = a.WorkspaceRoot
	if err := st.CreateConversation(parent); err != nil {
		t.Fatal(err)
	}
	a.Chat = parent

	convID, _, _, err := a.SpawnSubagent(defaultAgentOf(a), "计划任务", "只读调研循环")
	if err != nil {
		t.Fatal(err)
	}
	waitSubagent(t, a, convID)
	stored, err := st.ConversationByID(convID)
	if err != nil || stored == nil {
		t.Fatalf("load child: %v", err)
	}
	if stored.ParentID != parent.ID {
		t.Fatalf("parent id = %q", stored.ParentID)
	}
	if len(stored.Messages) != 2 || stored.Messages[1].Status != app.ChatDone {
		t.Fatalf("stored messages = %+v", stored.Messages)
	}
}

// TestZzCoverStartAgentFromComposer 覆盖手动点名的空任务、忙、无模型与成功
// 四种分支。
func TestZzCoverStartAgentFromComposer(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()
	explore, ok := a.AgentByName("explore")
	if !ok {
		t.Fatal("explore missing")
	}

	// 空任务：提示写法并消费草稿。
	if !a.StartAgentFromComposer(explore, "   ") {
		t.Fatal("empty task should be consumed")
	}
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	if last.Role != app.ChatLocal || !strings.Contains(last.Text, "请在 `@explore` 后") {
		t.Fatalf("empty task message = %+v", last)
	}

	// 主对话忙：不启动。
	a.Busy = true
	if !a.StartAgentFromComposer(explore, "看看 main.go") {
		t.Fatal("busy delegation should be consumed")
	}
	last = a.Chat.Messages[len(a.Chat.Messages)-1]
	if last.Role != app.ChatLocal || !strings.Contains(last.Text, "正在回复") {
		t.Fatalf("busy message = %+v", last)
	}
	a.Busy = false

	// 没有模型：启动失败也留下可见说明。
	a.Providers = nil
	if !a.StartAgentFromComposer(explore, "看看 main.go") {
		t.Fatal("failed delegation should be consumed")
	}
	last = a.Chat.Messages[len(a.Chat.Messages)-1]
	if last.Role != app.ChatLocal || !strings.Contains(last.Text, "没能启动子代理") {
		t.Fatalf("model error message = %+v", last)
	}

	// 成功：留下委派记录并真的启动一个只读子代理。
	useTestProvider(a)
	a.Stream = fakeStream(nil, streamText, "看完了")
	outer := NewConversation()
	outer.ID = "zz-cover-composer-parent"
	// 让当前会话看起来是子代理：SpawnSubagent 不会给它回灌汇报，测试
	// 不必等待后台的后续回合。
	outer.ParentID = "zz-cover-composer-grandparent"
	a.Chat = outer
	a.ProjectsDirty = false
	if !a.StartAgentFromComposer(explore, "看看 main.go") {
		t.Fatal("delegation should be consumed")
	}
	last = a.Chat.Messages[len(a.Chat.Messages)-1]
	if last.Role != app.ChatLocal || !strings.Contains(last.Text, "已把「看看 main.go」交给子代理 **explore**") {
		t.Fatalf("delegation message = %+v", last)
	}
	if !a.ProjectsDirty {
		t.Fatal("delegation should mark projects dirty")
	}
	if len(a.Subagents) != 1 {
		t.Fatalf("subagents = %d", len(a.Subagents))
	}
	for id := range a.Subagents {
		sub := waitSubagent(t, a, id)
		if sub == nil || sub.Name != "explore" || sub.Status != app.SubagentDone {
			t.Fatalf("subagent = %+v", sub)
		}
	}
}

// TestZzCoverAgentToolBranches 覆盖 agent 工具的参数解码与动作分派错误。
func TestZzCoverAgentToolBranches(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()

	if res := a.AgentTool(&ToolCall{Name: "agent", Arguments: "{bad"}); !res.IsError {
		t.Fatalf("bad json result = %+v", res)
	}
	if res := a.AgentTool(&ToolCall{Name: "agent", Arguments: `{"action":""}`}); !res.IsError || !strings.Contains(res.Text, "需要 action") {
		t.Fatalf("empty action result = %+v", res)
	}
	if res := a.AgentTool(&ToolCall{Name: "agent", Arguments: `{"action":"nap"}`}); !res.IsError || !strings.Contains(res.Text, "未知 action") {
		t.Fatalf("unknown action result = %+v", res)
	}
	if res := a.AgentTool(&ToolCall{Name: "agent", Arguments: `{"action":"status","id":"zz-none"}`}); !res.IsError {
		t.Fatalf("status unknown result = %+v", res)
	}
	if res := a.AgentTool(&ToolCall{Name: "agent", Arguments: `{"action":"send","id":"zz-none","message":"hi"}`}); !res.IsError {
		t.Fatalf("send unknown result = %+v", res)
	}
}
