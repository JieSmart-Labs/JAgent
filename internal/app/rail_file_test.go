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

// TestRailFileRejectsBinaryAndHuge 验证二进制与超大文件给出原因而不是空白
// 或卡死。
func TestRailFileRejectsBinaryAndHuge(t *testing.T) {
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
