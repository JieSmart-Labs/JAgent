package app

import (
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// explorerLabel 返回右侧栏开关当前动作的名称。
func (a *App) ExplorerLabel() string {
	if a.ExplorerOpen {
		return "收起右侧栏"
	}
	return "展开右侧栏"
}

// IconToggleState 给标题栏按钮着色，让已展开的面板一眼可辨。
func (a *App) IconToggleState(b ui.Element, t *ui.Theme, open bool) {
	if open {
		b.Background(t.Accent.Alpha(0.12))
	} else {
		b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
	}
}
