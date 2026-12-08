package terminal

import (
	"jagent/internal/app"
	"jagent/internal/logx"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// terminalCloseButton 隐藏底部面板；shell 继续运行。
func terminalCloseButton(a *app.App, c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c).Size(22, 22).Radius(6).Center().
		Label("关闭终端").Cursor(ui.CursorPointer).Tooltip("关闭终端")
	b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
	b.Children(func() {
		kit.AppIcon(c, kit.IconX, 12, t.TextMuted, b.Hovered())
	})
	if b.Clicked() {
		a.TermOpen = false
		a.FocusComposer = true
	}
}

// terminalErrorView 说明 shell 为何无法启动，并提供重试。底部面板与右侧栏
// 终端共用，retry 由调用方决定清掉哪个会话的错误。
func TerminalErrorView(c *ui.Context, message string, retry func()) {
	t := c.Theme()
	ui.Box(c).Fill().Center().Children(func() {
		ui.Column(c).MaxWidth(420).Gap(8).AlignItems(ui.Center).Children(func() {
			kit.AppIcon(c, kit.IconCircleAlert, 18, t.Danger, false)
			ui.Text(c, "终端不可用").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text)
			ui.Text(c, message).FontSize(kit.TextMeta).TextColor(t.TextMuted)
			if b := kit.ChatAction(c, "重试", true); b.Clicked() {
				retry()
			}
		})
	})
}

// terminalPanel 是底部窗格：运行中的 shell，带一个显示文件夹和关闭动作的
// 小标题栏。
func View(a *app.App, c *ui.Context) {
	t := c.Theme()
	a.Term.Ensure(a.WorkspaceRoot)
	a.Term.CheckExit()
	panel := ui.Column(c).FillWidth().FillHeight().ClipInset(0, 0, 0, 0, app.HoleRadius)
	panel.Children(func() {
		ui.Row(c).FillWidth().Height(32).Gap(7).AlignItems(ui.Center).
			PaddingY(0).PaddingLeft(12).PaddingRight(6).Children(func() {
			kit.AppIcon(c, kit.IconTerminal, 13, t.TextMuted, false)
			ui.Text(c, "终端").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.TextMuted)
			ui.Text(c, a.WorkspaceRoot).FontSize(kit.TextMeta).TextColor(t.TextMuted.Alpha(0.85)).
				SingleLine().Ellipsis("…").Grow(1).Tooltip(a.WorkspaceRoot)
			if a.Term.Exited {
				if b := kit.ChatAction(c, "重新启动", true); b.Clicked() {
					a.Term.Restart()
				}
			}
			terminalCloseButton(a, c)
		})
		ui.Box(c).FillWidth().Grow(1).
			PaddingLeft(4).PaddingRight(4).PaddingBottom(4).Children(func() {
			if a.Term.Err != "" {
				TerminalErrorView(c, a.Term.Err, func() {
					logx.Noticef("terminal", "bottom retry")
					a.Term.Err = ""
					a.Term.Focus = true
				})
				return
			}
			if a.Term.Term == nil {
				return
			}
			terminal.View(c, a.Term.Term).Fill().Bind(&a.Term.Handle)
		})
	})
}
