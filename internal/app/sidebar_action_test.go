package app_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"jagent/internal/app"
)

// TestSidebarActionKeepsChatTab 是一处回归：聊天选项卡下点「发起聊天」，新会
// 话必须落在聊天页自己的沙箱里，选项卡不能跳到项目。
//
// 曾经的实现是「先试 NewChatProject、失败再 NewChat」，而 NewChatProject 会
// 在会话没有归属时兜底选最近一次会话所在的项目，于是只要库里有项目，点「发
// 起聊天」就会开一条项目会话并把选项卡切到项目。
func TestSidebarActionKeepsChatTab(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.Section = app.SidebarChat
	a.Chat.ProjectID = ""
	a.WorkspaceRoot = t.TempDir()

	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	click(t, tt, "发起聊天")
	tt.Frame()

	if a.Section != app.SidebarChat {
		t.Fatalf("聊天选项卡下发起聊天后 section=%d，期望 %d", a.Section, app.SidebarChat)
	}
	if a.Chat.ProjectID != "" {
		t.Fatalf("聊天选项卡下发起聊天后会话仍有项目归属 %q（项目 %q）", a.Chat.ProjectID, project.ID)
	}
}

// TestSidebarActionInProjectOpensOneConversation 验证项目选项卡下点「新建对
// 话」只开一条会话，且落在该项目里。
//
// 曾经的 NewChatProject 内部已经调了 NewProjectChat，侧栏按钮又调了一次，于
// 是点一次会连续开两条会话。ChatEpoch 只由 NewChat 递增，用它数「开了几条」
// 比数会话可靠——空会话不落库，从外部看不出被丢弃的那条。
func TestSidebarActionInProjectOpensOneConversation(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.Section = app.SidebarProject
	if !a.SetWorkspace(project.Root, true) {
		t.Fatal("切到项目目录失败")
	}

	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	before := a.ChatEpoch
	click(t, tt, "新建对话")
	tt.Frame()

	if got := a.ChatEpoch - before; got != 1 {
		t.Fatalf("点一次新建对话开了 %d 条会话，期望 1 条", got)
	}
	if a.Chat.ProjectID != project.ID {
		t.Fatalf("项目选项卡下新建对话后 projectID=%q，期望 %q", a.Chat.ProjectID, project.ID)
	}
	if a.Section != app.SidebarProject {
		t.Fatalf("项目选项卡下新建对话后 section=%d，期望 %d", a.Section, app.SidebarProject)
	}
}
