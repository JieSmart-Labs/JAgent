//go:build visual

package main

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func saveShot(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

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

	a.addAttachmentPaths([]string{"README.md", "resources/icon.png"})
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-attachments.png")

	a.planMode = true
	a.doc.SetText(richtext.NewText("为这次改动排个计划"))
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-plan.png")

	a2 := newApp()
	t2 := ui.NewTester(a2.view, windowWidth, windowHeight)
	click(t, t2, "权限设置")
	t2.Frame()
	saveShot(t, t2, "/tmp/jagent-permission.png")

	a3 := newApp()
	t3 := ui.NewTester(a3.view, windowWidth, windowHeight)
	t3.Type("/model")
	t3.Frame()
	saveShot(t, t3, "/tmp/jagent-model-args.png")

	a4 := newApp()
	t4 := ui.NewTester(a4.view, windowWidth, windowHeight)
	click(t, t4, "添加")
	t4.Frame()
	saveShot(t, t4, "/tmp/jagent-plus.png")

	a5 := newApp()
	a5.chat.Add(chatUser, "你好", chatDone)
	reply := a5.chat.Add(chatAssistant, "", chatStreaming)
	reply.Thinking = "先确认用户想聊什么，再给出简短回答。"
	reply.ThinkingOpen = true
	a5.busy, a5.stopping = true, true
	t5 := ui.NewTester(a5.view, windowWidth, windowHeight)
	t5.Frame()
	saveShot(t, t5, "/tmp/jagent-stopping.png")
}

// TestVisualChat shows the conversation: a user bubble with its actions,
// the model's reply as Markdown, and the thinking fold above it.
func TestVisualChat(t *testing.T) {
	a := newApp()
	a.chat.Add(chatUser, "帮我用 Go 写一个带毛玻璃的侧栏，可以收起。", chatDone)
	older := a.chat.Add(chatAssistant, "先检查窗口的最小宽度，再按断点设计侧栏。", chatDone)
	older.Thinking = "先确认窗口尺寸和侧栏收起后的布局，再决定断点。"
	a.chat.Add(chatUser, "再加一个对话页，用户消息用气泡，助手回复直接铺在页面上。", chatDone)
	latest := a.chat.Add(chatAssistant,
		"## 对话页\n\n- 用户消息靠右，气泡下放复制与编辑图标\n- 助手回复用 Markdown 直接铺开\n\n```go\nui.List(c, &app.chatList, len(app.chat.Messages), app.chatRow)\n```",
		chatDone)
	latest.Thinking = "消息列表与输入卡要放进同一列，列表跟随末尾，折叠切换时保持位置。"
	latest.ThinkingOpen = true

	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-chat-dark.png")

	a.appearance = appearanceLight
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-chat-light.png")

	click(t, tt, "编辑")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-chat-edit.png")

	narrow := newApp()
	narrow.chat.Add(chatUser, "窄窗口下气泡也不该撑破内容区。", chatDone)
	reply := narrow.chat.Add(chatAssistant,
		"气泡最大 560，助手内容与输入卡同宽，窄窗口时一起收缩。", chatDone)
	reply.Thinking = "先量可用宽度，再决定气泡上限。"
	reply.ThinkingOpen = true
	nt := ui.NewTester(narrow.view, minWindowWidth, minWindowHeight)
	nt.SetDark(true)
	nt.Frame()
	saveShot(t, nt, "/tmp/jagent-chat-narrow.png")
}

func TestVisualCompletion(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.SetDark(true)
	tt.Frame()
	tt.Type("$")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-completion.png")
}

func TestVisualNarrow(t *testing.T) {
	a := newApp()
	a.planMode = true
	a.addAttachmentPaths([]string{"README.md"})
	a.doc.SetText(richtext.NewText("第一行\n第二行\n第三行\n第四行\n第五行\n第六行\n第七行\n第八行\n第九行\n第十行"))
	tt := ui.NewTester(a.view, minWindowWidth, minWindowHeight)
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

	a2 := newApp()
	t2 := ui.NewTester(a2.view, windowWidth, windowHeight)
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

	a.appearance = appearanceLight
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-settings-light.png")

	a.settingsOpen = false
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
	a := newApp()
	a.providers = []providerConfig{
		{
			Name:     "OpenAI",
			ID:       "openai",
			Protocol: protocolOpenAIChat,
			BaseURL:  "https://api.openai.com/v1",
			APIKey:   "sk-test",
			Models: []modelConfig{
				{Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000, Efforts: []string{"低", "中", "高", "极高"}},
				{Name: "GPT-5.2 mini", ID: "gpt-5.2-mini", Context: 200000, Output: 64000, Efforts: []string{"低", "中", "高"}},
			},
		},
		{
			Name:     "Claude",
			ID:       "claude",
			Protocol: protocolAnthropicMessages,
			APIKey:   "",
			Models: []modelConfig{
				{Name: "Claude Opus 4.5", ID: "claude-opus-4-5", Context: 200000, Output: 64000, Efforts: []string{"简单", "中度", "深度"}},
			},
		},
	}
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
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

	a.openProvider(0)
	a.openCatalog(0, []modelConfig{
		{Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000, Efforts: defaultEfforts()},
		{Name: "GPT-5.2 mini", ID: "gpt-5.2-mini", Context: 200000, Output: 64000, Efforts: defaultEfforts()},
		{Name: "GPT-5.2 nano", ID: "gpt-5.2-nano", Context: 128000, Output: 32000, Efforts: defaultEfforts()},
		{Name: "text-embedding-3-large", ID: "text-embedding-3-large", Efforts: defaultEfforts()},
	})
	a.configCatalog[2].Picked = true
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
	a.chat.Add(chatUser, "读一下 README，再跑个命令", chatDone)
	m := a.chat.Add(chatAssistant, "", chatDone)
	m.Thinking = "先读再跑。"
	m.ThinkingOpen = true
	m.Parts = []chatPart{
		{Kind: partThinking, Round: 0, Text: "先读再跑。"},
		{Kind: partText, Round: 0, Text: "我先看看 README。"},
		{Kind: partTool, Round: 0, Tool: &toolCall{
			ID: "call_1", Name: "read_file", Arguments: `{"path":"README.md"}`,
			Result: "# JAgent\n\nMyGo 原生 UI 桌面应用。", Status: toolDone, StreamIndex: 0, Expanded: true,
		}},
		{Kind: partTool, Round: 0, Tool: &toolCall{
			ID: "call_2", Name: "bash", Arguments: `{"command":"git status"}`,
			Status: toolAwaiting, Approval: "执行命令", StreamIndex: 1,
		}},
	}
	m.Aggregate()
	a.pendingApprovals[toolApprovalKey(m.Key, 0, 1)] = make(chan approvalChoice, 1)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-tool-cards.png")
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-tool-cards-light.png")
}

func TestVisualMCPSettings(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.mcpServers = []mcpServerConfig{
		{Name: "everything", Enabled: true, Transport: "stdio", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-everything"}},
		{Name: "remote", Enabled: false, Transport: "http", URL: "https://example.com/mcp"},
		{Name: "empty", Enabled: true, Transport: "stdio"},
	}
	a.openSettingsTab(settingsMCP)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mcp-settings.png")
	click(t, tt, "everything")
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mcp-editor.png")
	a.mcpView = 1
	a.refreshMCPJSON(a.mcpServers[a.mcpEditor])
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mcp-json.png")
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mcp-json-light.png")
	a.mcpView = 0
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mcp-editor-light.png")
}

func TestVisualSkillsPage(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.skills = []skill{
		{Name: "mygo", Description: "MyGo 框架开发：原生 UI、窗口、菜单、插件与打包。", Path: "/Users/example/JAgent/.agents/skills/mygo/SKILL.md"},
		{Name: "mygo-maintenance", Description: "MyGo 项目维护与升级检查。", Path: "/Users/example/JAgent/.agents/skills/mygo-maintenance/SKILL.md"},
	}
	a.instructions = []instructionFile{{Path: "/Users/example/JAgent/AGENTS.md", Text: "项目规则"}}
	a.section = 2
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-skills.png")
}

func TestVisualWorkspaceSettings(t *testing.T) {
	a, tt := newTester(t)
	tt.SetDark(true)
	a.openSettingsTab(settingsWorkspace)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-workspace.png")
}

// TestVisualPanels captures the right rail, the project page and the
// terminal's error chrome, none of which need a live shell.
func TestVisualPanels(t *testing.T) {
	explorer := newApp()
	explorer.explorerOpen = true
	explorer.rightView = rightViewFiles
	et := ui.NewTester(explorer.view, windowWidth, windowHeight)
	et.SetDark(true)
	et.Frame()
	saveShot(t, et, "/tmp/jagent-explorer-dark.png")

	narrow := newApp()
	narrow.explorerOpen = true
	narrow.rightView = rightViewFiles
	nt := ui.NewTester(narrow.view, minWindowWidth, minWindowHeight)
	nt.SetDark(true)
	nt.Frame()
	saveShot(t, nt, "/tmp/jagent-explorer-narrow.png")

	chooser := newApp()
	chooser.explorerOpen = true
	ct := ui.NewTester(chooser.view, windowWidth, windowHeight)
	ct.SetDark(true)
	ct.Frame()
	saveShot(t, ct, "/tmp/jagent-right-rail.png")

	chooserNarrow := newApp()
	chooserNarrow.explorerOpen = true
	cnt := ui.NewTester(chooserNarrow.view, minWindowWidth, minWindowHeight)
	cnt.SetDark(true)
	cnt.Frame()
	saveShot(t, cnt, "/tmp/jagent-right-rail-narrow.png")

	railTerm := newApp()
	railTerm.explorerOpen = true
	railTerm.rightView = rightViewTerminal
	railTerm.railTerm.err = "缺少 libghostty-vt"
	rt := ui.NewTester(railTerm.view, windowWidth, windowHeight)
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

	tree := newApp()
	tree.chatStore = store
	tree.chat = alpha
	tree.workspaceRoot = root
	tree.chat.Workspace = root
	tree.projectsDirty = true
	tt := ui.NewTester(tree.view, windowWidth, windowHeight)
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-sidebar-tree.png")

	projects := newApp()
	projects.chatStore = store
	projects.chat = alpha
	projects.workspaceRoot = root
	projects.chat.Workspace = root
	projects.section = 1
	projects.projectsDirty = true
	projects.projectsOpen[root] = true
	projects.projectsOpen[other] = true
	pt := ui.NewTester(projects.view, windowWidth, windowHeight)
	pt.SetDark(true)
	pt.Frame()
	saveShot(t, pt, "/tmp/jagent-projects.png")

	if err := store.SetConversationArchived(loose.ID, true); err != nil {
		t.Fatal(err)
	}
	archived := newApp()
	archived.chatStore = store
	archived.projectsDirty = true
	archived.openSettingsTab(settingsArchived)
	archived.archivedDirty = true
	at := ui.NewTester(archived.view, windowWidth, windowHeight)
	at.SetDark(true)
	at.Frame()
	saveShot(t, at, "/tmp/jagent-archived.png")

	term := newApp()
	term.term.err = "缺少 libghostty-vt"
	term.termOpen = true
	tt = ui.NewTester(term.view, windowWidth, windowHeight)
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-terminal-error.png")
}
