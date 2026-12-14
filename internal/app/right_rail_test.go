package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestRightRailTabs 验证右栏是真正的多标签：展开先看到选择页，选择文件或
// 终端后原地变成对应标签，新建标签追加而不是替换，关掉最后一个标签收起
// 右栏。
func TestRightRailTabs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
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
	if len(a.RailTabs) != 1 || a.RailTabs[0].Kind != RailTabChooser {
		t.Fatalf("expand should open one chooser tab: %+v", a.RailTabs)
	}
	for _, want := range []string{"新标签页", "打开", "文件", "终端"} {
		if !tt.HasText(want) {
			t.Fatalf("chooser missing %q in %q", want, tt.Texts())
		}
	}

	// 选择页原地变成文件标签，不留下空的标签页。
	click(t, tt, "打开文件")
	tt.Frame()
	if len(a.RailTabs) != 1 || a.RailTabs[0].Kind != RailTabFiles {
		t.Fatalf("chooser should become the file tab: %+v", a.RailTabs)
	}
	if !tt.HasText("root.txt") {
		t.Fatalf("file tab missing tree: %q", tt.Texts())
	}

	// 新建追加一个标签，前面那个文件标签保留。
	click(t, tt, "新建标签页")
	tt.Frame()
	if len(a.RailTabs) != 2 || a.RailActive != 1 || a.RailTabs[1].Kind != RailTabChooser {
		t.Fatalf("new tab should append a chooser: %+v active=%d", a.RailTabs, a.RailActive)
	}

	// 终端标签各自持有会话，测试里只画错误态，避免启动真实 shell。
	click(t, tt, "打开终端")
	tt.Frame()
	if len(a.RailTabs) != 2 || a.RailTabs[1].Kind != RailTabTerminal {
		t.Fatalf("chooser should become the terminal tab: %+v", a.RailTabs)
	}
	a.RailTabs[1].Term.Err = "缺少 libghostty-vt"
	tt.Frame()
	if !tt.HasText("终端不可用") || !tt.HasText("缺少 libghostty-vt") {
		t.Fatalf("rail terminal error missing: %q", tt.Texts())
	}
	if a.TermOpen {
		t.Fatalf("rail terminal must not open the bottom panel")
	}

	// 切回文件标签，树还在，终端标签的错误状态不受影响。
	a.ActivateRailTab(0)
	tt.Frame()
	if !tt.HasText("root.txt") {
		t.Fatalf("switching back should keep the file tab: %q", tt.Texts())
	}
	if a.RailTabs[1].Term.Err != "缺少 libghostty-vt" {
		t.Fatalf("terminal tab lost its state: %+v", a.RailTabs[1].Term)
	}

	// 关掉活动标签后选中邻居；关掉最后一个收起右栏。
	a.CloseRailTab(0)
	tt.Frame()
	if len(a.RailTabs) != 1 || a.RailTabs[0].Kind != RailTabTerminal {
		t.Fatalf("closing the first tab should leave the terminal: %+v", a.RailTabs)
	}
	a.CloseRailTab(0)
	tt.Frame()
	if a.ExplorerOpen || len(a.RailTabs) != 0 {
		t.Fatalf("closing the last tab should collapse: open=%v tabs=%+v", a.ExplorerOpen, a.RailTabs)
	}
}

// TestRightRailKeepsTabsWhenReopened 验证重新展开右栏时接着上次的标签，
// 而不是又添一张空的选择页。
func TestRightRailKeepsTabsWhenReopened(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.WorkspaceRoot = t.TempDir()
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()

	click(t, tt, "展开右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	click(t, tt, "打开文件")
	tt.Frame()

	click(t, tt, "收起右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	click(t, tt, "展开右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if len(a.RailTabs) != 1 || a.RailTabs[0].Kind != RailTabFiles {
		t.Fatalf("reopen should keep the file tab: %+v", a.RailTabs)
	}
}
