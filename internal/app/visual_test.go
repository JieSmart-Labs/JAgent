//go:build visual

package app_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jagent/internal/app"
	"jagent/internal/asr"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// visualVoice 是截图用的占位识别引擎：测试环境没有真实引擎时，语音按钮
// 会落到「平台不支持」的灰色禁用样式，看不到极光外观。
type visualVoice struct{}

func (visualVoice) Devices() ([]asr.Device, error) { return nil, nil }
func (visualVoice) Status(context.Context, string) (asr.Status, error) {
	return asr.Status{Engine: asr.EngineApple, Ready: true}, nil
}
func (visualVoice) Transcribe(context.Context, asr.Options, func(string)) (asr.Result, error) {
	return asr.Result{}, nil
}
func (visualVoice) Stop() error { return nil }

func TestVisualStates(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, tt := newTester(t)
	a.Voice = visualVoice{}
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-empty.png")

	click(t, tt, "收起侧边栏")
	tt.Advance(120 * time.Millisecond)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-sidebar-closing.png")
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-collapsed.png")
	click(t, tt, "展开侧边栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	click(t, tt, contextLabel(a))
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-context.png")
	click(t, tt, contextLabel(a))

	a.AddAttachmentPaths([]string{filepath.Join(repoRoot(t), "README.md"), filepath.Join(repoRoot(t), "resources", "icon.png")})
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-attachments.png")

	a.PlanMode = true
	a.Doc.SetText(richtext.NewText("为这次改动排个计划"))
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-plan.png")

	a2 := NewApp()
	t2 := ui.NewTester(func(c *ui.Context) { view(a2, c) }, WindowWidth, WindowHeight)
	click(t, t2, "权限设置")
	t2.Frame()
	saveShot(t, t2, "/tmp/jagent-permission.png")

	a3 := NewApp()
	t3 := ui.NewTester(func(c *ui.Context) { view(a3, c) }, WindowWidth, WindowHeight)
	t3.Type("/model")
	t3.Frame()
	saveShot(t, t3, "/tmp/jagent-model-args.png")

	a4 := NewApp()
	t4 := ui.NewTester(func(c *ui.Context) { view(a4, c) }, WindowWidth, WindowHeight)
	click(t, t4, "添加")
	t4.Frame()
	saveShot(t, t4, "/tmp/jagent-plus.png")

	a5 := NewApp()
	a5.Chat.Add(chatUser, "你好", chatDone)
	reply := a5.Chat.Add(chatAssistant, "", chatStreaming)
	reply.Thinking = "先确认用户想聊什么，再给出简短回答。"
	reply.Parts = []ChatPart{{Kind: partThinking, Round: 0, Text: reply.Thinking}}
	a5.Busy, a5.Stopping = true, true
	t5 := ui.NewTester(func(c *ui.Context) { view(a5, c) }, WindowWidth, WindowHeight)
	t5.Frame()
	saveShot(t, t5, "/tmp/jagent-stopping.png")
}

// TestVisualChat shows the Conversation: a user bubble with its actions,
// the collapsed work container, and the model's reply as Markdown.
func TestVisualChat(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.Voice = visualVoice{}
	a.Chat.Add(chatUser, "帮我用 Go 写一个带毛玻璃的侧栏，可以收起。", chatDone)
	older := a.Chat.Add(chatAssistant, "先检查窗口的最小宽度，再按断点设计侧栏。", chatDone)
	older.Thinking = "先确认窗口尺寸和侧栏收起后的布局，再决定断点。"
	a.Chat.Add(chatUser, "再加一个对话页，用户消息用气泡，助手回复直接铺在页面上。", chatDone)
	latest := a.Chat.Add(chatAssistant,
		"## 对话页\n\n- 用户消息靠右，气泡下放复制与编辑图标\n- 助手回复用 Markdown 直接铺开\n\n```go\nui.List(c, &app.ChatList, len(app.Chat.Messages), app.chatRow)\n```",
		chatDone)
	latest.Thinking = "消息列表与输入卡要放进同一列，列表跟随末尾，折叠切换时保持位置。"
	latest.Parts = []ChatPart{
		{Kind: partThinking, Round: 0, Text: latest.Thinking},
		{Kind: partText, Round: 0, Text: latest.Text},
	}
	latest.CloseAllWork()

	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-chat-dark.png")

	a.Appearance = kit.AppearanceLight
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-chat-light.png")

	a.Appearance = kit.AppearanceDark
	tt.SetDark(true)
	latest.SetWorkOpen(0, true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-chat-work-open.png")

	click(t, tt, "编辑")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-chat-edit.png")

	narrow := NewApp()
	narrow.Chat.Add(chatUser, "窄窗口下气泡也不该撑破内容区。", chatDone)
	reply := narrow.Chat.Add(chatAssistant,
		"气泡最大 560，助手内容与输入卡同宽，窄窗口时一起收缩。", chatDone)
	reply.Thinking = "先量可用宽度，再决定气泡上限。"
	reply.Parts = []ChatPart{
		{Kind: partThinking, Round: 0, Text: reply.Thinking},
		{Kind: partText, Round: 0, Text: reply.Text},
	}
	reply.SetWorkOpen(0, true)
	nt := ui.NewTester(func(c *ui.Context) { view(narrow, c) }, MinWindowWidth, MinWindowHeight)
	nt.SetDark(true)
	nt.Advance(300 * time.Millisecond)
	nt.Frame()
	saveShot(t, nt, "/tmp/jagent-chat-narrow.png")
}

// TestVisualChatSegments 展示一个回合里正文夹在工作段之间：两段折叠摘要、
// 中间与末尾各一块正文，顺带露出状态胶囊与它的面板。
func TestVisualChatSegments(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.Chat.Add(chatUser, "把这次重做拆成四路调研，然后动手重写。", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partThinking, Round: 0, Text: "先把范围拆清楚：渲染、文件、终端、设置四条线各要什么。\n然后并行交给子代理，避免串行等待。\n最后汇总结论再动手。"},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c1", Name: "bash", Arguments: `{"command":"go test ./...","description":"跑一遍全部测试"}`,
			Result: "(exit 0)", Status: toolDone, StreamIndex: 0,
		}},
		{Kind: partText, Round: 0, Text: "我先把这次重做拆成四路调研，并行交给子 agent 摸清 MyGo 这边该用什么 API，再动手重写。"},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c2", Name: "task", Arguments: `{"description":"核对渲染","prompt":"x","agent":"explore"}`,
			Result: "子代理 explore 已启动。", Status: toolDone, StreamIndex: 1, ChildID: "child-a",
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c3", Name: "task", Arguments: `{"description":"核对文件","prompt":"x","agent":"explore"}`,
			Result: "子代理 explore 已启动。", Status: toolDone, StreamIndex: 2, ChildID: "child-b",
		}},
		{Kind: partText, Round: 0, Text: "四路调研都回来了，我开始按结论重写。"},
	}
	m.Aggregate()
	a.Subagents["child-a"] = &app.Subagent{ConvID: "child-a", Parent: a.Chat.ID, Name: "explore", Task: "核对渲染", Status: app.SubagentRunning, Step: "正在读 chat.go"}
	a.Subagents["child-b"] = &app.Subagent{ConvID: "child-b", Parent: a.Chat.ID, Name: "explore", Task: "核对文件", Status: app.SubagentDone}
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-chat-segments.png")

	click(t, tt, "活跃工作")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-activity-panel.png")
}

// TestVisualTodoPanel 展开待办面板，三态各一条：待办、进行中、已完成。
func TestVisualTodoPanel(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.Chat.Add(chatUser, "把这次重做拆成四路调研，然后动手重写。", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "t1", Name: "todo_write",
			Arguments: `{"todos":[{"content":"拆清四条调研线","status":"done"},{"content":"并行派发子代理","status":"active"},{"content":"汇总结论并重写","status":"pending"}]}`,
			Result:    "待办：1/3 完成。", Status: toolDone, StreamIndex: 0,
		}},
		{Kind: partText, Round: 0, Text: "已经拆好范围，正在并行派发。"},
	}
	m.Aggregate()
	tt.Frame()
	click(t, tt, "待办进度")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-todo-panel.png")
}

func TestVisualCompletion(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.SetDark(true)
	tt.Frame()
	tt.Type("$")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-Completion.png")
}

func TestVisualNarrow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.PlanMode = true
	a.AddAttachmentPaths([]string{"README.md"})
	a.Doc.SetText(richtext.NewText("第一行\n第二行\n第三行\n第四行\n第五行\n第六行\n第七行\n第八行\n第九行\n第十行"))
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, MinWindowWidth, MinWindowHeight)
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-narrow.png")
}

// TestVisualUIScale 截界面缩放的对照图。内容 DIP 不变，缩放只改变内容到
// 窗口的兑换率，所以两张图里侧栏、输入卡、对话列的相对比例应当完全一致。
func TestVisualUIScale(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-scale-100.png")

	// 150%：窗口按 1.5 倍布局，界面元素同比例变大。
	a.UIScale = 1.5
	tt.SetZoom(1.5)
	w := float32(WindowWidth) * 1.5
	h := float32(WindowHeight) * 1.5
	tt.SetSize(int(w), int(h))
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-scale-150.png")
}

func TestVisualSliderDrag(t *testing.T) {
	_, tt := newTester(t)
	tt.SetDark(true)
	click(t, tt, "选择模型")
	r, ok := tt.Find("推理强度滑块")
	if !ok {
		t.Fatalf("no slider: texts %q", tt.Texts())
	}
	y := r.Y + r.H/2
	tt.Press(r.X+r.W*0.2, y)
	tt.Advance(16 * time.Millisecond)
	tt.Move(r.X+r.W*0.5, y)
	tt.Advance(16 * time.Millisecond)
	tt.Move(r.X+r.W*0.85, y)
	tt.Advance(16 * time.Millisecond)
	saveShot(t, tt, "/tmp/jagent-slider-drag.png")
	tt.Release(r.X+r.W*0.85, y)
	tt.Advance(800 * time.Millisecond)
	saveShot(t, tt, "/tmp/jagent-slider-settled.png")
}

func TestVisualLevels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, tt := newTester(t)
	tt.SetDark(true)
	click(t, tt, "选择模型")
	tt.Advance(120 * time.Millisecond)
	saveShot(t, tt, "/tmp/jagent-level-mid.png")
	click(t, tt, "推理强度：简单")
	tt.Advance(700 * time.Millisecond)
	saveShot(t, tt, "/tmp/jagent-level-low.png")
	click(t, tt, "推理强度：深度")
	tt.Advance(700 * time.Millisecond)
	saveShot(t, tt, "/tmp/jagent-level-high.png")

	a2 := NewApp()
	t2 := ui.NewTester(func(c *ui.Context) { view(a2, c) }, WindowWidth, WindowHeight)
	click(t, t2, "选择模型")
	click(t, t2, "推理强度：深度")
	t2.Advance(120 * time.Millisecond)
	saveShot(t, t2, "/tmp/jagent-level-high-light.png")
}

func TestVisualSettings(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	tt.Frame()
	click(t, tt, "设置")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-settings-dark.png")

	a.Appearance = kit.AppearanceLight
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-settings-light.png")

	a.SettingsOpen = false
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-empty-light.png")

	click(t, tt, "设置")
	click(t, tt, "模型")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-settings-models.png")
}

// TestVisualProviderSettings shows the model section with providers
// configured: the wide two-column layout, a model, the fetched catalog,
// the save prompt and the delete dialog, plus the narrow single column.
func TestVisualProviderSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	providers := []ProviderConfig{
		{
			Name:     "OpenAI",
			ID:       "openai",
			Protocol: protocolOpenAIChat,
			BaseURL:  "https://api.openai.com/v1",
			APIKey:   "sk-test",
			Models: []ModelConfig{
				{Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000, Efforts: []string{"低", "中", "高", "极高"}},
				{Name: "GPT-5.2 mini", ID: "gpt-5.2-mini", Context: 200000, Output: 64000, Efforts: []string{"低", "中", "高"}},
			},
		},
		{
			Name:     "Claude",
			ID:       "claude",
			Protocol: protocolAnthropicMessages,
			APIKey:   "",
			Models: []ModelConfig{
				{Name: "Claude Opus 4.5", ID: "claude-opus-4-5", Context: 200000, Output: 64000, Efforts: []string{"简单", "中度", "深度"}},
			},
		},
	}
	a := NewApp()
	a.Providers = providers
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.SetDark(true)
	click(t, tt, "设置")
	click(t, tt, "模型")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-providers-wide.png")

	click(t, tt, "GPT-5.2")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-provider-model-wide.png")

	a.OpenCatalog([]ModelConfig{
		{Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000, Efforts: defaultEfforts()},
		{Name: "GPT-5.2 mini", ID: "gpt-5.2-mini", Context: 200000, Output: 64000, Efforts: defaultEfforts()},
		{Name: "GPT-5.2 nano", ID: "gpt-5.2-nano", Context: 128000, Output: 32000, Efforts: defaultEfforts()},
		{Name: "text-embedding-3-large", ID: "text-embedding-3-large", Efforts: defaultEfforts()},
	})
	a.ConfigCatalog[2].Picked = true
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-provider-catalog-wide.png")

	a.OpenProvider(0)
	a.ConfigDraft.Name = "OpenAI 2"
	a.BackConfigPage()
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-provider-save-prompt.png")
	a.ResolveConfigPrompt(ConfigPromptCancel)

	a.BeginDeleteProvider()
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-provider-delete-dialog.png")
	a.ConfirmOpen = false

	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-providers-light.png")
	tt.SetDark(true)

	// 窄窗回退到单栏：列表 → 提供商。
	narrow := NewApp()
	narrow.Providers = providers
	ttN := ui.NewTester(func(c *ui.Context) { view(narrow, c) }, 900, 700)
	ttN.SetDark(true)
	click(t, ttN, "设置")
	click(t, ttN, "模型")
	ttN.Frame()
	saveShot(t, ttN, "/tmp/jagent-providers-narrow.png")
	click(t, ttN, "OpenAI")
	ttN.Frame()
	saveShot(t, ttN, "/tmp/jagent-provider-editor-narrow.png")

	// 最小窗口下双栏仍然放得下。
	minimal := NewApp()
	minimal.Providers = providers
	ttM := ui.NewTester(func(c *ui.Context) { view(minimal, c) }, MinWindowWidth, MinWindowHeight)
	ttM.SetDark(true)
	click(t, ttM, "设置")
	click(t, ttM, "模型")
	ttM.Frame()
	saveShot(t, ttM, "/tmp/jagent-providers-min.png")
}

func TestVisualToolCards(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.Chat.Add(chatUser, "读一下 README，再跑个命令", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Thinking = "先读再跑。"
	m.SetWorkOpen(0, true)
	m.Parts = []ChatPart{
		{Kind: partThinking, Round: 0, Text: "先读再跑。"},
		{Kind: partText, Round: 0, Text: "我先看看 README。"},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "call_1", Name: "read_file", Arguments: `{"path":"README.md"}`,
			Result: "# JAgent\n\nMyGo 原生 UI 桌面应用。", Status: toolDone, StreamIndex: 0, Expanded: true,
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "call_2", Name: "write_file", Arguments: `{"path":"notes.md","content":"# 笔记\n\n- 第一行\n- 第二行\n"}`,
			Result: "已写入 notes.md", Status: toolDone, StreamIndex: 1,
			DiffOld: "# 笔记\n\n- 旧的一行\n", DiffNew: "# 笔记\n\n- 第一行\n- 第二行\n",
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "call_3", Name: "bash", Arguments: `{"command":"git status"}`,
			Status: toolAwaiting, Approval: "执行命令", StreamIndex: 2,
		}},
	}
	m.Aggregate()
	a.PendingApprovals[toolApprovalKey(m.Key, 0, 2)] = make(chan ApprovalChoice, 1)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-tool-cards.png")
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-tool-cards-light.png")
}

// TestVisualWorkDiff 展示文件工具的差异视图与收起态。
func TestVisualWorkDiff(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.Chat.Add(chatUser, "把笔记改一下", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "call_1", Name: "edit_file", Arguments: `{"path":"notes.md","old_string":"旧的一行","new_string":"第一行"}`,
			Result: "已编辑 notes.md，替换 1 处。", Status: toolDone, StreamIndex: 0, Expanded: true,
			DiffOld: "# 笔记\n\n- 旧的一行\n- 第二行\n- 第三行\n", DiffNew: "# 笔记\n\n- 第一行\n- 第二行\n- 第三行\n",
		}},
	}
	m.Aggregate()
	m.SetWorkOpen(0, true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-tool-diff.png")
}

// TestVisualWorking 展示发送后、首个片段到达前的工作文案轮播。
func TestVisualWorking(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.Chat.Add(chatUser, "帮我看看这个项目", chatDone)
	a.Chat.Add(chatAssistant, "", chatStreaming)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-working.png")
}

func TestVisualMCPSettings(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.McpServers = []McpServerConfig{
		{Name: "everything", Enabled: true, Transport: "stdio", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-everything"}},
		{Name: "remote", Enabled: false, Transport: "http", URL: "https://example.com/mcp"},
		{Name: "empty", Enabled: true, Transport: "stdio"},
	}
	a.OpenSettingsTab(settingsMCP)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mcp-settings.png")
	click(t, tt, "everything")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mcp-editor.png")
	a.McpView = 1
	a.RefreshMCPJSON(a.McpServers[a.McpEditor])
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mcp-json.png")
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mcp-json-light.png")
	a.McpView = 0
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mcp-editor-light.png")
}

func TestVisualSkillsPage(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.Skills = []Skill{
		{Name: "mygo", Description: "MyGo 框架开发：原生 UI、窗口、菜单、插件与打包。", Path: "/Users/example/JAgent/.agents/skills/mygo/SKILL.md"},
		{Name: "mygo-maintenance", Description: "MyGo 项目维护与升级检查。", Path: "/Users/example/JAgent/.agents/skills/mygo-maintenance/SKILL.md"},
	}
	a.Instructions = []InstructionFile{{Path: "/Users/example/JAgent/AGENTS.md", Text: "项目规则"}}
	a.OpenSettingsTab(settingsSkills)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-skills.png")
}

func TestVisualWorkspaceSettings(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.OpenSettingsTab(settingsWorkspace)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-workspace.png")
}

// TestVisualPanels captures the right rail, the project page and the
// terminal's error chrome, none of which need a live shell.
func TestVisualPanels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// 截图用仓库里的真实文件，右栏才会同时有树、标签与代码。
	source := filepath.Join(repoRoot(t), "internal", "app", "right_rail.go")

	explorer := NewApp()
	explorer.WorkspaceRoot = repoRoot(t)
	explorer.OpenRailTab(RailTabFiles)
	explorer.OpenRailFile(source)
	et := ui.NewTester(func(c *ui.Context) { view(explorer, c) }, WindowWidth, WindowHeight)
	et.SetDark(true)
	et.Advance(300 * time.Millisecond)
	et.Frame()
	saveShot(t, et, "/tmp/jagent-explorer-dark.png")

	narrow := NewApp()
	narrow.WorkspaceRoot = repoRoot(t)
	narrow.OpenRailTab(RailTabFiles)
	narrow.OpenRailFile(source)
	nt := ui.NewTester(func(c *ui.Context) { view(narrow, c) }, MinWindowWidth, MinWindowHeight)
	nt.SetDark(true)
	nt.Advance(300 * time.Millisecond)
	nt.Frame()
	saveShot(t, nt, "/tmp/jagent-explorer-narrow.png")

	// 多个标签并存：文件、第二个文件与终端。
	multi := NewApp()
	multi.WorkspaceRoot = repoRoot(t)
	multi.OpenRailTab(RailTabFiles)
	multi.OpenRailFile(source)
	multi.OpenRailTab(RailTabFiles)
	multi.OpenRailFile(filepath.Join(repoRoot(t), "internal", "app", "rail_file.go"))
	multi.OpenRailTab(RailTabTerminal)
	multi.ActivateRailTab(1)
	mt := ui.NewTester(func(c *ui.Context) { view(multi, c) }, WindowWidth, WindowHeight)
	mt.SetDark(true)
	mt.Advance(300 * time.Millisecond)
	mt.Frame()
	saveShot(t, mt, "/tmp/jagent-right-tabs.png")

	chooser := NewApp()
	chooser.OpenRailTab(RailTabChooser)
	ct := ui.NewTester(func(c *ui.Context) { view(chooser, c) }, WindowWidth, WindowHeight)
	ct.SetDark(true)
	ct.Advance(300 * time.Millisecond)
	ct.Frame()
	saveShot(t, ct, "/tmp/jagent-right-rail.png")

	chooserNarrow := NewApp()
	chooserNarrow.OpenRailTab(RailTabChooser)
	cnt := ui.NewTester(func(c *ui.Context) { view(chooserNarrow, c) }, MinWindowWidth, MinWindowHeight)
	cnt.SetDark(true)
	cnt.Advance(300 * time.Millisecond)
	cnt.Frame()
	saveShot(t, cnt, "/tmp/jagent-right-rail-narrow.png")

	// Markdown 预览。
	readme := NewApp()
	readme.WorkspaceRoot = repoRoot(t)
	readme.Appearance = kit.AppearanceLight
	readme.OpenRailTab(RailTabFiles)
	readme.OpenRailFile(filepath.Join(repoRoot(t), "README.md"))
	rt := ui.NewTester(func(c *ui.Context) { view(readme, c) }, WindowWidth, WindowHeight)
	rt.SetDark(false)
	rt.Advance(300 * time.Millisecond)
	rt.Frame()
	saveShot(t, rt, "/tmp/jagent-right-markdown.png")

	railTerm := NewApp()
	railTerm.OpenRailTab(RailTabTerminal)
	railTerm.RailTabs[0].Term.Err = "缺少 libghostty-vt"
	rtm := ui.NewTester(func(c *ui.Context) { view(railTerm, c) }, WindowWidth, WindowHeight)
	rtm.SetDark(true)
	rtm.Advance(300 * time.Millisecond)
	rtm.Frame()
	saveShot(t, rtm, "/tmp/jagent-right-terminal.png")

	// 差异：内容区直接是差异，路径栏右侧有「查看源码」与打开控件。
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(data), "func (a *App) OpenRail() {",
		"func (a *App)  OpenRail() {", 1)
	diff := NewApp()
	diff.WorkspaceRoot = repoRoot(t)
	diff.OpenRailTab(RailTabFiles)
	diff.OpenRailFileAt(source, old, string(data))
	dt := ui.NewTester(func(c *ui.Context) { view(diff, c) }, WindowWidth, WindowHeight)
	dt.SetDark(true)
	dt.Advance(300 * time.Millisecond)
	dt.Frame()
	saveShot(t, dt, "/tmp/jagent-right-diff.png")
	click(t, dt, "查看源码")
	dt.Frame()
	saveShot(t, dt, "/tmp/jagent-right-source.png")

	root := t.TempDir()
	other := "/Users/example/另一个项目"
	store := openTestStore(t)
	alphaProject, err := store.CreateProject("JAgent", root)
	if err != nil {
		t.Fatal(err)
	}
	otherProject, err := store.CreateProject("另一个项目", other)
	if err != nil {
		t.Fatal(err)
	}
	alpha := storeThreadIn(t, store, root, alphaProject.ID, "侧栏里的项目会话")
	storeThreadIn(t, store, other, otherProject.ID, "另一个项目里的会话")
	loose := storeThread(t, store, root, "不归属项目的对话")

	tree := NewApp()
	tree.ChatStore = store
	tree.Chat = alpha
	tree.WorkspaceRoot = root
	tree.Chat.Workspace = root
	tree.ProjectsDirty = true
	tt := ui.NewTester(func(c *ui.Context) { view(tree, c) }, WindowWidth, WindowHeight)
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-sidebar-tree.png")

	projects := NewApp()
	projects.ChatStore = store
	projects.Chat = alpha
	projects.WorkspaceRoot = root
	projects.Chat.Workspace = root
	projects.Section = SidebarProject
	projects.ProjectsDirty = true
	projects.ProjectsOpen[root] = true
	projects.ProjectsOpen[other] = true
	pt := ui.NewTester(func(c *ui.Context) { view(projects, c) }, WindowWidth, WindowHeight)
	pt.SetDark(true)
	pt.Frame()
	saveShot(t, pt, "/tmp/jagent-projects.png")

	if err := store.SetConversationArchived(loose.ID, true); err != nil {
		t.Fatal(err)
	}
	archived := NewApp()
	archived.ChatStore = store
	archived.ProjectsDirty = true
	archived.OpenSettingsTab(settingsArchived)
	archived.ArchivedDirty = true
	at := ui.NewTester(func(c *ui.Context) { view(archived, c) }, WindowWidth, WindowHeight)
	at.SetDark(true)
	at.Frame()
	saveShot(t, at, "/tmp/jagent-archived.png")

	term := NewApp()
	term.Term.Err = "缺少 libghostty-vt"
	term.TermOpen = true
	tt = ui.NewTester(func(c *ui.Context) { view(term, c) }, WindowWidth, WindowHeight)
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-terminal-error.png")
}

// TestVisualSubagentCard 展示 task 卡片在运行中、等待批准、已完成三态，以及
// 汇报回到主会话后的样子。
func TestVisualSubagentCard(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.Chat.Add(chatUser, "帮我调研一下 agent 循环", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.SetWorkOpen(0, true)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "call_1", Name: "task", Arguments: `{"description":"核对 agent 循环","prompt":"看看 runExchange","agent":"explore"}`,
			Result: "子代理 explore 已启动。", Status: toolDone, StreamIndex: 0, ChildID: "child-1",
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "call_2", Name: "task", Arguments: `{"description":"改名并跑测试","prompt":"把 Y 里的函数改名","agent":"general"}`,
			Result: "子代理 general 已启动。", Status: toolDone, StreamIndex: 1, ChildID: "child-2",
		}},
	}
	m.Aggregate()

	a.Subagents["child-1"] = &Subagent{
		ConvID: "child-1", Name: "explore", Task: "核对 agent 循环",
		Status: app.SubagentRunning, Step: "正在读取 agent.go",
	}
	a.Subagents["child-2"] = &Subagent{
		ConvID: "child-2", Name: "general", Task: "改名并跑测试",
		Status: app.SubagentWaiting, Step: "等待批准：bash",
		Pending: &app.SubagentApproval{Round: 1, Index: 0, Tool: "bash", Risk: "执行命令", Detail: "运行命令"},
	}
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-subagent-card-v2.png")

	// 汇报回到主会话后的卡片。
	report := a.Chat.AddSourced(chatUser, "【子代理 explore 汇报】核对 agent 循环\n\n结论：循环在 runExchange 里。", chatDone, "agent")
	report.AgentName = "explore"
	report.AgentConvID = "child-1"
	if sub := a.Subagents["child-1"]; sub != nil {
		sub.Status = app.SubagentDone
		sub.Step = "已完成"
	}
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-subagent-report-v2.png")
}

// TestVisualSceneMesh 只截空会话的整窗背景，用来核对弥散底色：实色底上
// 三团焦点互相渗透，没有接缝、没有方形边界，也没有从一端到另一端的轴。
// 亮暗各一张，暗色下三团仍分得清冷暖。
func TestVisualSceneMesh(t *testing.T) {
	a, tt := newTester(t)
	a.Voice = visualVoice{}

	a.Appearance = kit.AppearanceLight
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-scene-mesh-light.png")

	a.Appearance = kit.AppearanceDark
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-scene-mesh-dark.png")
}
