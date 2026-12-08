package main

import (
	"jagent/internal/logx"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// 右侧栏视图：选择页（新标签页）、文件树、终端。零值即选择页，展开侧栏
// 时总是先看到它。
const (
	rightViewChooser = iota
	rightViewFiles
	rightViewTerminal
)

// rightRail 绘制右侧栏：顶部标签栏与当前视图。文件复用 explorer，终端
// 使用独立的 shell 会话，与底部终端互不影响。width 是栏的完整宽度，用于
// 在窄窗口里给视图选择页做紧凑排版。
func (a *app) rightRail(c *ui.Context, width float32) {
	a.rightTabBar(c)
	switch a.rightView {
	case rightViewFiles:
		a.explorer(c)
	case rightViewTerminal:
		a.railTerminalView(c)
	default:
		a.rightViewChooser(c, width)
	}
}

// rightTabBar 是右栏顶部的标签栏：当前标签、关闭与新建。视图标签的关闭
// 回到选择页；选择页的关闭收起整个右栏。
func (a *app) rightTabBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Height(30).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Height(28).Radius(8).Gap(6).AlignItems(ui.Center).
			PaddingY(0).PaddingLeft(9).PaddingRight(5).
			Background(t.SurfaceHover.Alpha(0.55)).
			Border(1, t.Border.Alpha(0.4)).Children(func() {
			appIcon(c, a.rightTabIcon(), 14, t.TextMuted, false)
			ui.Text(c, a.rightTabLabel()).FontSize(textSmall).FontWeight(500).
				TextColor(t.Text).SingleLine().Ellipsis("…")

			closeTab := ui.ButtonBase(c).Size(18, 18).Radius(5).Center().
				Label("关闭标签页").Tooltip("关闭标签页").Cursor(ui.CursorPointer)
			closeTab.Background(hoverTint(closeTab, ui.Color{}, t.SurfaceHover.Alpha(0.8)))
			closeTab.Children(func() {
				appIcon(c, iconX, 10, t.TextMuted, closeTab.Hovered())
			})
			if closeTab.Clicked() {
				if a.rightView == rightViewChooser {
					a.explorerOpen = false
				} else {
					a.openRightView(rightViewChooser)
				}
			}
		})

		plus := ui.ButtonBase(c).Size(26, 26).Radius(7).Center().
			Label("新建标签页").Tooltip("新建标签页").Cursor(ui.CursorPointer)
		plus.Background(hoverTint(plus, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
		plus.Children(func() {
			appIcon(c, iconPlus, 14, t.TextMuted, plus.Hovered())
		})
		if plus.Clicked() {
			a.openRightView(rightViewChooser)
		}
	})
}

// rightTabLabel 返回当前标签的名称。
func (a *app) rightTabLabel() string {
	switch a.rightView {
	case rightViewFiles:
		return "文件"
	case rightViewTerminal:
		return "终端"
	default:
		return "新标签页"
	}
}

// rightTabIcon 返回当前标签的图标。
func (a *app) rightTabIcon() *ui.SVG {
	switch a.rightView {
	case rightViewFiles:
		return iconFolder
	case rightViewTerminal:
		return iconTerminal
	default:
		return iconFile
	}
}

// openRightView 切换右侧栏视图；打开终端时把焦点排到下一帧。
func (a *app) openRightView(view int) {
	if a.rightView == view {
		return
	}
	a.rightView = view
	if view == rightViewTerminal {
		a.railTerm.focus = true
	}
	logx.Verbosef("right-rail", "view=%d", view)
}

// rightViewChooser 是新标签页：把可以打开的视图做成整块可点的卡片。
// 窄栏里省掉右侧胶囊，优先保证标题与说明能读。
func (a *app) rightViewChooser(c *ui.Context, width float32) {
	t := c.Theme()
	compact := width-24 < 190
	ui.Text(c, "打开").FontSize(textHeading).FontWeight(600).
		TextColor(t.Text).MarginTop(14)
	ui.Column(c).FillWidth().MarginTop(12).Gap(8).Children(func() {
		a.rightViewCard(c, iconFolder, "文件", "浏览会话所在目录", compact, func() {
			a.openRightView(rightViewFiles)
		})
		a.rightViewCard(c, iconTerminal, "终端", "运行命令并查看输出", compact, func() {
			a.openRightView(rightViewTerminal)
		})
	})
}

// rightViewCard 是一张打开视图的卡片：图标格、标题与说明、右侧「打开」
// 胶囊。整张卡片都是按钮，点胶囊与点卡片其余部分效果一致。
func (a *app) rightViewCard(c *ui.Context, icon *ui.SVG, title, subtitle string, compact bool, open func()) {
	t := c.Theme()
	card := ui.ButtonBase(c).FillWidth().Padding(10, 10).Gap(10).Radius(12).
		AlignItems(ui.Center).Border(1, t.Border.Alpha(0.5)).
		Label("打开" + title).Tooltip("打开" + title).Cursor(ui.CursorPointer)
	card.Background(hoverTint(card, t.Surface.Alpha(0.30), t.SurfaceHover.Alpha(0.55)))
	card = pressFeedback(card)
	card.Children(func() {
		ui.Box(c).Width(36).Height(36).Radius(10).Center().
			Background(t.SurfaceHover.Alpha(0.5)).Children(func() {
			appIcon(c, icon, 18, t.Text, card.Hovered())
		})
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(textSmall).FontWeight(500).
				TextColor(t.Text).SingleLine().Ellipsis("…")
			ui.Text(c, subtitle).FontSize(textMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…")
		})
		if compact {
			return
		}

		pill := ui.Box(c).Height(26).Padding(0, 10).Radius(13).Center().
			Border(1, t.Border.Alpha(0.45))
		pill.Background(hoverTintKey(card, "pill-hover",
			t.SurfaceHover.Alpha(0.55), t.SurfaceHover.Alpha(0.9)))
		pill.Children(func() {
			ui.Text(c, "打开").FontSize(textSmall).FontWeight(500).
				TextColor(t.Text).SingleLine()
		})
	})
	if card.Clicked() {
		open()
	}
}

// railTerminalView 是右侧栏里的终端标签页：独立会话占满剩余高度，顶部
// 只保留工作区路径，以及 shell 退出后的重新启动。
func (a *app) railTerminalView(c *ui.Context) {
	t := c.Theme()
	a.railTerm.ensure(a.workspaceRoot)
	a.railTerm.checkExit()
	ui.Row(c).FillWidth().Height(26).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.workspaceRoot).FontSize(textMeta).TextColor(t.TextMuted.Alpha(0.85)).
			SingleLine().Ellipsis("…").Grow(1).Tooltip(a.workspaceRoot)
		if a.railTerm.exited {
			if b := chatAction(c, "重新启动", true); b.Clicked() {
				a.railTerm.restart()
			}
		}
	})
	ui.Box(c).FillWidth().Grow(1).PaddingTop(6).Children(func() {
		if a.railTerm.err != "" {
			terminalErrorView(c, a.railTerm.err, func() {
				logx.Noticef("terminal", "rail retry")
				a.railTerm.err = ""
				a.railTerm.focus = true
			})
			return
		}
		if a.railTerm.term == nil {
			return
		}
		terminal.View(c, a.railTerm.term).Fill().Bind(&a.railTerm.handle)
	})
}
