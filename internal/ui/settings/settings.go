package settings

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// settingsDialog 是覆盖在应用上的偏好窗口：左侧为分区，右侧为所选分区的
// 内容。它和模态窗口一样，按 Escape 或点击外部关闭。
//
// 它身后的窗口保持原样：遮罩会位于卡片玻璃和薄膜之间并污染薄膜，因此对话
// 框改用阴影和描边突出自己，其材质与应用其他部分一样读取场景。
func View(a *app.App, c *ui.Context) {
	t := c.Theme()
	// 模型分区的双栏需要更宽的卡片；窗口不够宽时退回 740 的单栏布局。
	w, _ := c.Size()
	wide := a.SettingsPlugin == "" && a.SettingsTab == app.SettingsModels && settingsWide(w)
	width, height := float32(740), float32(540)
	if wide {
		width, height = 880, 560
	}
	// DialogBase 在按 Escape 或点击外部时把 open 置为 false。这里传副本，
	// 发现它被关掉时再走同一个关闭守卫：有未保存的模型输入就留着设置，
	// 改为弹出保存询问；否则才真正关闭。
	open := a.SettingsOpen
	ui.DialogBase(c, &open, func(_, panel ui.Element) {
		kit.FrostDialog(panel, t, 30).Width(width).Height(height).Padding(0).Gap(0).Radius(kit.RadiusDialog).
			Key("settings-panel").
			Transition(ui.ElementTransition{
				Duration: kit.MotionDuration(a.Win != nil, kit.MotionEnter),
				Enter:    &ui.Motion{Scale: 0.985, Opacity: 0, Blur: 4},
			})
		panel.Children(func() {
			ui.Row(c).FillWidth().FillHeight().Children(func() {
				settingsSections(a, c)
				ui.Box(c).Width(1).FillHeight().Background(t.Border.Alpha(0.5))
				ui.Column(c).Grow(1).FillHeight().Padding(22, 24, 22, 24).Children(func() {
					// 如果正在看的插件被停用或卸载了，回到内置分区。
					if a.SettingsPlugin != "" {
						if info, ok := a.PluginByName(a.SettingsPlugin); !ok || info.Disabled || info.State != app.PluginStateOK {
							a.SettingsPlugin = ""
						}
					}
					contentKey := "settings-content-" + strconv.Itoa(a.SettingsTab)
					if a.SettingsPlugin != "" {
						contentKey = "settings-content-plugin-" + a.SettingsPlugin
					}
					// 分区内容按页切换：旧页先退，新页再进，文字不会叠在
					// 一起；同一帧里只有当前页可交互。
					ui.Box(c).Key(contentKey).
						FillWidth().Grow(1).
						Transition(ui.ElementTransition{
							Duration:     kit.MotionDuration(a.Win != nil, kit.MotionTab),
							ExitDuration: kit.MotionDuration(a.Win != nil, kit.MotionExit),
							Enter:        &ui.Motion{X: 6, Opacity: 0},
							Exit:         &ui.Motion{X: -6, Opacity: 0},
							AfterExits:   true,
						}).Children(func() {
						if a.SettingsPlugin != "" {
							pluginDedicatedSettings(a, c, a.SettingsPlugin)
							return
						}
						switch a.SettingsTab {
						case app.SettingsWorkspace:
							workspaceSettings(a, c)
						case app.SettingsSkills:
							skillsSettings(a, c)
						case app.SettingsPlugins:
							pluginsSettings(a, c)
						case app.SettingsModels:
							providerSettings(a, c, wide)
						case app.SettingsVoice:
							voiceSettings(a, c)
						case app.SettingsVoiceCall:
							voiceCallSettings(a, c)
						case app.SettingsMCP:
							mcpSettings(a, c)
						case app.SettingsIM:
							imSettings(a, c)
						case app.SettingsArchived:
							archivedSettings(a, c)
						default:
							appearanceSettings(a, c)
						}
					})
				})
			})
		})
	})
	if a.SettingsOpen && !open {
		a.RequestCloseSettings()
	}
}

// settingsWide 报告窗口是否宽到能放下模型分区的 880 双栏卡片。
func settingsWide(width float32) bool {
	return width >= 960
}

// monoFont 是设置分区里等宽文本的统一字体栈：路径、模型 ID、参数与 JSON
// 都读同一套字，换栈只改这里。
const monoFont = "SF Mono, Menlo, monospace"

// settingsDivider 是设置分区里组内每行之间的 1px 分隔线。它不直接用
// ui.Divider：那个用的是整份 Border 色，在设置卡片里偏重；这里按分组层级
// 只取 Border 的一部分透明度，alpha 由调用方按所在卡片给。
func settingsDivider(c *ui.Context, alpha float32) ui.Element {
	return ui.Box(c).FillWidth().Height(1).Background(c.Theme().Border.Alpha(alpha))
}

// emptyState 是各分区没有条目时的整块提示：一枚染了强调色的图标圆、一行
// 标题、一段说明，以及可选的动作按钮。Grow 让它取满剩余高度并居中，所以
// 调用方把它放在分区内容里即可，不必自己排空态。
func emptyState(c *ui.Context, t *ui.Theme, icon kit.Icon, title, detail string, action func()) {
	ui.Column(c).FillWidth().Grow(1).AlignItems(ui.Center).Justify(ui.Center).
		Padding(28, 20).Gap(6).Children(func() {
		ui.Box(c).Size(52, 52).Radius(kit.RadiusPill(52)).Center().MarginBottom(4).
			Background(t.Accent.Alpha(0.12)).Children(func() {
			kit.AppIcon(c, icon, 22, t.Accent, false)
		})
		ui.Text(c, title).FontSize(kit.TextBody).FontWeight(500).TextColor(t.Text).Center()
		ui.Text(c, detail).FontSize(kit.TextMeta).TextColor(t.TextMuted).
			MaxWidth(320).LineHeight(1.5).Center()
		if action != nil {
			action()
		}
	})
}

// configDangerLink 是设置页危险动作的统一入口。没有图标时直接返回
// kit.ConfigButton 的 ConfigDanger 那颗胶囊，尺寸、配色、悬停与按压反馈都由
// kit 给；需要图标时（删除模型、删除提供商要在保存栏里一眼认出是删除）才在
// 这里补一层——kit 的 ConfigButton 没有图标位，但底色、悬停加深与按压回缩
// 仍与它同一套数值。label 是画出来的字，name 是读屏与测试找它的名字，空串
// 表示与 label 相同。
func configDangerLink(c *ui.Context, icon kit.Icon, label, name string) ui.Element {
	if icon == nil {
		b := kit.ConfigButton(c, label, kit.ConfigDanger, false)
		if name != "" && name != label {
			b.Label(name)
		}
		return b
	}
	t := c.Theme()
	if name == "" {
		name = label
	}
	b := ui.ButtonBase(c).Height(26).Padding(0, 10).Radius(kit.RadiusPill(26)).Gap(5).
		AlignItems(ui.Center).Label(name).Cursor(ui.CursorPointer)
	b.Background(kit.HoverTint(b, t.Danger.Alpha(0.10), t.Danger.Alpha(0.18)))
	b.Children(func() {
		kit.AppIcon(c, icon, 12, t.Danger, false)
		ui.Text(c, label).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Danger).SingleLine()
	})
	return kit.PressFeedback(b)
}

// settingsSectionTint 是让分区列与内容区分开的淡淡色调：只上一层淡色而
// 非整块底板，因为对话框自身的薄膜已经承载了卡片。
func settingsSectionTint(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Surface.Alpha(0.40)
	}
	return t.Surface.Alpha(0.20)
}

// settingsSections 是对话框的左列：标题、关闭按钮和各设置分区。
func settingsSections(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(200).FillHeight().Padding(14, 10, 14, 10).Gap(2).
		Background(settingsSectionTint(t)).
		Radius(kit.RadiusDialog, 0, 0, kit.RadiusDialog).Children(func() {
		ui.Row(c).FillWidth().Height(30).Padding(0, 4, 0, 8).
			AlignItems(ui.Center).Children(func() {
			ui.Text(c, "设置").FontSize(kit.TextHeading).FontWeight(600).TextColor(t.Text).Grow(1)
			close := kit.IconButton(c, kit.IconX, 24, kit.RadiusPill(24), "关闭设置")
			if close.Clicked() {
				a.RequestCloseSettings()
			}
		})

		sections := []struct {
			Label string
			Icon  kit.Icon
		}{
			{Label: "外观", Icon: kit.IconSun},
			{Label: "工作区", Icon: kit.IconFolder},
			{Label: "技能", Icon: kit.IconSparkles},
			{Label: "插件", Icon: kit.IconPuzzle},
			{Label: "模型", Icon: kit.IconLightbulb},
			{Label: "语音", Icon: kit.IconMic},
			{Label: "MCP", Icon: kit.IconBlocks},
			{Label: "通话", Icon: kit.IconPhone},
			{Label: "消息通道", Icon: kit.IconMessageSquareDot},
			{Label: "归档", Icon: kit.IconArchive},
		}
		pluginOwnsTab := a.SettingsPlugin != "" && a.PluginHasSettingsTab(a.SettingsPlugin)
		pluginEntries := a.PluginEntries(app.PluginEntrySettings)
		ui.Scroll(c).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				for i, section := range sections {
					selected := !pluginOwnsTab && a.SettingsTab == i
					row := kit.NavRowHover(c, section.Icon, section.Label, selected, 0.6)
					if row.Clicked() {
						a.SettingsPlugin = ""
						a.SettingsTab = i
						if i == app.SettingsVoice {
							a.RefreshVoiceDevices()
							a.RefreshVoiceStatus()
						}
						if i == app.SettingsVoiceCall {
							a.SyncVoiceCallBackendPick()
							a.SyncVoiceCallLocalVoicePick()
							a.SyncVoiceCallVoicePick()
							a.SyncVoiceCallModelPick()
							a.VoiceCallGapValue = float64(a.VoiceCallGap)
							a.RefreshSherpaStatus()
						}
					}
				}
				if len(pluginEntries) > 0 {
					settingsDivider(c, 0.35).Margin(6, 4)
					ui.Text(c, "插件设置").FontSize(kit.TextMeta).FontWeight(500).
						TextColor(t.TextMuted).Padding(2, 10)
					for _, entry := range pluginEntries {
						selected := a.SettingsPlugin == entry.Name
						row := kit.NavRowHover(c.Key("settings-plugin-nav-"+entry.Name),
							kit.PluginIcon(entry.Icon), entry.Title, selected, 0.6)
						if row.Clicked() {
							a.OpenPluginSettings(entry.Name)
						}
					}
				}
			})
		})
	})
}

// appearanceSettings 是外观分区：主题是设置列表里的一行，后续外观项可以
// 按同样的行结构往下排。
func appearanceSettings(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "外观").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "选择窗口与页面的亮暗。切换立即生效，无需重启。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2)

	ui.Box(c).FillWidth().MarginTop(16).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.20)).
		Children(func() {
			settingsRow(a, c, "亮暗", "窗口、页面与玻璃材质一起切换。", func() {
				if kit.SlidingSegmented(c, "appearance", &a.Appearance, "亮色", "暗色").
					Width(156).Changed() {
					a.ApplyAppearance()
				}
			})
			settingsDivider(c, 0.4)
			settingsRow(a, c, "界面缩放",
				"自动按屏幕推导。手动选择会等比放大整个界面，布局比例不变，窗口随之变大。", func() {
					// 用步进滑杆而不是下拉框：下拉弹出层在窄窗口里会被下边缘
					// 裁掉。StepSlider 把每档画成一个刻度，拖动吸附到刻度，
					// 方向键也能逐档走；档位文字标在滑杆下方。
					//
					// 滑杆的值挂在带稳定 Key 的列上：视图每帧重建，绑栈上临时
					// 变量会让拖动过程的位置帧帧归位。
					//
					// 档位分三种时机落：按住期间只记本地值（缩放一改窗口尺寸
					// 就跟着变，指针下的滑杆相对内容挪位，边拖边落会让档位在
					// 首尾之间来回跳）；抬手那一帧才应用；方向键改档不经过按住，
					// 按 Changed 当场应用。没按住也没在拖时滑杆跟随 App 的档位，
					// 启动恢复与别的入口改了档位也能反映到旋钮上。
					opts := app.UIScaleOptions()
					col := ui.Column(c.Key("ui-scale-slider")).Width(210).Gap(4)
					pick := ui.Local(col, "value", func() float64 { return float64(a.UIScalePick) })
					col.Children(func() {
						slider := ui.StepSlider(c, pick, 0, float64(len(opts)-1), 1).
							Label("界面缩放")
						switch {
						case slider.Pressed():
							a.UIScaleDragging = true
							a.UIScalePick = int(*pick + 0.5)
						case a.UIScaleDragging:
							a.UIScaleDragging = false
							a.SetUIScale(app.UIScaleOfIndex(a.UIScalePick))
							*pick = float64(a.UIScalePick)
						case slider.Changed():
							a.UIScalePick = int(*pick + 0.5)
							a.SetUIScale(app.UIScaleOfIndex(a.UIScalePick))
						default:
							a.SyncUIScalePick()
							*pick = float64(a.UIScalePick)
						}
						ui.Text(c, opts[a.UIScalePick]).
							FontSize(kit.TextMeta).TextColor(t.TextMuted)
					})
				})
			settingsDivider(c, 0.4)
			settingsRow(a, c, "下一条消息预测",
				"回复结束后用当前模型预测下一句话，显示在输入框上方；输入框为空时按 → 采纳。每轮会多发一次短请求。", func() {
					if ui.Switch(c.Key("suggest-next"), &a.SuggestNext).
						Label("下一条消息预测").Changed() {
						a.SetSuggestNext(a.SuggestNext)
					}
				})
		})
}

// settingsRow 是一行设置：左侧标题与说明，右侧控件。外观后续新增的项也
// 沿用这个结构。
func settingsRow(a *app.App, c *ui.Context, title, subtitle string, control func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinHeight(58).Padding(12, 14).Gap(16).
		AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text)
			ui.Text(c, subtitle).FontSize(kit.TextMeta).TextColor(t.TextMuted).LineHeight(1.4)
		})
		control()
	})
}

// workspaceSettings 是工具工作区的设置分区。
func workspaceSettings(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "工作区").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "工具、技能、AGENTS.md 与 @ 文件补全都相对这个目录。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2)

	ui.Box(c).FillWidth().Padding(9, 11).Radius(kit.RadiusControl).MarginTop(14).
		Border(1, t.Border.Alpha(0.7)).Background(t.Surface.Alpha(0.30)).Children(func() {
		ui.Text(c, a.WorkspaceRoot).Font(monoFont).
			FontSize(kit.TextSmall).TextColor(t.Text).Selectable()
	})

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(10).Children(func() {
		if kit.ConfigButton(c, "选择文件夹", kit.ConfigPrimary, false).Clicked() {
			a.PickWorkspace()
		}
		if a.WorkspaceRoot != a.LaunchRoot {
			if kit.ConfigButton(c, "使用启动目录", kit.ConfigNeutral, false).Clicked() {
				a.UseLaunchWorkspace()
			}
		}
		ui.Spacer(c)
		ui.Textf(c, "%d 个技能 · %d 份 AGENTS.md", len(a.Skills), len(a.Instructions)).
			FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
	})

	ui.Textf(c, "文件索引 %d 个；切换后技能与 AGENTS.md 会重新扫描。", len(a.Files)).
		FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(8)
	if a.LaunchRoot != "" {
		ui.Text(c, "启动目录："+a.LaunchRoot).FontSize(kit.TextMeta).TextColor(t.TextMuted).
			MarginTop(2).SingleLine().Ellipsis("…").Tooltip(a.LaunchRoot)
	}
	if len(a.Instructions) > 0 {
		ui.Text(c, "已加载："+a.InstructionsSummary(a.Instructions)).FontSize(kit.TextMeta).
			TextColor(t.TextMuted).MarginTop(2).SingleLine().Ellipsis("…")
	}
}

// voiceSettings 是「语音」分区：选引擎、看状态、换语言与输入设备。外挂
// 引擎的下载与卸载也在这里。
func voiceSettings(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "语音").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "输入卡右下角的麦克风把说的话转成文字。点一下开始、再点一下停止，按住说话则松开即结束。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2).LineHeight(1.4)

	voiceEngineCard(a, c, t)

	switch a.VoiceEngine {
	case app.EngineSherpa:
		sherpaCard(a, c, t)
	default:
		voiceRecognitionCard(a, c, t)
	}
}

// voiceEngineCard 是引擎选择：系统识别零配置，外挂引擎需下载。
func voiceEngineCard(a *app.App, c *ui.Context, t *ui.Theme) {
	ui.Text(c, "识别引擎").FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(16)
	ui.Box(c).FillWidth().MarginTop(6).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.20)).
		Role(ui.RoleRadioGroup).Label("识别引擎").Children(func() {
		engineRow(a, c, t, app.EngineApple, "系统语音识别",
			"零配置，使用系统自带的识别引擎。")
		settingsDivider(c, 0.4)
		desc := "中文识别更强，支持长语音。需要下载引擎与模型。"
		if a.SherpaStatus.Ready() {
			desc = "已安装 " + app.SherpaVersionLabel() + "，共 " + app.FormatMB(a.SherpaStatus.Total()) + "。"
		}
		engineRow(a, c, t, app.EngineSherpa, "sherpa-onnx", desc)
	})
}

// engineRow 是一行引擎选项：左侧单选圆点与名称，右侧一句说明。行是单选
// 按钮，选中态用 Checked 告诉读屏；说明并进名字，读屏一句读完。
func engineRow(a *app.App, c *ui.Context, t *ui.Theme, kind app.EngineKind, title, detail string) {
	selected := a.VoiceEngine == kind
	row := ui.Row(c).FillWidth().MinHeight(58).Padding(12, 14).Gap(12).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).
		Role(ui.RoleRadio).Checked(selected).Label(title + "，" + detail)
	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.4)))
	row.Children(func() {
		mark := ui.Box(c).Size(16, 16).Shrink(0).Radius(kit.RadiusPill(16)).Center()
		if selected {
			mark.Background(t.Accent)
		} else {
			mark.Border(1.5, t.TextMuted.Alpha(0.45))
		}
		mark.Children(func() {
			if selected {
				ui.Box(c).Size(6, 6).Radius(kit.RadiusPill(6)).Background(t.Background)
			}
		})
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			color, weight := t.TextMuted, 400
			if selected {
				color, weight = t.Text, 500
			}
			ui.Text(c, title).FontSize(kit.TextSmall).FontWeight(weight).TextColor(color)
			ui.Text(c, detail).FontSize(kit.TextMeta).TextColor(t.TextMuted).LineHeight(1.4)
		})
	})
	if row.Clicked() {
		a.SetVoiceEngine(kind)
	}
}

// voiceRecognitionCard 是系统识别的状态、语言与设备。
func voiceRecognitionCard(a *app.App, c *ui.Context, t *ui.Theme) {
	if a.Voice == nil {
		ui.Box(c).FillWidth().MarginTop(12).Padding(12, 14).Radius(kit.RadiusCard).
			Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18)).Children(func() {
			ui.Text(c, "这个平台没有内置的系统语音识别，可以改选 sherpa-onnx 引擎。").
				FontSize(kit.TextSmall).TextColor(t.TextMuted).LineHeight(1.4)
		})
		return
	}
	ui.Box(c).FillWidth().MarginTop(12).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.20)).Children(func() {
		settingsRow(a, c, "语言资产", a.VoiceStatusLine(), func() {
			refresh := "重新检查"
			if kit.ConfigButton(c, refresh, kit.ConfigNeutral, false).Clicked() {
				a.RefreshVoiceStatus()
			}
		})
		settingsDivider(c, 0.4)
		voiceLocaleRow(a, c)
		settingsDivider(c, 0.4)
		voiceDeviceRow(a, c)
	})
	if a.VoiceDevicesErr != "" {
		ui.Text(c, "读取设备失败："+a.VoiceDevicesErr).FontSize(kit.TextMeta).
			TextColor(t.Danger).MarginTop(8).LineHeight(1.4)
	}
	ui.Text(c, "Windows 的系统识别使用默认麦克风，并在 设置 › 时间和语言 › 语音 里安装需要的语言包。").
		FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(10).LineHeight(1.4)
}

// sherpaCard 是外挂引擎的下载、状态与卸载。
func sherpaCard(a *app.App, c *ui.Context, t *ui.Theme) {
	ui.Box(c).FillWidth().MarginTop(12).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.20)).Children(func() {
		ui.Row(c).FillWidth().MinHeight(58).Padding(12, 14).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, "安装状态").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text)
				ui.Text(c, a.SherpaStatusLine()).FontSize(kit.TextMeta).TextColor(t.TextMuted).LineHeight(1.4)
			})
			switch {
			case a.SherpaInstalling:
				if kit.ConfigButton(c, "取消", kit.ConfigNeutral, false).Clicked() {
					a.CancelSherpaInstall()
				}
			case a.SherpaStatus.Ready():
				if kit.ConfigButton(c, "重新下载", kit.ConfigNeutral, false).Clicked() {
					a.BeginRedownloadSherpa()
				}
				if kit.ConfigButton(c, "卸载", kit.ConfigDanger, false).Clicked() {
					a.RequestRemoveSherpa()
				}
			default:
				if kit.ConfigButton(c, "下载并安装", kit.ConfigPrimary, false).Clicked() {
					a.BeginInstallSherpa()
				}
			}
		})
		if a.SherpaInstalling {
			sherpaProgressRow(a, c, t)
		}
	})

	ui.Box(c).FillWidth().MarginTop(12).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.20)).Children(func() {
		voiceLocaleRow(a, c)
		settingsDivider(c, 0.4)
		voiceDeviceRow(a, c)
	})

	if a.SherpaNote != "" {
		color := t.TextMuted
		if strings.HasPrefix(a.SherpaNote, "安装失败") || strings.HasPrefix(a.SherpaNote, "删除失败") {
			color = t.Danger
		}
		ui.Text(c, a.SherpaNote).FontSize(kit.TextMeta).TextColor(color).
			MarginTop(8).LineHeight(1.4)
	}
	ui.Text(c, "引擎与模型下载到 ~/.jagent/voice，识别在独立进程里完成，崩溃不会影响主应用。").
		FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(10).LineHeight(1.4)
}

// sherpaProgressRow 是下载进度条与已下载量。
func sherpaProgressRow(a *app.App, c *ui.Context, t *ui.Theme) {
	p := a.SherpaProgress
	pct := float64(0)
	if p.Total > 0 {
		pct = float64(p.Done) / float64(p.Total)
	}
	label := "准备中"
	switch {
	case p.Label != "" && p.Total > 0:
		label = fmt.Sprintf("正在下载%s %s / %s", p.Label, app.FormatMB(p.Done), app.FormatMB(p.Total))
	case p.Label != "":
		label = "正在下载" + p.Label
	}
	ui.Box(c).FillWidth().Padding(12, 14).Children(func() {
		ui.Text(c, label).FontSize(kit.TextMeta).TextColor(t.TextMuted)
		track := ui.Box(c).FillWidth().Height(4).Radius(kit.RadiusPill(4)).MarginTop(8).
			Background(t.Text.Alpha(0.12)).Clip()
		track.Children(func() {
			ui.Box(c).WidthPercent(float32(pct * 100)).Height(4).Radius(kit.RadiusPill(4)).Background(t.Accent)
		})
	})
}

// voiceLocaleRow 是语言选择，两种引擎共用。
func voiceLocaleRow(a *app.App, c *ui.Context) {
	settingsRow(a, c, "识别语言", "跟随系统时由引擎自己判断。", func() {
		a.SyncVoicePicks()
		if ui.Select(c, &a.VoiceLocalePick, app.VoiceLocaleOptions()).
			Width(178).Height(32).Label("识别语言").Changed() {
			a.SetVoiceLocale(app.VoiceLocaleOfLabel(a.VoiceLocalePick))
		}
	})
}

// voiceDeviceRow 是输入设备选择，两种引擎共用。
func voiceDeviceRow(a *app.App, c *ui.Context) {
	settingsRow(a, c, "输入设备", voiceDeviceHint(a), func() {
		a.SyncVoicePicks()
		if ui.Select(c, &a.VoiceDevicePick, app.VoiceDeviceOptions(a.VoiceDevices)).
			Width(178).Height(32).Label("输入设备").Changed() {
			a.SetVoiceDevice(app.VoiceDeviceOfLabel(a.VoiceDevicePick, a.VoiceDevices))
		}
		refresh := "刷新"
		if a.VoiceDeviceBusy {
			refresh = "读取中…"
		}
		if kit.ConfigButton(c, refresh, kit.ConfigNeutral, a.VoiceDeviceBusy).Clicked() {
			a.RefreshVoiceDevices()
		}
	})
}

// voiceDeviceHint 是输入设备一行的说明。
func voiceDeviceHint(a *app.App) string {
	if a.VoiceDevice == "" {
		return "留空使用系统默认输入。"
	}
	return "已指定一个设备；拔掉后自动回到系统默认。"
}

// archivedSettings 是设置的「归档」分区：归档的会话在这里恢复或删除。
func archivedSettings(a *app.App, c *ui.Context) {
	t := c.Theme()
	if a.ArchivedDirty {
		a.LoadArchivedConversations()
	}
	ui.Text(c, "归档").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "归档的会话不出现在侧栏的对话与项目列表中，可以在这里恢复或删除。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2)

	if a.ChatStore == nil {
		ui.Text(c, "对话存储不可用，归档列表暂时无法读取。").FontSize(kit.TextSmall).
			TextColor(t.Danger).MarginTop(16)
		return
	}
	if len(a.ArchivedConversations) == 0 {
		emptyState(c, t, kit.IconArchive, "还没有归档的会话",
			"归档的会话会先收在这里，确认不再需要时再删除。", nil)
		return
	}
	ui.Scroll(c).FillWidth().Grow(1).MarginTop(12).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for _, conv := range a.ArchivedConversations {
				archivedConversationRow(a, c, conv)
			}
		})
	})
}

// archivedConversationRow 是一条归档会话：标题、文件夹与归档时间，右侧
// 是恢复与删除；删除会先弹出全局确认框。
func archivedConversationRow(a *app.App, c *ui.Context, conv app.ConversationSummary) {
	t := c.Theme()
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	row := ui.Row(c).FillWidth().Padding(10, 12).Radius(kit.RadiusControl).
		AlignItems(ui.Center).Gap(10).
		Background(t.Surface.Alpha(0.25)).Border(1, t.Border.Alpha(0.4))
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).
				SingleLine().Ellipsis("…")
			meta := conv.Workspace
			if stamp := kit.RelativeTime(conv.UpdatedAt, a.Now); stamp != "" {
				if meta != "" {
					meta += " · "
				}
				meta += stamp
			}
			ui.Text(c, meta).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…").Tooltip(conv.Workspace)
		})
		if kit.ConfigButton(c, "恢复", kit.ConfigPrimary, false).Clicked() {
			a.RestoreConversation(conv.ID)
		}
		if kit.ConfigButton(c, "删除", kit.ConfigDanger, false).Clicked() {
			a.BeginDeleteArchivedConversation(conv)
		}
	})
}

// providerSettings 是设置对话框的模型分区。窗口够宽时用双栏（方案 B）：
// 提供商列表常驻左侧，右侧是所选提供商的连接、模型与保存栏；窗口偏窄时
// 退回逐层进入的单栏（方案 A），避免内容被挤成一条。
func providerSettings(a *app.App, c *ui.Context, wide bool) {
	if wide && a.ConfigPage == app.ConfigPageList && len(a.Providers) > 0 {
		a.OpenProvider(0)
	}
	switch a.ConfigPage {
	case app.ConfigPageProvider, app.ConfigPageModel, app.ConfigPageCatalog:
		if wide {
			providerSplit(a, c)
			return
		}
		switch a.ConfigPage {
		case app.ConfigPageModel:
			modelEditor(a, c, false)
		case app.ConfigPageCatalog:
			catalogView(a, c, false)
		default:
			providerEditor(a, c, false)
		}
	default:
		if wide {
			providerSplit(a, c)
			return
		}
		providerList(a, c, false)
	}
}

// providerSplit 是方案 B 的双栏：左列提供商，右列当前页。
func providerSplit(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().FillHeight().Gap(14).Children(func() {
		providerSide(a, c)
		ui.Box(c).Width(1).FillHeight().Background(t.Border.Alpha(0.35))
		ui.Column(c).Grow(1).FillHeight().Children(func() {
			switch a.ConfigPage {
			case app.ConfigPageProvider:
				providerEditor(a, c, true)
			case app.ConfigPageModel:
				modelEditor(a, c, true)
			case app.ConfigPageCatalog:
				catalogView(a, c, true)
			default:
				providerList(a, c, true)
			}
		})
	})
}

// providerSide 是双栏布局的左列：提供商行、添加按钮与子代理模型选择。
func providerSide(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(176).FillHeight().Children(func() {
		ui.Row(c).FillWidth().Height(26).Padding(0, 2, 0, 6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "提供商").FontSize(kit.TextMeta).TextColor(t.TextMuted).Grow(1)
			add := kit.IconButtonKeyed(c, "config-side-add", kit.IconPlus, 22,
				kit.RadiusMicro, "添加提供商")
			if add.Clicked() {
				a.RequestNewProvider()
			}
		})

		ui.Scroll(c.Key("config-side-scroll")).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Padding(0, 0, 2, 0).Children(func() {
				if len(a.Providers) == 0 {
					ui.Text(c, "还没有提供商").FontSize(kit.TextMeta).TextColor(t.TextMuted).Padding(8, 8)
				}
				for i, p := range a.Providers {
					providerSideRow(a, c, i, p)
				}
			})
		})

		settingsDivider(c, 0.4).MarginTop(10)
		ui.Text(c, "子代理模型").FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(10)
		subagentModelSelect(a, c, 152, true)
	})
}

// providerRowKey 返回提供商行的稳定键：优先用配置里的 ID，它也用作提供商
// 的持久标识。手改配置文件留下的空 ID 才退回下标——那种情况下没有别的
// 不变标识可用，下标至少保证同一帧内各行互不串位。
func providerRowKey(prefix string, p app.ProviderConfig, i int) string {
	if id := strings.TrimSpace(p.ID); id != "" {
		return prefix + id
	}
	return prefix + strconv.Itoa(i)
}

// providerSideRow 是双栏左列的一行提供商：状态点、名称与模型数。选中时
// 铺一层强调色染过的磨砂，未选中悬停提亮。
func providerSideRow(a *app.App, c *ui.Context, i int, p app.ProviderConfig) {
	t := c.Theme()
	selected := i == a.ConfigProvider && !a.ConfigNewProvider && a.ConfigPage != app.ConfigPageList
	row := ui.ButtonBase(c.Key(providerRowKey("config-side-", p, i))).
		FillWidth().Height(50).Padding(0, 9).Gap(8).Radius(kit.RadiusControl).
		AlignItems(ui.Center).Label(app.DisplayProviderName(p)).Cursor(ui.CursorPointer)
	if selected {
		// 静态胶囊：形状取上面设好的 RadiusControl，与侧栏那颗滑动胶囊同族同质感。
		kit.SelectedCapsule(row, t)
	} else {
		row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.45)))
	}
	row.Children(func() {
		dot := t.Success
		if strings.TrimSpace(p.APIKey) == "" {
			dot = t.Danger
		}
		ui.Box(c).Size(6, 6).Radius(kit.RadiusPill(6)).Shrink(0).Background(dot)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			color := t.TextMuted
			if selected {
				color = t.Text
			}
			ui.Text(c, app.DisplayProviderName(p)).FontSize(kit.TextSmall).FontWeight(500).
				TextColor(color).SingleLine().Ellipsis("…")
			ui.Textf(c, "%d 个模型", len(p.Models)).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				SingleLine()
		})
	})
	if row.Clicked() {
		a.RequestSwitchProvider(i)
	}
}

// providerList 是单栏布局的提供商列表：标题、子代理模型与提供商卡片。
func providerList(a *app.App, c *ui.Context, wide bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "模型").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
			ui.Text(c, "配置模型来源，新对话从这些模型中选择。").
				FontSize(kit.TextSmall).TextColor(t.TextMuted)
		})
		// 双栏时提供商左列已有添加按钮，标题行不再重复。
		if !wide {
			add := kit.ConfigButton(c, "添加提供商", kit.ConfigPrimary, false)
			if add.Clicked() {
				a.AddProvider()
			}
		}
	})

	// 双栏的子代理选择固定在左列底部，右侧空态不再重复一行。
	if !wide {
		subagentRow(a, c)
	}

	ui.Scroll(c.Key("config-provider-list")).FillWidth().Grow(1).MarginTop(14).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			if len(a.Providers) == 0 {
				providerEmptyState(a, c)
				return
			}
			providerGroup(a, c)
		})
	})

	ui.Text(c, "配置以明文 JSON 保存在 ~/.jagent/config.json；API Key 不会写进日志。").
		FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(8).SingleLine().Ellipsis("…")
}

// providerEmptyState 是还没有提供商时的整块提示。
func providerEmptyState(a *app.App, c *ui.Context) {
	emptyState(c, c.Theme(), kit.IconLightbulb, "还没有配置提供商",
		"支持 OpenAI Chat、OpenAI Responses 与 Claude Messages。", func() {
			if kit.ConfigButton(c, "添加提供商", kit.ConfigPrimary, false).MarginTop(8).Clicked() {
				a.AddProvider()
			}
		})
}

// providerGroup 是列表里的提供商卡片：行之间用淡分隔线，整组只有一层底。
func providerGroup(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.2)).Children(func() {
		for i, p := range a.Providers {
			providerRow(a, c, i, p)
			if i < len(a.Providers)-1 {
				settingsDivider(c, 0.35).
					MarginLeft(54)
			}
		}
	})
}

// providerRow 是列表中的一行提供商：图标、名称与协议、模型数、密钥状态。
func providerRow(a *app.App, c *ui.Context, i int, p app.ProviderConfig) {
	t := c.Theme()
	name := app.DisplayProviderName(p)
	row := ui.ButtonBase(c.Key(providerRowKey("config-provider-", p, i))).
		FillWidth().Height(60).Padding(10, 12, 10, 14).Gap(11).
		AlignItems(ui.Center).Label(name).Cursor(ui.CursorPointer)
	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.4)))
	row.Children(func() {
		ui.Box(c).Size(30, 30).Radius(kit.RadiusField).Center().Background(t.Accent.Alpha(0.12)).Children(func() {
			kit.AppIcon(c, kit.IconBrain, 15, t.Accent, row.Hovered())
		})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Text(c, name).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).
					SingleLine().Ellipsis("…")
				ui.Text(c, app.ProtocolLabel(p.Protocol)).FontSize(kit.TextMeta).TextColor(t.TextMuted).
					Padding(2, 6).Radius(kit.RadiusMicro).
					Background(t.SurfaceHover.Alpha(0.45)).SingleLine()
			})
			meta, color := providerRowMeta(p, t)
			ui.Text(c, meta).FontSize(kit.TextMeta).TextColor(color).SingleLine().Ellipsis("…")
		})
		kit.AppIcon(c, kit.IconChevronDown, 11, t.TextMuted, row.Hovered()).Rotate(-90)
	})
	if row.Clicked() {
		a.OpenProvider(i)
	}
}

// providerRowMeta 是提供商行的单行说明：模型数与密钥状态；缺密钥时用危险色。
func providerRowMeta(p app.ProviderConfig, t *ui.Theme) (string, ui.Color) {
	meta := fmt.Sprintf("%d 个模型 · API Key 已配置", len(p.Models))
	if strings.TrimSpace(p.APIKey) == "" {
		return fmt.Sprintf("%d 个模型 · 缺少 API Key", len(p.Models)), t.Danger
	}
	if len(p.Models) == 0 {
		return "还没有模型", t.TextMuted
	}
	return meta, t.TextMuted
}

// subagentRow 是单栏布局里的子代理模型选择行。
func subagentRow(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinHeight(64).Padding(11, 14).Gap(11).MarginTop(14).
		Radius(kit.RadiusCard).Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.2)).
		AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(30, 30).Radius(kit.RadiusField).Center().Background(t.Accent.Alpha(0.12)).Children(func() {
			kit.AppIcon(c, kit.IconSparkles, 15, t.Accent, false)
		})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "子代理模型").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text)
			ui.Text(c, "默认跟随当前模型；也可以在子代理定义里用 model 指定。").
				FontSize(kit.TextMeta).TextColor(t.TextMuted).LineHeight(1.4)
		})
		subagentModelSelect(a, c, 168, false)
	})
}

// subagentModelSelect 是子代理模型的下拉框；标签换成稳定 ID 落盘。
func subagentModelSelect(a *app.App, c *ui.Context, width float32, compact bool) {
	models := a.Models()
	labels := make([]string, 0, len(models)+1)
	labels = append(labels, "跟随当前模型")
	keys := make([]string, 0, len(models)+1)
	keys = append(keys, "")
	for _, p := range a.Providers {
		for _, m := range p.Models {
			labels = append(labels, app.DisplayProviderName(p)+" · "+app.DisplayModelName(m))
			keys = append(keys, p.ID+"/"+m.ID)
		}
	}
	current := ""
	if a.SubagentModel != "" {
		current = a.SubagentProvider + "/" + a.SubagentModel
	}
	index := 0
	for i, key := range keys {
		if key == current && current != "" {
			index = i
		}
	}
	if a.SubagentModelLabel == "" {
		a.SubagentModelLabel = labels[index]
	}
	sel := ui.Select(c, &a.SubagentModelLabel, labels).Width(width).Height(30).Label("子代理模型")
	if compact {
		sel.MarginTop(6)
	}
	if !sel.Changed() {
		return
	}
	for i, l := range labels {
		if l != a.SubagentModelLabel || i >= len(keys) {
			continue
		}
		if keys[i] == "" {
			a.SetSubagentModel("", "")
		} else if pid, mid, cut := strings.Cut(keys[i], "/"); cut {
			a.SetSubagentModel(pid, mid)
		}
		return
	}
}

// providerEditor 是提供商详情：连接信息、模型列表与保存栏。wide 为真时
// 在双栏右侧绘制，不显示返回按钮。
func providerEditor(a *app.App, c *ui.Context, wide bool) {
	t := c.Theme()
	dirty := a.ConfigIsDirty()
	ui.Column(c).FillWidth().FillHeight().Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(10).Children(func() {
			if !wide {
				configBackButton(a, c, "返回提供商列表")
			}
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, app.DisplayProviderName(a.ConfigDraft)).FontSize(kit.TextHeading).
						FontWeight(600).TextColor(t.Text).SingleLine().Ellipsis("…")
					ui.Text(c, app.ProtocolLabel(a.ConfigDraft.Protocol)).FontSize(kit.TextMeta).
						TextColor(t.TextMuted).Padding(2, 6).Radius(kit.RadiusMicro).
						Background(t.SurfaceHover.Alpha(0.45)).SingleLine()
				})
				meta, _ := providerRowMeta(a.ConfigDraft, t)
				ui.Text(c, meta).FontSize(kit.TextMeta).
					TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			})
			if dirty {
				dirtyChip(c, t)
			}
		})

		ui.Scroll(c.Key("config-provider-scroll")).FillWidth().Grow(1).MarginTop(14).Children(func() {
			providerFields(a, c)
		})

		configSaveBar(a, c, "删除提供商", func() { a.BeginDeleteProvider() })
	})
}

// configBackButton 是编辑页左上角的返回按钮：一个左箭头。
func configBackButton(a *app.App, c *ui.Context, label string) {
	t := c.Theme()
	back := kit.IconButtonKeyed(c, "config-back", kit.IconChevronLeft, 26, kit.RadiusPill(26), label)
	back.MarginTop(1)
	back.Children(func() {
		kit.AppIcon(c, kit.IconChevronLeft, 13, t.TextMuted, back.Hovered())
	})
	if back.Clicked() {
		a.BackConfigPage()
	}
}

// providerFields 是连接卡片与模型列表，双栏与单栏共用。
func providerFields(a *app.App, c *ui.Context) {
	t := c.Theme()
	p := &a.ConfigDraft
	ui.Text(c, "连接").FontSize(kit.TextMeta).TextColor(t.TextMuted)
	ui.Column(c).FillWidth().Padding(13, 14).Gap(11).MarginTop(6).
		Radius(kit.RadiusCard).Border(1, t.Border.Alpha(0.45)).
		Background(t.Surface.Alpha(0.18)).Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.End).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				kit.ConfigLabel(c, "名称")
				kit.ConfigInput(c, "provider-name", "名称", "例如 OpenAI", &p.Name)
			})
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				kit.ConfigLabel(c, "ID")
				kit.ConfigInput(c, "provider-id", "ID", "例如 openai", &p.ID)
			})
		})
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.End).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				kit.ConfigLabel(c, "协议")
				if ui.Select(c, &a.ConfigProtocol, app.ProtocolLabels()).
					FillWidth().Height(32).Label("协议").Changed() {
					p.Protocol = app.ProtocolValue(a.ConfigProtocol)
				}
			})
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				kit.ConfigLabel(c, "Base URL")
				kit.ConfigInput(c, "provider-base", "Base URL", app.ProviderDefaultBaseURL(*p), &p.BaseURL)
			})
		})
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			kit.ConfigLabel(c, "API Key")
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				key := kit.ConfigInput(c, "provider-key", "API Key", "sk-…", &p.APIKey).Grow(1)
				if !a.ConfigReveal {
					key.Password()
				}
				label := "显示"
				if a.ConfigReveal {
					label = "隐藏"
				}
				if kit.ConfigButton(c, label, kit.ConfigNeutral, false).Clicked() {
					a.ConfigReveal = !a.ConfigReveal
				}
			})
			ui.Text(c, "明文保存在 ~/.jagent/config.json。").FontSize(kit.TextMeta).
				TextColor(t.TextMuted).MarginTop(2)
		})
	})

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(14).Children(func() {
		ui.Textf(c, "模型 %d", len(p.Models)).FontSize(kit.TextSmall).FontWeight(600).
			TextColor(t.Text).Grow(1)
		running := a.ConfigRunning[app.FetchKey(a.ConfigProvider)]
		fetchLabel := "获取模型列表"
		if running {
			fetchLabel = "获取中…"
		}
		if kit.ConfigButton(c, fetchLabel, kit.ConfigNeutral, running).Clicked() {
			a.FetchModels()
		}
		if kit.ConfigButton(c, "添加模型", kit.ConfigPrimary, false).Clicked() {
			a.AddModel()
		}
	})
	if note, ok := a.ConfigNotes[app.FetchKey(a.ConfigProvider)]; ok {
		color := t.TextMuted
		if note.Bad {
			color = t.Danger
		}
		ui.Text(c, note.Text).FontSize(kit.TextMeta).TextColor(color).
			MarginTop(4).SingleLine().Ellipsis("…").Tooltip(note.Text)
	}

	if len(p.Models) == 0 {
		ui.Text(c, "还没有模型。点「获取模型列表」从提供商拉取，或手动添加。").
			FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(10).Padding(0, 2)
		return
	}
	ui.Column(c).FillWidth().MarginTop(8).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18)).Children(func() {
		for mi := range p.Models {
			modelRow(a, c, mi)
			if mi < len(p.Models)-1 {
				settingsDivider(c, 0.3).MarginLeft(14)
			}
		}
	})
}

// modelRow 是提供商里的一个模型：名称、元信息与测试按钮；点行进入模型页。
func modelRow(a *app.App, c *ui.Context, mi int) {
	t := c.Theme()
	m := &a.ConfigDraft.Models[mi]
	note, hasNote := a.ConfigNotes[app.TestKey(a.ConfigProvider, mi)]
	running := a.ConfigRunning[app.TestKey(a.ConfigProvider, mi)]

	// 行内还有「测试」按钮，所以只给 Label 不给叶子的 Button 角色：按钮
	// 类的叶子角色会把内层按钮从无障碍树里摘掉。有名字的分组同样被读屏
	// 读到，并保留里面的测试按钮。
	row := ui.Row(c).FillWidth().MinHeight(56).Padding(8, 12).Gap(8).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).
		Label("模型 " + app.DisplayModelName(*m) + "，" + app.ModelMeta(*m))
	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.4)))
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, app.DisplayModelName(*m)).FontSize(kit.TextSmall).FontWeight(500).
				TextColor(t.Text).SingleLine().Ellipsis("…")
			meta := app.ModelMeta(*m)
			if m.ID != "" {
				meta = m.ID + " · " + meta
			}
			ui.Text(c, meta).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…")
			if hasNote {
				color := t.TextMuted
				if note.Bad {
					color = t.Danger
				}
				ui.Text(c, note.Text).FontSize(kit.TextMeta).TextColor(color).
					SingleLine().Ellipsis("…").Tooltip(note.Text)
			}
		})
		label := "测试"
		if running {
			label = "测试中…"
		}
		if kit.ConfigButton(c, label, kit.ConfigNeutral, running).Clicked() {
			a.TestModel(mi)
		}
		kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, row.Hovered()).Rotate(-90)
	})
	if row.Clicked() {
		a.OpenModel(mi)
	}
}

// modelEditor 是一个模型的字段：名称、ID、上下文、输出与思考强度。
func modelEditor(a *app.App, c *ui.Context, wide bool) {
	t := c.Theme()
	m := &a.ConfigDraftModel
	dirty := a.ConfigIsDirty()
	ui.Column(c).FillWidth().FillHeight().Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(10).Children(func() {
			configBackButton(a, c, "返回提供商")
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, app.DisplayModelName(*m)).FontSize(kit.TextHeading).FontWeight(600).
						TextColor(t.Text).SingleLine().Ellipsis("…")
					ui.Text(c, app.DisplayProviderName(a.ConfigDraft)).FontSize(kit.TextMeta).
						TextColor(t.TextMuted).Padding(2, 6).Radius(kit.RadiusMicro).
						Background(t.SurfaceHover.Alpha(0.45)).SingleLine()
				})
				ui.Text(c, m.ID).FontSize(kit.TextMeta).TextColor(t.TextMuted).
					SingleLine().Ellipsis("…")
			})
			if dirty {
				dirtyChip(c, t)
			}
		})

		ui.Scroll(c.Key("config-model-scroll")).FillWidth().Grow(1).MarginTop(14).Children(func() {
			ui.Text(c, "模型").FontSize(kit.TextMeta).TextColor(t.TextMuted)
			ui.Column(c).FillWidth().Padding(13, 14).Gap(11).MarginTop(6).
				Radius(kit.RadiusCard).Border(1, t.Border.Alpha(0.45)).
				Background(t.Surface.Alpha(0.18)).Children(func() {
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.End).Children(func() {
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						kit.ConfigLabel(c, "名称")
						kit.ConfigInput(c, "model-name", "名称", "例如 GPT-5.2", &m.Name)
					})
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						kit.ConfigLabel(c, "模型 ID")
						kit.ConfigInput(c, "model-id", "模型 ID", "例如 gpt-5.2", &m.ID)
					})
				})
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.End).Children(func() {
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						kit.ConfigLabel(c, "上下文窗口")
						if in := kit.ConfigInput(c, "model-context", "上下文窗口", "例如 200000 或 200k", &a.ConfigContext); in.Changed() {
							if v, ok := app.ParseTokenCount(a.ConfigContext); ok {
								m.Context = v
							}
						}
					})
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						kit.ConfigLabel(c, "最大输出")
						if in := kit.ConfigInput(c, "model-output", "最大输出", "例如 128000 或 128k", &a.ConfigOutput); in.Changed() {
							if v, ok := app.ParseTokenCount(a.ConfigOutput); ok {
								m.Output = v
							}
						}
					})
				})
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					kit.ConfigLabel(c, "思考强度")
					if in := kit.ConfigInput(c, "model-efforts", "思考强度", "低, 中, 高", &a.ConfigEfforts); in.Changed() {
						m.Efforts = app.ParseEfforts(a.ConfigEfforts)
					}
					ui.Text(c, "用逗号分隔；输入框的强度滑杆按这里的顺序显示。").
						FontSize(kit.TextMeta).TextColor(t.TextMuted)
				})
			})
			if note, ok := a.ConfigNotes[app.TestKey(a.ConfigProvider, a.ConfigModel)]; ok {
				color := t.TextMuted
				if note.Bad {
					color = t.Danger
				}
				ui.Text(c, note.Text).FontSize(kit.TextMeta).TextColor(color).
					MarginTop(8).LineHeight(1.45)
			}
		})

		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(8).Children(func() {
			configDirtyStatus(a, c)
			ui.Spacer(c)
			running := a.ConfigRunning[app.TestKey(a.ConfigProvider, a.ConfigModel)]
			label := "测试模型"
			if running {
				label = "测试中…"
			}
			if kit.ConfigButton(c, label, kit.ConfigNeutral, running).Clicked() {
				a.TestModel(a.ConfigModel)
			}
			if configDangerLink(c, kit.IconTrash, "删除模型", "").Clicked() {
				a.BeginDeleteModel()
			}
			save := kit.ConfigButton(c, "保存", kit.ConfigPrimary, !a.ConfigIsDirty())
			if save.Clicked() {
				a.SaveConfigPage()
			}
		})
	})
}

// dirtyChip 是标题旁的未保存标记。
func dirtyChip(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Height(20).Padding(0, 7).
		Radius(kit.RadiusMicro).Gap(5).AlignItems(ui.Center).
		Background(t.Warning.Alpha(0.13)).Children(func() {
		ui.Box(c).Size(6, 6).Radius(kit.RadiusPill(6)).Background(t.Warning)
		ui.Text(c, "未保存").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Warning).SingleLine()
	})
}

// configDirtyStatus 是保存栏左侧的未保存提示。
func configDirtyStatus(a *app.App, c *ui.Context) {
	t := c.Theme()
	if !a.ConfigIsDirty() {
		return
	}
	ui.Box(c).Size(6, 6).Radius(kit.RadiusPill(6)).Background(t.Warning)
	ui.Text(c, "未保存的修改").FontSize(kit.TextMeta).TextColor(t.Warning).SingleLine()
}

// configSaveBar 是提供商页底部的保存栏：左侧状态，右侧删除与保存。
func configSaveBar(a *app.App, c *ui.Context, deleteLabel string, delete func()) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).MarginTop(8).Children(func() {
		configDirtyStatus(a, c)
		ui.Spacer(c)
		if configDangerLink(c, kit.IconTrash, deleteLabel, "").Clicked() {
			delete()
		}
		save := kit.ConfigButton(c, "保存", kit.ConfigPrimary, !a.ConfigIsDirty())
		if save.Clicked() {
			a.SaveConfigPage()
		}
	})
}

// catalogView 是拉取到的模型清单：搜索、全选、逐项勾选与添加所选。
func catalogView(a *app.App, c *ui.Context, wide bool) {
	t := c.Theme()
	query := strings.ToLower(strings.TrimSpace(a.ConfigCatalogQuery))
	matched := 0
	selected := 0
	for _, entry := range a.ConfigCatalog {
		if entry.Picked && !entry.Added {
			selected++
		}
		if catalogMatch(entry.Model, query) {
			matched++
		}
	}

	ui.Column(c).FillWidth().FillHeight().Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(10).Children(func() {
			configBackButton(a, c, "返回提供商")
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, "可获取的模型").FontSize(kit.TextHeading).FontWeight(600).TextColor(t.Text)
				ui.Textf(c, "来自 %s · 共 %d 个", app.DisplayProviderName(a.ConfigDraft), len(a.ConfigCatalog)).
					FontSize(kit.TextMeta).TextColor(t.TextMuted)
			})
		})

		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(10).Children(func() {
			ui.SearchField(c, &a.ConfigCatalogQuery).FillWidth().Height(30).Grow(1).
				Label("搜索模型").Placeholder("搜索名称或 ID")
			if kit.ConfigButton(c, "全选", kit.ConfigNeutral, false).Clicked() {
				for i := range a.ConfigCatalog {
					if !a.ConfigCatalog[i].Added && catalogMatch(a.ConfigCatalog[i].Model, query) {
						a.ConfigCatalog[i].Picked = true
					}
				}
			}
			if kit.ConfigButton(c, "清除", kit.ConfigNeutral, false).Clicked() {
				for i := range a.ConfigCatalog {
					a.ConfigCatalog[i].Picked = false
				}
			}
		})

		ui.Scroll(c.Key("config-catalog-scroll")).FillWidth().Grow(1).MarginTop(10).Children(func() {
			if matched == 0 {
				ui.Text(c, "没有匹配的模型").FontSize(kit.TextMeta).TextColor(t.TextMuted).Padding(4, 2)
				return
			}
			ui.Column(c).FillWidth().Radius(kit.RadiusCard).Clip().
				Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18)).Children(func() {
				first := true
				for i := range a.ConfigCatalog {
					entry := &a.ConfigCatalog[i]
					if !catalogMatch(entry.Model, query) {
						continue
					}
					if !first {
						settingsDivider(c, 0.3).MarginLeft(14)
					}
					first = false
					catalogRow(a, c, i)
				}
			})
		})

		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).MarginTop(8).Children(func() {
			text := "选择要添加的模型"
			if selected > 0 {
				text = fmt.Sprintf("已选 %d 个", selected)
			}
			ui.Text(c, text).FontSize(kit.TextMeta).TextColor(t.TextMuted).Grow(1)
			if kit.ConfigButton(c, "取消", kit.ConfigNeutral, false).Clicked() {
				a.BackConfigPage()
			}
			label := "添加所选"
			if selected > 0 {
				label = fmt.Sprintf("添加所选 (%d)", selected)
			}
			if kit.ConfigButton(c, label, kit.ConfigPrimary, selected == 0).Clicked() && selected > 0 {
				a.AddPickedModels()
			}
		})
	})
}

// catalogMatch 报告一个模型是否匹配搜索词；空词匹配全部。
func catalogMatch(m app.ModelConfig, query string) bool {
	if query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(m.Name), query) ||
		strings.Contains(strings.ToLower(m.ID), query)
}

// catalogRow 是一款获取到的模型：复选框，或一条说明它已在提供商模型中的
// 提示。
func catalogRow(a *app.App, c *ui.Context, i int) {
	t := c.Theme()
	entry := &a.ConfigCatalog[i]
	name := app.DisplayModelName(entry.Model)
	key := entry.Model.ID
	if key == "" {
		key = fmt.Sprintf("#%d", i)
	}
	if entry.Added {
		row := ui.Row(c).FillWidth().Height(38).Padding(0, 14).Gap(9).
			AlignItems(ui.Center)
		row.Children(func() {
			kit.AppIcon(c, kit.IconCheck, 12, t.Accent, false)
			ui.Text(c, name).FontSize(kit.TextSmall).TextColor(t.TextMuted).
				Grow(1).SingleLine().Ellipsis("…")
			ui.Text(c, "已添加").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
		})
		return
	}

	cb := ui.CheckboxBase(c.Key("catalog-"+key), &entry.Picked).
		FillWidth().Height(38).Padding(0, 14).Gap(9).Label(name)
	cb.Background(kit.HoverTint(cb, ui.Color{}, t.SurfaceHover.Alpha(0.4)))
	cb.Children(func() {
		box := ui.Box(c).Size(16, 16).Radius(kit.RadiusMicro).Border(1, t.Border)
		if entry.Picked {
			box.Background(t.Accent)
		}
		box.Children(func() {
			if entry.Picked {
				kit.AppIcon(c, kit.IconCheck, 10, t.AccentText, false)
			}
		})
		ui.Text(c, name).FontSize(kit.TextSmall).TextColor(t.Text).
			Grow(1).SingleLine().Ellipsis("…")
		if entry.Model.ID != "" {
			ui.Text(c, entry.Model.ID).Font(monoFont).
				FontSize(kit.TextMeta).TextColor(t.TextMuted).
				MaxWidth(170).SingleLine().Ellipsis("…")
		}
	})
}

func mcpSettings(a *app.App, c *ui.Context) {
	transition := mcpPaneTransition
	transition.Duration = kit.MotionDuration(a.Win != nil, transition.Duration)
	transition.ExitDuration = kit.MotionDuration(a.Win != nil, transition.ExitDuration)
	if a.McpEditor < 0 || a.McpEditor >= len(a.McpServers) {
		ui.Box(c).Key("mcp-list").FillWidth().FillHeight().
			Transition(transition).Children(func() {
			mcpServerList(a, c)
		})
		return
	}
	ui.Box(c).Key("mcp-editor").FillWidth().FillHeight().
		Transition(transition).Children(func() {
		mcpServerEditor(a, c, a.McpEditor)
	})
}

// mcpServerList 是 MCP 分区的主页面：说明、服务器列表和新增入口。
func mcpServerList(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "MCP").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "服务器在本机运行，拥有与应用相同的权限。只添加你信任的服务器。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2)

	if len(a.McpServers) == 0 {
		emptyState(c, t, kit.IconBlocks, "还没有 MCP 服务器",
			"添加后，模型会在下一轮请求里看到它提供的工具。", func() {
				if kit.ConfigButton(c, "添加服务器", kit.ConfigPrimary, false).MarginTop(8).Clicked() {
					a.AddMCPServer()
				}
			})
		mcpConfigFoot(a, c)
		return
	}

	statuses := a.McpStatuses()
	ui.Scroll(c).FillWidth().Grow(1).MarginTop(14).Children(func() {
		group := ui.Column(c).FillWidth().Radius(kit.RadiusCard).
			Border(1, t.Border.Alpha(0.45)).
			Background(t.Surface.Alpha(0.18)).Clip()
		group.Children(func() {
			for i := range a.McpServers {
				if i > 0 {
					settingsDivider(c, 0.35)
				}
				mcpServerRow(a, c, i, app.McpStatusAt(statuses, i, a.McpServers[i]))
			}
			settingsDivider(c, 0.35)
			mcpAddRow(a, c)
		})
	})
	mcpConfigFoot(a, c)
}

// mcpConfigFoot 是列表底部的配置文件说明。插件带来的服务器不在这里，只
// 在「插件」分区只读展示，因此有插件服务器时多一行指路。
func mcpConfigFoot(a *app.App, c *ui.Context) {
	t := c.Theme()
	path := a.ConfigFile
	if path == "" {
		path = "~/.jagent/config.json"
	}
	ui.Text(c, "配置文件："+path+"（明文保存 Headers 与环境变量）").
		FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(10).
		SingleLine().Ellipsis("…").Tooltip(path)
	if servers := a.PluginServers(); len(servers) > 0 {
		ui.Text(c, fmt.Sprintf("另有 %d 个插件带来的服务器，见「插件」分区；它们只在本进程内连接，不写进配置文件。", len(servers))).
			FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(4)
	}
}

// mcpServerRow 是列表中的一个服务器：状态点、名称与传输、单行状态、行内
// 开关。开关是独立控件，点它不会打开编辑器。
func mcpServerRow(a *app.App, c *ui.Context, i int, status app.McpServerStatus) {
	t := c.Theme()
	cfg := &a.McpServers[i]
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		name = "未命名服务器"
	}
	row := ui.Row(c).FillWidth().Height(60).Padding(0, 14, 0, 14).Gap(11).
		AlignItems(ui.Center)
	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.42)))

	// 行的键用下标：McpServer 没有不变的 ID 字段，Name 可编辑、改一次键就换
	// 一次，读到旧状态的控件会串位；下标在「只有删除会移动元素」的模型下
	// 是这一行唯一稳定的定位，删除由 app 侧的 CloseMCPServer 顺手清掉编辑页。
	row.Children(func() {
		open := ui.ButtonBase(c.Key(fmt.Sprintf("mcp-open-%d", i))).Grow(1).
			FillHeight().Gap(11).AlignItems(ui.Center).
			Label(name).Cursor(ui.CursorPointer)
		open.Children(func() {
			dot := ui.Box(c).Size(8, 8).Radius(kit.RadiusPill(8)).Shrink(0).
				Background(mcpStateColor(status, t))
			if status.Enabled && status.State == app.McpConnecting && kit.MotionOn() {
				pulse := dot.Loop("mcp-pulse", 1400*time.Millisecond, ui.Bounce(ui.EaseInOut))
				dot.Background(mcpStateColor(status, t).Alpha(0.45 + 0.45*pulse))
			}
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
					color := t.Text
					if !cfg.Enabled {
						color = t.TextMuted
					}
					ui.Text(c, name).FontSize(kit.TextSmall).FontWeight(500).TextColor(color).
						SingleLine().Ellipsis("…")
					ui.Text(c, app.McpTransportLabel(cfg.Transport)).FontSize(kit.TextMeta).
						TextColor(t.TextMuted).Padding(2, 6).Radius(kit.RadiusMicro).
						Background(t.SurfaceHover.Alpha(0.45)).SingleLine()
				})
				meta, color := mcpRowMeta(status, t)
				ui.Text(c, meta).FontSize(kit.TextMeta).TextColor(color).SingleLine().
					Ellipsis("…").Tooltip(meta)
			})
			kit.AppIcon(c, kit.IconChevronDown, 11, t.TextMuted, row.Hovered()).Rotate(-90)
		})
		if open.Clicked() {
			a.OpenMCPServer(i)
		}
		if ui.Switch(c.Key(fmt.Sprintf("mcp-enabled-%d", i)), &cfg.Enabled).
			Label("启用 " + name).Changed() {
			a.SaveConfig()
			a.ReloadMCP()
		}
	})
}

// mcpRowMeta 返回列表行的单行状态与颜色：状态、工具数与错误压在同一行，
// 不再用第二行重复同一个含义。
func mcpRowMeta(status app.McpServerStatus, t *ui.Theme) (string, ui.Color) {
	if !status.Enabled {
		return "已停用", t.TextMuted
	}
	switch status.State {
	case app.McpReady:
		meta := "已连接"
		if status.Tools > 0 {
			meta += fmt.Sprintf(" · %d 个工具", status.Tools)
		}
		return meta, t.TextMuted
	case app.McpConnecting:
		return "正在连接…", t.Warning
	case app.McpFailed:
		meta := "连接失败"
		if status.Error != "" && status.Error != "已停用" {
			meta += " · " + status.Error
		}
		return meta, t.Danger
	case app.McpUnconfigured:
		return "未配置 · 填写命令或 URL", t.TextMuted
	}
	return "未连接", t.TextMuted
}

// mcpStateColor 返回状态圆点的颜色。
func mcpStateColor(status app.McpServerStatus, t *ui.Theme) ui.Color {
	if !status.Enabled {
		return t.TextMuted.Alpha(0.45)
	}
	switch status.State {
	case app.McpReady:
		return t.Success
	case app.McpFailed:
		return t.Danger
	case app.McpConnecting:
		return t.Warning
	case app.McpUnconfigured:
		return t.TextMuted.Alpha(0.6)
	}
	return t.TextMuted.Alpha(0.55)
}

// mcpAddRow 是列表末尾的新增入口。
func mcpAddRow(a *app.App, c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("mcp-add")).FillWidth().Height(44).
		Padding(0, 14).Gap(7).AlignItems(ui.Center).Justify(ui.Start).
		Label("添加服务器").Cursor(ui.CursorPointer)
	b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.35)))
	b.Children(func() {
		color := t.TextMuted
		if b.Hovered() {
			color = t.Accent
		}
		kit.AppIcon(c, kit.IconPlus, 11, color, b.Hovered())
		ui.Text(c, "添加服务器").FontSize(kit.TextSmall).FontWeight(500).TextColor(color)
	})
	if b.Clicked() {
		a.AddMCPServer()
	}
}

// mcpServerEditor 编辑一个服务器；视图区可滚动，操作栏固定在底部。
func mcpServerEditor(a *app.App, c *ui.Context, i int) {
	ui.Column(c).FillWidth().FillHeight().Children(func() {
		mcpEditorHeader(a, c, i)
		mcpViewSwitch(a, c, i)
		status := a.McpStatusFor(i)
		if status.State == app.McpFailed && status.Error != "" && status.Error != "已停用" {
			mcpErrorStrip(c, status.Error)
		}
		ui.Scroll(c).FillWidth().Grow(1).MarginTop(2).Children(func() {
			if a.McpView == 1 {
				mcpJSONView(a, c, i)
			} else {
				mcpFormattedView(a, c, i)
			}
		})
		mcpEditorFooter(a, c, i)
	})
}

// mcpEditorHeader 是编辑器顶部：返回、名称、状态徽标和启用开关。
func mcpEditorHeader(a *app.App, c *ui.Context, i int) {
	t := c.Theme()
	srv := &a.McpServers[i]
	name := strings.TrimSpace(srv.Name)
	if name == "" {
		name = "MCP 服务器"
	}
	status := a.McpStatusFor(i)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		back := kit.IconButtonKeyed(c, "mcp-back", kit.IconChevronLeft, 26, kit.RadiusPill(26), "返回")
		back.Children(func() {
			kit.AppIcon(c, kit.IconChevronLeft, 13, t.TextMuted, back.Hovered())
		})
		if back.Clicked() {
			a.CloseMCPServer()
		}
		ui.Text(c, name).FontSize(kit.TextHeading).FontWeight(600).TextColor(t.Text).
			Grow(1).SingleLine().Ellipsis("…")
		mcpStatusChip(a, c, status)
		ui.Text(c, "启用").FontSize(kit.TextMeta).TextColor(t.TextMuted)
		if ui.Switch(c.Key("mcp-editor-enabled"), &srv.Enabled).
			Label("启用 " + name).Changed() {
			a.SaveConfig()
			a.ReloadMCP()
		}
	})
}

// mcpStatusChip 是名称旁的状态徽标。
func mcpStatusChip(a *app.App, c *ui.Context, status app.McpServerStatus) {
	t := c.Theme()
	label, color := "未连接", t.TextMuted
	switch {
	case !status.Enabled:
		label, color = "已停用", t.TextMuted
	case status.State == app.McpReady:
		label, color = "已连接", t.Success
	case status.State == app.McpConnecting:
		label, color = "连接中…", t.Warning
	case status.State == app.McpFailed:
		label, color = "连接失败", t.Danger
	case status.State == app.McpUnconfigured:
		label, color = "未配置", t.TextMuted
	}
	ui.Row(c).Height(20).Padding(0, 7).
		Radius(kit.RadiusMicro).Gap(5).AlignItems(ui.Center).
		Background(color.Alpha(0.12)).Children(func() {
		ui.Box(c).Size(6, 6).Radius(kit.RadiusPill(6)).Background(color)
		ui.Text(c, label).FontSize(kit.TextMeta).FontWeight(500).TextColor(color).SingleLine()
	})
}

// mcpErrorStrip 在连接失败时把错误放在名称下面，而不是藏在提示里。
func mcpErrorStrip(c *ui.Context, message string) {
	kit.Callout(c, kit.ToneDanger, kit.IconCircleAlert, message).MarginTop(10)
}

// mcpViewSwitch 是「格式化 / JSON」两层视图的切换。
func mcpViewSwitch(a *app.App, c *ui.Context, i int) {
	if kit.SlidingSegmented(c, "mcp-view", &a.McpView, "格式化", "JSON").
		Width(168).MarginTop(10).Changed() && a.McpView == 1 {
		// 进入 JSON 时以配置为准，丢掉上次没解析成功的草稿。
		a.RefreshMCPJSON(a.McpServers[i])
	}
}

// mcpFormattedView 是结构化字段视图。
func mcpFormattedView(a *app.App, c *ui.Context, i int) {
	t := c.Theme()
	srv := &a.McpServers[i]

	ui.Text(c, "连接").FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(12)
	card := ui.Column(c).FillWidth().Padding(13, 14).Gap(11).Radius(kit.RadiusCard).
		Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18))
	card.Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.End).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				kit.ConfigLabel(c, "名称")
				if in := kit.ConfigInput(c, "mcp-name", "名称", "例如 filesystem", &srv.Name); in.Changed() {
					a.SaveConfig()
					a.RefreshMCPJSON(*srv)
				}
			})
			ui.Column(c).Width(156).Gap(4).Children(func() {
				kit.ConfigLabel(c, "传输")
				if kit.SlidingSegmented(c, "mcp-transport", &a.McpTransport, "stdio", "HTTP").
					Width(156).Changed() {
					a.ApplyMCPDrafts(srv)
					a.SaveConfig()
					a.RefreshMCPJSON(*srv)
				}
			})
		})

		if a.McpTransport == 1 {
			mcpHTTPFields(a, c, srv)
		} else {
			mcpStdioFields(a, c, srv)
		}
	})

	if a.McpTransport == 0 {
		ui.Text(c, "参数按数组逐项传递；相对路径以工作区为目录。").
			FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(8)
	}
}

// mcpStdioFields 是本地服务器的命令、参数与环境变量。
func mcpStdioFields(a *app.App, c *ui.Context, srv *app.McpServerConfig) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		kit.ConfigLabel(c, "命令")
		if in := kit.ConfigInput(c, "mcp-command", "命令", "绝对路径优先，例如 /opt/homebrew/bin/npx", &srv.Command); in.Changed() {
			a.SaveConfig()
			a.RefreshMCPJSON(*srv)
		}
	})
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		kit.ConfigLabel(c, "参数")
		mcpArgsRow(a, c, srv)
	})
	mcpPairsField(a, c, &a.McpEnvRows, "环境变量", "KEY", "VALUE", "添加变量", func() {
		a.ApplyMCPDrafts(srv)
		a.SaveConfig()
		a.RefreshMCPJSON(*srv)
	})
}

// mcpHTTPFields 是远程服务器的 URL 与 Headers。
func mcpHTTPFields(a *app.App, c *ui.Context, srv *app.McpServerConfig) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		kit.ConfigLabel(c, "URL")
		if in := kit.ConfigInput(c, "mcp-url", "URL", "https://example.com/mcp", &srv.URL); in.Changed() {
			a.SaveConfig()
			a.RefreshMCPJSON(*srv)
		}
	})
	mcpPairsField(a, c, &a.McpHeaderRows, "Headers", "Name", "Value", "添加 Header", func() {
		a.ApplyMCPDrafts(srv)
		a.SaveConfig()
		a.RefreshMCPJSON(*srv)
	})
}

// mcpArgsRow 是一行参数：每个参数一颗可删除的标签，末尾输入框回车或点
// 加号添加。参数保持为数组项，带空格的一个参数不会被拆开。
func mcpArgsRow(a *app.App, c *ui.Context, srv *app.McpServerConfig) {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Wrap().Gap(5).AlignItems(ui.Center)
	row.Children(func() {
		for idx := range a.McpArgs {
			idx := idx
			arg := a.McpArgs[idx]
			chip := ui.Row(c).Height(22).Padding(0, 3, 0, 7).
				Radius(kit.RadiusMicro).Gap(3).
				AlignItems(ui.Center).Background(t.SurfaceHover.Alpha(0.55)).
				Border(1, t.Border.Alpha(0.5))
			chip.Children(func() {
				ui.Text(c, arg).Font(monoFont).
					FontSize(kit.TextMeta).TextColor(t.Text).SingleLine().MaxWidth(240).
					Ellipsis("…").Tooltip(arg)
				// 参数是纯字符串切片，没有可用作键的标识；下标是唯一能区分
				// 同一帧内几个同名参数的东西。
				del := ui.ButtonBase(c.Key(fmt.Sprintf("mcp-arg-del-%d", idx))).
					Size(15, 15).Radius(kit.RadiusMicro).Center().Label("删除参数").
					Tooltip("删除参数").Cursor(ui.CursorPointer)
				del.Background(kit.HoverTint(del, ui.Color{}, t.Danger.Alpha(0.14)))
				del.Children(func() {
					color := t.TextMuted
					if del.Hovered() {
						color = t.Danger
					}
					kit.AppIcon(c, kit.IconX, 8, color, del.Hovered())
				})
				if del.Clicked() {
					a.McpArgs = append(a.McpArgs[:idx], a.McpArgs[idx+1:]...)
					a.ApplyMCPDrafts(srv)
					a.SaveConfig()
					a.RefreshMCPJSON(*srv)
				}
			})
		}
		in := kit.ConfigInputCompact(c, "mcp-arg-input", "新参数", "添加参数后回车", &a.McpArgInput).
			Width(150)
		if in.Submitted() {
			a.AddMCPArg(srv)
		}
		add := ui.ButtonBase(c.Key("mcp-arg-add")).Size(24, 24).Radius(kit.RadiusPill(24)).Center().
			Label("添加参数").Tooltip("添加参数").Cursor(ui.CursorPointer)
		add.Background(kit.HoverTint(add, ui.Color{}, t.SurfaceHover.Alpha(0.5)))
		add.Children(func() {
			color := t.TextMuted
			if add.Hovered() {
				color = t.Accent
			}
			kit.AppIcon(c, kit.IconPlus, 11, color, add.Hovered())
		})
		if add.Clicked() {
			a.AddMCPArg(srv)
		}
	})
}

// mcpPairsField 是一组键值行，环境变量与 Headers 共用。
func mcpPairsField(a *app.App, c *ui.Context, rows *[]app.McpPairRow, label, keyHint, valueHint, addLabel string, changed func()) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		kit.ConfigLabel(c, label)
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for idx := range *rows {
				idx := idx
				list := *rows
				row := list[idx]
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					keyIn := kit.ConfigInputCompact(c, fmt.Sprintf("mcp-pair-key-%d", row.ID), keyHint, keyHint, &list[idx].Key).
						Width(160)
					valIn := kit.ConfigInputCompact(c, fmt.Sprintf("mcp-pair-val-%d", row.ID), valueHint, valueHint, &list[idx].Value).
						Grow(1)
					if keyIn.Changed() || valIn.Changed() {
						changed()
					}
					del := ui.ButtonBase(c.Key(fmt.Sprintf("mcp-pair-del-%d", row.ID))).
						Size(22, 22).Radius(kit.RadiusMicro).Center().Label("移除").
						Tooltip("移除").Cursor(ui.CursorPointer)
					del.Background(kit.HoverTint(del, ui.Color{}, t.Danger.Alpha(0.12)))
					del.Children(func() {
						color := t.TextMuted
						if del.Hovered() {
							color = t.Danger
						}
						kit.AppIcon(c, kit.IconX, 9, color, del.Hovered())
					})
					if del.Clicked() {
						if len(*rows) > 1 {
							*rows = append((*rows)[:idx], (*rows)[idx+1:]...)
						} else {
							(*rows)[idx].Key, (*rows)[idx].Value = "", ""
						}
						changed()
					}
				})
			}
			add := ui.ButtonBase(c.Key("mcp-pair-add")).Height(22).Padding(0, 5).
				Radius(kit.RadiusMicro).Gap(4).AlignItems(ui.Center).Justify(ui.Start).
				Label(addLabel).Cursor(ui.CursorPointer)
			add.Background(kit.HoverTint(add, ui.Color{}, t.SurfaceHover.Alpha(0.35)))
			add.Children(func() {
				color := t.TextMuted
				if add.Hovered() {
					color = t.Accent
				}
				kit.AppIcon(c, kit.IconPlus, 9, color, add.Hovered())
				ui.Text(c, addLabel).FontSize(kit.TextMeta).TextColor(color).SingleLine()
			})
			if add.Clicked() {
				*rows = append(*rows, app.McpPairRow{ID: a.NewMCPPairID()})
			}
		})
	})
}

// mcpJSONView 是整份服务器配置的 JSON 视图。修改合法即回写格式化视图；
// 非法时只提示错误，保留上一次合法配置。
func mcpJSONView(a *app.App, c *ui.Context, i int) {
	t := c.Theme()
	srv := &a.McpServers[i]
	ui.Text(c, "JSON").FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(12)
	area := ui.TextArea(c.Key("mcp-json"), &a.McpJSONText).FillWidth().Height(140).
		Padding(7, 9).Radius(kit.RadiusField).Font(monoFont).
		Background(t.Surface.Alpha(0.35)).Border(1, t.Border.Alpha(0.7)).
		Label("MCP JSON").Placeholder("在此编辑服务器的 JSON")
	if a.McpJSONBad {
		area.Border(1, t.Danger.Alpha(0.8))
	}
	if area.Changed() {
		a.ApplyMCPJSONText(srv)
	}
	if a.McpJSONNote != "" {
		color := t.TextMuted
		if a.McpJSONBad {
			color = t.Danger
		}
		ui.Text(c, a.McpJSONNote).FontSize(kit.TextMeta).TextColor(color).
			MarginTop(6).LineHeight(1.45)
	}
	ui.Text(c, "示例").FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(12)
	example := app.McpJSONExampleStdio
	if a.McpTransport == 1 {
		example = app.McpJSONExampleHTTP
	}
	ui.Text(c, example).Font(monoFont).FontSize(kit.TextMeta).
		TextColor(t.TextMuted).LineHeight(1.4).MarginTop(4)
}

// mcpEditorFooter 是编辑器底部的固定操作栏：危险动作在左，主动作靠右。
func mcpEditorFooter(a *app.App, c *ui.Context, i int) {
	if i < 0 || i >= len(a.McpServers) {
		return
	}
	srv := &a.McpServers[i]
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(10).Children(func() {
		if configDangerLink(c, nil, "删除服务器", "").Clicked() {
			a.BeginDeleteMCPServer(i)
		}
		ui.Spacer(c)
		if kit.ConfigButton(c, "重新连接", kit.ConfigPrimary, false).Clicked() {
			a.ApplyMCPDrafts(srv)
			a.SaveConfig()
			a.ReloadMCP()
		}
	})
}

// mcpPaneTransition 是列表与编辑器之间的转场：旧页先退，新页再进，避免
// 两页的文字叠在一起。退出比进入短，方向相反，读起来像翻下一页。
var mcpPaneTransition = ui.ElementTransition{
	Duration:     kit.MotionEnter,
	ExitDuration: kit.MotionExit,
	Enter:        &ui.Motion{X: 8, Opacity: 0},
	Exit:         &ui.Motion{X: -8, Opacity: 0},
	AfterExits:   true,
}
