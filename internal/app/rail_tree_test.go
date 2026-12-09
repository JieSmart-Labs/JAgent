package app_test

import (
	"math"
	"path/filepath"
	"strings"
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

// TestRailTabBarAlignedWithToggle 验证标签栏与右上角的右侧栏开关同高齐平：
// 两者的上边与高度完全一致，且标签不压到开关。
func TestRailTabBarAlignedWithToggle(t *testing.T) {
	a, tt := newTester(t)
	a.OpenRailTab(RailTabChooser)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	tab, ok := tt.Access("新标签页")
	if !ok {
		t.Fatalf("tab chip not found: %+v", tt.AccessAll())
	}
	toggle, ok := tt.Access("收起右侧栏")
	if !ok {
		t.Fatalf("rail toggle not found")
	}
	if diff := tab.Bounds.Y - toggle.Bounds.Y; diff < -1 || diff > 1 {
		t.Fatalf("tab top %.1f vs toggle top %.1f, want them level", tab.Bounds.Y, toggle.Bounds.Y)
	}
	if tab.Bounds.H != toggle.Bounds.H {
		t.Fatalf("tab height %.1f vs toggle height %.1f", tab.Bounds.H, toggle.Bounds.H)
	}
	if gap := toggle.Bounds.X - (tab.Bounds.X + tab.Bounds.W); gap < 0 {
		t.Fatalf("tab overlaps the toggle by %.1f", -gap)
	}
}

// TestRailPathBar 验证标签下面那行：面包屑从工作区名到文件名，右侧是打开
// 方式按钮。
func TestRailPathBar(t *testing.T) {
	a, tt := railFilesTester(t)
	click(t, tt, "main.go")
	tt.Frame()

	file := a.ActiveRailTab().File
	if file == nil {
		t.Fatal("file did not open")
	}
	parts := a.RailBreadcrumb(file.Path)
	if len(parts) < 2 || parts[0] != filepath.Base(a.WorkspaceRoot) || parts[len(parts)-1] != "main.go" {
		t.Fatalf("breadcrumb = %q, want workspace name first and file name last", parts)
	}
	for _, part := range parts {
		if !tt.HasText(part) {
			t.Fatalf("breadcrumb missing segment %q in %q", part, tt.Texts())
		}
	}
	if !tt.HasText("打开方式") {
		t.Fatalf("opener button missing: %q", tt.Texts())
	}
}

// TestRailBreadcrumbOutsideWorkspace 验证工作区外的文件从路径开头拆，仍然
// 以文件名结尾。
func TestRailBreadcrumbOutsideWorkspace(t *testing.T) {
	a, _ := newTester(t)
	path := filepath.Join(string(filepath.Separator), "tmp", "other", "note.txt")
	parts := a.RailBreadcrumb(path)
	if parts[len(parts)-1] != "note.txt" {
		t.Fatalf("breadcrumb = %q, want note.txt last", parts)
	}
	if got := strings.Join(parts, "/"); got != "tmp/other/note.txt" {
		t.Fatalf("breadcrumb = %q", got)
	}
}

// TestRailOpenerMenu 验证「打开方式」按钮与它的菜单：默认程序总在，查到
// 系统应用时逐个列出，第一项是系统默认。查询在后台进行，这里等它完成。
func TestRailOpenerMenu(t *testing.T) {
	a, tt := railFilesTester(t)
	click(t, tt, "main.go")
	tt.Frame()

	file := a.ActiveRailTab().File
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !a.RailOpenersFor(file.Path).Loading {
			break
		}
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
	openers := a.RailOpenersFor(file.Path)
	if openers.Loading {
		t.Fatalf("opener lookup did not finish: %+v", openers)
	}

	if err := tt.Click("打开方式"); err != nil && !tt.HasText("打开") {
		t.Fatalf("opener button click: %v (%q)", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("默认程序") {
		t.Fatalf("menu missing the default opener: %q", tt.Texts())
	}
	for _, opener := range openers.Items {
		if !tt.HasText(opener.Name) {
			t.Fatalf("menu missing opener %q: %q", opener.Name, tt.Texts())
		}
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
