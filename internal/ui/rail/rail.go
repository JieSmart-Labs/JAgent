package rail

import (
	"jagent/internal/app"
	"jagent/internal/logx"
	uiexplorer "jagent/internal/ui/explorer"
	"jagent/internal/ui/kit"
	uiterminal "jagent/internal/ui/terminal"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// rightTabBar 是右栏顶部的标签栏：当前标签、关闭与新建。视图标签的关闭
// 回到选择页；选择页的关闭收起整个右栏。
func rightTabBar(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Height(30).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Height(28).Radius(8).Gap(6).AlignItems(ui.Center).
			PaddingY(0).PaddingLeft(9).PaddingRight(5).
			Background(t.SurfaceHover.Alpha(0.55)).
			Border(1, t.Border.Alpha(0.4)).Children(func() {
			kit.AppIcon(c, rightTabIcon(a), 14, t.TextMuted, false)
			ui.Text(c, a.RightTabLabel()).FontSize(kit.TextSmall).FontWeight(500).
				TextColor(t.Text).SingleLine().Ellipsis("…")

			closeTab := ui.ButtonBase(c).Size(18, 18).Radius(5).Center().
				Label("关闭标签页").Tooltip("关闭标签页").Cursor(ui.CursorPointer)
			closeTab.Background(kit.HoverTint(closeTab, ui.Color{}, t.SurfaceHover.Alpha(0.8)))
			closeTab.Children(func() {
				kit.AppIcon(c, kit.IconX, 10, t.TextMuted, closeTab.Hovered())
			})
			if closeTab.Clicked() {
				if a.RightView == app.RightViewChooser {
					a.ExplorerOpen = false
				} else {
					a.OpenRightView(app.RightViewChooser)
				}
			}
		})

		plus := ui.ButtonBase(c).Size(26, 26).Radius(7).Center().
			Label("新建标签页").Tooltip("新建标签页").Cursor(ui.CursorPointer)
		plus.Background(kit.HoverTint(plus, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
		plus.Children(func() {
			kit.AppIcon(c, kit.IconPlus, 14, t.TextMuted, plus.Hovered())
		})
		if plus.Clicked() {
			a.OpenRightView(app.RightViewChooser)
		}
	})
}

// app.RightViewChooser 是新标签页：把可以打开的视图做成整块可点的卡片。
// 窄栏里省掉右侧胶囊，优先保证标题与说明能读。
func rightViewChooserView(a *app.App, c *ui.Context, width float32) {
	t := c.Theme()
	compact := width-24 < 190
	ui.Text(c, "打开").FontSize(kit.TextHeading).FontWeight(600).
		TextColor(t.Text).MarginTop(14)
	ui.Column(c).FillWidth().MarginTop(12).Gap(8).Children(func() {
		rightViewCard(a, c, kit.IconFolder, "文件", "浏览会话所在目录", compact, func() {
			a.OpenRightView(app.RightViewFiles)
		})
		rightViewCard(a, c, kit.IconTerminal, "终端", "运行命令并查看输出", compact, func() {
			a.OpenRightView(app.RightViewTerminal)
		})
	})
}

// rightViewCard 是一张打开视图的卡片：图标格、标题与说明、右侧「打开」
// 胶囊。整张卡片都是按钮，点胶囊与点卡片其余部分效果一致。
func rightViewCard(a *app.App, c *ui.Context, icon *ui.SVG, title, subtitle string, compact bool, open func()) {
	t := c.Theme()
	card := ui.ButtonBase(c).FillWidth().Padding(10, 10).Gap(10).Radius(12).
		AlignItems(ui.Center).Border(1, t.Border.Alpha(0.5)).
		Label("打开" + title).Tooltip("打开" + title).Cursor(ui.CursorPointer)
	card.Background(kit.HoverTint(card, t.Surface.Alpha(0.30), t.SurfaceHover.Alpha(0.55)))
	card = kit.PressFeedback(card)
	card.Children(func() {
		ui.Box(c).Width(36).Height(36).Radius(10).Center().
			Background(t.SurfaceHover.Alpha(0.5)).Children(func() {
			kit.AppIcon(c, icon, 18, t.Text, card.Hovered())
		})
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(kit.TextSmall).FontWeight(500).
				TextColor(t.Text).SingleLine().Ellipsis("…")
			ui.Text(c, subtitle).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…")
		})
		if compact {
			return
		}

		pill := ui.Box(c).Height(26).Padding(0, 10).Radius(13).Center().
			Border(1, t.Border.Alpha(0.45))
		pill.Background(kit.HoverTintKey(card, "pill-hover",
			t.SurfaceHover.Alpha(0.55), t.SurfaceHover.Alpha(0.9)))
		pill.Children(func() {
			ui.Text(c, "打开").FontSize(kit.TextSmall).FontWeight(500).
				TextColor(t.Text).SingleLine()
		})
	})
	if card.Clicked() {
		open()
	}
}

// railTerminalView 是右侧栏里的终端标签页：独立会话占满剩余高度，顶部
// 只保留工作区路径，以及 shell 退出后的重新启动。
func railTerminalView(a *app.App, c *ui.Context) {
	t := c.Theme()
	a.RailTerm.Ensure(a.WorkspaceRoot)
	a.RailTerm.CheckExit()
	ui.Row(c).FillWidth().Height(26).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.WorkspaceRoot).FontSize(kit.TextMeta).TextColor(t.TextMuted.Alpha(0.85)).
			SingleLine().Ellipsis("…").Grow(1).Tooltip(a.WorkspaceRoot)
		if a.RailTerm.Exited {
			if b := kit.ChatAction(c, "重新启动", true); b.Clicked() {
				a.RailTerm.Restart()
			}
		}
	})
	ui.Box(c).FillWidth().Grow(1).PaddingTop(6).Children(func() {
		if a.RailTerm.Err != "" {
			uiterminal.TerminalErrorView(c, a.RailTerm.Err, func() {
				logx.Noticef("terminal", "rail retry")
				a.RailTerm.Err = ""
				a.RailTerm.Focus = true
			})
			return
		}
		if a.RailTerm.Term == nil {
			return
		}
		terminal.View(c, a.RailTerm.Term).Fill().Bind(&a.RailTerm.Handle)
	})
}

// View 绘制右侧栏：顶部标签栏与当前视图。文件复用 explorer，终端
// 使用独立的 shell 会话，与底部终端互不影响。width 是栏的完整宽度，用于
// 在窄窗口里给视图选择页做紧凑排版。
func View(a *app.App, c *ui.Context, width float32) {
	rightTabBar(a, c)
	switch a.RightView {
	case app.RightViewFiles:
		uiexplorer.View(a, c)
	case app.RightViewTerminal:
		railTerminalView(a, c)
	default:
		rightViewChooserView(a, c, width)
	}
}

// rightTabIcon 返回当前右栏标签的图标。
func rightTabIcon(a *app.App) *ui.SVG {
	switch a.RightView {
	case app.RightViewFiles:
		return kit.IconFolder
	case app.RightViewTerminal:
		return kit.IconTerminal
	default:
		return kit.IconFile
	}
}
