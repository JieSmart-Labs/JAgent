package app

// 这组测试覆盖 rail 的文件入口、附件增删与打开方式查询的异步分支。打开
// 外部应用的部分仍然只走错误分支；不弹选择框、不启动任何应用。

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// TestRailOpenRailFileNeedsFilesTab 验证只有在文件标签打开时才换内容，
// 选择页与没有标签时什么都不做。
func TestRailOpenRailFileNeedsFilesTab(t *testing.T) {
	a := zzMoreRailApp(t)
	root := a.WorkspaceRoot
	path := filepath.Join(root, "hello.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.OpenRailFile(path) // 没有标签
	if len(a.RailTabs) != 0 {
		t.Fatalf("opening a file created a tab: %+v", a.RailTabs)
	}

	a.RailTabs = []RailTab{{Kind: RailTabChooser}}
	a.RailActive = 0
	a.OpenRailFile(path)
	if a.RailTabs[0].File != nil {
		t.Fatal("chooser tab took the file")
	}

	a.RailTabs = []RailTab{{Kind: RailTabFiles}}
	a.RailActive = 0
	a.OpenRailFile(path)
	file := a.RailTabs[0].File
	if file == nil || file.Err != "" || file.Name != "hello.go" || file.Text != "package main\n" {
		t.Fatalf("file tab state = %+v", file)
	}
	if file.Editor == nil || !file.Editor.ReadOnly {
		t.Fatalf("editor = %+v", file.Editor)
	}
}

// TestRailOpenRailFileAt 验证空路径直接返回，带前后文本时进入差异
// 视图，并从选择页建出文件标签。
func TestRailOpenRailFileAt(t *testing.T) {
	a := zzMoreRailApp(t)
	root := a.WorkspaceRoot
	dir := filepath.Join(root, "internal", "deep")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "note.go")
	body := "package main\n\nconst a = 1\nconst b = 2\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	a.OpenRailFileAt("   ", "", "")
	if len(a.RailTabs) != 0 || a.ExplorerOpen {
		t.Fatalf("blank path opened the rail: open=%v tabs=%+v", a.ExplorerOpen, a.RailTabs)
	}

	a.OpenRailFileAt("internal/deep/note.go", "package main\n\nconst a = 1\nconst b = 1\n", body)
	tab := a.ActiveRailTab()
	if tab == nil || tab.Kind != RailTabFiles || tab.File == nil {
		t.Fatalf("no file tab: %+v", a.RailTabs)
	}
	if tab.File.Mode != RailFileDiff || tab.File.Diff == nil {
		t.Fatalf("diff state = %+v", tab.File)
	}
	for _, want := range []string{dir} {
		if !a.ExplorerExpanded[want] {
			t.Fatalf("tree not expanded to %s: %v", want, a.ExplorerExpanded)
		}
	}

	// 再来一次不带差异的：模式回到文件类型自身的选择。
	a.OpenRailFileAt("internal/deep/note.go", "", "")
	if got := a.ActiveRailTab().File.Mode; got != RailFileSource {
		t.Fatalf("mode after reopening = %d, want source", got)
	}
}

// TestRailShowRailFileSource 验证差异视图能切回源码并停到第一处改动；
// 不在差异、没有编辑器或没有标签时不动。
func TestRailShowRailFileSource(t *testing.T) {
	a := zzMoreRailApp(t)
	root := a.WorkspaceRoot
	path := filepath.Join(root, "a.go")
	if err := os.WriteFile(path, []byte("package main\n\nconst b = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.ShowRailFileSource() // 没有标签

	a.RailTabs = []RailTab{{Kind: RailTabFiles, File: readRailFile(root, path)}}
	a.RailActive = 0
	a.ShowRailFileSource()
	if a.RailTabs[0].File.Mode != RailFileSource {
		t.Fatalf("plain source view changed mode")
	}

	// 差异但没有编辑器正文（例如二进制文件那种没有 Editor 的状态）。
	a.RailTabs[0].File = &RailFile{Path: path, Mode: RailFileDiff, Diff: NewDiffState(path, "a", "b")}
	a.ShowRailFileSource()
	if a.RailTabs[0].File.Mode != RailFileDiff {
		t.Fatal("diff without an editor switched modes")
	}

	file := readRailFile(root, path)
	file.Diff = NewDiffState(path, "package main\n\nconst b = 1\n", "package main\n\nconst b = 2\n")
	file.Mode = RailFileDiff
	a.RailTabs[0].File = file
	a.ShowRailFileSource()
	if file.Mode != RailFileSource {
		t.Fatalf("mode = %d, want source", file.Mode)
	}
	if line := file.Editor.CursorPos().Line; line != 2 {
		t.Fatalf("caret line = %d, want 2", line)
	}
}

// TestRailRailTreeWidth 验证默认宽度、拖动后的夹取与零值兜底。
func TestRailRailTreeWidth(t *testing.T) {
	a := zzMoreRailApp(t)
	a.RailTree = 0
	if got := a.RailTreeWidth(); got != DefaultRailTreeWidth {
		t.Fatalf("zero width = %v, want %v", got, DefaultRailTreeWidth)
	}
	a.SetRailTreeWidth(RailTreeMaxWidth + 100)
	if got := a.RailTreeWidth(); got != RailTreeMaxWidth {
		t.Fatalf("high width = %v, want %v", got, RailTreeMaxWidth)
	}
	a.SetRailTreeWidth(1)
	if got := a.RailTreeWidth(); got != RailTreeMinWidth {
		t.Fatalf("low width = %v, want %v", got, RailTreeMinWidth)
	}
	a.SetRailTreeWidth(320)
	if got := a.RailTreeWidth(); got != 320 {
		t.Fatalf("width = %v, want 320", got)
	}
}

// TestRailAddRailFileToChat 验证加入附件与复制路径两条界面动作。
func TestRailAddRailFileToChat(t *testing.T) {
	a := zzMoreRailApp(t)
	root := a.WorkspaceRoot
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.AddRailFileToChat(path)
	a.AddRailFileToChat(path) // 已存在时不动
	if len(a.Attachments) != 1 || a.Attachments[0].Path != path {
		t.Fatalf("attachments = %+v", a.Attachments)
	}
	if a.Attachments[0].Kind != AttachText {
		t.Fatalf("kind = %v, want text", a.Attachments[0].Kind)
	}

	var copied string
	a.Clipboard = func(s string) { copied = s }
	a.CopyRailFilePath(path, false)
	if copied != "main.go" {
		t.Fatalf("relative copy = %q", copied)
	}
	a.CopyRailFilePath(path, true)
	if copied != path {
		t.Fatalf("absolute copy = %q", copied)
	}
	if got := a.RailFileRelPath(path); got != "main.go" {
		t.Fatalf("relative path = %q", got)
	}
	outside := filepath.Join(filepath.Dir(root), "elsewhere.txt")
	if got := a.RailFileRelPath(outside); got != filepath.ToSlash(outside) {
		t.Fatalf("outside path = %q", got)
	}
}

// TestRailAddAttachmentPathsBranches 验证上限、重复、目录与读不到的
// 文件都被跳过，图片缩略图失败时降级成普通文件卡片。
func TestRailAddAttachmentPathsBranches(t *testing.T) {
	a := zzMoreRailApp(t)
	root := a.WorkspaceRoot
	text := filepath.Join(root, "a.txt")
	if err := os.WriteFile(text, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "sub")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	badImg := filepath.Join(root, "bad.png")
	if err := os.WriteFile(badImg, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	goodImg := filepath.Join(root, "good.png")
	if err := os.WriteFile(goodImg, zzMoreRailPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}

	a.AddAttachmentPaths([]string{
		"", "   ", dir, filepath.Join(root, "missing.txt"), text, text, badImg, goodImg,
	})
	if len(a.Attachments) != 3 {
		t.Fatalf("attachments = %+v, want text, bad.png and good.png", a.Attachments)
	}
	if a.Attachments[0].Kind != AttachText || a.Attachments[0].Name != "a.txt" {
		t.Fatalf("text attachment = %+v", a.Attachments[0])
	}
	if a.Attachments[1].Kind != attachFile || a.Attachments[1].Thumb != nil {
		t.Fatalf("bad image should fall back to a file card: %+v", a.Attachments[1])
	}
	if a.Attachments[2].Kind != AttachImage || a.Attachments[2].Thumb == nil {
		t.Fatalf("good image = %+v", a.Attachments[2])
	}
	if a.Attachments[0].ID == a.Attachments[1].ID {
		t.Fatalf("ids repeat: %+v", a.Attachments)
	}
	if !a.hasAttachmentPath(text) {
		t.Fatal("hasAttachmentPath missed an added file")
	}
	if a.hasAttachmentPath(filepath.Join(root, "missing.txt")) {
		t.Fatal("hasAttachmentPath found a skipped file")
	}

	// 达到上限后不再追加。
	for i := 0; i < attachmentLimit; i++ {
		name := filepath.Join(root, "more"+string(rune('a'+i))+".txt")
		if err := os.WriteFile(name, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		a.AddAttachmentPaths([]string{name})
	}
	if len(a.Attachments) != attachmentLimit {
		t.Fatalf("attachments = %d, want %d", len(a.Attachments), attachmentLimit)
	}

	// 删除：命中移除，未命中不动。
	id := a.Attachments[0].ID
	a.RemoveAttachment(-1)
	if len(a.Attachments) != attachmentLimit {
		t.Fatal("removing an unknown id changed the list")
	}
	a.RemoveAttachment(id)
	if len(a.Attachments) != attachmentLimit-1 {
		t.Fatalf("attachments = %d after remove", len(a.Attachments))
	}
	for _, att := range a.Attachments {
		if att.ID == id {
			t.Fatal("removed attachment still present")
		}
	}
}

// TestRailAddRailSnippetError 验证读不到文件时片段不加入附件，且不发
// 配额给坏路径。
func TestRailAddRailSnippetError(t *testing.T) {
	a := zzMoreRailApp(t)
	a.AddRailSnippetToChat(filepath.Join(a.WorkspaceRoot, "nope.go"), 1, 2)
	if len(a.Attachments) != 0 {
		t.Fatalf("attachments = %+v", a.Attachments)
	}
}

// TestRailPickFilesNoWindow 验证没有窗口时文件对话框不启动。
func TestRailPickFilesNoWindow(t *testing.T) {
	a := zzMoreRailApp(t)
	a.Win = nil
	a.PickFiles()
	if len(a.Attachments) != 0 {
		t.Fatalf("attachments = %+v", a.Attachments)
	}
}

// TestRailNewDiffState 验证差异状态用统一布局并给编辑缓冲设语言。
func TestRailNewDiffState(t *testing.T) {
	d := NewDiffState("a.go", "package main\n", "package main\n\nfunc main() {}\n")
	if d.Old == nil || d.New == nil || !d.Wrap || !d.FitContent || d.ContextLines != -1 {
		t.Fatalf("diff state = %+v", d)
	}
	if d.Old.Language() == nil || d.New.Language() == nil {
		t.Fatal("go files should get a language")
	}
	if plain := NewDiffState("", "a\n", "b\n"); plain.Old.Language() != nil {
		t.Fatal("no path should leave the language unset")
	}
}

// TestRailResetExplorer 验证切换工作区时目录缓存与展开状态一起清空。
func TestRailResetExplorer(t *testing.T) {
	a := zzMoreRailApp(t)
	a.ExplorerDirs["/x"] = ExplorerListing{Entries: []ExplorerEntry{{Name: "a"}}}
	a.ExplorerExpanded["/x"] = true
	a.ResetExplorer()
	if len(a.ExplorerDirs) != 0 || len(a.ExplorerExpanded) != 0 {
		t.Fatalf("reset left dirs=%v expanded=%v", a.ExplorerDirs, a.ExplorerExpanded)
	}
}

// TestRailLoadExplorerDirSortsDirsFirst 验证目录在前、各自按名字的
// 小写形式排序。
func TestRailLoadExplorerDirSortsDirsFirst(t *testing.T) {
	a := zzMoreRailApp(t)
	dir := t.TempDir()
	for _, name := range []string{"b.txt", "A.txt", "zeta", "alpha"} {
		path := filepath.Join(dir, name)
		if name == "zeta" || name == "alpha" {
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := a.LoadExplorerDir(dir)
	want := []string{"alpha", "zeta", "A.txt", "b.txt"}
	if len(got.Entries) != len(want) {
		t.Fatalf("entries = %+v", got.Entries)
	}
	for i, name := range want {
		if got.Entries[i].Name != name {
			t.Fatalf("entry %d = %q, want %q", i, got.Entries[i].Name, name)
		}
		if got.Entries[i].Dir != (name == "alpha" || name == "zeta") {
			t.Fatalf("entry %d dir flag = %v", i, got.Entries[i].Dir)
		}
	}
}

// TestRailRailOpenersAsyncError 验证后台查询把失败写进缓存而不是让
// 菜单一直转圈。查询是只读的系统调用，不打开任何应用。
func TestRailRailOpenersAsyncError(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the opener query is darwin-only")
	}
	a := zzMoreRailApp(t)
	path := filepath.Join(t.TempDir(), "file.zzunknown")
	first := a.RailOpenersFor(path)
	if !first.Loading {
		t.Fatalf("first call = %+v, want Loading", first)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		got := a.RailOpenersFor(path)
		if !got.Loading {
			if got.Err == "" && len(got.Items) == 0 {
				t.Fatalf("finished lookup has neither error nor items: %+v", got)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("opener lookup never finished")
}
