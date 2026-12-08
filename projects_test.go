package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// storeThread writes one finished exchange under a folder, without a project.
func storeThread(t *testing.T, store *chatStore, workspace, text string) *conversation {
	return storeThreadIn(t, store, workspace, "", text)
}

// storeThreadIn writes one finished exchange into a folder and project.
func storeThreadIn(t *testing.T, store *chatStore, workspace, projectID, text string) *conversation {
	t.Helper()
	conv := newConversation()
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
func projectApp(t *testing.T) (*app, *chatStore, projectGroup, *conversation) {
	t.Helper()
	projectDir, looseDir := t.TempDir(), t.TempDir()
	store := openTestStore(t)
	project, err := store.CreateProject("测试项目", projectDir)
	if err != nil {
		t.Fatal(err)
	}
	storeThreadIn(t, store, projectDir, project.ID, "项目会话")
	loose := storeThread(t, store, looseDir, "散会话")

	a := newApp()
	a.chatStore = store
	a.workspaceRoot = looseDir
	a.chat.Workspace = looseDir
	a.projectsDirty = true
	a.projectsOpen[projectDir] = true
	a.loadProjects()
	if len(a.projects) != 1 {
		t.Fatalf("projects %+v", a.projects)
	}
	return a, store, a.projects[0], loose
}

// TestProjectPageShowsExplicitProjects checks the project page lists explicit
// projects and their sessions, not loose conversations grouped by folder.
func TestProjectPageShowsExplicitProjects(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.section = 1
	a.sidebarCollapsed = true
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	for _, want := range []string{project.Name, project.Root, "项目会话"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("散会话") {
		t.Fatalf("loose conversation listed as a project: %q", tt.Texts())
	}
}

// TestSidebarListsLooseConversations checks the 对话 section only contains
// conversations that belong to no project.
func TestSidebarListsLooseConversations(t *testing.T) {
	a, _, _, loose := projectApp(t)
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()
	if !tt.HasText("散会话") {
		t.Fatalf("loose conversation missing: %q", tt.Texts())
	}
	// The project is expanded, so its session is visible in the tree, but it
	// must not appear in the loose list.
	if !tt.HasText("项目会话") {
		t.Fatalf("project session missing from tree: %q", tt.Texts())
	}
	if len(a.chatConversations) != 1 || a.chatConversations[0].ID != loose.ID {
		t.Fatalf("loose list %+v", a.chatConversations)
	}
	if len(a.projects[0].Conversations) != 1 {
		t.Fatalf("project list %+v", a.projects[0].Conversations)
	}
	click(t, tt, "散会话")
	tt.Frame()
	if a.chat.ID != loose.ID || a.workspaceRoot != loose.Workspace || a.section != 0 {
		t.Fatalf("opened chat=%s workspace=%s section=%d", a.chat.ID, a.workspaceRoot, a.section)
	}
}

// TestNewChatJoinsProjectInCurrentFolder checks a new chat follows the last
// directory: it joins the project rooted there, or stays loose elsewhere.
func TestNewChatJoinsProjectInCurrentFolder(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.setWorkspace(project.Root, false)
	a.newChat()
	if a.chat.ProjectID != project.ID {
		t.Fatalf("project %q", a.chat.ProjectID)
	}
	looseDir := t.TempDir()
	a.setWorkspace(looseDir, false)
	a.newChat()
	if a.chat.ProjectID != "" {
		t.Fatalf("loose chat joined project %q", a.chat.ProjectID)
	}
}

// TestNewProjectChatStartsInProject checks the project row's new-session
// action opens a chat assigned to that project.
func TestNewProjectChatStartsInProject(t *testing.T) {
	a, _, project, _ := projectApp(t)
	a.newProjectChat(project)
	if a.chat.ProjectID != project.ID || a.workspaceRoot != project.Root || a.section != 0 {
		t.Fatalf("chat=%+v workspace=%s section=%d", a.chat, a.workspaceRoot, a.section)
	}
}

// TestArchiveHidesAndRestores checks archived chats leave both lists and can
// be restored from the settings tab.
func TestArchiveHidesAndRestores(t *testing.T) {
	a, store, _, loose := projectApp(t)
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()
	a.archiveConversation(loose.ID)
	tt.Frame()
	if tt.HasText("散会话") {
		t.Fatalf("archived chat still listed: %q", tt.Texts())
	}
	archived, err := store.ListArchivedConversations()
	if err != nil || len(archived) != 1 || archived[0].ID != loose.ID {
		t.Fatalf("archived %+v err %v", archived, err)
	}
	a.openSettingsTab(settingsArchived)
	tt.Frame()
	if !tt.HasText("散会话") {
		t.Fatalf("settings archive tab missing chat: %q", tt.Texts())
	}
	a.restoreConversation(loose.ID)
	tt.Frame()
	if list, err := store.ListArchivedConversations(); err != nil || len(list) != 0 {
		t.Fatalf("archived after restore %+v err %v", list, err)
	}
}

// TestArchivedSettingsRestore clicks the settings tab's restore button.
func TestArchivedSettingsRestore(t *testing.T) {
	a, store, _, loose := projectApp(t)
	a.archiveConversation(loose.ID)
	a.openSettingsTab(settingsArchived)
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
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
	if !a.renameOpen || a.renameText != "散会话" {
		t.Fatalf("rename state open=%v text=%q", a.renameOpen, a.renameText)
	}
	a.renameText = "改名之后"
	a.commitRename()
	if a.renameOpen {
		t.Fatal("rename dialog still open")
	}
	if a.chat.Title != "改名之后" {
		t.Fatalf("current title %q", a.chat.Title)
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
	a.branchConversation(loose.ID)
	if a.chat.ID == loose.ID {
		t.Fatal("branch reused id")
	}
	if a.chat.Title != "散会话（分支）" {
		t.Fatalf("branch title %q", a.chat.Title)
	}
	if len(a.chat.Messages) != 2 || a.chat.Messages[0].Text != "散会话" {
		t.Fatalf("branch messages %+v", a.chat.Messages)
	}
	if a.chat.ProjectID != "" {
		t.Fatalf("loose branch project %q", a.chat.ProjectID)
	}
	if list, err := store.ListConversations(); err != nil || len(list) != 3 {
		t.Fatalf("list %+v err %v", list, err)
	}
}

// TestDeleteConversationAndProject checks deletion removes stored chats while
// leaving the folder and other chats alone.
func TestDeleteConversationAndProject(t *testing.T) {
	a, store, project, loose := projectApp(t)
	a.deleteConversation(loose.ID)
	if loaded, err := store.ConversationByID(loose.ID); err != nil || loaded != nil {
		t.Fatalf("deleted chat %+v err %v", loaded, err)
	}
	// Open the project's chat so deleting the project also resets the page.
	projectChat := a.projects[0].Conversations[0].ID
	a.openConversation(projectChat)
	a.deleteProject(project.ID)
	if project, err := store.ProjectByID(project.ID); err != nil || project != nil {
		t.Fatalf("project survived %+v err %v", project, err)
	}
	if loaded, err := store.ConversationByID(projectChat); err != nil || loaded != nil {
		t.Fatalf("project chat survived %+v err %v", loaded, err)
	}
	if a.chat.ProjectID != "" {
		t.Fatalf("new chat joined deleted project %q", a.chat.ProjectID)
	}
	if _, err := filepath.EvalSymlinks(project.Root); err != nil {
		t.Fatalf("project folder removed: %v", err)
	}
}
