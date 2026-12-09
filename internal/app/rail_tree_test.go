package app_test

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// railFilesTester 打开右栏的文件标签，返回应用与测试器。
func railFilesTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a, tt := newTester(t)
	tt.Frame()
	openFilesTab(t, tt)
	return a, tt
}

// TestRailFileContextMenu 验证文件行的右键菜单四项：加入对话、在文件管理器
// 中打开、复制相对路径与绝对路径。
func TestRailFileContextMenu(t *testing.T) {
	a, tt := railFilesTester(t)
	path := filepath.Join(a.WorkspaceRoot, "main.go")

	if err := tt.RightClick("main.go"); err != nil {
		t.Fatalf("right click: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	for _, want := range []string{"添加到对话", "在文件管理器中打开", "复制相对路径", "复制绝对路径"} {
		if !tt.HasText(want) {
			t.Fatalf("menu missing %q: %q", want, tt.Texts())
		}
	}

	var copied string
	a.Clipboard = func(s string) { copied = s }
	click(t, tt, "复制相对路径")
	tt.Frame()
	if copied != "main.go" {
		t.Fatalf("relative path = %q, want main.go", copied)
	}

	if err := tt.RightClick("main.go"); err != nil {
		t.Fatalf("right click again: %v", err)
	}
	tt.Frame()
	click(t, tt, "复制绝对路径")
	tt.Frame()
	if copied != path {
		t.Fatalf("absolute path = %q, want %q", copied, path)
	}

	if err := tt.RightClick("main.go"); err != nil {
		t.Fatalf("right click for attachment: %v", err)
	}
	tt.Frame()
	click(t, tt, "添加到对话")
	tt.Frame()
	if len(a.Attachments) != 1 || a.Attachments[0].Path != path {
		t.Fatalf("attachments = %+v", a.Attachments)
	}
}

// TestRailTreeWidthDraggable 验证树与内容之间的分隔带能拖动左树宽度，双击
// 复位。
func TestRailTreeWidthDraggable(t *testing.T) {
	a, tt := railFilesTester(t)
	if a.RailTreeWidth() != DefaultRailTreeWidth {
		t.Fatalf("tree width = %v, want default %v", a.RailTreeWidth(), DefaultRailTreeWidth)
	}

	// 分隔带位于右栏左缘（含 12 的栏内边距）加树宽处，纵向取内容中部。
	bandX := func() float32 {
		return float32(WindowWidth-DefaultExplorerWidth) + 12 + a.RailTreeWidth() + ResizeBand/2
	}
	dragAcross(t, tt, bandX(), 300, 40, 0)
	if want := float32(DefaultRailTreeWidth + 40); math.Abs(float64(a.RailTreeWidth()-want)) > 1 {
		t.Fatalf("tree width = %v, want about %v", a.RailTreeWidth(), want)
	}

	// 双击回到默认宽度。
	tt.ClickAt(bandX(), 300)
	tt.Frame()
	tt.ClickAt(bandX(), 300)
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	tt.Frame()
	if a.RailTreeWidth() != DefaultRailTreeWidth {
		t.Fatalf("tree width = %v after double click, want %v", a.RailTreeWidth(), DefaultRailTreeWidth)
	}
}

// TestRailTreeRowsAlignLeft 验证树行贴在左树列左边，而不是被 ButtonBase
// 的默认居中推到列中间。
func TestRailTreeRowsAlignLeft(t *testing.T) {
	_, tt := railFilesTester(t)
	info, ok := tt.Access("main.go")
	if !ok {
		t.Fatalf("tree row main.go not found in %+v", tt.AccessAll())
	}
	// 右栏左缘 + 12 的栏内边距；行本身再有 6 的缩进，因此起点应落在 20 上下。
	panelLeft := float32(WindowWidth - DefaultExplorerWidth)
	if got := info.Bounds.X - panelLeft; got > 40 {
		t.Fatalf("tree row starts %.0f into the rail, want it near the left edge", got)
	}
}

// TestRailTreeVisible 验证文件树在文件标签里可见（左树右内容的左半边）。
func TestRailTreeVisible(t *testing.T) {
	_, tt := railFilesTester(t)
	for _, want := range []string{"go.mod", "main.go"} {
		if !tt.HasText(want) {
			t.Fatalf("tree missing %q: %q", want, tt.Texts())
		}
	}
}
