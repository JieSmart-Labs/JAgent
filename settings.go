package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The appearance the app draws, as the settings segment chooses it.
const (
	appearanceLight = iota
	appearanceDark
)

// appSettings is what the app remembers between launches.
type appSettings struct {
	Theme     string `json:"theme"`
	Model     int    `json:"model"`
	Workspace string `json:"workspace,omitempty"`
}

// settingsFile returns where the preferences live.
func settingsFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "JAgent", "settings.json")
}

// readSettings loads the preferences at path, keeping the default theme
// for anything missing or unknown. The model index is kept as saved; the
// provider config decides its range when the app loads both.
func readSettings(path string) appSettings {
	s := appSettings{Theme: "dark"}
	if path == "" {
		log.Printf("settings: no settings path")
		return s
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("settings: read %s: %v", path, err)
		}
		return s
	}
	var saved appSettings
	if err := json.Unmarshal(b, &saved); err != nil {
		log.Printf("settings: parse %s: %v", path, err)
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

// writeSettings saves the preferences at path.
func writeSettings(path string, s appSettings) {
	if path == "" {
		log.Printf("settings: no path to save")
		return
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		log.Printf("settings: encode: %v", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Printf("settings: create %s: %v", filepath.Dir(path), err)
		return
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		log.Printf("settings: write %s: %v", path, err)
		return
	}
	log.Printf("settings: saved theme=%s model=%d", s.Theme, s.Model)
}

// themeSource is the appearance the native window chrome takes.
func (a *app) themeSource() mygo.ThemeSource {
	if a.appearance == appearanceLight {
		return mygo.ThemeLight
	}
	return mygo.ThemeDark
}

// loadSettings reads the saved appearance and model, and starts the window
// in that appearance.
func (a *app) loadSettings() {
	a.settingsFile = settingsFile()
	s := readSettings(a.settingsFile)
	if s.Theme == "light" {
		a.appearance = appearanceLight
	} else {
		a.appearance = appearanceDark
	}
	a.model = s.Model
	// The saved index may outrun the providers configured since it was
	// written; keep it on the list.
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
			log.Printf("settings: saved workspace %s is unavailable", workspace)
		}
	}
	log.Printf("settings: loaded theme=%s model=%d level=%d workspace=%s from %s",
		s.Theme, a.model, a.level, a.workspaceRoot, a.settingsFile)
}

// saveSettings writes the appearance and model, once the window exists: the
// tests build the view without one and keep their state in memory.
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
		// The launch directory is the default; only an explicit choice is
		// remembered.
		workspace = ""
	}
	writeSettings(a.settingsFile, appSettings{Theme: theme, Model: a.model, Workspace: workspace})
}

// applyAppearance gives the window the chosen appearance.
func (a *app) applyAppearance() {
	if a.win == nil {
		return
	}
	mygo.Theme.SetSource(a.themeSource())
	theme := "dark"
	if a.appearance == appearanceLight {
		theme = "light"
	}
	log.Printf("settings: appearance=%s", theme)
	a.saveSettings()
}

// setModel picks model i, resets its effort to the middle level, and
// remembers the choice.
func (a *app) setModel(i int) {
	models := a.models()
	if i < 0 || i >= len(models) {
		return
	}
	a.model = i
	a.level = len(models[i].Levels) / 2
	a.levelValue = float64(a.level)
	log.Printf("settings: model=%s level=%d", models[i].Name, a.level)
	a.saveSettings()
}

// The sections the settings dialog offers.
const (
	settingsAppearance = iota
	settingsWorkspace
	settingsModels
	settingsMCP
)

// openSettings shows the dialog and closes whatever composer menu was open.
func (a *app) openSettings() {
	a.openSettingsTab(a.settingsTab)
}

// openSettingsTab shows the dialog on one section.
func (a *app) openSettingsTab(tab int) {
	a.settingsTab = tab
	a.settingsOpen = true
	a.plusOpen, a.permissionOpen, a.modelOpen, a.contextOpen = false, false, false, false
	a.closeCompletionForMenu()
	a.closeConfigViews()
}

// settingsDialog is the preferences window over the app: the sections on
// the left, the chosen section's content on the right. It closes on Escape
// or a click outside it, as a modal does.
//
// The window behind it is left as it is: a scrim would sit under the card's
// glass and stain the film, so the dialog stands apart by its shadow and
// rim instead, its material reading the scene as the rest of the app does.
func (a *app) settingsDialog(c *ui.Context) {
	t := c.Theme()
	ui.DialogBase(c, &a.settingsOpen, func(_, panel ui.Element) {
		frostDialog(panel, t, 30).Width(740).Height(540).Padding(0).Gap(0).Radius(20).
			Shadow(0, 24, 60, 0, ui.RGBA(0, 0, 0, 0.4))
		panel.Children(func() {
			ui.Row(c).FillWidth().FillHeight().Children(func() {
				a.settingsSections(c)
				ui.Box(c).Width(1).FillHeight().Background(t.Border.Alpha(0.5))
				ui.Column(c).Grow(1).FillHeight().Padding(22, 24, 22, 24).Children(func() {
					switch a.settingsTab {
					case settingsWorkspace:
						a.workspaceSettings(c)
					case settingsModels:
						a.providerSettings(c)
					case settingsMCP:
						a.mcpSettings(c)
					default:
						a.appearanceSettings(c)
					}
				})
			})
		})
	})
}

// settingsSectionTint is the whisper of tone that sets the sections column
// apart from the content: a shade, not a slab, since the dialog's own film
// already carries the card.
func settingsSectionTint(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.Surface.Alpha(0.40)
	}
	return t.Surface.Alpha(0.20)
}

// settingsSections is the dialog's left column: the title, its close
// button, and the settings sections.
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
		}
		for i, section := range sections {
			selected := a.settingsTab == i
			row := ui.ButtonBase(c).FillWidth().Height(34).
				Padding(0, 10).Gap(10).Radius(9).
				AlignItems(ui.Center).Justify(ui.Start).
				Label(section.Label).Cursor(ui.CursorPointer)
			switch {
			case selected:
				selectedPane(row, t)
			case row.Hovered():
				row.Background(t.SurfaceHover.Alpha(0.6))
			}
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
				a.settingsTab = i
			}
		}
	})
}

// appearanceSettings is the appearance section: the theme segment and a
// preview of the page it draws.
func (a *app) appearanceSettings(c *ui.Context) {
	t := c.Theme()
	pal := scenePalette(t)
	ui.Text(c, "外观").FontSize(textSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "选择窗口与页面的亮暗。").FontSize(textSmall).TextColor(t.TextMuted).MarginTop(2)

	preview := ui.Box(c).FillWidth().Height(150).Radius(12).MarginTop(16).Clip()
	preview.Children(func() {
		pageScene(c, preview, 392, 150, pal)
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Children(func() {
			ui.Text(c, "JAgent").FontSize(textWordmark).Bold().TextColor(pal.wordmark)
		})
	})

	if ui.Segmented(c, &a.appearance, "亮色", "暗色").FillEqually().Width(300).
		Label("外观").MarginTop(14).Changed() {
		a.applyAppearance()
	}
}

// setWorkspace switches the directory tools, skills, AGENTS.md and the @
// file list work from. reconnect applies it to the MCP servers as well.
func (a *app) setWorkspace(root string, reconnect bool) bool {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" {
		return false
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		log.Printf("settings: workspace %s is not a directory: %v", root, err)
		return false
	}
	if root == a.workspaceRoot {
		return true
	}
	a.workspaceRoot = root
	a.files = loadWorkspaceFiles(root)
	a.loadSkills()
	a.loadInstructions()
	// The active conversation belongs to the active folder: keep the thread
	// and the terminal and file tree on the same directory.
	if a.chat != nil {
		a.chat.Workspace = root
		if a.chatStore != nil && a.chat.ID != "" {
			if err := a.chatStore.updateConversationWorkspace(a.chat.ID, root); err != nil {
				a.setChatError(err)
			}
		}
	}
	a.resetTerminal()
	a.resetExplorer()
	a.projectsDirty = true
	if a.mcp != nil {
		a.mcp.setWorkspace(root)
		if reconnect {
			a.reloadMCP()
		}
	}
	log.Printf("settings: workspace=%s files=%d skills=%d instructions=%d",
		root, len(a.files), len(a.skills), len(a.instructions))
	return true
}

// workspaceSettings is the settings section for the tool workspace.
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

// instructionsSummary names the loaded AGENTS.md files for the setting.
func (a *app) instructionsSummary(files []instructionFile) string {
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, a.toolDisplayPath(file.Path))
	}
	return strings.Join(names, "、")
}

// pickWorkspace asks for a directory and switches to it.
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
			log.Printf("settings: workspace dialog: %v", err)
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

// useLaunchWorkspace returns to the directory the app started in.
func (a *app) useLaunchWorkspace() {
	if a.launchRoot == "" {
		return
	}
	if a.setWorkspace(a.launchRoot, true) {
		a.saveSettings()
	}
}
