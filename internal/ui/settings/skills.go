package settings

import (
	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// skillsSettings 是设置里的「技能」分区：列出发现的技能与已加载的 AGENTS.md。
// 点一条技能把 $名字 插进输入框并关掉设置，让用户接着补参数。
func skillsSettings(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "技能").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "在输入框里输入 $ 选择技能，模型也可以按描述自己加载。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2)

	if len(a.Instructions) > 0 {
		ui.Column(c).FillWidth().Gap(5).MarginTop(12).Children(func() {
			for _, file := range a.Instructions {
				ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Children(func() {
					kit.AppIcon(c, kit.IconFileText, 13, t.Success, false)
					ui.Text(c, "已加载 "+a.ToolDisplayPath(file.Path)).FontSize(kit.TextMeta).
						TextColor(t.TextMuted).SingleLine().Ellipsis("…")
				})
			}
		})
	}

	if len(a.Skills) == 0 {
		ui.Box(c).FillWidth().Padding(16, 14).Radius(kit.RadiusCard).MarginTop(12).
			Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.22)).Children(func() {
			ui.Text(c, "没有找到技能。把 <技能名>/SKILL.md 放进项目的 .agents/skills、~/.jagent/skills 或 ~/.agents/skills。").
				FontSize(kit.TextSmall).TextColor(t.TextMuted)
		})
		return
	}
	ui.Column(c).FillWidth().Gap(8).MarginTop(12).Children(func() {
		for _, s := range a.Skills {
			skillSettingRow(a, c, s)
		}
	})
}

// skillSettingRow 是技能列表中的一条：名称、描述与来源路径，点击插入 $名字。
// 行是按钮，名字取技能名与描述，读屏能读出点它会发生什么。
func skillSettingRow(a *app.App, c *ui.Context, s app.Skill) {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Padding(10, 12).Gap(10).Radius(12).AlignItems(ui.Start).
		Cursor(ui.CursorPointer).Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18)).
		Role(ui.RoleButton).Label("插入技能 " + s.Name + "：" + s.Description)
	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.45)))
	row.Children(func() {
		kit.AppIcon(c, kit.IconSparkles, 15, t.TextMuted, row.Hovered()).MarginTop(1)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, s.Name).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text)
			ui.Text(c, s.Description).FontSize(kit.TextMeta).TextColor(t.TextMuted)
			ui.Text(c, a.ToolDisplayPath(s.Path)).FontSize(kit.TextMeta).
				TextColor(t.TextMuted.Alpha(0.8)).SingleLine().Ellipsis("…")
		})
	})
	if row.Clicked() {
		a.Doc.InsertText("$" + s.Name + " ")
		a.FocusComposer = true
		// 技能已经插进输入框，设置该让开了。这里直接关，不走「未保存草稿」
		// 询问：那问的是模型配置，与点技能无关。
		a.SettingsOpen = false
	}
}
