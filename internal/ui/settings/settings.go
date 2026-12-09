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
	ui.DialogBase(c, &a.SettingsOpen, func(_, panel ui.Element) {
		kit.FrostDialog(panel, t, 30).Width(740).Height(540).Padding(0).Gap(0).Radius(kit.RadiusDialog).
			Shadow(0, 24, 60, 0, ui.RGBA(0, 0, 0, 0.4)).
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
					// 分区内容按页切换：旧页先退，新页再进，文字不会叠在
					// 一起；同一帧里只有当前页可交互。
					ui.Box(c).Key("settings-content-" + strconv.Itoa(a.SettingsTab)).
						FillWidth().Grow(1).
						Transition(ui.ElementTransition{
							Duration:     kit.MotionDuration(a.Win != nil, kit.MotionTab),
							ExitDuration: kit.MotionDuration(a.Win != nil, kit.MotionExit),
							Enter:        &ui.Motion{X: 6, Opacity: 0},
							Exit:         &ui.Motion{X: -6, Opacity: 0},
							AfterExits:   true,
						}).Children(func() {
						switch a.SettingsTab {
						case app.SettingsWorkspace:
							workspaceSettings(a, c)
						case app.SettingsModels:
							providerSettings(a, c)
						case app.SettingsMCP:
							mcpSettings(a, c)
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
		Background(settingsSectionTint(t)).Radius(20, 0, 0, 20).Children(func() {
		ui.Row(c).FillWidth().Height(30).Padding(0, 4, 0, 8).
			AlignItems(ui.Center).Children(func() {
			ui.Text(c, "设置").FontSize(kit.TextHeading).FontWeight(600).TextColor(t.Text).Grow(1)
			close := ui.ButtonBase(c).Size(24, 24).Radius(12).Center().
				Label("关闭设置").Cursor(ui.CursorPointer).Tooltip("关闭")
			if close.Hovered() {
				close.Background(t.SurfaceHover)
			}
			close.Children(func() {
				kit.AppIcon(c, kit.IconX, 11, t.TextMuted, close.Hovered())
			})
			if close.Clicked() {
				a.SettingsOpen = false
			}
		})

		sections := []struct {
			Label string
			Icon  *ui.SVG
		}{
			{Label: "外观", Icon: kit.IconSun},
			{Label: "工作区", Icon: kit.IconFolder},
			{Label: "模型", Icon: kit.IconBulb},
			{Label: "MCP", Icon: kit.IconBlocks},
			{Label: "归档", Icon: kit.IconFileLines},
		}
		for i, section := range sections {
			selected := a.SettingsTab == i
			row := ui.ButtonBase(c).FillWidth().Height(34).
				Padding(0, 10).Gap(10).Radius(9).
				AlignItems(ui.Center).Justify(ui.Start).
				Label(section.Label).Cursor(ui.CursorPointer)
			if selected {
				kit.SelectedPane(row, t)
			} else {
				row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
			}
			row = kit.PressFeedback(row)
			row.Children(func() {
				color, weight := t.TextMuted, 400
				if selected {
					color, weight = t.Text, 500
				}
				kit.AppIcon(c, section.Icon, 16, color, row.Hovered())
				ui.Text(c, section.Label).FontSize(kit.TextBody).FontWeight(weight).
					TextColor(color).SingleLine()
			})
			if row.Clicked() {
				if a.SettingsTab != i {
					a.ArchiveConfirmID = ""
				}
				a.SettingsTab = i
			}
		}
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

	ui.Box(c).FillWidth().Padding(9, 11).Radius(9).MarginTop(14).
		Border(1, t.Border.Alpha(0.7)).Background(t.Surface.Alpha(0.30)).Children(func() {
		ui.Text(c, a.WorkspaceRoot).Font("SF Mono, Menlo, monospace").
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
		ui.Text(c, "还没有归档的会话。").FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(16)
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
// 是恢复与删除；删除先变成行内二次确认。
func archivedConversationRow(a *app.App, c *ui.Context, conv app.ConversationSummary) {
	t := c.Theme()
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	row := ui.Row(c).FillWidth().Padding(10, 12).Radius(10).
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
		if a.ArchiveConfirmID == conv.ID {
			if kit.ConfigButton(c, "取消", kit.ConfigNeutral, false).Clicked() {
				a.ArchiveConfirmID = ""
			}
			if kit.ConfigButton(c, "确认删除", kit.ConfigDanger, false).Clicked() {
				a.ArchiveConfirmID = ""
				a.DeleteConversation(conv.ID)
			}
			return
		}
		if kit.ConfigButton(c, "恢复", kit.ConfigPrimary, false).Clicked() {
			a.RestoreConversation(conv.ID)
		}
		if kit.ConfigButton(c, "删除", kit.ConfigDanger, false).Clicked() {
			a.ArchiveConfirmID = conv.ID
		}
	})
}

// providerSettings 是设置对话框的模型分区：提供商列表，或用户打开的
// 提供商、模型列表或模型。
func providerSettings(a *app.App, c *ui.Context) {
	if a.ConfigProvider >= len(a.Providers) {
		a.CloseConfigViews()
	}
	if a.ConfigProvider >= 0 && a.ConfigModel >= len(a.Providers[a.ConfigProvider].Models) {
		a.ConfigModel = -1
	}
	switch {
	case a.ConfigProvider >= 0 && a.ConfigFetched == a.ConfigProvider:
		catalogView(a, c, a.ConfigProvider)
	case a.ConfigProvider >= 0 && a.ConfigModel >= 0:
		modelEditor(a, c, a.ConfigProvider, a.ConfigModel)
	case a.ConfigProvider >= 0:
		providerEditor(a, c, a.ConfigProvider)
	default:
		providerList(a, c)
	}
}

// providerList 是提供商列表，带有添加按钮。
func providerList(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "模型提供商").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
			ui.Text(c, "配置模型来源，新对话从这些模型中选择。").
				FontSize(kit.TextSmall).TextColor(t.TextMuted)
		})
		add := kit.ConfigButton(c, "添加提供商", kit.ConfigPrimary, false)
		if add.Clicked() {
			a.AddProvider()
		}
	})

	if a.ConfigError != "" {
		ui.Text(c, a.ConfigError).FontSize(kit.TextMeta).TextColor(t.Danger).
			MarginTop(8).SingleLine().Ellipsis("…").Tooltip(a.ConfigError)
	}

	subagentModelRow(a, c)

	ui.Scroll(c).FillWidth().Grow(1).MarginTop(14).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			if len(a.Providers) == 0 {
				ui.Column(c).FillWidth().Padding(16).Gap(4).Radius(kit.RadiusCard).
					Background(t.Surface.Alpha(0.3)).Border(1, t.Border.Alpha(0.5)).
					Children(func() {
						ui.Text(c, "还没有配置提供商").FontSize(kit.TextSmall).FontWeight(500).
							TextColor(t.Text)
						ui.Text(c, "支持 OpenAI Chat、OpenAI Responses 与 Claude Messages。").
							FontSize(kit.TextMeta).TextColor(t.TextMuted)
					})
			}
			for i, p := range a.Providers {
				providerRow(a, c, i, p)
			}
			if len(a.Providers) == 0 {
				ui.Text(c, "未配置提供商时，输入框使用内置示例模型。").
					FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(4)
			}
			ui.Text(c, "配置以明文 JSON 保存在 ~/.jagent/config.json。").
				FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(4)
		})
	})
}

// subagentModelRow 让用户为子代理单独挑一个模型。默认跟随当前模型；挑了
// 之后按 provider/model 的稳定 ID 保存，配置变动不会指错模型。
func subagentModelRow(a *app.App, c *ui.Context) {
	t := c.Theme()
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
	ui.Row(c).FillWidth().Gap(10).MarginTop(14).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, "子代理模型").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text)
			ui.Text(c, "子代理默认跟随当前模型；也可以在子代理定义里用 model 指定。").
				FontSize(kit.TextMeta).TextColor(t.TextMuted)
		})
		ui.Box(c).Width(240).Children(func() {
			// Select 把选中项存在 App 字段里，跨帧保留；变化时再按标签还原
			// 稳定 ID 落盘。
			if a.SubagentModelLabel == "" {
				a.SubagentModelLabel = labels[index]
			}
			sel := ui.Select(c, &a.SubagentModelLabel, labels).FillWidth().Height(32).Label("子代理模型")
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
		})
	})
}

// providerRow 是提供商列表中的一行。
func providerRow(a *app.App, c *ui.Context, i int, p app.ProviderConfig) {
	t := c.Theme()
	name := app.DisplayProviderName(p)
	row := ui.ButtonBase(c).FillWidth().Height(56).Padding(10, 12).Gap(10).Radius(10).
		AlignItems(ui.Center).Label(name).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(t.SurfaceHover.Alpha(0.5))
	} else {
		row.Background(t.Surface.Alpha(0.2))
	}
	row.Children(func() {
		ui.Box(c).Size(28, 28).Radius(8).Center().
			Background(t.Accent.Alpha(0.12)).Children(func() {
			kit.AppIcon(c, kit.IconBrain, 15, t.Accent, row.Hovered())
		})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).
				SingleLine().Ellipsis("…")
			ui.Text(c, app.ProviderMeta(p)).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…")
		})
		kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, row.Hovered())
	})
	if row.Clicked() {
		a.OpenProvider(i)
	}
}

// providerEditor 是一个提供商的字段和模型。
func providerEditor(a *app.App, c *ui.Context, pi int) {
	t := c.Theme()
	p := &a.Providers[pi]
	if a.ConfigProtocol == "" {
		a.ConfigProtocol = app.ProtocolLabel(p.Protocol)
	}

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		back := kit.ConfigButton(c, "返回", kit.ConfigNeutral, false)
		if back.Clicked() {
			a.CloseProvider()
		}
		ui.Text(c, app.DisplayProviderName(*p)).FontSize(kit.TextSection).FontWeight(600).
			TextColor(t.Text).Grow(1).SingleLine().Ellipsis("…")
	})

	ui.Row(c).FillWidth().Gap(10).MarginTop(14).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			kit.ConfigLabel(c, "名称")
			name := kit.ConfigInput(c, fmt.Sprintf("provider-%d-name", pi), "名称", "例如 OpenAI", &p.Name)
			if name.Changed() {
				a.SaveConfig()
			}
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			kit.ConfigLabel(c, "ID")
			id := kit.ConfigInput(c, fmt.Sprintf("provider-%d-id", pi), "ID", "例如 openai", &p.ID)
			if id.Changed() {
				a.SaveConfig()
			}
		})
	})

	ui.Row(c).FillWidth().Gap(10).MarginTop(10).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			kit.ConfigLabel(c, "协议")
			sel := ui.Select(c, &a.ConfigProtocol, app.ProtocolLabels()).
				FillWidth().Height(32).Label("协议")
			if sel.Changed() {
				p.Protocol = app.ProtocolValue(a.ConfigProtocol)
				a.SaveConfig()
			}
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			kit.ConfigLabel(c, "Base URL")
			base := kit.ConfigInput(c, fmt.Sprintf("provider-%d-base", pi), "Base URL", app.ProviderDefaultBaseURL(*p), &p.BaseURL)
			if base.Changed() {
				a.SaveConfig()
			}
		})
	})

	ui.Column(c).FillWidth().Gap(4).MarginTop(10).Children(func() {
		kit.ConfigLabel(c, "API Key")
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			key := kit.ConfigInput(c, fmt.Sprintf("provider-%d-key", pi), "API Key", "sk-…", &p.APIKey).Grow(1)
			if !a.ConfigReveal {
				key.Password()
			}
			if key.Changed() {
				a.SaveConfig()
			}
			reveal := "显示"
			if a.ConfigReveal {
				reveal = "隐藏"
			}
			if kit.ConfigButton(c, reveal, kit.ConfigNeutral, false).Clicked() {
				a.ConfigReveal = !a.ConfigReveal
			}
		})
	})

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(14).Children(func() {
		ui.Textf(c, "模型 %d", len(p.Models)).FontSize(kit.TextSmall).FontWeight(600).
			TextColor(t.Text).Grow(1)
		running := a.ConfigRunning[app.FetchKey(pi)]
		fetchLabel := "获取模型列表"
		if running {
			fetchLabel = "获取中…"
		}
		if kit.ConfigButton(c, fetchLabel, kit.ConfigNeutral, running).Clicked() {
			a.FetchModels(pi)
		}
		if kit.ConfigButton(c, "添加模型", kit.ConfigPrimary, false).Clicked() {
			a.AddModel(pi)
		}
	})
	if note, ok := a.ConfigNotes[app.FetchKey(pi)]; ok {
		color := t.TextMuted
		if note.Bad {
			color = t.Danger
		}
		ui.Text(c, note.Text).FontSize(kit.TextMeta).TextColor(color).
			MarginTop(4).SingleLine().Ellipsis("…").Tooltip(note.Text)
	}

	ui.Scroll(c).FillWidth().Grow(1).MarginTop(6).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			if len(p.Models) == 0 {
				ui.Text(c, "还没有模型。点「获取模型列表」从提供商拉取，或手动添加。").
					FontSize(kit.TextMeta).TextColor(t.TextMuted).Padding(4, 2)
			}
			for mi := range p.Models {
				modelRow(a, c, pi, mi)
			}
		})
	})

	ui.Row(c).FillWidth().MarginTop(8).Children(func() {
		label := "删除提供商"
		if a.ConfigConfirm {
			label = "确认删除提供商"
		}
		if kit.ConfigButton(c, label, kit.ConfigDanger, false).Clicked() {
			if a.ConfigConfirm {
				a.RemoveProvider(pi)
			} else {
				a.ConfigConfirm = true
			}
		}
	})
}

// modelRow 是提供商模型列表中的一行，带有测试按钮和上次测试结果。
func modelRow(a *app.App, c *ui.Context, pi, mi int) {
	t := c.Theme()
	m := &a.Providers[pi].Models[mi]
	note, hasNote := a.ConfigNotes[app.TestKey(pi, mi)]
	running := a.ConfigRunning[app.TestKey(pi, mi)]

	row := ui.Row(c).FillWidth().Padding(8, 10).Gap(8).Radius(10).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(t.SurfaceHover.Alpha(0.5))
	}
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
			a.TestModel(pi, mi)
		}
	})
	if row.Clicked() {
		a.OpenModel(pi, mi)
	}
}

// modelEditor 是一个模型的字段。
func modelEditor(a *app.App, c *ui.Context, pi, mi int) {
	t := c.Theme()
	p := &a.Providers[pi]
	m := &p.Models[mi]

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		back := kit.ConfigButton(c, "返回", kit.ConfigNeutral, false)
		if back.Clicked() {
			a.CloseModel()
		}
		ui.Text(c, app.DisplayModelName(*m)).FontSize(kit.TextSection).FontWeight(600).
			TextColor(t.Text).Grow(1).SingleLine().Ellipsis("…")
	})

	ui.Row(c).FillWidth().Gap(10).MarginTop(14).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			kit.ConfigLabel(c, "名称")
			name := kit.ConfigInput(c, fmt.Sprintf("model-%d-%d-name", pi, mi), "名称", "例如 GPT-5.2", &m.Name)
			if name.Changed() {
				a.SaveConfig()
			}
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			kit.ConfigLabel(c, "模型 ID")
			id := kit.ConfigInput(c, fmt.Sprintf("model-%d-%d-id", pi, mi), "模型 ID", "例如 gpt-5.2", &m.ID)
			if id.Changed() {
				a.SaveConfig()
			}
		})
	})

	ui.Row(c).FillWidth().Gap(10).MarginTop(10).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			kit.ConfigLabel(c, "上下文窗口")
			in := kit.ConfigInput(c, fmt.Sprintf("model-%d-%d-context", pi, mi), "上下文窗口", "例如 200000 或 200k", &a.ConfigContext)
			if in.Changed() {
				if v, ok := app.ParseTokenCount(a.ConfigContext); ok {
					m.Context = v
				}
				a.SaveConfig()
			}
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			kit.ConfigLabel(c, "最大输出")
			in := kit.ConfigInput(c, fmt.Sprintf("model-%d-%d-output", pi, mi), "最大输出", "例如 128000 或 128k", &a.ConfigOutput)
			if in.Changed() {
				if v, ok := app.ParseTokenCount(a.ConfigOutput); ok {
					m.Output = v
				}
				a.SaveConfig()
			}
		})
	})

	ui.Column(c).FillWidth().Gap(4).MarginTop(10).Children(func() {
		kit.ConfigLabel(c, "思考强度")
		in := kit.ConfigInput(c, fmt.Sprintf("model-%d-%d-efforts", pi, mi), "思考强度", "低, 中, 高", &a.ConfigEfforts)
		if in.Changed() {
			m.Efforts = app.ParseEfforts(a.ConfigEfforts)
			a.SaveConfig()
		}
		ui.Text(c, "用逗号分隔，输入框的强度滑杆按这里的顺序显示。").
			FontSize(kit.TextMeta).TextColor(t.TextMuted)
	})

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(14).Children(func() {
		running := a.ConfigRunning[app.TestKey(pi, mi)]
		label := "测试模型"
		if running {
			label = "测试中…"
		}
		if kit.ConfigButton(c, label, kit.ConfigPrimary, running).Clicked() {
			a.TestModel(pi, mi)
		}
		ui.Spacer(c)
		delLabel := "删除模型"
		if a.ConfigConfirm {
			delLabel = "确认删除模型"
		}
		if kit.ConfigButton(c, delLabel, kit.ConfigDanger, false).Clicked() {
			if a.ConfigConfirm {
				a.RemoveModel(pi, mi)
			} else {
				a.ConfigConfirm = true
			}
		}
	})
	if note, ok := a.ConfigNotes[app.TestKey(pi, mi)]; ok {
		color := t.TextMuted
		if note.Bad {
			color = t.Danger
		}
		ui.Text(c, note.Text).FontSize(kit.TextMeta).TextColor(color).
			MarginTop(6).SingleLine().Ellipsis("…").Tooltip(note.Text)
	}
}

// catalogView 是获取到的模型列表，用户在这里选择要添加的模型。
func catalogView(a *app.App, c *ui.Context, pi int) {
	t := c.Theme()
	p := &a.Providers[pi]
	selected := 0
	for _, entry := range a.ConfigCatalog {
		if entry.Picked && !entry.Added {
			selected++
		}
	}

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		back := kit.ConfigButton(c, "返回", kit.ConfigNeutral, false)
		if back.Clicked() {
			a.CloseCatalog()
		}
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "可获取的模型").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
			ui.Textf(c, "来自 %s · 共 %d 个", app.DisplayProviderName(*p), len(a.ConfigCatalog)).
				FontSize(kit.TextMeta).TextColor(t.TextMuted)
		})
	})

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(10).Children(func() {
		if kit.ConfigButton(c, "全选", kit.ConfigNeutral, false).Clicked() {
			for i := range a.ConfigCatalog {
				if !a.ConfigCatalog[i].Added {
					a.ConfigCatalog[i].Picked = true
				}
			}
		}
		if kit.ConfigButton(c, "清除选择", kit.ConfigNeutral, false).Clicked() {
			for i := range a.ConfigCatalog {
				a.ConfigCatalog[i].Picked = false
			}
		}
		ui.Spacer(c)
		addLabel := "添加所选"
		if selected > 0 {
			addLabel = fmt.Sprintf("添加所选 (%d)", selected)
		}
		if kit.ConfigButton(c, addLabel, kit.ConfigPrimary, selected == 0).Clicked() && selected > 0 {
			a.AddPickedModels(pi)
		}
	})

	ui.Scroll(c).FillWidth().Grow(1).MarginTop(8).Children(func() {
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			if len(a.ConfigCatalog) == 0 {
				ui.Text(c, "提供商没有返回模型").FontSize(kit.TextMeta).TextColor(t.TextMuted).Padding(4, 2)
			}
			for i := range a.ConfigCatalog {
				catalogRow(a, c, pi, i)
			}
		})
	})
}

// catalogRow 是一款获取到的模型：复选框，或一条说明它已在提供商模型中的
// 提示。
func catalogRow(a *app.App, c *ui.Context, pi, i int) {
	t := c.Theme()
	entry := &a.ConfigCatalog[i]
	name := app.DisplayModelName(entry.Model)
	if entry.Added {
		row := ui.Row(c).FillWidth().Height(34).Padding(0, 8).Gap(8).
			AlignItems(ui.Center)
		row.Children(func() {
			kit.AppIcon(c, kit.IconCheck, 13, t.Accent, false)
			ui.Text(c, name).FontSize(kit.TextSmall).TextColor(t.TextMuted).
				Grow(1).SingleLine().Ellipsis("…")
			ui.Text(c, "已添加").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
		})
		return
	}

	cb := ui.CheckboxBase(c.Key(fmt.Sprintf("catalog-%d-%d", pi, i)), &entry.Picked).
		FillWidth().Height(34).Padding(0, 8).Gap(8).Radius(8).Label(name)
	if cb.Hovered() {
		cb.Background(t.SurfaceHover.Alpha(0.5))
	}
	cb.Children(func() {
		box := ui.Box(c).Size(16, 16).Radius(5).Border(1, t.Border)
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
			ui.Text(c, entry.Model.ID).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				MaxWidth(160).SingleLine().Ellipsis("…")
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
		ui.Column(c).FillWidth().Grow(1).AlignItems(ui.Center).Justify(ui.Center).
			Gap(8).Children(func() {
			ui.Box(c).Size(52, 52).Radius(26).Center().
				Background(t.Accent.Alpha(0.12)).Children(func() {
				kit.AppIcon(c, kit.IconBlocks, 22, t.Accent, false)
			})
			ui.Text(c, "还没有 MCP 服务器").FontSize(kit.TextBody).FontWeight(500).
				TextColor(t.Text).MarginTop(2).Center()
			ui.Text(c, "添加后，模型会在下一轮请求里看到它提供的工具。").
				FontSize(kit.TextMeta).TextColor(t.TextMuted).MaxWidth(300).Center()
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
					ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.35))
				}
				mcpServerRow(a, c, i, app.McpStatusAt(statuses, i, a.McpServers[i]))
			}
			ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.35))
			mcpAddRow(a, c)
		})
	})
	mcpConfigFoot(a, c)
}

// mcpConfigFoot 是列表底部的配置文件说明。
func mcpConfigFoot(a *app.App, c *ui.Context) {
	t := c.Theme()
	path := a.ConfigFile
	if path == "" {
		path = "~/.jagent/config.json"
	}
	ui.Text(c, "配置文件："+path+"（明文保存 Headers 与环境变量）").
		FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(10).
		SingleLine().Ellipsis("…").Tooltip(path)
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

	row.Children(func() {
		open := ui.ButtonBase(c.Key(fmt.Sprintf("mcp-open-%d", i))).Grow(1).
			FillHeight().Gap(11).AlignItems(ui.Center).
			Label(name).Cursor(ui.CursorPointer)
		open.Children(func() {
			dot := ui.Box(c).Size(8, 8).Radius(4).Shrink(0).
				Background(mcpStateColor(status, t))
			if status.Enabled && status.State == app.McpConnecting && kit.MotionEnabled {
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
						TextColor(t.TextMuted).Padding(2, 6).Radius(5).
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
		if ui.Switch(c.Key(fmt.Sprintf("mcp-enabled-%d", i)), &cfg.Enabled).Changed() {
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
			mcpErrorStrip(a, c, status.Error)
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
		back := ui.ButtonBase(c.Key("mcp-back")).Size(26, 26).Radius(13).Center().
			Label("返回").Tooltip("返回").Cursor(ui.CursorPointer)
		back.Background(kit.HoverTint(back, ui.Color{}, t.SurfaceHover.Alpha(0.5)))
		back.Children(func() {
			kit.AppIcon(c, kit.IconChevronDown, 13, t.TextMuted, back.Hovered()).Rotate(90)
		})
		if back.Clicked() {
			a.CloseMCPServer()
		}
		ui.Text(c, name).FontSize(kit.TextHeading).FontWeight(600).TextColor(t.Text).
			Grow(1).SingleLine().Ellipsis("…")
		mcpStatusChip(a, c, status)
		ui.Text(c, "启用").FontSize(kit.TextMeta).TextColor(t.TextMuted)
		if ui.Switch(c.Key("mcp-editor-enabled"), &srv.Enabled).Changed() {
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
	ui.Row(c).Height(20).Padding(0, 7).Radius(6).Gap(5).AlignItems(ui.Center).
		Background(color.Alpha(0.12)).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(color)
		ui.Text(c, label).FontSize(kit.TextMeta).FontWeight(500).TextColor(color).SingleLine()
	})
}

// mcpErrorStrip 在连接失败时把错误放在名称下面，而不是藏在提示里。
func mcpErrorStrip(a *app.App, c *ui.Context, message string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Padding(7, 10).Radius(8).Gap(7).AlignItems(ui.Center).
		Background(t.Danger.Alpha(0.12)).MarginTop(10).Children(func() {
		kit.AppIcon(c, kit.IconCircleAlert, 13, t.Danger, false)
		ui.Text(c, message).FontSize(kit.TextMeta).TextColor(t.Danger).LineHeight(1.4)
	})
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
			chip := ui.Row(c).Height(22).Padding(0, 3, 0, 7).Radius(5).Gap(3).
				AlignItems(ui.Center).Background(t.SurfaceHover.Alpha(0.55)).
				Border(1, t.Border.Alpha(0.5))
			chip.Children(func() {
				ui.Text(c, arg).Font("SF Mono, Menlo, monospace").
					FontSize(kit.TextMeta).TextColor(t.Text).SingleLine().MaxWidth(240).
					Ellipsis("…").Tooltip(arg)
				del := ui.ButtonBase(c.Key(fmt.Sprintf("mcp-arg-del-%d", idx))).
					Size(15, 15).Radius(3).Center().Label("删除参数").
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
		in := mcpSmallInput(c, "mcp-arg-input", "新参数", "添加参数后回车", &a.McpArgInput).
			Width(150)
		if in.Submitted() {
			a.AddMCPArg(srv)
		}
		add := ui.ButtonBase(c.Key("mcp-arg-add")).Size(24, 24).Radius(12).Center().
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
					keyIn := mcpSmallInput(c, fmt.Sprintf("mcp-pair-key-%d", row.ID), keyHint, keyHint, &list[idx].Key).
						Width(160)
					valIn := mcpSmallInput(c, fmt.Sprintf("mcp-pair-val-%d", row.ID), valueHint, valueHint, &list[idx].Value).
						Grow(1)
					if keyIn.Changed() || valIn.Changed() {
						changed()
					}
					del := ui.ButtonBase(c.Key(fmt.Sprintf("mcp-pair-del-%d", row.ID))).
						Size(22, 22).Radius(6).Center().Label("移除").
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
				Radius(6).Gap(4).AlignItems(ui.Center).Justify(ui.Start).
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
		Padding(7, 9).Radius(8).Font("SF Mono, Menlo, monospace").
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
	ui.Text(c, example).Font("SF Mono, Menlo, monospace").FontSize(kit.TextMeta).
		TextColor(t.TextMuted).LineHeight(1.4).MarginTop(4)
}

// mcpEditorFooter 是编辑器底部的固定操作栏。
func mcpEditorFooter(a *app.App, c *ui.Context, i int) {
	t := c.Theme()
	if i < 0 || i >= len(a.McpServers) {
		return
	}
	srv := &a.McpServers[i]
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(10).Children(func() {
		label := "删除服务器"
		if a.McpConfirm {
			label = "确认删除"
		}
		del := ui.ButtonBase(c.Key("mcp-delete")).Height(26).Padding(0, 9).
			Radius(13).Label(label).Cursor(ui.CursorPointer)
		if a.McpConfirm {
			del.Background(t.Danger)
		} else {
			del.Background(kit.HoverTint(del, ui.Color{}, t.Danger.Alpha(0.10)))
		}
		del.Children(func() {
			color := t.Danger
			if a.McpConfirm {
				color = t.AccentText
			}
			ui.Text(c, label).FontSize(kit.TextSmall).FontWeight(500).TextColor(color).SingleLine()
		})
		if del.Clicked() {
			if a.McpConfirm {
				a.RemoveMCPServer(i)
			} else {
				a.McpConfirm = true
			}
		}
		ui.Spacer(c)
		if kit.ConfigButton(c, "重新连接", kit.ConfigPrimary, false).Clicked() {
			a.ApplyMCPDrafts(srv)
			a.SaveConfig()
			a.ReloadMCP()
		}
	})
}

// mcpSmallInput 是键值行与参数输入使用的紧凑输入框。
func mcpSmallInput(c *ui.Context, key, label, placeholder string, value *string) ui.Element {
	t := c.Theme()
	in := ui.TextInputBase(c.Key(key), value).
		Height(28).Padding(3, 8).Radius(7).
		Background(t.Surface.Alpha(0.35)).Border(1, t.Border.Alpha(0.7)).
		Placeholder(placeholder).Label(label)
	if in.Focused() {
		in.Border(1, t.Accent.Alpha(0.8))
	}
	return in
}

// mcpPaneTransition 是列表与编辑器之间的转场：旧页先退，新页再进，避免
// 两页的文字叠在一起。退出比进入短，方向相反，读起来像翻下一页。
var mcpPaneTransition = ui.ElementTransition{
	Duration:     220 * time.Millisecond,
	ExitDuration: 140 * time.Millisecond,
	Enter:        &ui.Motion{X: 8, Opacity: 0},
	Exit:         &ui.Motion{X: -8, Opacity: 0},
	AfterExits:   true,
}
