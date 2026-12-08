package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSidebarNewChat(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("你好")
	a.planMode = true
	a.addAttachmentPaths([]string{"README.md"})
	tt.Frame()

	click(t, tt, "新对话")
	if got := a.doc.Text().PlainText(); got != "" {
		t.Fatalf("draft %q", got)
	}
	if a.planMode {
		t.Fatal("plan mode survived the new chat")
	}
	if len(a.attachments) != 0 {
		t.Fatalf("attachments %d", len(a.attachments))
	}
	if a.section != 0 {
		t.Fatalf("section %d", a.section)
	}
}

func TestSidebarNav(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "项目")
	if a.section != 1 {
		t.Fatalf("section %d", a.section)
	}
	click(t, tt, "技能")
	if a.section != 2 {
		t.Fatalf("section %d", a.section)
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
	if !a.sidebarCollapsed {
		t.Fatal("sidebar stayed open")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if tt.HasText("新对话") {
		t.Fatalf("rail survived the collapse: %q", tt.Texts())
	}
	if !tt.HasText("展开侧边栏") {
		t.Fatalf("no way back: %q", tt.Texts())
	}

	click(t, tt, "展开侧边栏")
	if a.sidebarCollapsed {
		t.Fatal("sidebar stayed collapsed")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("新对话") {
		t.Fatalf("rail did not come back: %q", tt.Texts())
	}
}

func TestSidebarChatSectionCollapses(t *testing.T) {
	a, _, _, _ := projectApp(t)
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()
	if !tt.HasText("散会话") {
		t.Fatalf("loose chat missing: %q", tt.Texts())
	}
	click(t, tt, "对话")
	tt.Frame()
	if a.chatsExpanded {
		t.Fatal("chat section stayed open")
	}
	if tt.HasText("散会话") {
		t.Fatalf("loose chat survived collapse: %q", tt.Texts())
	}
	click(t, tt, "对话")
	tt.Frame()
	if !tt.HasText("散会话") {
		t.Fatalf("loose chat did not come back: %q", tt.Texts())
	}
}

// TestSidebarProjectRowCountToggles 检查项目行的会话数也在折叠热区里：
// 点击它应该收起项目，而不是被当成独立文字吞掉。
func TestSidebarProjectRowCountToggles(t *testing.T) {
	a, _, project, _ := projectApp(t)
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()
	click(t, tt, "1")
	tt.Frame()
	if a.projectsOpen[project.Root] {
		t.Fatal("project stayed open")
	}
	if tt.HasText("项目会话") {
		t.Fatalf("conversation survived collapse: %q", tt.Texts())
	}
}

func TestSidebarProjectSectionCollapses(t *testing.T) {
	a, _, project, _ := projectApp(t)
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()
	if !tt.HasText("新建项目") {
		t.Fatalf("no new project button: %q", tt.Texts())
	}
	if !tt.HasText(project.Name) {
		t.Fatalf("project missing: %q", tt.Texts())
	}
	click(t, tt, "项目")
	tt.Frame()
	if a.projectsExpanded {
		t.Fatal("project section stayed open")
	}
	if a.section != 1 {
		t.Fatalf("section %d", a.section)
	}
}

func TestSidebarContextMenuBranch(t *testing.T) {
	a, _, _, loose := projectApp(t)
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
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
	if a.chat.ID == loose.ID || a.chat.Title != "散会话（分支）" {
		t.Fatalf("branch chat=%s title=%q", a.chat.ID, a.chat.Title)
	}
}

func TestRenameDialogSaves(t *testing.T) {
	a, store, _, loose := projectApp(t)
	a.openConversation(loose.ID)
	list, err := store.ListConversations()
	if err != nil {
		t.Fatal(err)
	}
	var summary conversationSummary
	for _, conv := range list {
		if conv.ID == loose.ID {
			summary = conv
		}
	}
	a.beginRename(summary)
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()
	if !tt.HasText("重命名会话") {
		t.Fatalf("rename dialog missing: %q", tt.Texts())
	}
	a.renameText = "改名之后"
	tt.Frame()
	click(t, tt, "保存")
	tt.Frame()
	if a.renameOpen || a.chat.Title != "改名之后" {
		t.Fatalf("rename open=%v title=%q", a.renameOpen, a.chat.Title)
	}
}

func TestDeleteDialogRemovesConversation(t *testing.T) {
	a, store, _, loose := projectApp(t)
	a.beginDeleteConversation(conversationSummary{ID: loose.ID, Title: "散会话"})
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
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
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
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
