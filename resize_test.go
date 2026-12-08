package main

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// dragAcross 先悬停让高光线出现，再在 (x, y) 按下，移动 (dx, dy) 后松开，
// 每次移动都重建一帧。
func dragAcross(t *testing.T, tt *ui.Tester, x, y, dx, dy float32) {
	t.Helper()
	tt.Move(x, y)
	tt.Frame()
	tt.Press(x, y)
	tt.Frame()
	tt.Move(x+dx, y+dy)
	tt.Frame()
	tt.Release(x+dx, y+dy)
	tt.Frame()
	tt.Advance(10 * time.Millisecond)
	tt.Frame()
}

// TestSidebarBandResizes 验证侧栏与对话之间玻璃带的拖动。
func TestSidebarBandResizes(t *testing.T) {
	a, tt := newTester(t)
	tt.Frame()
	dragAcross(t, tt, defaultSidebarWidth, 300, 40, 0)
	if want := float32(defaultSidebarWidth + 40); math.Abs(float64(a.sidebarW-want)) > 0.01 {
		t.Fatalf("sidebarW = %v, want %v", a.sidebarW, want)
	}

	// 越过上限时停在上限。
	dragAcross(t, tt, a.sidebarW, 300, 1000, 0)
	if a.sidebarW != sidebarMaxWidth {
		t.Fatalf("sidebarW = %v, want max %v", a.sidebarW, sidebarMaxWidth)
	}

	// 双击回到默认宽度。
	tt.ClickAt(a.sidebarW, 300)
	tt.Frame()
	tt.ClickAt(a.sidebarW, 300)
	tt.Frame()
	if a.sidebarW != defaultSidebarWidth {
		t.Fatalf("sidebarW = %v, want reset %v", a.sidebarW, defaultSidebarWidth)
	}
}

// TestExplorerBandResizes 验证对话与右侧文件栏之间玻璃带的拖动。
func TestExplorerBandResizes(t *testing.T) {
	a, tt := newTester(t)
	a.explorerOpen = true
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	x := float32(windowWidth) - defaultExplorerWidth - holeEdge/2
	dragAcross(t, tt, x, 300, -40, 0)
	if want := float32(defaultExplorerWidth + 40); math.Abs(float64(a.explorerW-want)) > 0.01 {
		t.Fatalf("explorerW = %v, want %v", a.explorerW, want)
	}
}

// TestTerminalBandResizes 验证对话与终端之间玻璃带的拖动，以及双击复位。
func TestTerminalBandResizes(t *testing.T) {
	a, tt := newTester(t)
	a.term.err = "占位"
	a.termOpen = true
	tt.Frame()

	y := float32(windowHeight) - holeEdge - defaultTerminalHeight - holeEdge/2
	dragAcross(t, tt, 540, y, 0, -40)
	if want := float32(defaultTerminalHeight + 40); math.Abs(float64(a.termHeight-want)) > 0.01 {
		t.Fatalf("termHeight = %v, want %v", a.termHeight, want)
	}

	// 越界时停在终端最小高度。
	y = float32(windowHeight) - holeEdge - a.termHeight - holeEdge/2
	dragAcross(t, tt, 540, y, 0, 1000)
	if a.termHeight != terminalMinHeight {
		t.Fatalf("termHeight = %v, want min %v", a.termHeight, terminalMinHeight)
	}

	// 双击回到默认高度。
	y = float32(windowHeight) - holeEdge - a.termHeight - holeEdge/2
	tt.ClickAt(540, y)
	tt.Frame()
	tt.ClickAt(540, y)
	tt.Frame()
	if a.termHeight != defaultTerminalHeight {
		t.Fatalf("termHeight = %v, want reset %v", a.termHeight, defaultTerminalHeight)
	}
}
