package app_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSidebarNewChat(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("你好")
	a.PlanMode = true
	a.AddAttachmentPaths([]string{filepath.Join(repoRoot(t), "README.md")})
	tt.Frame()

	click(t, tt, "发起聊天")
	if got := a.Doc.Text().PlainText(); got != "" {
		t.Fatalf("draft %q", got)
	}
	if a.PlanMode {
		t.Fatal("plan mode survived the new chat")
	}
	if len(a.Attachments) != 0 {
		t.Fatalf("attachments %d", len(a.Attachments))
	}
	if a.Section != SidebarChat {
		t.Fatalf("section %d", a.Section)
	}
}

// TestSidebarTabs 检查顶部选项卡：点「项目」切到项目列表，点「聊天」切回对话，
// 空会话的项目归属跟着变。
func TestSidebarTabs(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "项目")
	if a.Section != SidebarProject {
		t.Fatalf("section %d", a.Section)
	}
	click(t, tt, "聊天")
	if a.Section != SidebarChat {
		t.Fatalf("section %d", a.Section)
	}
}

func TestSidebarToggle(t *testing.T) {
	a, tt := newTester(t)
	tt.SetTitleBar(ui.TitleBar{Height: 38, Left: 74, Bottom: 34})
	tt.Frame()
	r, ok := tt.Find("收起侧边栏")
	if !ok {
		t.Fatalf("no toggle: texts %q", tt.Texts())
	}
	if r.X < 82 || r.X+r.W > 108 || r.Y < 0 || r.Y+r.H > 38 {
		t.Fatalf("toggle at %v, outside the title bar", r)
	}

	click(t, tt, "收起侧边栏")
	if !a.SidebarCollapsed {
		t.Fatal("sidebar stayed open")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if tt.HasText("发起聊天") {
		t.Fatalf("rail survived the collapse: %q", tt.Texts())
	}
	if !tt.HasText("展开侧边栏") {
		t.Fatalf("no way back: %q", tt.Texts())
	}

	click(t, tt, "展开侧边栏")
	if a.SidebarCollapsed {
		t.Fatal("sidebar stayed collapsed")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("发起聊天") {
		t.Fatalf("rail did not come back: %q", tt.Texts())
	}
}

// TestSidebarChatListAlwaysFlat 检查「聊天」选项卡下会话平铺一列：没有分区
// 标题可以折叠，散会话一直在。
func TestSidebarChatListAlwaysFlat(t *testing.T) {
	a, _, _, _ := projectApp(t)
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	if !tt.HasText("散会话") {
		t.Fatalf("loose chat missing: %q", tt.Texts())
	}
	if a.Section != SidebarChat {
		t.Fatalf("section %d", a.Section)
	}
}

// TestSidebarProjectRowCountToggles 检查项目行的会话数也在折叠热区里：
// 点击它应该收起项目，而不是被当成独立文字吞掉。
func TestSidebarProjectRowCountToggles(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.Section = SidebarProject
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	click(t, tt, "1")
	tt.Frame()
	if a.ProjectsOpen[project.Root] {
		t.Fatal("project stayed open")
	}
	if tt.HasText("项目会话") {
		t.Fatalf("Conversation survived collapse: %q", tt.Texts())
	}
}

// TestSidebarProjectListShowsProjects 检查「项目」选项卡下每个项目一个可折叠
// 行，并带「新建项目」入口。
func TestSidebarProjectListShowsProjects(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.Section = SidebarProject
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	if !tt.HasText("新建项目") {
		t.Fatalf("no new project entry: %q", tt.Texts())
	}
	if !tt.HasText(project.Name) {
		t.Fatalf("project missing: %q", tt.Texts())
	}
}

func TestSidebarContextMenuBranch(t *testing.T) {
	a, _, _, loose := projectApp(t)
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	if err := tt.RightClick("散会话"); err != nil {
		t.Fatalf("right click: %v", err)
	}
	tt.Frame()
	if !tt.HasText("创建分支") {
		t.Fatalf("no context menu: %q", tt.Texts())
	}
	click(t, tt, "创建分支")
	tt.Frame()
	if a.Chat.ID == loose.ID || a.Chat.Title != "散会话（分支）" {
		t.Fatalf("branch chat=%s title=%q", a.Chat.ID, a.Chat.Title)
	}
}

func TestRenameDialogSaves(t *testing.T) {
	a, store, _, loose := projectApp(t)
	a.OpenConversation(loose.ID)
	list, err := store.ListConversations()
	if err != nil {
		t.Fatal(err)
	}
	var summary ConversationSummary
	for _, conv := range list {
		if conv.ID == loose.ID {
			summary = conv
		}
	}
	a.BeginRename(summary)
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	if !tt.HasText("重命名会话") {
		t.Fatalf("rename dialog missing: %q", tt.Texts())
	}
	a.RenameText = "改名之后"
	tt.Frame()
	click(t, tt, "保存")
	tt.Frame()
	if a.RenameOpen || a.Chat.Title != "改名之后" {
		t.Fatalf("rename open=%v title=%q", a.RenameOpen, a.Chat.Title)
	}
}

func TestDeleteDialogRemovesConversation(t *testing.T) {
	a, store, _, loose := projectApp(t)
	a.BeginDeleteConversation(ConversationSummary{ID: loose.ID, Title: "散会话"})
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	if !tt.HasText("删除会话？") {
		t.Fatalf("confirm dialog missing: %q", tt.Texts())
	}
	click(t, tt, "删除")
	tt.Frame()
	if loaded, err := store.ConversationByID(loose.ID); err != nil || loaded != nil {
		t.Fatalf("chat survived %+v err %v", loaded, err)
	}
}

func TestSidebarContextMenuDeleteProject(t *testing.T) {
	a, store, project, _ := projectApp(t)
	a.Section = SidebarProject
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	if err := tt.RightClick(project.Name); err != nil {
		t.Fatalf("right click: %v", err)
	}
	tt.Frame()
	if !tt.HasText("删除项目…") {
		t.Fatalf("no project menu: %q", tt.Texts())
	}
	click(t, tt, "删除项目…")
	tt.Frame()
	if !tt.HasText("删除项目？") {
		t.Fatalf("no confirm dialog: %q", tt.Texts())
	}
	click(t, tt, "删除")
	tt.Frame()
	if loaded, err := store.ProjectByID(project.ID); err != nil || loaded != nil {
		t.Fatalf("project survived %+v err %v", loaded, err)
	}
}

// TestSelectSidebarTabMovesEmptyChat 验证切选项卡时空会话的项目归属跟着变：
// 切到项目进入最近一次会话所在项目，切回聊天脱离项目；已有消息的会话不动。
func TestSelectSidebarTabMovesEmptyChat(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.SelectSidebarTab(SidebarProject)
	if a.Section != SidebarProject || a.Chat.ProjectID != project.ID {
		t.Fatalf("section=%d project=%q", a.Section, a.Chat.ProjectID)
	}
	a.SelectSidebarTab(SidebarChat)
	if a.Section != SidebarChat || a.Chat.ProjectID != "" {
		t.Fatalf("section=%d project=%q", a.Section, a.Chat.ProjectID)
	}

	// 已有消息的会话只换列表，不改归属。
	a.SelectSidebarTab(SidebarProject)
	a.Chat.Add(chatUser, "说点什么", chatDone)
	a.SelectSidebarTab(SidebarChat)
	if a.Section != SidebarChat {
		t.Fatalf("section %d", a.Section)
	}
	if a.Chat.ProjectID != project.ID {
		t.Fatalf("a started chat lost its project: %q", a.Chat.ProjectID)
	}
}

// TestOpenConversationSyncsTab 验证打开项目会话时选项卡对到项目，打开散会话
// 时回到聊天。
func TestOpenConversationSyncsTab(t *testing.T) {
	a, _, project, loose := projectApp(t)
	a.OpenConversation(loose.ID)
	if a.Section != SidebarChat {
		t.Fatalf("loose chat section %d", a.Section)
	}
	a.OpenConversation(project.Conversations[0].ID)
	if a.Section != SidebarProject {
		t.Fatalf("project chat section %d", a.Section)
	}
}

// TestProjectChipClearsProject 验证胶囊里选「不选择项目」会让会话脱离项目并
// 把选项卡切回聊天。
func TestProjectChipClearsProject(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.SelectSidebarTab(SidebarProject)
	if a.Chat.ProjectID != project.ID {
		t.Fatalf("setup project %q", a.Chat.ProjectID)
	}
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	click(t, tt, "所属项目")
	tt.Frame()
	click(t, tt, "不选择项目")
	tt.Frame()
	if a.Chat.ProjectID != "" {
		t.Fatalf("project survived: %q", a.Chat.ProjectID)
	}
	if a.Section != SidebarChat {
		t.Fatalf("section %d", a.Section)
	}
}

// TestSidebarSearchFiltersLists 验证搜索框按标题过滤当前列表：聊天选项卡只留
// 匹配的散会话，项目选项卡只留有匹配会话的项目且只列匹配项；清空后恢复。
func TestSidebarSearchFiltersLists(t *testing.T) {
	a, _, project, loose := projectApp(t)
	if len(a.ChatConversations) != 1 || a.ChatConversations[0].ID != loose.ID {
		t.Fatalf("setup loose list %+v", a.ChatConversations)
	}

	a.SidebarQuery = "散会话"
	if shown := a.ChatListShown(); len(shown) != 1 || shown[0].ID != loose.ID {
		t.Fatalf("chat list with a matching query: %+v", shown)
	}
	a.SidebarQuery = "项目会话"
	if shown := a.ChatListShown(); len(shown) != 0 {
		t.Fatalf("chat list kept a non-matching chat: %+v", shown)
	}
	// 项目选项卡：会话匹配时项目保留，只剩匹配的那条。
	groups := a.ProjectListShown()
	if len(groups) != 1 || len(groups[0].Conversations) != 1 {
		t.Fatalf("project list with a matching query: %+v", groups)
	}
	a.SidebarQuery = "不存在的标题"
	if groups := a.ProjectListShown(); len(groups) != 0 {
		t.Fatalf("project list kept groups without matches: %+v", groups)
	}

	// 空查询恢复全部，并保持原项目数为 1。
	a.SidebarQuery = ""
	if groups := a.ProjectListShown(); len(groups) != len(a.Projects) || len(groups[0].Conversations) != 1 {
		t.Fatalf("project list after clearing: %+v", groups)
	}
	if shown := a.ChatListShown(); len(shown) != 1 {
		t.Fatalf("chat list after clearing: %+v", shown)
	}
	_ = project
}
