package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestRightRailViews 验证展开右栏先看到视图块，打开文件/终端后标签切换，
// 关闭标签回到选择页，且右栏终端不会连带打开底部终端。
func TestRightRailViews(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "root.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.WorkspaceRoot = root
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()

	click(t, tt, "展开右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	for _, want := range []string{"新标签页", "打开", "文件", "终端"} {
		if !tt.HasText(want) {
			t.Fatalf("chooser missing %q in %q", want, tt.Texts())
		}
	}

	click(t, tt, "打开文件")
	tt.Frame()
	if tt.HasText("新标签页") {
		t.Fatalf("chooser should be replaced: %q", tt.Texts())
	}
	if !tt.HasText("root.txt") {
		t.Fatalf("file view missing tree: %q", tt.Texts())
	}
	if a.RightView != RightViewFiles {
		t.Fatalf("rightView = %d, want files", a.RightView)
	}

	click(t, tt, "关闭标签页")
	tt.Frame()
	if a.RightView != RightViewChooser || !tt.HasText("新标签页") {
		t.Fatalf("close tab should return to chooser: view=%d texts=%q", a.RightView, tt.Texts())
	}

	click(t, tt, "打开文件")
	tt.Frame()
	click(t, tt, "新建标签页")
	tt.Frame()
	if a.RightView != RightViewChooser {
		t.Fatalf("new tab should show chooser, view=%d", a.RightView)
	}

	// 终端视图只画错误状态，避免测试里启动真实 shell。
	a.RailTerm.Err = "缺少 libghostty-vt"
	click(t, tt, "打开终端")
	tt.Frame()
	if a.RightView != RightViewTerminal {
		t.Fatalf("rightView = %d, want terminal", a.RightView)
	}
	if !tt.HasText("终端不可用") || !tt.HasText("缺少 libghostty-vt") {
		t.Fatalf("rail terminal error missing: %q", tt.Texts())
	}
	if a.TermOpen {
		t.Fatalf("rail terminal must not open the bottom panel")
	}

	// 收起再展开：回到选择页，而不是上次的终端视图。
	click(t, tt, "收起右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	click(t, tt, "展开右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.RightView != RightViewChooser {
		t.Fatalf("reopen should show chooser, view=%d", a.RightView)
	}

	// 选择页的关闭按钮收起整个右栏。
	click(t, tt, "关闭标签页")
	tt.Frame()
	if a.ExplorerOpen {
		t.Fatalf("closing the chooser tab should collapse the rail")
	}
}
