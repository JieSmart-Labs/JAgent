package settings

import (
	"fmt"
	"strings"

	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// pluginsSettings 是设置里的「插件」分区：只读列出发现的插件、状态、组件
// 数量与诊断，以及插件带来的 MCP 服务器。这里不提供任何写入配置的按钮，
// 插件来源的服务器也不能在这里编辑。
func pluginsSettings(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "插件").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "插件放在工作区的 .jagent/plugins 或 ~/.jagent/plugins，每个目录读取 plugin.json。重新扫描用 /plugins reload。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2).LineHeight(1.4)

	if len(a.Plugins) == 0 {
		ui.Column(c).FillWidth().Grow(1).AlignItems(ui.Center).Justify(ui.Center).
			Gap(8).Children(func() {
			ui.Box(c).Size(52, 52).Radius(26).Center().
				Background(t.Accent.Alpha(0.12)).Children(func() {
				kit.AppIcon(c, kit.IconPuzzle, 22, t.Accent, false)
			})
			ui.Text(c, "还没有插件").FontSize(kit.TextBody).FontWeight(500).
				TextColor(t.Text).MarginTop(2).Center()
			ui.Text(c, "把一个带 plugin.json 的目录放进 ~/.jagent/plugins 即可。").
				FontSize(kit.TextMeta).TextColor(t.TextMuted).MaxWidth(320).Center()
		})
		return
	}

	infos := a.PluginList()
	ui.Scroll(c).FillWidth().Grow(1).MarginTop(14).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			for _, info := range infos {
				pluginRow(a, c, info)
			}
			pluginServers(a, c)
		})
	})
}

// pluginRow 是一条插件：状态点、名称与版本、来源与组件摘要，诊断另起一行
// 用危险色列出。
func pluginRow(a *app.App, c *ui.Context, info app.PluginInfo) {
	t := c.Theme()
	card := ui.Column(c).FillWidth().Padding(12, 14).Gap(6).Radius(kit.RadiusCard).
		Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18))

	card.Children(func() {
		ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Shrink(0).Background(pluginStateColor(info.State, t))
			ui.Text(c, info.Name).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).
				SingleLine().Ellipsis("…")
			ui.Text(c, info.Version).FontSize(kit.TextMeta).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, app.PluginScopeLabel(info.Scope)).FontSize(kit.TextMeta).
				TextColor(t.TextMuted).Padding(2, 6).Radius(5).
				Background(t.SurfaceHover.Alpha(0.45)).Shrink(0)
			ui.Box(c).Grow(1)
			ui.Text(c, app.PluginStateLabel(info.State)).FontSize(kit.TextMeta).
				TextColor(pluginStateColor(info.State, t)).Shrink(0)
		})
		if info.Description != "" {
			ui.Text(c, info.Description).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				LineHeight(1.4)
		}
		if summary := pluginComponentSummary(info); summary != "" {
			ui.Text(c, summary).FontSize(kit.TextMeta).TextColor(t.TextMuted)
		}
		for _, diag := range info.Diagnostics {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
				kit.AppIcon(c, kit.IconCircleAlert, 12, t.Danger, false).MarginTop(2)
				ui.Text(c, diag).FontSize(kit.TextMeta).TextColor(t.Danger).
					Grow(1).LineHeight(1.4)
			})
		}
	})
}

// pluginComponentSummary 把技能、子代理与 MCP 服务器数压成一行；全为 0 时
// 返回空串，表示这个插件没有带来可加载的组件。
func pluginComponentSummary(info app.PluginInfo) string {
	parts := make([]string, 0, 3)
	if info.Skills > 0 {
		parts = append(parts, fmt.Sprintf("%d 个技能", info.Skills))
	}
	if info.Agents > 0 {
		parts = append(parts, fmt.Sprintf("%d 个子代理", info.Agents))
	}
	if info.Servers > 0 {
		parts = append(parts, fmt.Sprintf("%d 个 MCP 服务器", info.Servers))
	}
	return strings.Join(parts, " · ")
}

// pluginServers 列出插件带来的 MCP 服务器。它们只在本进程内合并，不写进
// 配置文件，所以这里没有开关也没有编辑入口。
func pluginServers(a *app.App, c *ui.Context) {
	servers := a.PluginServers()
	if len(servers) == 0 {
		return
	}
	t := c.Theme()
	source := a.PluginServerSource()
	ui.Column(c).FillWidth().Gap(5).MarginTop(6).Children(func() {
		ui.Text(c, "插件带来的 MCP 服务器").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted)
		for _, srv := range servers {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(8, 10).
				Radius(kit.RadiusControl).Background(t.Surface.Alpha(0.18)).
				Border(1, t.Border.Alpha(0.35)).Children(func() {
				kit.AppIcon(c, kit.IconBlocks, 13, t.TextMuted, false)
				ui.Text(c, srv.Name).FontSize(kit.TextMeta).TextColor(t.Text).
					SingleLine().Ellipsis("…")
				ui.Text(c, app.McpTransportLabel(srv.Transport)).FontSize(kit.TextMeta).
					TextColor(t.TextMuted).Shrink(0)
				ui.Box(c).Grow(1)
				if owner := source[srv.Name]; owner != "" {
					ui.Text(c, "来自 "+owner).FontSize(kit.TextMeta).
						TextColor(t.TextMuted).Shrink(0)
				}
			})
		}
	})
}

// pluginStateColor 返回插件状态对应的颜色。
func pluginStateColor(state string, t *ui.Theme) ui.Color {
	switch state {
	case app.PluginStateOK:
		return t.Success
	case app.PluginStateInvalid:
		return t.Danger
	case app.PluginStateIncompatible:
		return t.Warning
	}
	return t.TextMuted
}
