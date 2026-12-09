package app_test

import (
	"testing"
	"time"
)

// TestCloseRailTabWhileViewing 复现这一崩溃：两个标签时点第一个的关闭钮，
// 标签切片在视图构建中途缩短，循环剩下的下标就越界了（index out of range）。
// 视图改为按快照遍历、把动作挂到构建结束后执行，所以这一帧必须是干净的。
func TestCloseRailTabWhileViewing(t *testing.T) {
	a, tt := newTester(t)
	a.OpenRailTab(RailTabChooser)
	a.OpenRailTab(RailTabChooser)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if len(a.RailTabs) != 2 {
		t.Fatalf("setup: tabs = %d, want 2", len(a.RailTabs))
	}

	// 「关闭标签页」这个标签在每一帧里出现两次；点第一个（第一个标签）。
	if err := tt.Click("关闭标签页"); err != nil {
		t.Fatalf("click close: %v (texts %q)", err, tt.Texts())
	}
	// 崩溃发生在下一帧的构建里：这里不 panic 就说明越界已修好。
	tt.Frame()

	if len(a.RailTabs) != 1 {
		t.Fatalf("tabs = %d, want 1 after closing one", len(a.RailTabs))
	}
	if a.ViewFault != "" {
		t.Fatalf("view crashed: %q", a.ViewFault)
	}
	if a.Fault != "" {
		t.Fatalf("background fault recorded: %q", a.Fault)
	}
}

// TestMiddleClickClosesRailTab 验证滚轮按下（中键）关掉按下位置的那个标签。
// mygo 只把主键与次键的释放算作点击，中键只能靠 PressedButton 读按下状态。
func TestMiddleClickClosesRailTab(t *testing.T) {
	a, tt := newTester(t)
	a.OpenRailTab(RailTabChooser)
	a.OpenRailTab(RailTabChooser)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if len(a.RailTabs) != 2 {
		t.Fatalf("setup: tabs = %d, want 2", len(a.RailTabs))
	}

	r, ok := tt.Find("新标签页")
	if !ok {
		t.Fatalf("tab label not found; texts %q", tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.PressButton(2, x, y)
	tt.Frame()
	tt.ReleaseButton(2, x, y)
	tt.Frame()

	if len(a.RailTabs) != 1 {
		t.Fatalf("tabs = %d, want 1 after middle-clicking one", len(a.RailTabs))
	}
	if a.ViewFault != "" {
		t.Fatalf("view crashed: %q", a.ViewFault)
	}
}

// TestCloseLastRailTabWhileViewing 验证关掉最后一个标签会收起右栏，同样不能
// 在构建中途越界。
func TestCloseLastRailTabWhileViewing(t *testing.T) {
	a, tt := newTester(t)
	a.OpenRailTab(RailTabChooser)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if err := tt.Click("关闭标签页"); err != nil {
		t.Fatalf("click close: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()

	if len(a.RailTabs) != 0 {
		t.Fatalf("tabs = %d, want 0", len(a.RailTabs))
	}
	if a.ExplorerOpen {
		t.Fatal("rail should collapse when its last tab closes")
	}
	if a.ViewFault != "" {
		t.Fatalf("view crashed: %q", a.ViewFault)
	}
}

// TestOpenRailTabWhileViewing 验证点 ＋ 新建标签也不会在构建中途追加切片。
func TestOpenRailTabWhileViewing(t *testing.T) {
	a, tt := newTester(t)
	a.OpenRailTab(RailTabChooser)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if err := tt.Click("新建标签页"); err != nil {
		t.Fatalf("click plus: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()

	if len(a.RailTabs) != 2 {
		t.Fatalf("tabs = %d, want 2", len(a.RailTabs))
	}
	if a.ViewFault != "" {
		t.Fatalf("view crashed: %q", a.ViewFault)
	}
}
