package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"jagent/internal/config"
	"jagent/internal/logx"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 应用呈现的外观，由设置中的分段控件选择。
const (
	appearanceLight = iota
	appearanceDark
)

// appSettings 是应用在启动之间记住的偏好；类型定义在 internal/config。
type appSettings = config.Preferences

// settingsFile 返回偏好文件的位置。
func settingsFile() string { return config.PreferencesFile() }

// readSettings 读取偏好；读取失败或主题未知时用默认值。模型索引按保存值
// 保留，工作区路径去除首尾空白。
func readSettings(path string) appSettings {
	s := appSettings{Theme: "dark"}
	if path == "" {
		logx.Warnf("settings", "no settings path")
		return s
	}
	saved, err := config.ReadPreferences(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logx.Warnf("settings", "read %s: %v", logx.SafePath(path), err)
		}
		return s
	}
	if saved.Theme == "light" || saved.Theme == "dark" {
		s.Theme = saved.Theme
	}
	if saved.Model >= 0 {
		s.Model = saved.Model
	}
	s.Workspace = strings.TrimSpace(saved.Workspace)
	return s
}

// writeSettings 保存偏好。
func writeSettings(path string, s appSettings) {
	if path == "" {
		logx.Warnf("settings", "no path to save")
		return
	}
	if err := config.WritePreferences(path, s); err != nil {
		logx.Errorf("settings", "write %s: %v", logx.SafePath(path), err)
		return
	}
	logx.Infof("settings", "saved theme=%s model=%d", s.Theme, s.Model)
}

// themeSource 返回原生窗口边框采用的外观。
func (a *app) themeSource() mygo.ThemeSource {
	if a.appearance == appearanceLight {
		return mygo.ThemeLight
	}
	return mygo.ThemeDark
}

// loadSettings 读取已保存的外观、模型和工作区，让窗口以该外观启动，并把
// 模型索引校正到提供商列表范围内。
func (a *app) loadSettings() {
	a.settingsFile = settingsFile()
	s := readSettings(a.settingsFile)
	if s.Theme == "light" {
		a.appearance = appearanceLight
	} else {
		a.appearance = appearanceDark
	}
	a.model = s.Model
	// 保存的索引可能超出后来配置的提供商数量；把它限制在列表范围内。
	if n := len(a.models()); n == 0 {
		a.model = 0
	} else if a.model >= n {
		a.model = n - 1
	}
	a.level = len(a.currentLevels()) / 2
	a.levelValue = float64(a.level)
	mygo.Theme.SetSource(a.themeSource())
	if workspace := strings.TrimSpace(s.Workspace); workspace != "" {
		if !a.setWorkspace(workspace, false) {
			logx.Warnf("settings", "saved workspace %s is unavailable", logx.SafePath(workspace))
		}
	}
	a.lastAppearance = a.appearance
	logx.Infof("settings", "loaded theme=%s model=%d level=%d workspace=%s from %s",
		s.Theme, a.model, a.level, logx.SafePath(a.workspaceRoot), logx.SafePath(a.settingsFile))
}

// saveSettings 在窗口存在后写出外观、模型和工作区；测试构建的视图没有窗口，
// 状态只留在内存中。
func (a *app) saveSettings() {
	if a.win == nil || a.settingsFile == "" {
		return
	}
	theme := "dark"
	if a.appearance == appearanceLight {
		theme = "light"
	}
	workspace := a.workspaceRoot
	if workspace == a.launchRoot {
		// 启动目录是默认值；只记住用户显式选择的目录。
		workspace = ""
	}
	writeSettings(a.settingsFile, appSettings{Theme: theme, Model: a.model, Workspace: workspace})
}

// applyAppearance 让窗口采用所选外观。
func (a *app) applyAppearance() {
	if a.win == nil {
		return
	}
	mygo.Theme.SetSource(a.themeSource())
	theme := "dark"
	if a.appearance == appearanceLight {
		theme = "light"
	}
	logx.Infof("settings", "appearance=%s", theme)
	a.saveSettings()
}

// setModel 选择第 i 个模型，把推理强度重置为中间档，并记住这一选择。
func (a *app) setModel(i int) {
	models := a.models()
	if i < 0 || i >= len(models) {
		return
	}
	a.model = i
	a.level = len(models[i].Levels) / 2
	a.levelValue = float64(a.level)
	logx.Infof("settings", "model=%s level=%d", models[i].Name, a.level)
	a.saveSettings()
}

// 设置对话框提供的分区。
const (
	settingsAppearance = iota
	settingsWorkspace
	settingsModels
	settingsMCP
	settingsArchived
)

// openSettings 显示设置对话框，并关闭输入框上打开的任何菜单。
func (a *app) openSettings() {
	a.openSettingsTab(a.settingsTab)
}

// openSettingsTab 在指定分区上显示设置对话框。
func (a *app) openSettingsTab(tab int) {
	a.settingsTab = tab
	a.settingsOpen = true
	a.archiveConfirmID = ""
	a.plusOpen, a.permissionOpen, a.modelOpen, a.contextOpen = false, false, false, false
	a.closeCompletionForMenu()
	a.closeConfigViews()
}

// settingsDialog 是覆盖在应用上的偏好窗口：左侧为分区，右侧为所选分区的
// 内容。它和模态窗口一样，按 Escape 或点击外部关闭。
//
// 它身后的窗口保持原样：遮罩会位于卡片玻璃和薄膜之间并污染薄膜，因此对话
// 框改用阴影和描边突出自己，其材质与应用其他部分一样读取场景。
func (a *app) settingsDialog(c *ui.Context) {
	t := c.Theme()
	ui.DialogBase(c, &a.settingsOpen, func(_, panel ui.Element) {
		frostDialog(panel, t, 30).Width(740).Height(540).Padding(0).Gap(0).Radius(radiusDialog).
			Shadow(0, 24, 60, 0, ui.RGBA(0, 0, 0, 0.4)).
			Key("settings-panel").
			Transition(ui.ElementTransition{
				Duration: a.motionDuration(motionEnter),
				Enter:    &ui.Motion{Scale: 0.985, Opacity: 0, Blur: 4},
			})
		panel.Children(func() {
			ui.Row(c).FillWidth().FillHeight().Children(func() {
				a.settingsSections(c)
				ui.Box(c).Width(1).FillHeight().Background(t.Border.Alpha(0.5))
				ui.Column(c).Grow(1).FillHeight().Padding(22, 24, 22, 24).Children(func() {
					// 分区内容按页切换：旧页先退，新页再进，文字不会叠在
					// 一起；同一帧里只有当前页可交互。
					ui.Box(c).Key("settings-content-" + strconv.Itoa(a.settingsTab)).
						FillWidth().Grow(1).
						Transition(ui.ElementTransition{
							Duration:     a.motionDuration(motionTab),
							ExitDuration: a.motionDuration(motionExit),
							Enter:        &ui.Motion{X: 6, Opacity: 0},
							Exit:         &ui.Motion{X: -6, Opacity: 0},
							AfterExits:   true,
						}).Children(func() {
						switch a.settingsTab {
						case settingsWorkspace:
							a.workspaceSettings(c)
						case settingsModels:
							a.providerSettings(c)
						case settingsMCP:
							a.mcpSettings(c)
						case settingsArchived:
							a.archivedSettings(c)
						default:
							a.appearanceSettings(c)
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
func (a *app) settingsSections(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(200).FillHeight().Padding(14, 10, 14, 10).Gap(2).
		Background(settingsSectionTint(t)).Radius(20, 0, 0, 20).Children(func() {
		ui.Row(c).FillWidth().Height(30).Padding(0, 4, 0, 8).
			AlignItems(ui.Center).Children(func() {
			ui.Text(c, "设置").FontSize(textHeading).FontWeight(600).TextColor(t.Text).Grow(1)
			close := ui.ButtonBase(c).Size(24, 24).Radius(12).Center().
				Label("关闭设置").Cursor(ui.CursorPointer).Tooltip("关闭")
			if close.Hovered() {
				close.Background(t.SurfaceHover)
			}
			close.Children(func() {
				appIcon(c, iconX, 11, t.TextMuted, close.Hovered())
			})
			if close.Clicked() {
				a.settingsOpen = false
			}
		})

		sections := []struct {
			Label string
			Icon  *ui.SVG
		}{
			{Label: "外观", Icon: iconSun},
			{Label: "工作区", Icon: iconFolder},
			{Label: "模型", Icon: iconBulb},
			{Label: "MCP", Icon: iconBlocks},
			{Label: "归档", Icon: iconFileLines},
		}
		for i, section := range sections {
			selected := a.settingsTab == i
			row := ui.ButtonBase(c).FillWidth().Height(34).
				Padding(0, 10).Gap(10).Radius(9).
				AlignItems(ui.Center).Justify(ui.Start).
				Label(section.Label).Cursor(ui.CursorPointer)
			if selected {
				selectedPane(row, t)
			} else {
				row.Background(hoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
			}
			row = pressFeedback(row)
			row.Children(func() {
				color, weight := t.TextMuted, 400
				if selected {
					color, weight = t.Text, 500
				}
				appIcon(c, section.Icon, 16, color, row.Hovered())
				ui.Text(c, section.Label).FontSize(textBody).FontWeight(weight).
					TextColor(color).SingleLine()
			})
			if row.Clicked() {
				if a.settingsTab != i {
					a.archiveConfirmID = ""
				}
				a.settingsTab = i
			}
		}
	})
}

// appearanceSettings 是外观分区：主题是设置列表里的一行，后续外观项可以
// 按同样的行结构往下排。
func (a *app) appearanceSettings(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "外观").FontSize(textSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "选择窗口与页面的亮暗。切换立即生效，无需重启。").
		FontSize(textSmall).TextColor(t.TextMuted).MarginTop(2)

	ui.Box(c).FillWidth().MarginTop(16).Radius(radiusCard).Clip().
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.20)).
		Children(func() {
			a.settingsRow(c, "亮暗", "窗口、页面与玻璃材质一起切换。", func() {
				if a.slidingSegmented(c, "appearance", &a.appearance, "亮色", "暗色").
					Width(156).Changed() {
					a.applyAppearance()
				}
			})
		})
}

// settingsRow 是一行设置：左侧标题与说明，右侧控件。外观后续新增的项也
// 沿用这个结构。
func (a *app) settingsRow(c *ui.Context, title, subtitle string, control func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinHeight(58).Padding(12, 14).Gap(16).
		AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(textSmall).FontWeight(500).TextColor(t.Text)
			ui.Text(c, subtitle).FontSize(textMeta).TextColor(t.TextMuted).LineHeight(1.4)
		})
		control()
	})
}

// setWorkspace 切换工具、技能、AGENTS.md 和 @ 文件列表所基于的目录。
// reconnect 为 true 时同时应用到 MCP 服务器。
func (a *app) setWorkspace(root string, reconnect bool) bool {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" {
		return false
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		logx.Warnf("settings", "workspace %s is not a directory: %v", logx.SafePath(root), err)
		return false
	}
	if root == a.workspaceRoot {
		return true
	}
	a.workspaceRoot = root
	a.files = loadWorkspaceFiles(root)
	a.loadSkills()
	a.loadInstructions()
	// 当前会话属于当前文件夹：让会话、终端和文件树保持在同一目录上。
	if a.chat != nil {
		a.chat.Workspace = root
		// 尚未发过消息的新会话还没有归组，切目录后跟随新目录的项目归属；
		// 已有内容的会话保留它显式的项目归属。
		if len(a.chat.Messages) == 0 {
			a.chat.ProjectID = a.projectIDForRoot(root)
		}
		if a.chatStore != nil && a.chat.ID != "" {
			if err := a.chatStore.UpdateWorkspace(a.chat.ID, root); err != nil {
				a.setChatError(err)
			}
		}
	}
	a.resetTerminal()
	a.resetExplorer()
	a.startExplorerWatch()
	a.projectsDirty = true
	if a.mcp != nil {
		a.mcp.SetWorkspace(root)
		if reconnect {
			a.reloadMCP()
		}
	}
	logx.Noticef("settings", "workspace=%s files=%d skills=%d instructions=%d",
		logx.SafePath(root), len(a.files), len(a.skills), len(a.instructions))
	return true
}

// workspaceSettings 是工具工作区的设置分区。
func (a *app) workspaceSettings(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "工作区").FontSize(textSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "工具、技能、AGENTS.md 与 @ 文件补全都相对这个目录。").
		FontSize(textSmall).TextColor(t.TextMuted).MarginTop(2)

	ui.Box(c).FillWidth().Padding(9, 11).Radius(9).MarginTop(14).
		Border(1, t.Border.Alpha(0.7)).Background(t.Surface.Alpha(0.30)).Children(func() {
		ui.Text(c, a.workspaceRoot).Font("SF Mono, Menlo, monospace").
			FontSize(textSmall).TextColor(t.Text).Selectable()
	})

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(10).Children(func() {
		if configButton(c, "选择文件夹", configPrimary, false).Clicked() {
			a.pickWorkspace()
		}
		if a.workspaceRoot != a.launchRoot {
			if configButton(c, "使用启动目录", configNeutral, false).Clicked() {
				a.useLaunchWorkspace()
			}
		}
		ui.Spacer(c)
		ui.Textf(c, "%d 个技能 · %d 份 AGENTS.md", len(a.skills), len(a.instructions)).
			FontSize(textMeta).TextColor(t.TextMuted).SingleLine()
	})

	ui.Textf(c, "文件索引 %d 个；切换后技能与 AGENTS.md 会重新扫描。", len(a.files)).
		FontSize(textMeta).TextColor(t.TextMuted).MarginTop(8)
	if a.launchRoot != "" {
		ui.Text(c, "启动目录："+a.launchRoot).FontSize(textMeta).TextColor(t.TextMuted).
			MarginTop(2).SingleLine().Ellipsis("…").Tooltip(a.launchRoot)
	}
	if len(a.instructions) > 0 {
		ui.Text(c, "已加载："+a.instructionsSummary(a.instructions)).FontSize(textMeta).
			TextColor(t.TextMuted).MarginTop(2).SingleLine().Ellipsis("…")
	}
}

// instructionsSummary 返回设置中已加载的 AGENTS.md 文件名称。
func (a *app) instructionsSummary(files []instructionFile) string {
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, a.toolDisplayPath(file.Path))
	}
	return strings.Join(names, "、")
}

// pickWorkspace 请求选择一个目录并切换过去。
func (a *app) pickWorkspace() {
	win := a.win
	if win == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "选择工作区",
			ButtonLabel: "选择",
			Directory:   true,
		})
		if err != nil {
			logx.Warnf("settings", "workspace dialog: %v", err)
			return
		}
		if len(paths) == 0 {
			return
		}
		win.Update(func() {
			if a.setWorkspace(paths[0], true) {
				a.saveSettings()
			}
		})
	}()
}

// useLaunchWorkspace 返回应用启动时所在的目录。
func (a *app) useLaunchWorkspace() {
	if a.launchRoot == "" {
		return
	}
	if a.setWorkspace(a.launchRoot, true) {
		a.saveSettings()
	}
}
