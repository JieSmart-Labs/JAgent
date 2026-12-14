package app

// 这组测试补 internal/app 里尚未覆盖的纯函数与轻量状态函数：用量归一化、
// 工具 schema 与风险判定、MCP 工具名拆分、补全光标移动、编辑取消、数据库
// 故障提示、未知工具与截断。全部不碰麦克风、不起子进程、不访问网络。

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// TestUsageNormalization 检查两套协议的用量字段都归一化成同一组计数：
// InputTokens 一律是不含提示缓存的新输入，缓存读写单独计。
func TestUsageNormalization(t *testing.T) {
	openai := usageFromOpenAI(1000, 400, 200)
	if openai.InputTokens != 600 || openai.CacheReadTokens != 400 || openai.OutputTokens != 200 {
		t.Fatalf("openai usage = %+v", openai)
	}
	if openai.TotalInput() != 1000 {
		t.Fatalf("openai total input = %d, want 1000", openai.TotalInput())
	}
	if openai.HitPercent() != 40 {
		t.Fatalf("openai hit = %d%%, want 40%%", openai.HitPercent())
	}

	anthropic := usageFromAnthropic(500, 120, 80, 60)
	if anthropic.InputTokens != 500 || anthropic.CacheReadTokens != 120 || anthropic.CacheWriteTokens != 80 {
		t.Fatalf("anthropic usage = %+v", anthropic)
	}
	if anthropic.TotalInput() != 700 {
		t.Fatalf("anthropic total input = %d, want 700", anthropic.TotalInput())
	}

	// 缓存命中数超过输入时夹回输入，不出现负数。
	clamped := usageFromOpenAI(100, 200, 10)
	if clamped.InputTokens != 0 || clamped.CacheReadTokens != 100 {
		t.Fatalf("clamped usage = %+v", clamped)
	}
	if (UsageInfo{}).HitPercent() != 0 {
		t.Fatal("empty usage hit percent should be zero")
	}
}

// TestConversationUsageEmpty 检查空会话与空消息不影响汇总。
func TestConversationUsageEmpty(t *testing.T) {
	if got := ConversationUsage(nil); got != (UsageInfo{}) {
		t.Fatalf("nil conversation usage = %+v", got)
	}
	if got := ConversationUsage(NewConversation()); got != (UsageInfo{}) {
		t.Fatalf("empty conversation usage = %+v", got)
	}
}

// TestObjectSchema 检查 schema 只在有必填项时带上 required。
func TestObjectSchema(t *testing.T) {
	props := map[string]any{"path": stringProperty("文件路径")}
	bare := objectSchema(props)
	if bare["type"] != "object" {
		t.Fatalf("schema type = %v", bare["type"])
	}
	if _, ok := bare["required"]; ok {
		t.Fatal("no required list should be emitted when nothing is required")
	}

	withReq := objectSchema(props, "path")
	req, ok := withReq["required"].([]string)
	if !ok || len(req) != 1 || req[0] != "path" {
		t.Fatalf("required = %v", withReq["required"])
	}
}

// TestPropertyHelpers 检查三种属性 helper 的类型与描述。
func TestPropertyHelpers(t *testing.T) {
	cases := []struct {
		got  map[string]any
		typ  string
		desc string
	}{
		{stringProperty("s"), "string", "s"},
		{integerProperty("i"), "integer", "i"},
		{booleanProperty("b"), "boolean", "b"},
	}
	for _, c := range cases {
		if c.got["type"] != c.typ || c.got["description"] != c.desc {
			t.Fatalf("property = %+v, want type %q", c.got, c.typ)
		}
	}
}

// TestRiskyCommand 检查风险命令判定覆盖破坏性与安全命令。
func TestRiskyCommand(t *testing.T) {
	for _, cmd := range []string{"rm -rf build", "sudo ls", "git push origin main"} {
		if !riskyCommand(cmd) {
			t.Fatalf("%q should be risky", cmd)
		}
	}
	for _, cmd := range []string{"ls -la", "go test ./...", "git status"} {
		if riskyCommand(cmd) {
			t.Fatalf("%q should not be risky", cmd)
		}
	}
}

// TestSplitMCPToolName 检查畸形名称不误拆。
func TestSplitMCPToolName(t *testing.T) {
	server, name, ok := SplitMCPToolName("mcp__github__create_issue")
	if !ok || server != "github" || name != "create_issue" {
		t.Fatalf("split = %q/%q/%v", server, name, ok)
	}
	for _, bad := range []string{"read_file", "mcp__only", "mcp____tool", "mcp__server__"} {
		if _, _, ok := SplitMCPToolName(bad); ok {
			t.Fatalf("%q should not split", bad)
		}
	}
}

// TestMoveCompletionEmpty 检查没有候选时移动是空操作。
func TestMoveCompletionEmpty(t *testing.T) {
	a := zzMoreApp(t)
	a.Completion.Index = 5
	a.moveCompletion(1)
	a.moveCompletion(-1)
	if a.Completion.Index != 5 {
		t.Fatalf("empty candidates changed index to %d", a.Completion.Index)
	}
}

// TestCancelEditClearsDraft 检查取消编辑清空草稿与编辑标记。
func TestCancelEditClearsDraft(t *testing.T) {
	a := zzMoreApp(t)
	a.Chat = NewConversation()
	m := a.Chat.Add(ChatUser, "改我", ChatDone)
	a.BeginEdit(m)
	if a.EditingKey != m.Key {
		t.Fatalf("editing key = %d, want %d", a.EditingKey, m.Key)
	}
	a.CancelEdit()
	if a.EditingKey != 0 {
		t.Fatalf("editing key after cancel = %d", a.EditingKey)
	}
	if got := a.Doc.Text().PlainText(); got != "" {
		t.Fatalf("draft after cancel = %q", got)
	}
	// 再次取消是空操作。
	a.CancelEdit()
}

// TestSetChatErrorDeduplicates 检查同一错误只记一次，恢复后清空。
func TestSetChatErrorDeduplicates(t *testing.T) {
	a := zzMoreApp(t)
	a.setChatError(errors.New("disk full"))
	if a.ChatError != "disk full" {
		t.Fatalf("chat error = %q", a.ChatError)
	}
	a.setChatError(errors.New("disk full"))
	if a.ChatError != "disk full" {
		t.Fatalf("duplicate changed error = %q", a.ChatError)
	}
	a.setChatError(nil)
	if a.ChatError != "disk full" {
		t.Fatal("nil error must not clear the message")
	}
	a.clearChatError()
	if a.ChatError != "" {
		t.Fatalf("error after recover = %q", a.ChatError)
	}
	// 没有错误时清理是空操作。
	a.clearChatError()
}

// TestExecuteToolUnknownName 检查未知工具返回错误结果而不是 panic。
func TestExecuteToolUnknownName(t *testing.T) {
	a := zzMoreApp(t)
	res := a.executeTool(context.Background(), &ToolCall{Name: "no_such_tool"}, nil)
	if !res.IsError || !strings.Contains(res.Text, "no_such_tool") {
		t.Fatalf("unknown tool result = %+v", res)
	}
}

// TestCallMCPToolWithoutManager 检查没有 MCP 管理器时返回可读错误。
func TestCallMCPToolWithoutManager(t *testing.T) {
	a := zzMoreApp(t)
	a.Mcp = nil
	res := a.callMCPTool(context.Background(), &ToolCall{Name: "mcp__x__y", Arguments: "{}"})
	if !res.IsError || !strings.Contains(res.Text, "MCP") {
		t.Fatalf("mcp result = %+v", res)
	}
}

// TestApprovalHelpers 检查审批键稳定，不同参数得到不同键，权限档位生效。
func TestApprovalHelpers(t *testing.T) {
	call := &ToolCall{Name: "bash", Arguments: `{"command":"ls"}`}
	key := ApprovalKey(call)
	if key == "" {
		t.Fatal("approval key is empty")
	}
	if ApprovalKey(&ToolCall{Name: "bash", Arguments: `{"command":"ls"}`}) != key {
		t.Fatal("approval key must be stable for identical calls")
	}
	if ApprovalKey(&ToolCall{Name: "bash", Arguments: `{"command":"rm -rf /"}`}) == key {
		t.Fatal("different arguments should yield a different key")
	}
	spec := ToolSpec{Name: "bash", Mutating: true}
	if !NeedsApproval(PermissionAsk, RiskExec, spec, call) {
		t.Fatal("exec risk in ask mode should need approval")
	}
	if NeedsApproval(PermissionFull, RiskExec, spec, call) {
		t.Fatal("full access should skip approval")
	}
}

// TestMcpServerConfigured 检查配置完整性判定与传输显示名。
func TestMcpServerConfigured(t *testing.T) {
	empty := McpServerConfig{Name: "empty", Enabled: true}
	if mcpServerConfigured(empty) {
		t.Fatal("server without command/url should be unconfigured")
	}
	stdio := McpServerConfig{Name: "s", Enabled: true, Transport: "stdio", Command: "npx"}
	if !mcpServerConfigured(stdio) {
		t.Fatal("stdio server with command should be configured")
	}
	http := McpServerConfig{Name: "h", Enabled: true, Transport: "http", URL: "https://example.com/mcp"}
	if !mcpServerConfigured(http) {
		t.Fatal("http server with url should be configured")
	}
	if got := McpTransportLabel("stdio"); got == "" {
		t.Fatal("stdio transport label is empty")
	}
}

// TestToolSpecPlaces 检查工具目录包含核心工具，且计划模式去掉改动类工具。
func TestToolSpecPlaces(t *testing.T) {
	a := zzMoreApp(t)
	names := map[string]bool{}
	for _, s := range a.ToolSpecs(false) {
		names[s.Name] = true
	}
	for _, want := range []string{"read_file", "write_file", "bash", "task"} {
		if !names[want] {
			t.Fatalf("missing tool %q in %v", want, names)
		}
	}
	for _, s := range a.ToolSpecs(true) {
		if s.Mutating {
			t.Fatalf("plan mode leaked mutating tool %q", s.Name)
		}
	}
}

// TestTruncateToolText 检查短文本原样返回，超长结果被截断且变短。
func TestTruncateToolText(t *testing.T) {
	short := strings.Repeat("a", 10)
	if got := TruncateToolText(short); got != short {
		t.Fatal("short text should pass through")
	}
	long := strings.Repeat("b", ToolResultLimit+100)
	got := TruncateToolText(long)
	if len(got) >= len(long) {
		t.Fatalf("long text not truncated: %d bytes", len(got))
	}
}

// zzMoreApp 构造隔离的应用：HOME 与工作区都在临时目录，不读写真实状态。
func zzMoreApp(t *testing.T) *App {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := NewApp()
	a.SuggestNext = false
	a.HomeDir = home
	a.WorkspaceRoot = t.TempDir()
	a.LaunchRoot = a.WorkspaceRoot
	t.Cleanup(a.Shutdown)
	return a
}
