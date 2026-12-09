package app

import (
	"jagent/internal/logx"
)

// 右侧栏视图：选择页（新标签页）、文件树、终端。零值即选择页，展开侧栏
// 时总是先看到它。
const (
	RightViewChooser = iota
	RightViewFiles
	RightViewTerminal
)

// rightTabLabel 返回当前标签的名称。
func (a *App) RightTabLabel() string {
	switch a.RightView {
	case RightViewFiles:
		return "文件"
	case RightViewTerminal:
		return "终端"
	default:
		return "新标签页"
	}
}

// openRightView 切换右侧栏视图；打开终端时把焦点排到下一帧。
func (a *App) OpenRightView(view int) {
	if a.RightView == view {
		return
	}
	a.RightView = view
	if view == RightViewTerminal {
		a.RailTerm.Focus = true
	}
	logx.Verbosef("right-rail", "view=%d", view)
}
