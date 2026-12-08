package skills

import (
	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// skillsView 是侧栏的技能页：展示发现的技能以及是否加载了 AGENTS.md。
// 点击技能会把它放进输入卡。
func View(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).FillWidth().Grow(1).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(768).Padding(12, 0).Gap(10).Children(func() {
				ui.Text(c, "技能").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
				ui.Text(c, "在输入框里输入 $ 选择技能，模型也可以按描述自己加载。").
					FontSize(kit.TextSmall).TextColor(t.TextMuted)
				if len(a.Instructions) > 0 {
					for _, file := range a.Instructions {
						ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Children(func() {
							kit.AppIcon(c, kit.IconFileLines, 13, ui.Hex("#2f9e68"), false)
							ui.Text(c, "已加载 "+a.ToolDisplayPath(file.Path)).FontSize(kit.TextMeta).
								TextColor(t.TextMuted).SingleLine().Ellipsis("…")
						})
					}
				}
				if len(a.Skills) == 0 {
					ui.Box(c).FillWidth().Padding(16, 14).Radius(kit.RadiusCard).
						Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.22)).Children(func() {
						ui.Text(c, "没有找到技能。把 <技能名>/SKILL.md 放进项目的 .agents/skills、~/.jagent/skills 或 ~/.agents/skills。").
							FontSize(kit.TextSmall).TextColor(t.TextMuted)
					})
					return
				}
				for _, s := range a.Skills {
					skillRow(a, c, s)
				}
			})
		})
	})
}

// skillRow 是技能页中的一个技能条目。
func skillRow(a *app.App, c *ui.Context, s app.Skill) {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Padding(10, 12).Gap(10).Radius(12).AlignItems(ui.Start).
		Cursor(ui.CursorPointer).Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18))
	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.45)))
	row.Children(func() {
		kit.AppIcon(c, kit.IconSparkles, 15, t.TextMuted, row.Hovered()).MarginTop(1)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, s.Name).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text)
			ui.Text(c, s.Description).FontSize(kit.TextMeta).TextColor(t.TextMuted)
			ui.Text(c, a.ToolDisplayPath(s.Path)).FontSize(kit.TextMeta).TextColor(t.TextMuted.Alpha(0.8)).SingleLine().Ellipsis("…")
		})
	})
	if row.Clicked() {
		a.Section = 0
		a.Doc.InsertText("$" + s.Name + " ")
		a.FocusComposer = true
	}
}
