package app_test

import (
	"os"
	"path/filepath"
	"testing"
)

// TestChatWorkspacePath 验证沙箱路径的形状：~/.jagent/workspaces/chat-<UUID>，
// 会话没有标识或家目录取不到时为空。
func TestChatWorkspacePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	id := "11111111-2222-3333-4444-555555555555"
	want := filepath.Join(home, ".jagent", "workspaces", "chat-"+id)
	if got := ChatWorkspace(id); got != want {
		t.Fatalf("path %q, want %q", got, want)
	}
	if got := ChatWorkspace(""); got != "" {
		t.Fatalf("empty id gave %q", got)
	}
}

// TestNewChatUsesSandbox 验证聊天选项卡下新会话落在自己的沙箱里，而项目选项卡
// 下落在项目文件夹。
func TestNewChatUsesSandbox(t *testing.T) {
	a, _, project, _ := projectApp(t)
	// 先站在项目目录里，模拟「刚从项目会话切过来」。
	a.SetWorkspace(project.Root, false)
	a.Section = SidebarChat
	a.NewChat()

	want := ChatWorkspace(a.Chat.ID)
	if want == "" {
		t.Fatal("sandbox path empty")
	}
	if a.WorkspaceRoot != want || a.Chat.Workspace != want {
		t.Fatalf("chat workspace root=%q chat=%q want %q", a.WorkspaceRoot, a.Chat.Workspace, want)
	}
	if a.Chat.ProjectID != "" {
		t.Fatalf("sandbox chat joined project %q", a.Chat.ProjectID)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Fatalf("sandbox not created: %v", err)
	}
	// 不该借用项目目录。
	if a.WorkspaceRoot == project.Root {
		t.Fatal("chat chat reused the project folder")
	}

	// 项目选项卡下仍然落在项目里。
	a.Section = SidebarProject
	a.NewChat()
	if a.Chat.ProjectID != project.ID || a.WorkspaceRoot != project.Root {
		t.Fatalf("project chat project=%q root=%q", a.Chat.ProjectID, a.WorkspaceRoot)
	}
}

// TestSetWorkspaceKeepsChatLoose 验证聊天选项卡下切到项目目录不会把会话挂回
// 项目，沙箱目录同样不归入项目。
func TestSetWorkspaceKeepsChatLoose(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.Section = SidebarChat
	a.NewChat()
	if a.Chat.ProjectID != "" {
		t.Fatalf("setup project %q", a.Chat.ProjectID)
	}
	a.SetWorkspace(project.Root, false)
	if a.Chat.ProjectID != "" {
		t.Fatalf("chat tab chat joined project %q after a folder switch", a.Chat.ProjectID)
	}
}

// TestMoveOutOfProjectToSandbox 验证脱离项目时工作区一起挪到沙箱。
func TestMoveOutOfProjectToSandbox(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.SelectSidebarTab(SidebarProject)
	if a.Chat.ProjectID != project.ID {
		t.Fatalf("setup project %q", a.Chat.ProjectID)
	}
	a.MoveOutOfProject()
	want := ChatWorkspace(a.Chat.ID)
	if a.Chat.ProjectID != "" {
		t.Fatalf("project survived %q", a.Chat.ProjectID)
	}
	if a.WorkspaceRoot != want {
		t.Fatalf("workspace %q, want sandbox %q", a.WorkspaceRoot, want)
	}
}

// TestMigrateChatWorkspaces 验证旧聊天会话被挪进沙箱、项目会话不受影响，且
// 重复执行不再改动。
func TestMigrateChatWorkspaces(t *testing.T) {
	a, store, project, loose := projectApp(t)
	// 造一条旧的聊天会话：不归属项目，工作区是项目目录。
	old := storeThreadIn(t, store, project.Root, "", "旧聊天会话")
	if err := store.UpdateProject(old.ID, ""); err != nil {
		t.Fatal(err)
	}
	a.ProjectsDirty = true
	a.LoadProjects()

	a.MigrateChatWorkspaces()

	loaded, err := store.ConversationByID(old.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := ChatWorkspace(old.ID)
	if loaded.Workspace != want {
		t.Fatalf("migrated workspace %q, want %q", loaded.Workspace, want)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Fatalf("sandbox not created: %v", err)
	}

	// 项目会话的工作区不该被改。
	projChat, err := store.ConversationByID(project.Conversations[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if projChat.Workspace != project.Root {
		t.Fatalf("project chat workspace moved to %q", projChat.Workspace)
	}
	// 散会话（loose）同样进了沙箱。
	looseRow, err := store.ConversationByID(loose.ID)
	if err != nil {
		t.Fatal(err)
	}
	if looseRow.Workspace != ChatWorkspace(loose.ID) {
		t.Fatalf("loose chat workspace %q", looseRow.Workspace)
	}

	// 再跑一次：不应再产生改动。
	before := loaded.Workspace
	a.MigrateChatWorkspaces()
	again, err := store.ConversationByID(old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Workspace != before {
		t.Fatalf("second migration moved %q -> %q", before, again.Workspace)
	}
}
