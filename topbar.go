package main

import (
	"github.com/egoist/mygo/ui"
)

// topRightIcons 把终端开关放在对话洞的右上角；右侧栏展开时，右侧栏开关
// 放在文件浏览洞的右上角，收起时两个图标一起放在对话洞的右上角。
func (a *app) topRightIcons(c *ui.Context, dialog, files ui.Rect, filesOpen bool) {
	t := c.Theme()
	const size = float32(26)
	const inset = float32(8)
	w, _ := c.Size()

	// 右侧栏收起时，两个图标都在对话洞右上角，从左到右是终端、侧边展开；
	// 展开时开关移到文件浏览洞的右上角，终端占据对话洞的最右。
	explorerRight := w - (dialog.X + dialog.W) + inset
	explorerTop := dialog.Y + inset
	termRight := explorerRight
	termTop := dialog.Y + inset
	if filesOpen {
		explorerRight = w - (files.X + files.W) + inset
		explorerTop = files.Y + inset
	} else {
		termRight += size + 4
	}

	term := ui.ButtonBase(c).Key("terminal-toggle").Absolute().
		Right(termRight).Top(termTop).Size(size, size).Radius(7).Center().
		Label("终端").Cursor(ui.CursorPointer).Tooltip("终端")
	a.iconToggleState(term, t, a.termOpen)
	term.Children(func() {
		color := t.TextMuted
		if a.termOpen {
			color = t.Accent
		}
		appIcon(c, iconTerminal, 16, color, term.Hovered())
	})
	if term.Clicked() {
		a.termOpen = !a.termOpen
		if a.termOpen {
			a.term.focus = true
		} else {
			a.focusComposer = true
		}
	}

	// 右侧栏开关：收起时在对话洞最右。
	explorer := ui.ButtonBase(c).Key("explorer-toggle").Absolute().
		Right(explorerRight).Top(explorerTop).Size(size, size).Radius(7).Center().
		Label(a.explorerLabel()).Cursor(ui.CursorPointer).Tooltip(a.explorerLabel())
	a.iconToggleState(explorer, t, a.explorerOpen)
	explorer.Children(func() {
		icon, color := iconPanelRightOpen, t.TextMuted
		if a.explorerOpen {
			icon, color = iconPanelRightClose, t.Accent
		}
		appIcon(c, icon, 16, color, explorer.Hovered())
	})
	if explorer.Clicked() {
		a.explorerOpen = !a.explorerOpen
		if a.explorerOpen {
			// 展开时先回到视图块选择页，而不是接着上次的视图。
			a.rightView = rightViewChooser
		}
	}
}

// explorerLabel 返回右侧栏开关当前动作的名称。
func (a *app) explorerLabel() string {
	if a.explorerOpen {
		return "收起右侧栏"
	}
	return "展开右侧栏"
}

// iconToggleState 给标题栏按钮着色，让已展开的面板一眼可辨。
func (a *app) iconToggleState(b ui.Element, t *ui.Theme, open bool) {
	if open {
		b.Background(t.Accent.Alpha(0.12))
	} else {
		b.Background(hoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
	}
}
