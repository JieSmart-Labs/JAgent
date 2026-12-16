package app

import (
	"context"
	"strings"
	"testing"
)

// TestIMExecToolRejectsProtectedAndUnknown 覆盖消息通道执行器的两条拒绝
// 路径：不在白名单里的工具，以及任何需要审批的风险（受保护文件正是其一）。
// IM 里没人能点审批按钮，所以这些调用必须直接拒绝而不是排队等一个永远
// 不会来的答复。
func TestIMExecToolRejectsProtectedAndUnknown(t *testing.T) {
	a := NewApp()
	b := &imBridge{app: a}
	conv := NewConversation()
	specs := a.imToolSpecs(true)

	cases := []struct {
		desc string
		call *ToolCall
		want string
	}{
		{"未下发工具", &ToolCall{Name: "bash", Arguments: `{"command":"ls"}`}, "这个通道不允许调用工具"},
		{"受保护文件", &ToolCall{Name: "read_file", Arguments: `{"path":"~/.jagent/config.json"}`}, "这个操作需要在桌面端确认"},
	}
	for _, c := range cases {
		m := &ChatMessage{Role: ChatAssistant, Status: ChatStreaming}
		m.AppendPart(ChatPart{Kind: PartTool, Round: 0, Tool: &ToolCall{
			Name: c.call.Name, Arguments: c.call.Arguments, Status: ToolPending,
		}})
		b.execTool(context.Background(), conv, m, 0, m.Parts[0].Tool, specs, nil)
		part := m.ToolPart(0, 0)
		if part == nil || !part.IsError {
			t.Fatalf("%s: expected error result, got %+v", c.desc, part)
		}
		if !strings.Contains(part.Result, c.want) {
			t.Fatalf("%s: result %q missing %q", c.desc, part.Result, c.want)
		}
	}
}
