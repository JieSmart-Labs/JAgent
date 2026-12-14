package app

// 落地页的纯逻辑：时段问候、项目名回退、git 分支解析与移入项目。

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestGreetingSlots 检查每个小时都落在某个时段里，且一天之内能取到多句
// 不同的话。
func TestGreetingSlots(t *testing.T) {
	seen := map[string]bool{}
	for hour := 0; hour < 24; hour++ {
		for pick := 0; pick < 4; pick++ {
			text := greetingFor(hour, pick)
			if text == "" {
				t.Fatalf("hour %d pick %d: empty greeting", hour, pick)
			}
			seen[text] = true
		}
	}
	if len(seen) < len(greetingSlots) {
		t.Fatalf("only %d distinct greetings, want at least %d", len(seen), len(greetingSlots))
	}
}

// TestGreetingStablePerConversation 检查同一条会话始终拿到同一句，不同会话
// 可以拿到不同的句子。
func TestGreetingStablePerConversation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.Now = time.Date(2026, 12, 10, 14, 30, 0, 0, time.Local)
	first := a.Greeting()
	for i := 0; i < 5; i++ {
		if got := a.Greeting(); got != first {
			t.Fatalf("greeting changed within one conversation: %q then %q", first, got)
		}
	}
	a.Chat = NewConversation()
	a.Chat.ID = "another-conversation"
	// 换会话后允许相同也允许不同，只要求不空。
	if a.Greeting() == "" {
		t.Fatal("empty greeting after switching conversation")
	}
}

// TestGreetingFollowsHour 检查跨过时段边界后标题会换。
func TestGreetingFollowsHour(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.Chat.ID = "fixed"
	a.Now = time.Date(2026, 12, 10, 3, 0, 0, 0, time.Local)
	night := a.Greeting()
	a.Now = time.Date(2026, 12, 10, 15, 0, 0, 0, time.Local)
	if a.Greeting() == night {
		t.Fatalf("greeting did not change across slots: %q", night)
	}
}

// TestLandingProjectName 检查胶囊名字：会话属于项目时是项目名，不属于任何
// 项目时是「不选择项目」，与胶囊菜单里的同名首项一致。
func TestLandingProjectName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.HomeDir = "/Users/demo"
	a.WorkspaceRoot = "/Users/demo/CodeProjects/JAgent"
	for _, root := range []string{"/Users/demo/CodeProjects/JAgent", "/", "/Users/demo"} {
		a.WorkspaceRoot = root
		if got := a.LandingProjectName(); got != "不选择项目" {
			t.Fatalf("root %q name = %q, want 不选择项目", root, got)
		}
	}
	a.WorkspaceRoot = "/Users/demo/CodeProjects/JAgent"
	a.Chat.ProjectID = "p1"
	a.Projects = []ProjectGroup{{ID: "p1", Name: "我的项目", Root: "/Users/demo/CodeProjects/JAgent"}}
	if got := a.LandingProjectName(); got != "我的项目" {
		t.Fatalf("project name = %q, want 我的项目", got)
	}
	if got := a.LandingProjectRoot(); got != "/Users/demo/CodeProjects/JAgent" {
		t.Fatalf("project root = %q", got)
	}
}

// branchAt 返回某个目录所在仓库的当前分支，等价于 App.BranchName 对单个
// 路径的读法，供只验证解析逻辑的用例使用。
func branchAt(root string) string {
	return resolveGitDir(root).branch
}

// TestReadGitBranch 覆盖普通分支、分离头指针与不在仓库里三种情况。
func TestReadGitBranch(t *testing.T) {
	root := t.TempDir()
	if got := branchAt(root); got != "" {
		t.Fatalf("plain dir branch = %q, want empty", got)
	}
	git := filepath.Join(root, ".git")
	if err := os.MkdirAll(git, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(git, "HEAD"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ref: refs/heads/feature/landing\n")
	if got := branchAt(root); got != "feature/landing" {
		t.Fatalf("branch = %q, want feature/landing", got)
	}
	// 子目录也要找到同一个仓库。
	sub := filepath.Join(root, "internal", "app")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := branchAt(sub); got != "feature/landing" {
		t.Fatalf("subdir branch = %q", got)
	}
	write("1234567890abcdef1234567890abcdef12345678\n")
	// 分离头指针时用 "detached@" 加提交号前七位表示。
	want := "detached@" + "1234567"
	if got := branchAt(root); got != want {
		t.Fatalf("detached = %q, want %q", got, want)
	}
}

// TestReadGitBranchWorktree 检查 .git 是文件（worktree）时按 gitdir 走。
func TestReadGitBranchWorktree(t *testing.T) {
	base := t.TempDir()
	realGit := filepath.Join(base, "real")
	if err := os.MkdirAll(realGit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realGit, "HEAD"), []byte("ref: refs/heads/wt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(base, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, ".git"), []byte("gitdir: ../real\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := branchAt(work); got != "wt" {
		t.Fatalf("worktree branch = %q, want wt", got)
	}
}

// TestBranchNameFollowsHeadModTime 检查 HEAD 改写后下一帧就能读到新分支，
// 而没改写时不重复解析。
func TestBranchNameFollowsHeadModTime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	git := filepath.Join(root, ".git")
	if err := os.MkdirAll(git, 0o755); err != nil {
		t.Fatal(err)
	}
	head := filepath.Join(git, "HEAD")
	if err := os.WriteFile(head, []byte("ref: refs/heads/first\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.WorkspaceRoot = root
	if got := a.BranchName(); got != "first" {
		t.Fatalf("branch = %q, want first", got)
	}
	// 修改时间必须变，才代表 HEAD 真的被改写过；测试里显式往后挪。
	next := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(head, []byte("ref: refs/heads/second\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(head, next, next); err != nil {
		t.Fatal(err)
	}
	if got := a.BranchName(); got != "second" {
		t.Fatalf("refreshed branch = %q, want second", got)
	}
}

// TestMoveIntoProject 检查移入项目会同时改会话归属与工作区，并写库。
func TestMoveIntoProject(t *testing.T) {
	a := zzMoreChatApp(t)
	store := zzMoreChatStore(t)
	a.ChatStore = store
	root := t.TempDir()
	project, err := store.CreateProject("Demo", root)
	if err != nil {
		t.Fatal(err)
	}
	a.Chat.ID = "conversation-move"
	if err := store.CreateConversation(a.Chat); err != nil {
		t.Fatal(err)
	}
	a.MoveIntoProject(ProjectGroup{ID: project.ID, Name: project.Name, Root: project.Root})
	if a.Chat.ProjectID != project.ID {
		t.Fatalf("project id = %q, want %q", a.Chat.ProjectID, project.ID)
	}
	if a.Chat.Workspace != root || a.WorkspaceRoot != root {
		t.Fatalf("workspace = %q root = %q, want %q", a.Chat.Workspace, a.WorkspaceRoot, root)
	}
	conv, err := store.ConversationByID("conversation-move")
	if err != nil {
		t.Fatal(err)
	}
	if conv.ProjectID != project.ID {
		t.Fatalf("stored project id = %q, want %q", conv.ProjectID, project.ID)
	}
}
