package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// openFilesTab 展开右栏并切到文件标签。
func openFilesTab(t *testing.T, tt *ui.Tester) {
	t.Helper()
	click(t, tt, "展开右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	click(t, tt, "打开文件")
	tt.Frame()
}

// TestRailFileShowsContent 验证点文件把内容读进右栏，并把标签标题换成文
// 件名。
func TestRailFileShowsContent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	root := t.TempDir()
	a.WorkspaceRoot = root
	writeTestFile(t, root, "hello.go", "package main\n\nfunc main() {}\n")
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	openFilesTab(t, tt)

	click(t, tt, "hello.go")
	tt.Frame()
	tab := a.ActiveRailTab()
	if tab == nil || tab.File == nil || tab.File.Err != "" {
		t.Fatalf("file did not open: %+v", tab)
	}
	if tab.File.Name != "hello.go" || tab.File.Mode != RailFileSource {
		t.Fatalf("unexpected file state: %+v", tab.File)
	}
	if !tt.HasText("hello.go") {
		t.Fatalf("tab title should be the file name: %q", tt.Texts())
	}
}

// TestRailFileMarkdownPreview 验证 Markdown 默认走预览，并能在预览与源码
// 之间切换。
func TestRailFileMarkdownPreview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	root := t.TempDir()
	a.WorkspaceRoot = root
	writeTestFile(t, root, "note.md", "# 标题\n\n正文一段。\n")
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	openFilesTab(t, tt)

	click(t, tt, "note.md")
	tt.Frame()
	tab := a.ActiveRailTab()
	if tab == nil || tab.File == nil || tab.File.Mode != RailFilePreview {
		t.Fatalf("markdown should default to preview: %+v", tab)
	}
	if !tt.HasText("标题") || tt.HasText("# 标题") {
		t.Fatalf("preview should render the heading: %q", tt.Texts())
	}

	click(t, tt, "源码")
	tt.Frame()
	if a.ActiveRailTab().File.Mode != RailFileSource {
		t.Fatalf("source switch did not take: %+v", a.ActiveRailTab().File)
	}
}

// TestRailViewSource 验证差异视图旁的「查看源码」：切回源码、把视图停在
// 第一处改动，并把文件树重新展开到该文件。
func TestRailViewSource(t *testing.T) {
	a, tt := newTester(t)
	dir := filepath.Join(a.WorkspaceRoot, "internal", "deep")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, dir, "note.go", "package main\n\nconst a = 1\nconst b = 2\n")
	tt.Frame()
	openFilesTab(t, tt)

	a.OpenRailFileAt("internal/deep/note.go",
		"package main\n\nconst a = 1\nconst b = 1\n",
		"package main\n\nconst a = 1\nconst b = 2\n")
	tt.Frame()
	file := a.ActiveRailTab().File
	if file == nil || file.Mode != RailFileDiff || file.Diff == nil {
		t.Fatalf("write should open as a diff: %+v", file)
	}

	// 用户把树收起来之后，查看源码要重新展开到目标文件。
	delete(a.ExplorerExpanded, dir)
	tt.Frame()

	click(t, tt, "查看源码")
	tt.Frame()

	file = a.ActiveRailTab().File
	if file == nil || file.Mode != RailFileSource {
		t.Fatalf("view source did not switch mode: %+v", file)
	}
	// 改动在 new 文本的第 4 行（从 0 数 3），光标应停在那里。
	if pos := file.Editor.CursorPos(); pos.Line != 3 {
		t.Fatalf("caret line = %d, want 3", pos.Line)
	}
	if !a.ExplorerExpanded[dir] {
		t.Fatalf("tree not expanded to the file: %+v", a.ExplorerExpanded)
	}
}

// TestRailFileRejectsBinaryAndHuge 验证二进制与超大文件给出原因而不是空白
// 或卡死。
func TestRailFileRejectsBinaryAndHuge(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	root := t.TempDir()
	a.WorkspaceRoot = root
	if err := os.WriteFile(filepath.Join(root, "blob.bin"), []byte("ab\x00cd"), 0o644); err != nil {
		t.Fatal(err)
	}
	huge := filepath.Join(root, "huge.txt")
	f, err := os.Create(huge)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(16 << 20); err != nil {
		t.Fatal(err)
	}
	f.Close()

	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	openFilesTab(t, tt)

	click(t, tt, "blob.bin")
	tt.Frame()
	if got := a.ActiveRailTab().File.Err; !strings.Contains(got, "二进制") {
		t.Fatalf("binary file err = %q", got)
	}

	click(t, tt, "huge.txt")
	tt.Frame()
	if got := a.ActiveRailTab().File.Err; !strings.Contains(got, "太大") {
		t.Fatalf("huge file err = %q", got)
	}
}

// TestRailFileReloadsOnWatch 验证磁盘上的文件变了之后，文件标签会重新读
// 一次，并保留用户在预览与源码之间的选择。
func TestRailFileReloadsOnWatch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	root := t.TempDir()
	a.WorkspaceRoot = root
	path := filepath.Join(root, "note.md")
	writeTestFile(t, root, "note.md", "# 旧标题\n")
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	openFilesTab(t, tt)

	click(t, tt, "note.md")
	tt.Frame()
	a.ActiveRailTab().File.Mode = RailFileSource
	tt.Frame()

	if err := os.WriteFile(path, []byte("# 新标题\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.ApplyExplorerHints(root, []mygo.FileEvent{{Op: mygo.FileHint, Path: "note.md"}})
	tt.Frame()
	file := a.ActiveRailTab().File
	if !strings.Contains(file.Text, "新标题") {
		t.Fatalf("file was not reloaded: %q", file.Text)
	}
	if file.Mode != RailFileSource {
		t.Fatalf("reload should keep the chosen mode, got %d", file.Mode)
	}
}

// TestRailFileImage 验证图片按图片解码而不是当文本读。
func TestRailFileImage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	root := t.TempDir()
	a.WorkspaceRoot = root
	// 1×1 的 PNG。
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	if err := os.WriteFile(filepath.Join(root, "dot.png"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	openFilesTab(t, tt)

	click(t, tt, "dot.png")
	tt.Frame()
	file := a.ActiveRailTab().File
	if file == nil {
		t.Fatal("image file did not open")
	}
	// 这份字节不是完整 PNG，解码失败时说清原因，而不是当文本显示。
	if file.Image == nil && !strings.Contains(file.Err, "图片") {
		t.Fatalf("image neither decoded nor explained: %+v", file)
	}
}

// TestRailFileNoFolding 验证只读预览不发折叠三角：设置 NoFolding 之后行号
// 右侧不再出现可点的折叠标记。
func TestRailFileNoFolding(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	root := t.TempDir()
	a.WorkspaceRoot = root
	writeTestFile(t, root, "hello.go", "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n")
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	openFilesTab(t, tt)

	click(t, tt, "hello.go")
	tt.Frame()
	file := a.ActiveRailTab().File
	if file == nil || file.Editor == nil {
		t.Fatal("file did not open")
	}
	if !file.Editor.NoFolding {
		t.Fatal("read-only preview should turn folding off")
	}
}

// TestRailAddSnippetToChat 验证从代码视图挑的行变成带正文的附件，发消息时
// 拼进正文，而不是只报一个文件名。
func TestRailAddSnippetToChat(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	root := t.TempDir()
	a.WorkspaceRoot = root
	writeTestFile(t, root, "hello.go", "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n")

	a.AddRailSnippetToChat(filepath.Join(root, "hello.go"), 3, 5)
	if len(a.Attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(a.Attachments))
	}
	att := a.Attachments[0]
	if att.LineFrom != 3 || att.LineTo != 5 {
		t.Fatalf("line range = %d-%d, want 3-5", att.LineFrom, att.LineTo)
	}
	if !strings.Contains(att.Snippet, "func main") || !strings.Contains(att.Snippet, "println") {
		t.Fatalf("snippet = %q, want the lines' text", att.Snippet)
	}

	// 发送路径会把这些片段拼进正文；这里直接验附件内容即可（拼接逻辑在
	// 包内，外部测试看不到）。
	if !strings.Contains(att.Snippet, "func main") {
		t.Fatalf("snippet should carry the code: %q", att.Snippet)
	}
}

// TestRailAddSnippetDedupAndLimit 验证同一段不重复加，且越过上限时不再加。
func TestRailAddSnippetDedupAndLimit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	root := t.TempDir()
	a.WorkspaceRoot = root
	path := filepath.Join(root, "f.go")
	writeTestFile(t, root, "f.go", "a\nb\nc\nd\ne\nf\ng\n")

	a.AddRailSnippetToChat(path, 1, 1)
	a.AddRailSnippetToChat(path, 1, 1)
	if len(a.Attachments) != 1 {
		t.Fatalf("same range added twice: %d", len(a.Attachments))
	}
	for i := 2; i <= 6; i++ {
		a.AddRailSnippetToChat(path, i, i)
	}
	if len(a.Attachments) > 5 {
		t.Fatalf("attachments = %d, over the limit 5", len(a.Attachments))
	}
}

// TestRailSnippetLinesClamped 验证越界的行号被夹回文件范围，不会读到文件外。
func TestRailSnippetLinesClamped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	root := t.TempDir()
	a.WorkspaceRoot = root
	path := filepath.Join(root, "f.go")
	writeTestFile(t, root, "f.go", "one\ntwo\n")

	a.AddRailSnippetToChat(path, -3, 99)
	att := a.Attachments[0]
	if !strings.Contains(att.Snippet, "one") || !strings.Contains(att.Snippet, "two") {
		t.Fatalf("clamped snippet = %q", att.Snippet)
	}
}
