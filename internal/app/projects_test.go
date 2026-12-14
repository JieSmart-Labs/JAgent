package app_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// storeThread writes one finished exchange under a folder, without a project.
func storeThread(t *testing.T, store *ChatStore, workspace, text string) *Conversation {
	return storeThreadIn(t, store, workspace, "", text)
}

// storeThreadIn writes one finished exchange into a folder and project.
func storeThreadIn(t *testing.T, store *ChatStore, workspace, projectID, text string) *Conversation {
	t.Helper()
	conv := NewConversation()
	conv.Workspace = workspace
	conv.ProjectID = projectID
	if err := store.AppendExchange(conv,
		storeMessage(1, chatUser, text, chatDone),
		storeMessage(2, chatAssistant, "回复", chatDone)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	return conv
}

// projectApp 准备一个带项目和散会话的测试应用。
func projectApp(t *testing.T) (*App, *ChatStore, ProjectGroup, *Conversation) {
	t.Helper()
	// NewApp 构造期会按 HOME 扫描插件、技能与子代理，先隔离到临时目录。
	t.Setenv("HOME", t.TempDir())
	projectDir, looseDir := t.TempDir(), t.TempDir()
	store := openTestStore(t)
	project, err := store.CreateProject("测试项目", projectDir)
	if err != nil {
		t.Fatal(err)
	}
	storeThreadIn(t, store, projectDir, project.ID, "项目会话")
	loose := storeThread(t, store, looseDir, "散会话")

	a := NewApp()
	a.ChatStore = store
	a.WorkspaceRoot = looseDir
	a.Chat.Workspace = looseDir
	a.ProjectsDirty = true
	a.ProjectsOpen[projectDir] = true
	a.LoadProjects()
	if len(a.Projects) != 1 {
		t.Fatalf("projects %+v", a.Projects)
	}
	return a, store, a.Projects[0], loose
}

// TestProjectTabListsProjects checks the project tab lists explicit projects
// and their sessions in the sidebar, and leaves loose conversations out.
func TestProjectTabListsProjects(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.Section = SidebarProject
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	for _, want := range []string{project.Name, "项目会话", "新建项目"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("散会话") {
		t.Fatalf("loose Conversation listed under projects: %q", tt.Texts())
	}
	// 中间区不再有项目页：项目会话标题只出现在侧栏列表里，不是独立页面。
	if a.Section != SidebarProject {
		t.Fatalf("section %d", a.Section)
	}
}

// TestSidebarListsLooseConversations checks the 对话 section only contains
// conversations that belong to no project.
func TestSidebarListsLooseConversations(t *testing.T) {
	a, _, _, loose := projectApp(t)
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	if !tt.HasText("散会话") {
		t.Fatalf("loose Conversation missing: %q", tt.Texts())
	}
	// 聊天选项卡只列散会话：项目会话要切到项目选项卡才出现。
	if tt.HasText("项目会话") {
		t.Fatalf("project session leaked into the chat tab: %q", tt.Texts())
	}
	if len(a.ChatConversations) != 1 || a.ChatConversations[0].ID != loose.ID {
		t.Fatalf("loose list %+v", a.ChatConversations)
	}
	if len(a.Projects[0].Conversations) != 1 {
		t.Fatalf("project list %+v", a.Projects[0].Conversations)
	}
	click(t, tt, "散会话")
	tt.Frame()
	if a.Chat.ID != loose.ID || a.WorkspaceRoot != loose.Workspace || a.Section != SidebarChat {
		t.Fatalf("opened chat=%s workspace=%s section=%d", a.Chat.ID, a.WorkspaceRoot, a.Section)
	}
}

// TestNewChatFollowsSidebarTab checks a new chat joins a project only on the
// project tab, and stays loose on the chat tab regardless of the folder.
func TestNewChatFollowsSidebarTab(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.SetWorkspace(project.Root, false)
	a.Section = SidebarProject
	a.NewChat()
	if a.Chat.ProjectID != project.ID {
		t.Fatalf("project tab chat project %q", a.Chat.ProjectID)
	}
	a.Section = SidebarChat
	a.NewChat()
	if a.Chat.ProjectID != "" {
		t.Fatalf("chat tab chat joined project %q", a.Chat.ProjectID)
	}
}

// TestNewProjectChatStartsInProject checks the project row's new-session
// action opens a chat assigned to that project.
func TestNewProjectChatStartsInProject(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.NewProjectChat(project)
	if a.Chat.ProjectID != project.ID || a.WorkspaceRoot != project.Root || a.Section != SidebarProject {
		t.Fatalf("chat=%+v workspace=%s section=%d", a.Chat, a.WorkspaceRoot, a.Section)
	}
}

// TestArchiveHidesAndRestores checks archived chats leave both lists and can
// be restored from the settings tab.
func TestArchiveHidesAndRestores(t *testing.T) {
	a, store, _, loose := projectApp(t)
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	a.ArchiveConversation(loose.ID)
	tt.Frame()
	if tt.HasText("散会话") {
		t.Fatalf("archived chat still listed: %q", tt.Texts())
	}
	archived, err := store.ListArchivedConversations()
	if err != nil || len(archived) != 1 || archived[0].ID != loose.ID {
		t.Fatalf("archived %+v err %v", archived, err)
	}
	a.OpenSettingsTab(settingsArchived)
	tt.Frame()
	if !tt.HasText("散会话") {
		t.Fatalf("settings archive tab missing Chat: %q", tt.Texts())
	}
	a.RestoreConversation(loose.ID)
	tt.Frame()
	if list, err := store.ListArchivedConversations(); err != nil || len(list) != 0 {
		t.Fatalf("archived after restore %+v err %v", list, err)
	}
}

// TestArchivedSettingsRestore clicks the settings tab's restore button.
func TestArchivedSettingsRestore(t *testing.T) {
	a, store, _, loose := projectApp(t)
	a.ArchiveConversation(loose.ID)
	a.OpenSettingsTab(settingsArchived)
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	if !tt.HasText("散会话") {
		t.Fatalf("archived chat missing from settings: %q", tt.Texts())
	}
	click(t, tt, "恢复")
	tt.Frame()
	if list, err := store.ListArchivedConversations(); err != nil || len(list) != 0 {
		t.Fatalf("archived after restore %+v err %v", list, err)
	}
}

// TestRenameConversation checks the rename dialog writes the new title.
func TestRenameConversation(t *testing.T) {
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
	if !a.RenameOpen || a.RenameText != "散会话" {
		t.Fatalf("rename state open=%v text=%q", a.RenameOpen, a.RenameText)
	}
	a.RenameText = "改名之后"
	a.CommitRename()
	if a.RenameOpen {
		t.Fatal("rename dialog still open")
	}
	if a.Chat.Title != "改名之后" {
		t.Fatalf("current title %q", a.Chat.Title)
	}
	loaded, err := store.ConversationByID(loose.ID)
	if err != nil || loaded.Title != "改名之后" {
		t.Fatalf("stored title %q err %v", loaded.Title, err)
	}
}

// TestBranchConversationCopiesHistory checks a branch gets a new id and the
// same messages.
func TestBranchConversationCopiesHistory(t *testing.T) {
	a, store, _, loose := projectApp(t)
	a.BranchConversation(loose.ID)
	if a.Chat.ID == loose.ID {
		t.Fatal("branch reused id")
	}
	if a.Chat.Title != "散会话（分支）" {
		t.Fatalf("branch title %q", a.Chat.Title)
	}
	if len(a.Chat.Messages) != 2 || a.Chat.Messages[0].Text != "散会话" {
		t.Fatalf("branch messages %+v", a.Chat.Messages)
	}
	if a.Chat.ProjectID != "" {
		t.Fatalf("loose branch project %q", a.Chat.ProjectID)
	}
	if list, err := store.ListConversations(); err != nil || len(list) != 3 {
		t.Fatalf("list %+v err %v", list, err)
	}
}

// TestDeleteConversationAndProject checks deletion removes stored chats while
// leaving the folder and other chats alone.
func TestDeleteConversationAndProject(t *testing.T) {
	a, store, project, loose := projectApp(t)
	a.DeleteConversation(loose.ID)
	if loaded, err := store.ConversationByID(loose.ID); err != nil || loaded != nil {
		t.Fatalf("deleted chat %+v err %v", loaded, err)
	}
	// Open the project's chat so deleting the project also resets the page.
	projectChat := a.Projects[0].Conversations[0].ID
	a.OpenConversation(projectChat)
	a.DeleteProject(project.ID)
	if project, err := store.ProjectByID(project.ID); err != nil || project != nil {
		t.Fatalf("project survived %+v err %v", project, err)
	}
	if loaded, err := store.ConversationByID(projectChat); err != nil || loaded != nil {
		t.Fatalf("project chat survived %+v err %v", loaded, err)
	}
	if a.Chat.ProjectID != "" {
		t.Fatalf("new chat joined deleted project %q", a.Chat.ProjectID)
	}
	if _, err := filepath.EvalSymlinks(project.Root); err != nil {
		t.Fatalf("project folder removed: %v", err)
	}
}

// TestConversationRemembersPermission checks each chat restores the approval
// mode it last selected, and a new chat keeps the current selection.
func TestConversationRemembersPermission(t *testing.T) {
	a, store, _, loose := projectApp(t)
	projectChat := a.Projects[0].Conversations[0].ID

	a.OpenConversation(loose.ID)
	a.SetPermission(permissionFull)
	if a.Permission != permissionFull || a.Chat.Permission != permissionFull {
		t.Fatalf("selected permission app=%d chat=%d", a.Permission, a.Chat.Permission)
	}
	loaded, err := store.ConversationByID(loose.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Permission != permissionFull {
		t.Fatalf("stored permission %d", loaded.Permission)
	}

	// The other chat never changed its mode and still reads as the default.
	a.OpenConversation(projectChat)
	if a.Permission != permissionAsk {
		t.Fatalf("other chat permission %d", a.Permission)
	}

	// Switching back restores the stored selection.
	a.OpenConversation(loose.ID)
	if a.Permission != permissionFull {
		t.Fatalf("restored permission %d", a.Permission)
	}

	// A new chat carries the last selection instead of resetting.
	a.NewChat()
	if a.Permission != permissionFull || a.Chat.Permission != permissionFull {
		t.Fatalf("new chat permission app=%d chat=%d", a.Permission, a.Chat.Permission)
	}
}
