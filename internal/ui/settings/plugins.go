package settings

import (
	"fmt"
	"strconv"
	"strings"

	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// pluginsSettings 是设置里的「插件」分区：提供 .jat 插件包安装入口、重新扫描、
// 已发现插件的状态、组件数量与诊断，以及插件带来的 MCP 服务器。每条插件根据自身
// 声明决定是否提供可展开的「设置」按钮，并支持打包为 .jat、停用/启用与卸载。
// 卸载会把插件目录移到废纸篓，经全局确认框二次确认。
func pluginsSettings(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "插件").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text).Grow(1)
		if kit.ConfigButton(c.Key("plugins-reload"), "重新扫描", kit.ConfigNeutral, false).Clicked() {
			a.ReloadPluginsNow()
		}
		if kit.ConfigButton(c.Key("plugins-install"), "安装插件", kit.ConfigPrimary, false).Clicked() {
			a.PickInstallPlugin()
		}
	})
	ui.Text(c, "可导入以 .jat 结尾的插件包（也支持直接拖进窗口），或把插件目录放进工作区的 .jagent/plugins 或 ~/.jagent/plugins。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2).LineHeight(1.4)

	if a.PluginNotice != "" {
		tone := kit.ToneSuccess
		icon := kit.IconCircleCheck
		if a.PluginNoticeBad {
			tone = kit.ToneDanger
			icon = kit.IconCircleAlert
		}
		kit.Callout(c, tone, icon, a.PluginNotice).MarginTop(10)
	}

	if len(a.Plugins) == 0 {
		emptyState(c, t, kit.IconPuzzle, "还没有插件",
			"点击下方按钮安装 .jat 插件包，或把带 plugin.json 的目录放进 ~/.jagent/plugins。", func() {
				if kit.ConfigButton(c.Key("plugins-empty-install"), "安装插件 (.jat)", kit.ConfigPrimary, false).
					MarginTop(8).Clicked() {
					a.PickInstallPlugin()
				}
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

// pluginRow 是一条插件：状态点、名称与版本、来源与组件摘要、停用/启用与卸载
// 两个操作，诊断另起一行。停用态整行转灰，状态文字显示「已停用」。
func pluginRow(a *app.App, c *ui.Context, info app.PluginInfo) {
	t := c.Theme()
	card := ui.Column(c).FillWidth().Padding(12, 14).Gap(6).Radius(kit.RadiusCard).
		Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18))

	card.Children(func() {
		ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
			dot := pluginStateColor(info.State, t)
			nameColor := t.Text
			if info.Disabled {
				dot = t.TextMuted.Alpha(0.45)
				nameColor = t.TextMuted
			}
			ui.Box(c).Size(8, 8).Radius(kit.RadiusPill(8)).Shrink(0).Background(dot)
			ui.Text(c, info.Name).FontSize(kit.TextSmall).FontWeight(500).TextColor(nameColor).
				SingleLine().Ellipsis("…")
			ui.Text(c, info.Version).FontSize(kit.TextMeta).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, app.PluginScopeLabel(info.Scope)).FontSize(kit.TextMeta).
				TextColor(t.TextMuted).Padding(2, 6).Radius(kit.RadiusMicro).
				Background(t.SurfaceHover.Alpha(0.45)).Shrink(0)
			ui.Box(c).Grow(1)
			pluginTrustChip(a, c, info)
			ui.Text(c, pluginStatusText(info)).FontSize(kit.TextMeta).
				TextColor(pluginStateColor(info.State, t)).Shrink(0)
			pluginRowActions(a, c, info)
		})
		if info.Description != "" {
			ui.Text(c, info.Description).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				LineHeight(1.4)
		}
		if summary := pluginComponentSummary(info); summary != "" {
			ui.Text(c, summary).FontSize(kit.TextMeta).TextColor(t.TextMuted)
		}
		if info.InlineSettings && !info.Disabled && a.PluginSettingsOpen(info.Name) {
			pluginSettingsSection(a, c, info)
		}
		for i, diag := range info.Diagnostics {
			// 警告用琥珀色：拼错的字段被忽略但不影响加载，与真正阻止加载的
			// 问题分开配色。
			color := t.Danger
			if i < len(info.DiagnosticWarnings) && info.DiagnosticWarnings[i] {
				color = t.Warning
			}
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
				kit.AppIcon(c, kit.IconCircleAlert, 12, color, false).MarginTop(2)
				ui.Text(c, diag).FontSize(kit.TextMeta).TextColor(color).
					Grow(1).LineHeight(1.4)
			})
		}
	})
}

// pluginSettingsSection 按插件声明的设置项渲染控件。插件没声明时不画任何
// 东西。开关与数字改完立刻落盘并重启插件；文本与路径走输入框，回车或失焦
// 时保存——逐字保存会每敲一下就重启一次插件进程。
func pluginSettingsSection(a *app.App, c *ui.Context, info app.PluginInfo) {
	if len(info.Settings) == 0 || info.Disabled {
		return
	}
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(6).MarginTop(4).Children(func() {
		ui.Text(c, "设置").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted)
		for _, setting := range info.Settings {
			pluginSettingRow(a, c, info.Name, setting)
		}
	})
}

// pluginSettingRow 是一行插件设置：左侧标签与说明，右侧按类型给控件。
func pluginSettingRow(a *app.App, c *ui.Context, pluginName string, setting app.PluginSetting) {
	t := c.Theme()
	control := func() {
		pluginSettingControl(a, c, pluginName, setting)
	}
	ui.Row(c).FillWidth().Padding(8, 10).Gap(14).AlignItems(ui.Center).
		Radius(kit.RadiusControl).Background(t.Surface.Alpha(0.14)).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, setting.Title).FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Text)
			if setting.Description != "" {
				ui.Text(c, setting.Description).FontSize(kit.TextMeta).
					TextColor(t.TextMuted).LineHeight(1.35)
			}
		})
		control()
	})
}

// pluginSettingControl 按设置类型画控件：
//   - bool 用开关，切一下立刻保存；
//   - int 用紧凑输入框，回车保存，解析失败保持原值；
//   - model 用下拉框列出 JAgent 当前模型（首项为「跟随默认模型」），选中立刻保存；
//   - string / path 用输入框，回车保存。
func pluginSettingControl(a *app.App, c *ui.Context, pluginName string, setting app.PluginSetting) {
	switch setting.Type {
	case app.SettingBool:
		on, _ := setting.Value.(bool)
		if ui.Switch(c.Key(pluginSettingKey(pluginName, setting.Key)), &on).
			Label(setting.Title).Changed() {
			a.SetPluginSettingValue(pluginName, setting.Key, on)
		}
	case app.SettingInt:
		buf := a.PluginSettingText(pluginName, setting.Key, fmt.Sprintf("%v", setting.Value))
		field := kit.ConfigInputCompact(c, pluginSettingKey(pluginName, setting.Key),
			setting.Title, "", buf).Width(110)
		if field.Submitted() {
			if n, err := strconv.Atoi(strings.TrimSpace(*buf)); err == nil {
				a.SetPluginSettingValue(pluginName, setting.Key, n)
			}
		}
	case app.SettingModel:
		cur, _ := setting.Value.(string)
		pick := a.PluginModelPick(pluginName, setting.Key, cur)
		if ui.Select(c.Key(pluginSettingKey(pluginName, setting.Key)), pick, a.PluginModelOptions()).
			Width(220).Height(30).Label(setting.Title).Changed() {
			a.SetPluginModelPick(pluginName, setting.Key, *pick)
		}
	default:
		buf := a.PluginSettingText(pluginName, setting.Key, fmt.Sprintf("%v", setting.Value))
		placeholder := "留空表示默认"
		if setting.Type == app.SettingPath {
			placeholder = "绝对路径，留空用默认位置"
		}
		field := kit.ConfigInputCompact(c, pluginSettingKey(pluginName, setting.Key),
			setting.Title, placeholder, buf).Width(260)
		if field.Submitted() {
			a.SetPluginSettingValue(pluginName, setting.Key, strings.TrimSpace(*buf))
		}
	}
}

// pluginDedicatedSettings 是插件自己的独立设置页：通过设置页左栏、主窗口侧栏或
// 右上角图标区点进来时渲染。若插件未在设置页左栏注册独立入口，则在顶部补一枚
// 返回「插件」列表的按钮。
func pluginDedicatedSettings(a *app.App, c *ui.Context, name string) {
	info, ok := a.PluginByName(name)
	if !ok {
		a.ClosePluginSettings()
		return
	}
	t := c.Theme()
	if !a.PluginHasSettingsTab(name) {
		back := ui.ButtonBase(c.Key("plugin-settings-back")).Height(24).Padding(0, 6).
			Radius(kit.RadiusMicro).Gap(4).AlignItems(ui.Center).
			Label("返回插件").Cursor(ui.CursorPointer).MarginBottom(8)
		back.Background(kit.HoverWash(back, t, kit.HoverWashRow))
		back.Children(func() {
			kit.AppIcon(c, kit.IconChevronLeft, 12, t.TextMuted, back.Hovered())
			ui.Text(c, "返回插件").FontSize(kit.TextMeta).TextColor(t.TextMuted)
		})
		if back.Clicked() {
			a.ClosePluginSettings()
		}
	}

	title := info.SettingsTitle
	if title == "" {
		title = info.Name
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
		ui.Text(c, info.Version).FontSize(kit.TextMeta).TextColor(t.TextMuted).
			Padding(2, 6).Radius(kit.RadiusMicro).Background(t.SurfaceHover.Alpha(0.45))
	})
	if info.Description != "" {
		ui.Text(c, info.Description).FontSize(kit.TextSmall).TextColor(t.TextMuted).
			MarginTop(2).LineHeight(1.4)
	}

	if len(info.Settings) == 0 {
		emptyState(c, t, kit.PluginIcon(info.SettingsIcon), "暂无可配置项",
			"该插件没有在 plugin.json 中声明 settings 字段。", nil)
		return
	}

	ui.Scroll(c).FillWidth().Grow(1).MarginTop(14).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for _, setting := range info.Settings {
				pluginSettingRow(a, c, info.Name, setting)
			}
		})
	})
}

// pluginSettingKey 给控件一个跨插件唯一的键，避免两个插件同 key 的设置项
// 抢同一份输入状态。
func pluginSettingKey(pluginName, key string) string {
	return "plugin-setting-" + pluginName + "-" + key
}

// pluginStatusText 返回右侧状态文字：停用优先于清单状态，用户最关心的是它
// 现在有没有在起作用。
func pluginStatusText(info app.PluginInfo) string {
	if info.Disabled {
		return "已停用"
	}
	if info.State == app.PluginStateOK && info.HasExecutable && !info.Trusted {
		return "未信任"
	}
	return app.PluginStateLabel(info.State)
}

// pluginTrustChip 对带可执行内容但未信任的插件显示一枚可点的「未信任」胶囊，
// 点它直接打开信任确认框——否则用户只能等下一次启动才被问到。
func pluginTrustChip(a *app.App, c *ui.Context, info app.PluginInfo) {
	if info.Disabled || !info.HasExecutable || info.Trusted || info.State != app.PluginStateOK {
		return
	}
	t := c.Theme()
	chip := ui.ButtonBase(c.Key("plugin-trust-"+info.Name)).
		Height(20).Padding(0, 8).Radius(kit.RadiusPill(20)).Gap(4).AlignItems(ui.Center).
		Label("信任「" + info.Name + "」").Cursor(ui.CursorPointer)
	chip.Background(kit.HoverTint(chip, ui.Color{}, t.Warning.Alpha(0.14)))
	chip.Children(func() {
		kit.AppIcon(c, kit.IconShieldHalf, 11, t.Warning, chip.Hovered())
		ui.Text(c, "未信任").FontSize(kit.TextMeta).FontWeight(500).
			TextColor(t.Warning).SingleLine()
	})
	if chip.Clicked() {
		a.OfferPluginTrust(info.Name)
	}
}

// pluginRowActions 是行内的操作按钮：按插件声明可选的「设置」展开切换、
// 正常插件的「打包」（导出 .jat）、停用/启用与卸载。
func pluginRowActions(a *app.App, c *ui.Context, info app.PluginInfo) {
	if info.InlineSettings && !info.Disabled {
		expanded := a.PluginSettingsOpen(info.Name)
		label, a11y, style := "设置", "展开设置："+info.Name, kit.ConfigNeutral
		if expanded {
			label, a11y, style = "收起设置", "收起设置："+info.Name, kit.ConfigPrimary
		}
		btn := kit.ConfigButton(c.Key("plugin-settings-toggle-"+info.Name), label, style, false).Label(a11y)
		if btn.Clicked() {
			a.TogglePluginSettingsExpanded(info.Name)
		}
	}
	if info.State == app.PluginStateOK {
		packBtn := kit.ConfigButton(c.Key("plugin-pack-"+info.Name), "打包", kit.ConfigNeutral, false).
			Label("打包「" + info.Name + "」")
		if packBtn.Clicked() {
			a.PickPackPlugin(info.Name)
		}
	}
	if info.Disabled {
		if kit.ConfigButton(c, "启用", kit.ConfigPrimary, false).Clicked() {
			a.SetPluginDisabled(info.Name, false)
		}
	} else {
		if kit.ConfigButton(c, "停用", kit.ConfigNeutral, false).Clicked() {
			a.SetPluginDisabled(info.Name, true)
		}
	}
	if !info.Builtin {
		// 卸载走与保存栏删除同一套危险胶囊：底色、按压回缩与圆角都不再各自写。
		// 可见文字保持短的「卸载」，插件名放无障碍名——按钮在行内，名字长时
		// 会把整行撑开。内置插件不可卸载，只能停用。
		if configDangerLink(c, nil, "卸载", "卸载「"+info.Name+"」").Clicked() {
			a.BeginUninstallPlugin(info.Name)
		}
	}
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
// 配置文件，所以这里没有开关也没有编辑入口；启停随插件本身的停用/卸载走。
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
