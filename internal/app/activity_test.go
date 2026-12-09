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
