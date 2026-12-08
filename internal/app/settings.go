package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"jagent/internal/config"
	"jagent/internal/logx"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo"
)

// AppSettings 是应用在启动之间记住的偏好；类型定义在 internal/config。
type AppSettings = config.Preferences

// settingsFile 返回偏好文件的位置。
func settingsFile() string { return config.PreferencesFile() }

// readSettings 读取偏好；读取失败或主题未知时用默认值。模型索引按保存值
// 保留，工作区路径去除首尾空白。
func ReadSettings(path string) AppSettings {
	s := AppSettings{Theme: "dark"}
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
func WriteSettings(path string, s AppSettings) {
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
func (a *App) ThemeSource() mygo.ThemeSource {
	if a.Appearance == kit.AppearanceLight {
		return mygo.ThemeLight
	}
	return mygo.ThemeDark
}

// loadSettings 读取已保存的外观、模型和工作区，让窗口以该外观启动，并把
// 模型索引校正到提供商列表范围内。
func (a *App) LoadSettings() {
	a.SettingsFile = settingsFile()
	s := ReadSettings(a.SettingsFile)
	if s.Theme == "light" {
		a.Appearance = kit.AppearanceLight
	} else {
		a.Appearance = kit.AppearanceDark
	}
	a.Model = s.Model
	// 保存的索引可能超出后来配置的提供商数量；把它限制在列表范围内。
	if n := len(a.Models()); n == 0 {
		a.Model = 0
	} else if a.Model >= n {
		a.Model = n - 1
	}
	a.Level = len(a.CurrentLevels()) / 2
	a.LevelValue = float64(a.Level)
	mygo.Theme.SetSource(a.ThemeSource())
	if workspace := strings.TrimSpace(s.Workspace); workspace != "" {
		if !a.SetWorkspace(workspace, false) {
			logx.Warnf("settings", "saved workspace %s is unavailable", logx.SafePath(workspace))
		}
	}
	a.LastAppearance = a.Appearance
	logx.Infof("settings", "loaded theme=%s model=%d level=%d workspace=%s from %s",
		s.Theme, a.Model, a.Level, logx.SafePath(a.WorkspaceRoot), logx.SafePath(a.SettingsFile))
}

// saveSettings 在窗口存在后写出外观、模型和工作区；测试构建的视图没有窗口，
// 状态只留在内存中。
func (a *App) SaveSettings() {
	if a.Win == nil || a.SettingsFile == "" {
		return
	}
	theme := "dark"
	if a.Appearance == kit.AppearanceLight {
		theme = "light"
	}
	workspace := a.WorkspaceRoot
	if workspace == a.LaunchRoot {
		// 启动目录是默认值；只记住用户显式选择的目录。
		workspace = ""
	}
	WriteSettings(a.SettingsFile, AppSettings{Theme: theme, Model: a.Model, Workspace: workspace})
}

// applyAppearance 让窗口采用所选外观。
func (a *App) ApplyAppearance() {
	if a.Win == nil {
		return
	}
	mygo.Theme.SetSource(a.ThemeSource())
	theme := "dark"
	if a.Appearance == kit.AppearanceLight {
		theme = "light"
	}
	logx.Infof("settings", "appearance=%s", theme)
	a.SaveSettings()
}

// SetModel 选择第 i 个模型，把推理强度重置为中间档，并记住这一选择。
func (a *App) SetModel(i int) {
	models := a.Models()
	if i < 0 || i >= len(models) {
		return
	}
	a.Model = i
	a.Level = len(models[i].Levels) / 2
	a.LevelValue = float64(a.Level)
	logx.Infof("settings", "model=%s level=%d", models[i].Name, a.Level)
	a.SaveSettings()
}

// 设置对话框提供的分区。
const (
	SettingsAppearance = iota
	SettingsWorkspace
	SettingsModels
	SettingsMCP
	SettingsArchived
)

// openSettings 显示设置对话框，并关闭输入框上打开的任何菜单。
func (a *App) OpenSettings() {
	a.OpenSettingsTab(a.SettingsTab)
}

// openSettingsTab 在指定分区上显示设置对话框。
func (a *App) OpenSettingsTab(tab int) {
	a.SettingsTab = tab
	a.SettingsOpen = true
	a.ArchiveConfirmID = ""
	a.PlusOpen, a.PermissionOpen, a.ModelOpen, a.ContextOpen = false, false, false, false
	a.CloseCompletionForMenu()
	a.CloseConfigViews()
}

// setWorkspace 切换工具、技能、AGENTS.md 和 @ 文件列表所基于的目录。
// reconnect 为 true 时同时应用到 MCP 服务器。
func (a *App) SetWorkspace(root string, reconnect bool) bool {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" {
		return false
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		logx.Warnf("settings", "workspace %s is not a directory: %v", logx.SafePath(root), err)
		return false
	}
	if root == a.WorkspaceRoot {
		return true
	}
	a.WorkspaceRoot = root
	a.Files = LoadWorkspaceFiles(root)
	a.LoadSkills()
	a.loadInstructions()
	// 当前会话属于当前文件夹：让会话、终端和文件树保持在同一目录上。
	if a.Chat != nil {
		a.Chat.Workspace = root
		// 尚未发过消息的新会话还没有归组，切目录后跟随新目录的项目归属；
		// 已有内容的会话保留它显式的项目归属。
		if len(a.Chat.Messages) == 0 {
			a.Chat.ProjectID = a.projectIDForRoot(root)
		}
		if a.ChatStore != nil && a.Chat.ID != "" {
			if err := a.ChatStore.UpdateWorkspace(a.Chat.ID, root); err != nil {
				a.setChatError(err)
			}
		}
	}
	a.ResetTerminal()
	a.ResetExplorer()
	a.StartExplorerWatch()
	a.ProjectsDirty = true
	if a.Mcp != nil {
		a.Mcp.SetWorkspace(root)
		if reconnect {
			a.ReloadMCP()
		}
	}
	logx.Noticef("settings", "workspace=%s files=%d skills=%d instructions=%d",
		logx.SafePath(root), len(a.Files), len(a.Skills), len(a.Instructions))
	return true
}

// instructionsSummary 返回设置中已加载的 AGENTS.md 文件名称。
func (a *App) InstructionsSummary(files []InstructionFile) string {
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, a.ToolDisplayPath(file.Path))
	}
	return strings.Join(names, "、")
}

// pickWorkspace 请求选择一个目录并切换过去。
func (a *App) PickWorkspace() {
	win := a.Win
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
			if a.SetWorkspace(paths[0], true) {
				a.SaveSettings()
			}
		})
	}()
}

// useLaunchWorkspace 返回应用启动时所在的目录。
func (a *App) UseLaunchWorkspace() {
	if a.LaunchRoot == "" {
		return
	}
	if a.SetWorkspace(a.LaunchRoot, true) {
		a.SaveSettings()
	}
}
