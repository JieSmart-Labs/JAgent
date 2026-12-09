package app_test

import (
	"math"
	"testing"
	"time"
)

// TestRailDefaultWidth 验证右栏默认宽度翻倍，且默认窗口下真的拿到这个宽
// 度，而不是被内容列下限收窄。
func TestRailDefaultWidth(t *testing.T) {
	if DefaultExplorerWidth < 2*272-1 {
		t.Fatalf("default explorer width = %v, want about twice the old 272", DefaultExplorerWidth)
	}
	a, tt := newTester(t)
	a.OpenRailTab(RailTabChooser)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	// 布局用与 root 相同的收窄规则，确认默认窗口能给出完整宽度。
	w := float32(WindowWidth)
	if room := w - DefaultSidebarWidth - 48 - MinContentWidth; room < a.ExplorerW {
		t.Fatalf("default window %v leaves only %v for the rail, want %v", w, room, a.ExplorerW)
	}
	if math.Abs(float64(a.ExplorerW-DefaultExplorerWidth)) > 0.01 {
		t.Fatalf("explorerW = %v, want %v", a.ExplorerW, DefaultExplorerWidth)
	}
}
