//go:build visual

package app_test

import (
	"path/filepath"
	"testing"
	"time"

	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func TestVisualStates(t *testing.T) {
	a, tt := newTester(t)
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
	a := NewApp()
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
	latest.WorkOpen = false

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
	latest.WorkOpen = true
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
	reply.WorkOpen = true
	nt := ui.NewTester(func(c *ui.Context) { view(narrow, c) }, MinWindowWidth, MinWindowHeight)
	nt.SetDark(true)
	nt.Frame()
	saveShot(t, nt, "/tmp/jagent-chat-narrow.png")
}

func TestVisualCompletion(t *testing.T) {
	a := NewApp()
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.SetDark(true)
	tt.Frame()
	tt.Type("$")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-Completion.png")
}

func TestVisualNarrow(t *testing.T) {
	a := NewApp()
	a.PlanMode = true
	a.AddAttachmentPaths([]string{"README.md"})
	a.Doc.SetText(richtext.NewText("第一行\n第二行\n第三行\n第四行\n第五行\n第六行\n第七行\n第八行\n第九行\n第十行"))
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, MinWindowWidth, MinWindowHeight)
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-narrow.png")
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
// configured: the list, a provider, a model, and the fetched catalog.
func TestVisualProviderSettings(t *testing.T) {
	a := NewApp()
	a.Providers = []ProviderConfig{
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
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.SetDark(true)
	click(t, tt, "设置")
	click(t, tt, "模型")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-providers-list.png")

	click(t, tt, "OpenAI")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-provider-editor.png")

	click(t, tt, "GPT-5.2")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-provider-model.png")

	a.OpenProvider(0)
	a.OpenCatalog(0, []ModelConfig{
		{Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000, Efforts: defaultEfforts()},
		{Name: "GPT-5.2 mini", ID: "gpt-5.2-mini", Context: 200000, Output: 64000, Efforts: defaultEfforts()},
		{Name: "GPT-5.2 nano", ID: "gpt-5.2-nano", Context: 128000, Output: 32000, Efforts: defaultEfforts()},
		{Name: "text-embedding-3-large", ID: "text-embedding-3-large", Efforts: defaultEfforts()},
	})
	a.ConfigCatalog[2].Picked = true
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-provider-catalog.png")

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, "选择模型")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-provider-model-menu.png")
}

func TestVisualToolCards(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.Chat.Add(chatUser, "读一下 README，再跑个命令", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Thinking = "先读再跑。"
	m.WorkOpen = true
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
	m.WorkOpen = true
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
	a.Section = 2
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
	explorer := NewApp()
	explorer.ExplorerOpen = true
	explorer.RightView = RightViewFiles
	et := ui.NewTester(func(c *ui.Context) { view(explorer, c) }, WindowWidth, WindowHeight)
	et.SetDark(true)
	et.Frame()
	saveShot(t, et, "/tmp/jagent-explorer-dark.png")

	narrow := NewApp()
	narrow.ExplorerOpen = true
	narrow.RightView = RightViewFiles
	nt := ui.NewTester(func(c *ui.Context) { view(narrow, c) }, MinWindowWidth, MinWindowHeight)
	nt.SetDark(true)
	nt.Frame()
	saveShot(t, nt, "/tmp/jagent-explorer-narrow.png")

	chooser := NewApp()
	chooser.ExplorerOpen = true
	ct := ui.NewTester(func(c *ui.Context) { view(chooser, c) }, WindowWidth, WindowHeight)
	ct.SetDark(true)
	ct.Frame()
	saveShot(t, ct, "/tmp/jagent-right-rail.png")

	chooserNarrow := NewApp()
	chooserNarrow.ExplorerOpen = true
	cnt := ui.NewTester(func(c *ui.Context) { view(chooserNarrow, c) }, MinWindowWidth, MinWindowHeight)
	cnt.SetDark(true)
	cnt.Frame()
	saveShot(t, cnt, "/tmp/jagent-right-rail-narrow.png")

	railTerm := NewApp()
	railTerm.ExplorerOpen = true
	railTerm.RightView = RightViewTerminal
	railTerm.RailTerm.Err = "缺少 libghostty-vt"
	rt := ui.NewTester(func(c *ui.Context) { view(railTerm, c) }, WindowWidth, WindowHeight)
	rt.SetDark(true)
	rt.Frame()
	saveShot(t, rt, "/tmp/jagent-right-terminal.png")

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
	projects.Section = 1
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
	m.WorkOpen = true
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
