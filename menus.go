package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// menuPanel gives a popover panel the frosted look the composer's menus
// share.
func menuPanel(c *ui.Context, p ui.Element, width float32, t *ui.Theme) ui.Element {
	p = p.Width(width).Padding(6).Radius(24).
		Shadow(0, 18, 44, 0, ui.RGBA(0, 0, 0, 0.42)).
		AttachEdgeMargin(8)
	frostPanel(p, t, 26)
	return p
}

// menuTitle is the small heading above a section of a menu.
func menuTitle(c *ui.Context, title string, t *ui.Theme) {
	ui.Row(c).FillWidth().Padding(2, 6).Children(func() {
		ui.Text(c, title).FontSize(textMeta).FontWeight(500).TextColor(t.Text)
	})
}

// permissionMenu offers the three approval modes with their icons and
// explanations. The full access mode runs amber, as the reference marks it.
func (a *app) permissionMenu(c *ui.Context, anchor ui.Element) {
	t := c.Theme()
	ui.PopoverBase(c, anchor, &a.permissionOpen, func(p ui.Element) {
		p = menuPanel(c, p, 288, t)
		p.Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				for i, mode := range permissionList {
					selected := i == a.permission
					full := i == 2
					row := ui.Row(c).Height(50).Padding(8).Gap(7).Radius(12).
						AlignItems(ui.Start).Cursor(ui.CursorPointer)
					if row.Hovered() {
						if full {
							row.Background(permissionColor(2, t).Alpha(0.12))
						} else {
							row.Background(t.SurfaceHover)
						}
					}
					row.Children(func() {
						iconColor := t.TextMuted
						titleColor := t.Text
						detailColor := t.TextMuted
						if full {
							iconColor = permissionColor(2, t)
							titleColor = permissionColor(2, t)
							detailColor = permissionColor(2, t).Alpha(0.8)
						}
						ui.Box(c).Width(14).MarginTop(2).Children(func() {
							appIcon(c, permissionIcon(i), 14, iconColor, row.Hovered())
						})
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, mode.Label).FontSize(textSmall).FontWeight(500).TextColor(titleColor).SingleLine()
							ui.Text(c, mode.Detail).FontSize(textMeta).TextColor(detailColor).SingleLine().Ellipsis("…")
						})
						if selected {
							appIcon(c, iconCheck, 11, iconColor, row.Hovered()).MarginTop(2)
						}
					})
					if row.Clicked() {
						a.permission = i
						a.permissionOpen = false
						a.composer.Focus(c)
					}
				}
			})
		})
	})
}

// modelMenu lists the models, then the effort slider and its stops under
// a rule.
func (a *app) modelMenu(c *ui.Context, anchor ui.Element) {
	t := c.Theme()
	if a.modelOpen {
		// The clouds animate while the menu shows.
		c.After(16 * time.Millisecond)
	}
	ui.PopoverBase(c, anchor, &a.modelOpen, func(p ui.Element) {
		p = menuPanel(c, p, 264, t)
		p.Children(func() {
			menuTitle(c, "模型", t)
			models := a.models()
			ui.Scroll(c).FillWidth().MaxHeight(140).Children(func() {
				ui.Column(c).FillWidth().Gap(1).Children(func() {
					for i, m := range models {
						selected := i == a.model
						row := ui.Row(c).Height(34).Padding(8, 10).Gap(4).Radius(12).
							AlignItems(ui.Center).Cursor(ui.CursorPointer)
						switch {
						case selected:
							selectedPane(row, t)
						case row.Hovered():
							row.Background(t.SurfaceHover.Alpha(0.5))
						}
						row.Children(func() {
							weight := 400
							color := t.TextMuted
							if selected {
								weight, color = 500, t.Text
							}
							ui.Text(c, m.Name).FontSize(textSmall).FontWeight(weight).TextColor(color).
								Grow(1).SingleLine().Ellipsis("…")
							if m.Provider != "" {
								ui.Text(c, m.Provider).FontSize(textMeta).TextColor(t.TextMuted).
									MaxWidth(70).SingleLine().Ellipsis("…")
							}
						})
						if row.Clicked() {
							a.setModel(i)
						}
					}
					if len(models) == 0 {
						ui.Text(c, "还没有模型").FontSize(textMeta).TextColor(t.TextMuted).
							Padding(6, 10)
					}
				})
			})
			a.syncLevel()
			ui.Divider(c).Margin(6, 6)

			menuTitle(c, "推理强度", t)
			levels := a.currentLevels()
			ui.Column(c).FillWidth().Padding(0, 6).Children(func() {
				a.levelSlider(c, levels)
				a.levelLabels(c, levels)
			})
		})
	})
}

// levelLabels are the clickable stops under the strength slider.
func (a *app) levelLabels(c *ui.Context, levels []string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Justify(ui.SpaceBetween).Padding(3, 0, 4, 0).Children(func() {
		for i, level := range levels {
			selected := i == a.level
			color, weight := t.TextMuted, 400
			if selected {
				color, weight = effortTextColor(i, len(levels), t), 600
			}
			b := ui.ButtonBase(c).Height(23).Padding(3, 2).Radius(6).
				Label("推理强度：" + level).Cursor(ui.CursorPointer)
			if b.Hovered() && !selected {
				color = t.Text
			}
			b.Children(func() {
				ui.Text(c, level).FontSize(textMeta).FontWeight(weight).TextColor(color).SingleLine()
			})
			if b.Clicked() {
				a.levelValue = float64(i)
				a.level = i
			}
		}
	})
}

// plusMenu attaches a file, then offers the three kinds of reference the
// composer can insert.
func (a *app) plusMenu(c *ui.Context, anchor ui.Element) {
	t := c.Theme()
	ui.PopoverBase(c, anchor, &a.plusOpen, func(p ui.Element) {
		p = menuPanel(c, p, 200, t)
		p.Children(func() {
			attach := ui.Row(c).Height(32).Padding(0, 10).Gap(8).Radius(10).
				AlignItems(ui.Center).Cursor(ui.CursorPointer)
			if attach.Hovered() {
				attach.Background(t.SurfaceHover)
			}
			attach.Children(func() {
				appIcon(c, iconPaperclip, 16, t.TextMuted, attach.Hovered())
				ui.Text(c, "添加文件").FontSize(textSmall).TextColor(t.Text)
			})
			if attach.Clicked() {
				a.plusOpen = false
				a.pickFiles()
			}
			ui.Divider(c).Margin(4, 2)

			rows := []struct {
				label string
				icon  *ui.SVG
				kind  triggerKind
			}{
				{label: "插入技能", icon: iconSparkles, kind: triggerSkill},
				{label: "引用文件", icon: iconFile, kind: triggerFile},
			}
			for _, entry := range rows {
				row := ui.Row(c).Height(32).Padding(0, 10).Gap(8).Radius(10).
					AlignItems(ui.Center).Cursor(ui.CursorPointer)
				if row.Hovered() {
					row.Background(t.SurfaceHover)
				}
				row.Children(func() {
					appIcon(c, entry.icon, 16, t.TextMuted, row.Hovered())
					ui.Text(c, entry.label).FontSize(textSmall)
				})
				if row.Clicked() {
					a.plusOpen = false
					a.startCompletionAtCaret(c, entry.kind)
				}
			}
			mcpRow := ui.Row(c).Height(32).Padding(0, 10).Gap(8).Radius(10).
				AlignItems(ui.Center).Cursor(ui.CursorPointer)
			if mcpRow.Hovered() {
				mcpRow.Background(t.SurfaceHover)
			}
			mcpRow.Children(func() {
				appIcon(c, iconBlocks, 16, t.TextMuted, mcpRow.Hovered())
				ui.Text(c, "MCP 服务器").FontSize(textSmall)
			})
			if mcpRow.Clicked() {
				a.plusOpen = false
				a.openSettingsTab(settingsMCP)
			}
		})
	})
}
