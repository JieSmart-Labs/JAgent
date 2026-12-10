package app_test

// 空会话落地页：问候、项目胶囊、git 分支与选择项目。

import (
	"os"
	"path/filepath"
	"testing"
)

// writeGitHead 在工作区里建一个最小 .git 目录，并把 HEAD 写成给定内容。
func writeGitHead(t *testing.T, root, head string) string {
	t.Helper()
	git := filepath.Join(root, ".git")
	if err := os.MkdirAll(git, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(git, "HEAD")
	if err := os.WriteFile(path, []byte(head), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestLandingShowsGreetingAndProject 检查空会话显示问候、项目胶囊与分支名，
// 发出第一条消息后这些都不再出现。
func TestLandingShowsGreetingAndProject(t *testing.T) {
	a, tt := newTester(t)
	writeGitHead(t, a.WorkspaceRoot, "ref: refs/heads/landing\n")
	tt.Frame()
	greeting := a.Greeting()
	if !tt.HasText(greeting) {
		t.Fatalf("greeting %q missing: %q", greeting, tt.Texts())
	}
	if !tt.HasText("landing") {
		t.Fatalf("branch missing: %q", tt.Texts())
	}
	if !tt.HasText(a.LandingProjectName()) {
		t.Fatalf("project chip missing: %q", tt.Texts())
	}

	a.Chat.Add(chatUser, "你好", chatDone)
	a.Chat.Add(chatAssistant, "在", chatDone)
	tt.Frame()
	if tt.HasText(greeting) {
		t.Fatalf("greeting survived the first message: %q", tt.Texts())
	}
	if tt.HasText("landing") {
		t.Fatalf("branch chip survived the first message: %q", tt.Texts())
	}
}

// TestLandingProjectMenuMovesConversation 检查胶囊下拉里选一个项目后，当前
// 会话的归属与工作区都换成该项目。
func TestLandingProjectMenuMovesConversation(t *testing.T) {
	a, tt := newTester(t)
	root := t.TempDir()
	store, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	a.ChatStore = store
	project, err := store.CreateProject("Demo", root)
	if err != nil {
		t.Fatal(err)
	}
	a.ProjectsDirty = true
	tt.Frame()

	click(t, tt, "所属项目")
	if !a.ProjectMenuOpen {
		t.Fatalf("project menu did not open: %q", tt.Texts())
	}
	if !tt.HasText("Demo") {
		t.Fatalf("project missing from menu: %q", tt.Texts())
	}
	click(t, tt, "选择 Demo")
	if a.ProjectMenuOpen {
		t.Fatal("project menu stayed open after choosing")
	}
	if a.Chat.ProjectID != project.ID {
		t.Fatalf("project id = %q, want %q", a.Chat.ProjectID, project.ID)
	}
	if a.WorkspaceRoot != root {
		t.Fatalf("workspace = %q, want %q", a.WorkspaceRoot, root)
	}
	tt.Frame()
	if !tt.HasText("Demo") {
		t.Fatalf("chip should show the new project: %q", tt.Texts())
	}
}

// TestLandingProjectMenuKeepsSidebarFold 检查胶囊只换项目，不改变侧栏
// 项目树的折叠状态：原项目保持展开，新项目保持收起；展开状态以后由侧栏
// 自己维护。
func TestLandingProjectMenuKeepsSidebarFold(t *testing.T) {
	a, tt := newTester(t)
	store, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	a.ChatStore = store
	rootA := a.WorkspaceRoot
	rootB := t.TempDir()
	projectA, err := store.CreateProject("A", rootA)
	if err != nil {
		t.Fatal(err)
	}
	projectB, err := store.CreateProject("B", rootB)
	if err != nil {
		t.Fatal(err)
	}
	a.Chat.ProjectID = projectA.ID
	a.ProjectsDirty = true
	tt.Frame()
	if !a.ProjectOpen(rootA) {
		t.Fatal("current project should start expanded")
	}
	if a.ProjectOpen(rootB) {
		t.Fatal("other project should start collapsed")
	}

	click(t, tt, "所属项目")
	click(t, tt, "选择 B")
	if a.Chat.ProjectID != projectB.ID {
		t.Fatalf("project id = %q, want %q", a.Chat.ProjectID, projectB.ID)
	}
	if !a.ProjectOpen(rootA) {
		t.Fatal("old project collapsed after choosing")
	}
	if a.ProjectOpen(rootB) {
		t.Fatal("new project expanded after choosing")
	}

	// 侧栏自己点一次仍然可以展开，胶囊没有删掉用户的操作。
	a.ProjectsOpen[rootB] = true
	if !a.ProjectOpen(rootB) {
		t.Fatal("sidebar toggle lost its effect")
	}
}

// TestLandingEmptyProjectList 检查没有项目时下拉给出说明与新建入口。
func TestLandingEmptyProjectList(t *testing.T) {
	a, tt := newTester(t)
	store, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	a.ChatStore = store
	a.ProjectsDirty = true
	tt.Frame()
	click(t, tt, "所属项目")
	if !tt.HasText("新建项目") {
		t.Fatalf("new project entry missing: %q", tt.Texts())
	}
}

// TestLandingBranchMissingWithoutRepo 检查不在仓库里时分支胶囊整块不占位。
func TestLandingBranchMissingWithoutRepo(t *testing.T) {
	a, tt := newTester(t)
	tt.Frame()
	if got := a.BranchName(); got != "" {
		t.Fatalf("branch = %q, want empty outside a repo", got)
	}
	if tt.HasText("当前分支") {
		t.Fatalf("branch chip rendered without a repo: %q", tt.Texts())
	}
}

// TestLandingBranchUpdatesAfterSwitch 检查切分支后缓存过期就会跟着换。
func TestLandingBranchUpdatesAfterSwitch(t *testing.T) {
	a, tt := newTester(t)
	head := writeGitHead(t, a.WorkspaceRoot, "ref: refs/heads/one\n")
	tt.Frame()
	if !tt.HasText("one") {
		t.Fatalf("branch one missing: %q", tt.Texts())
	}
	if err := os.WriteFile(head, []byte("ref: refs/heads/two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// HEAD 的修改时间一变，下一帧就显示新分支，不必等缓存过期。
	tt.Frame()
	if !tt.HasText("two") {
		t.Fatalf("branch did not refresh: %q", tt.Texts())
	}
}
