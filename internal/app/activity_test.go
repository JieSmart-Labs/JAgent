package app_test

import (
	"fmt"
	"path/filepath"
	"testing"
)

// TestCurrentActivitySessionScope 验证胶囊按整会话累计：跨回合相加，同一
// 文件的相对与绝对写法只算一次，命令结束后计数仍在。
func TestCurrentActivitySessionScope(t *testing.T) {
	a, _ := newTester(t)
	a.Chat.Add(chatUser, "第一轮", chatDone)
	m1 := a.Chat.Add(chatAssistant, "", chatDone)
	m1.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c1", Name: "bash", Arguments: `{"command":"go test ./..."}`,
			Status: toolDone, StreamIndex: 0,
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c2", Name: "write_file", Arguments: `{"path":"notes.md"}`,
			Status: toolDone, StreamIndex: 1,
			DiffOld: "一\n", DiffNew: "一\n二\n",
		}},
	}

	abs := filepath.Join(a.WorkspaceRoot, "notes.md")
	a.Chat.Add(chatUser, "第二轮", chatDone)
	m2 := a.Chat.Add(chatAssistant, "", chatDone)
	m2.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c3", Name: "bash", Arguments: `{"command":"go vet ./..."}`,
			Status: toolDone, StreamIndex: 0,
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c4", Name: "edit_file", Arguments: fmt.Sprintf(`{"path":%q}`, abs),
			Status: toolDone, StreamIndex: 1,
			DiffOld: "一\n二\n", DiffNew: "一\n二\n三\n",
		}},
	}

	act := a.CurrentActivity()
	if act.Commands != 2 || act.RunningCommands != 0 {
		t.Fatalf("commands = %d (running %d), want 2 and 0", act.Commands, act.RunningCommands)
	}
	if act.Files != 1 {
		t.Fatalf("files = %d, want the two path spellings counted once", act.Files)
	}
	if len(act.Items) != 3 {
		t.Fatalf("items = %d, want 2 commands and 1 file", len(act.Items))
	}
	// 最近改过的文件排最前，差异行数按两次改动累加。
	if act.Items[0].Kind != activityFile || act.Items[0].Detail != "+2 −0" {
		t.Fatalf("head item = %+v, want accumulated file diff", act.Items[0])
	}
}

// TestCurrentActivityTracksStreamingStatus 验证 memo 缓存会被流式消息里的
// 工具状态变化击穿，而不是只在消息增删时更新。
func TestCurrentActivityTracksStreamingStatus(t *testing.T) {
	a, _ := newTester(t)
	a.Chat.Add(chatUser, "跑测试", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatStreaming)
	m.Parts = []ChatPart{{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "c1", Name: "bash", Arguments: `{"command":"go test ./..."}`,
		Status: toolRunning, StreamIndex: 0,
	}}}
	a.StreamMsg = m

	act := a.CurrentActivity()
	if act.Commands != 1 || act.RunningCommands != 1 {
		t.Fatalf("before finish: %+v", act)
	}

	// 状态从不运行到完成，片段数不变；缓存必须按状态码失效。
	m.Parts[0].Tool.Status = toolDone
	act = a.CurrentActivity()
	if act.Commands != 1 || act.RunningCommands != 0 {
		t.Fatalf("after finish: %+v", act)
	}
}

// TestCurrentActivityTodoList 验证待办清单取最后一条 todo_write 的参数重建，
// 空清单清掉胶囊，非法状态整条忽略。
func TestCurrentActivityTodoList(t *testing.T) {
	a, _ := newTester(t)
	a.Chat.Add(chatUser, "拆任务", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "t1", Name: "todo_write",
			Arguments: `{"todos":[{"content":"读代码","status":"done"},{"content":"重写","status":"active"}]}`,
			Status:    toolDone, StreamIndex: 0,
		}},
	}
	act := a.CurrentActivity()
	if !act.HasTodo() || act.Todo.Done != 1 || act.Todo.Total != 2 {
		t.Fatalf("todo after first write: %+v", act.Todo)
	}
	if act.AllDone() {
		t.Fatal("active list reported complete")
	}

	// 后一条清单覆盖前一条。
	m.Parts = append(m.Parts, ChatPart{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "t2", Name: "todo_write",
		Arguments: `{"todos":[{"content":"读代码","status":"done"},{"content":"重写","status":"done"},{"content":"收尾","status":"pending"}]}`,
		Status:    toolDone, StreamIndex: 1,
	}})
	act = a.CurrentActivity()
	if act.Todo.Total != 3 || act.Todo.Done != 2 {
		t.Fatalf("todo after second write: %+v", act.Todo)
	}

	// 空清单把胶囊清掉。
	m.Parts = append(m.Parts, ChatPart{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "t3", Name: "todo_write", Arguments: `{"todos":[]}`,
		Status: toolDone, StreamIndex: 2,
	}})
	if act = a.CurrentActivity(); act.HasTodo() {
		t.Fatalf("empty list kept the pill: %+v", act.Todo)
	}
}

// TestCurrentActivityFailuresAndTotals 验证失败计数与文件行合计：失败的命令与
// 子代理一起进红色数，文件的行数按会话累加。
func TestCurrentActivityFailuresAndTotals(t *testing.T) {
	a, _ := newTester(t)
	a.Chat.Add(chatUser, "跑一遍", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c1", Name: "bash", Arguments: `{"command":"false"}`, Status: toolError, StreamIndex: 0,
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c2", Name: "bash", Arguments: `{"command":"true"}`, Status: toolDone, StreamIndex: 1,
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c3", Name: "write_file", Arguments: `{"path":"a.md"}`,
			Status: toolDone, StreamIndex: 2, DiffOld: "一\n", DiffNew: "一\n二\n三\n",
		}},
	}
	a.Subagents["child-a"] = &Subagent{ConvID: "child-a", Parent: a.Chat.ID, Name: "explore", Status: SubagentFailed, Err: "断网"}
	a.Subagents["child-b"] = &Subagent{ConvID: "child-b", Parent: a.Chat.ID, Name: "explore", Status: SubagentRunning}

	act := a.CurrentActivity()
	if act.FailedCommands != 1 || act.FailedSubagents != 1 || act.FailedCount() != 2 {
		t.Fatalf("failures: commands=%d subagents=%d total=%d", act.FailedCommands, act.FailedSubagents, act.FailedCount())
	}
	if act.LiveCount() != 1 {
		t.Fatalf("live count = %d, want the running subagent", act.LiveCount())
	}
	if act.FilesAdded != 2 || act.FilesRemoved != 0 {
		t.Fatalf("file totals +%d -%d", act.FilesAdded, act.FilesRemoved)
	}
	if len(a.ActiveSubagents()) != 1 {
		t.Fatalf("active subagents = %d", len(a.ActiveSubagents()))
	}
}

// TestCurrentActivityAwaitingCountsLive 验证等待批准的命令算在途：用户还没
// 回答，这一步没结束。
func TestCurrentActivityAwaitingCountsLive(t *testing.T) {
	a, _ := newTester(t)
	a.Chat.Add(chatUser, "跑", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatStreaming)
	m.Parts = []ChatPart{{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "c1", Name: "bash", Arguments: `{"command":"rm -rf build"}`, Status: toolAwaiting, StreamIndex: 0,
	}}}
	a.StreamMsg = m

	act := a.CurrentActivity()
	if act.RunningCommands != 1 || act.LiveCount() != 1 {
		t.Fatalf("awaiting command not counted live: %+v", act)
	}
}

// TestCurrentActivitySkipsTimedOutCommands 验证跑满超时的长跑命令不进胶囊。
// 这类命令主线程本就不会等它跑完（开发服务器、监听、tail -f），收进来会让
// 活跃胶囊在跑过一次开发服务器之后永远常驻。
func TestCurrentActivitySkipsTimedOutCommands(t *testing.T) {
	a, _ := newTester(t)
	a.Chat.Add(chatUser, "起开发服务器", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c1", Name: "bash", Arguments: `{"command":"go tool mygo dev"}`,
			Status: toolDone, StreamIndex: 0, TimedOut: true,
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c2", Name: "bash", Arguments: `{"command":"go test ./..."}`,
			Status: toolDone, StreamIndex: 1,
		}},
	}

	act := a.CurrentActivity()
	if act.Commands != 1 {
		t.Fatalf("commands = %d, want only the short command counted", act.Commands)
	}
	if len(act.Items) != 1 || act.Items[0].Title != "go test ./..." {
		t.Fatalf("items = %+v, want only the short command", act.Items)
	}
}

// TestCurrentActivityAllTimedOutHidesLivePill 验证只有长跑命令时活跃胶囊
// 整颗不出现：HasLive 按计数判定，一旦登记就会常驻。
func TestCurrentActivityAllTimedOutHidesLivePill(t *testing.T) {
	a, _ := newTester(t)
	a.Chat.Add(chatUser, "起服务", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "c1", Name: "bash", Arguments: `{"command":"npm run dev"}`,
		Status: toolDone, StreamIndex: 0, TimedOut: true,
	}}}

	act := a.CurrentActivity()
	if act.HasLive() {
		t.Fatalf("live pill should stay hidden for timed-out commands: %+v", act)
	}
	if act.FailedCount() != 0 || act.LiveCount() != 0 {
		t.Fatalf("timed-out command leaked into counts: %+v", act)
	}
}
