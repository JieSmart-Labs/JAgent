package main

import (
	"github.com/egoist/mygo/ui"
)

// topRightIcons puts the terminal and the right rail's toggle at the top
// right corner of the window, left of any window controls the platform
// draws there.
func (a *app) topRightIcons(c *ui.Context) {
	t := c.Theme()
	bar := c.TitleBar()
	band := titleBand(bar)
	const size = float32(26)
	right := bar.Right + 8

	explorer := ui.ButtonBase(c).Key("explorer-toggle").Absolute().
		Right(right).Top((band-size)/2).Size(size, size).Radius(7).Center().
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
			a.refreshExplorer()
		}
	}

	term := ui.ButtonBase(c).Key("terminal-toggle").Absolute().
		Right(right+size+4).Top((band-size)/2).Size(size, size).Radius(7).Center().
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
			a.termFocus = true
		} else {
			a.focusComposer = true
		}
	}
}

// explorerLabel names what the right rail's toggle does now.
func (a *app) explorerLabel() string {
	if a.explorerOpen {
		return "收起右侧栏"
	}
	return "展开右侧栏"
}

// iconToggleState tints a title bar button so an open panel reads at a
// glance.
func (a *app) iconToggleState(b ui.Element, t *ui.Theme, open bool) {
	switch {
	case open:
		b.Background(t.Accent.Alpha(0.12))
	case b.Hovered():
		b.Background(t.SurfaceHover.Alpha(0.6))
	}
}
