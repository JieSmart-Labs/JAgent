package app_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"jagent/internal/app"
)

// zzMoreAgents 构造一份包含内置与项目自定义定义的小清单。
func zzMoreAgents(workspace string) []Agent {
	return []Agent{
		{Name: "explore", Description: "只读调研", Type: "explore", Builtin: true},
		{Name: "custom", Description: "自定义", Type: "general", Path: filepath.Join(workspace, ".agents", "agents", "custom.md")},
	}
}

// TestCommandAgentList 检查 /agent 无参数时列出全部子代理，内置与
// 自定义定义的来源分别显示为「内置」和工作区相对路径。
func TestCommandAgentList(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = zzMoreAgents(a.WorkspaceRoot)
	a.RunCommand("/agent", "")
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	if last.Role != chatLocal {
		t.Fatalf("role %q", last.Role)
	}
	for _, want := range []string{"## 子代理", "`explore`（内置）：只读调研", "`custom`（.agents/agents/custom.md）：自定义", "用法："} {
		if !strings.Contains(last.Text, want) {
			t.Fatalf("agent list missing %q: %q", want, last.Text)
		}
	}

	// 没有发现定义时给出放置说明。
	a.Agents = nil
	a.RunCommand("/agent", "")
	last = a.Chat.Messages[len(a.Chat.Messages)-1]
	if !strings.Contains(last.Text, "没有找到子代理。") {
		t.Fatalf("empty agent list %q", last.Text)
	}
}

// TestCommandAgentErrors 检查未知名字、空任务、主对话忙与启动失败四条
// 分支各自留下的提示。
func TestCommandAgentErrors(t *testing.T) {
	a, _ := newTester(t)
	useTestProvider(a)
	a.Agents = zzMoreAgents(a.WorkspaceRoot)

	a.RunCommand("/agent", "nope 做点什么")
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	if !strings.Contains(last.Text, "没有子代理「nope」。可用：explore、custom") {
		t.Fatalf("unknown agent %q", last.Text)
	}

	a.RunCommand("/agent", "explore")
	last = a.Chat.Messages[len(a.Chat.Messages)-1]
	if !strings.Contains(last.Text, "请在 `@explore` 后写清要它做什么。") {
		t.Fatalf("empty task %q", last.Text)
	}

	a.Busy = true
	a.RunCommand("/agent", "explore 查一下")
	last = a.Chat.Messages[len(a.Chat.Messages)-1]
	if !strings.Contains(last.Text, "主对话正在回复") {
		t.Fatalf("busy delegation %q", last.Text)
	}
	a.Busy = false

	// 同时运行的子代理已满，启动被拒绝，提示带上原因。
	for _, id := range []string{"s1", "s2", "s3", "s4"} {
		a.Subagents[id] = &Subagent{ConvID: id, Status: app.SubagentRunning}
	}
	a.RunCommand("/agent", "explore 查一下")
	last = a.Chat.Messages[len(a.Chat.Messages)-1]
	if !strings.Contains(last.Text, "没能启动子代理：") || !strings.Contains(last.Text, "同时运行的子代理已达 4 个") {
		t.Fatalf("spawn failure %q", last.Text)
	}
}

// TestCommandModelBranches 检查无参数打开菜单、大小写精确匹配、子串
// 匹配与找不到时的可用模型清单。
func TestCommandModelBranches(t *testing.T) {
	a, _ := newTester(t)
	useTestProvider(a)
	a.Providers[0].Models = append(a.Providers[0].Models, ModelConfig{
		Name: "Other Model", ID: "other", Efforts: []string{"低", "中"},
	})

	a.RunCommand("/model", "")
	if !a.ModelOpen {
		t.Fatal("empty arg did not open the model menu")
	}
	count := len(a.Chat.Messages)

	a.RunCommand("/model", "other model")
	if a.Model != 1 {
		t.Fatalf("case-insensitive exact match model=%d", a.Model)
	}
	if last := a.Chat.Messages[len(a.Chat.Messages)-1]; !strings.Contains(last.Text, "**Other Model**") {
		t.Fatalf("switch note %q", last.Text)
	}

	a.RunCommand("/model", "test")
	if a.Model != 0 {
		t.Fatalf("substring match model=%d", a.Model)
	}

	a.RunCommand("/model", "zzz")
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	if !strings.Contains(last.Text, "没有找到模型「zzz」。可用模型：Test Model、Other Model") {
		t.Fatalf("model not found %q", last.Text)
	}
	if len(a.Chat.Messages) != count+3 {
		t.Fatalf("unexpected message count %d", len(a.Chat.Messages))
	}
}

// TestCommandThinkingBranches 检查没有档位、无参数开菜单、序号越界后
// 回落到名字匹配，以及找不到档位的提示。
func TestCommandThinkingBranches(t *testing.T) {
	a, _ := newTester(t)
	useTestProvider(a)
	a.Providers[0].Models[0].Efforts = nil
	a.RunCommand("/thinking", "")
	if last := a.Chat.Messages[len(a.Chat.Messages)-1]; !strings.Contains(last.Text, "当前模型没有配置推理强度。") {
		t.Fatalf("no levels %q", last.Text)
	}

	a.Providers[0].Models[0].Efforts = []string{"低", "中", "高"}
	a.RunCommand("/thinking", "")
	if !a.ModelOpen {
		t.Fatal("empty arg did not open the model menu")
	}

	// 序号 9 超出三档，继续按名字匹配，最终报错并列出可用档位。
	a.RunCommand("/thinking", "9")
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	if !strings.Contains(last.Text, "没有找到推理强度「9」。可用：低、中、高") {
		t.Fatalf("out-of-range level %q", last.Text)
	}

	// 按名字精确匹配（大小写不敏感），「高」是这一档的唯一名字。
	a.RunCommand("/thinking", "高")
	if a.Level != 2 {
		t.Fatalf("level %d", a.Level)
	}
}

// TestCommandReload 检查 /reload 重新扫描插件、技能、子代理与 AGENTS.md，
// 并把五类数量写进提示；MCP 管理器缺失时服务器数按 0 计。
func TestCommandReload(t *testing.T) {
	a, _ := newTester(t)
	writeTestFile(t, a.WorkspaceRoot, "AGENTS.md", "# 规则\n")
	a.McpServers = []McpServerConfig{{Name: "off", Enabled: false}}
	a.RunCommand("/reload", "")
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	want := "已重新加载：" + itoa(len(a.Plugins)) + " 个插件、" + itoa(len(a.Skills)) +
		" 个技能、2 个子代理、1 份 AGENTS.md、1 个 MCP 服务器。"
	if last.Text != want {
		t.Fatalf("reload note = %q, want %q", last.Text, want)
	}

	a.Mcp = nil
	a.RunCommand("/reload", "")
	last = a.Chat.Messages[len(a.Chat.Messages)-1]
	if !strings.Contains(last.Text, "、0 个 MCP 服务器。") {
		t.Fatalf("reload without manager %q", last.Text)
	}
}

// itoa 只用正数，避免为一条断言引入 fmt。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// TestAddLocalMessageStoreFailure 检查没有当前会话时先建一条，以及
// 存储写入失败时错误停留在 ChatError 上。
func TestAddLocalMessageStoreFailure(t *testing.T) {
	a, _ := newTester(t)
	store := openTestStore(t)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	a.ChatStore = store
	a.Chat = nil

	a.RunCommand("/help", "")
	if a.Chat == nil || len(a.Chat.Messages) != 1 || a.Chat.Messages[0].Role != chatLocal {
		t.Fatalf("local message not added: %+v", a.Chat)
	}
	if a.ChatError == "" || !strings.Contains(a.ChatError, "写入消息") {
		t.Fatalf("store failure not surfaced: %q", a.ChatError)
	}
}

// TestTextCommandsEmpty 检查 /skills 在三类内容都为空时给出放置说明。
func TestTextCommandsEmpty(t *testing.T) {
	a, _ := newTester(t)
	a.Skills = nil
	a.Agents = nil
	a.Instructions = nil
	a.RunCommand("/skills", "")
	text := a.Chat.Messages[len(a.Chat.Messages)-1].Text
	for _, want := range []string{
		"没有找到技能。",
		"没有找到子代理。",
		"没有加载 AGENTS.md。",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("skills text missing %q: %q", want, text)
		}
	}
}

// TestMcpStatusConfigured 检查配置了服务器时 /mcp 走管理器格式化，
// 停用的服务器显示「已停用」而不是连接中。
func TestMcpStatusConfigured(t *testing.T) {
	a, _ := newTester(t)
	a.McpServers = []McpServerConfig{{Name: "off", Transport: "stdio", Enabled: false}}
	a.Mcp.Reload(a.McpServers)

	a.RunCommand("/mcp", "")
	text := a.Chat.Messages[len(a.Chat.Messages)-1].Text
	if !strings.Contains(text, "**off**") || !strings.Contains(text, "已停用") {
		t.Fatalf("mcp status %q", text)
	}
	if !strings.Contains(text, "/tools") {
		t.Fatalf("mcp footer missing: %q", text)
	}
}

// TestCompactGuards 检查 /compact 的拒绝路径：忙碌、空会话、一条消息、
// 没有提供商、以及记录里没有可压缩正文。
func TestCompactGuards(t *testing.T) {
	a, _ := newTester(t)
	useTestProvider(a)

	a.Busy = true
	before := len(a.Chat.Messages)
	if !a.RunCommand("/compact", "") {
		t.Fatal("compact command not consumed")
	}
	if len(a.Chat.Messages) != before || a.Busy != true {
		t.Fatalf("busy compact changed state: %d messages", len(a.Chat.Messages))
	}
	a.Busy = false

	a.Chat = nil
	a.RunCommand("/compact", "")
	text := a.Chat.Messages[len(a.Chat.Messages)-1].Text
	if !strings.Contains(text, "没有可压缩的对话。") {
		t.Fatalf("nil chat compact %q", text)
	}

	a.Chat = NewConversation()
	a.Chat.Add(chatUser, "只有一条", chatDone)
	a.RunCommand("/compact", "")
	text = a.Chat.Messages[len(a.Chat.Messages)-1].Text
	if !strings.Contains(text, "没有可压缩的对话。") {
		t.Fatalf("short chat compact %q", text)
	}

	// 两条本地提示不算可压缩内容。
	a.Chat = NewConversation()
	a.Chat.Add(chatLocal, "提示一", chatDone)
	a.Chat.Add(chatLocal, "提示二", chatDone)
	a.RunCommand("/compact", "")
	text = a.Chat.Messages[len(a.Chat.Messages)-1].Text
	if !strings.Contains(text, "没有可压缩的对话。") {
		t.Fatalf("local-only compact %q", text)
	}

	// 有内容但没有提供商。
	a.Providers = nil
	a.Chat = NewConversation()
	a.Chat.Add(chatUser, "问题", chatDone)
	a.Chat.Add(chatAssistant, "回答", chatDone)
	a.RunCommand("/compact", "")
	text = a.Chat.Messages[len(a.Chat.Messages)-1].Text
	if !strings.Contains(text, "没有可用的模型提供商。") {
		t.Fatalf("no provider compact %q", text)
	}
}

// TestCompactFailureAndEmpty 检查压缩请求失败与模型不返回摘要时，进度
// 行被标成失败并带上原因。
func TestCompactFailureAndEmpty(t *testing.T) {
	a, _ := newTester(t)
	useTestProvider(a)
	a.Chat.Add(chatUser, "问题", chatDone)
	a.Chat.Add(chatAssistant, "回答", chatDone)

	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		return errors.New("boom")
	}
	a.RunCommand("/compact", "")
	if a.Busy {
		t.Fatal("failed compact left the app busy")
	}
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	if last.Status != chatFailed || !strings.Contains(last.Error, "压缩失败：boom") {
		t.Fatalf("failure row %+v", last)
	}

	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		return nil
	}
	a.RunCommand("/compact", "")
	if a.Busy {
		t.Fatal("empty compact left the app busy")
	}
	last = a.Chat.Messages[len(a.Chat.Messages)-1]
	if last.Status != chatFailed || last.Error != "模型没有返回摘要。" {
		t.Fatalf("empty summary row %+v", last)
	}
}

// TestRunCommandDispatch 检查 /reload 与 /agent 在 RunCommand 里被分发，
// 以及未知命令返回 false。
func TestRunCommandDispatch(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	if !a.RunCommand("/reload", "") {
		t.Fatal("reload not consumed")
	}
	if !a.RunCommand("/agent", "") {
		t.Fatal("agent not consumed")
	}
	if a.RunCommand("/nope", "") {
		t.Fatal("unknown command consumed")
	}
	if a.RunCommand("", "") {
		t.Fatal("empty command consumed")
	}
}
