package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"jagent/internal/appearance"
	"jagent/internal/config"
	"jagent/internal/logx"
	"jagent/internal/plugins"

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
			logx.Warnf("settings", "read %s: %v", logx.SafePath(path), logx.SafeError(err))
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
	s.SubagentProvider = strings.TrimSpace(saved.SubagentProvider)
	s.SubagentModel = strings.TrimSpace(saved.SubagentModel)
	s.VoiceLocale = strings.TrimSpace(saved.VoiceLocale)
	s.VoiceDevice = strings.TrimSpace(saved.VoiceDevice)
	s.VoiceEngine = strings.TrimSpace(saved.VoiceEngine)
	s.VoiceMirror = strings.TrimSpace(saved.VoiceMirror)
	s.VoiceCallBackend = strings.TrimSpace(saved.VoiceCallBackend)
	s.VoiceCallLocalVoice = strings.TrimSpace(saved.VoiceCallLocalVoice)
	s.VoiceCallVoice = strings.TrimSpace(saved.VoiceCallVoice)
	s.VoiceCallGap = saved.VoiceCallGap
	s.VoiceCallProvider = strings.TrimSpace(saved.VoiceCallProvider)
	s.VoiceCallModel = strings.TrimSpace(saved.VoiceCallModel)
	s.VoiceCallSpeakWork = saved.VoiceCallSpeakWork
	s.SuggestNext = saved.SuggestNext
	s.UIZoom = saved.UIZoom
	s.PluginTrust = cleanKeys(saved.PluginTrust)
	s.PluginDeclined = cleanKeys(saved.PluginDeclined)
	s.PluginGrants = cleanKeys(saved.PluginGrants)
	s.PluginGrantDeclined = cleanKeys(saved.PluginGrantDeclined)
	s.PluginDisabled = cleanKeys(saved.PluginDisabled)
	return s
}

// cleanKeys 去掉列表里的空串与重复项，保留首次出现的顺序。插件信任与通道
// 授权都是字符串集合，读盘时顺手清一遍，避免坏文件带进空键。
func cleanKeys(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	out := make([]string, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, key := range list {
		key = strings.TrimSpace(key)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

// cleanPluginTrust 只留下「名字@版本」两段都非空的信任键。缺版本的记录既
// 对不上插件也判断不了升级，留着没有意义。
func cleanPluginTrust(list []string) []string {
	out := cleanKeys(list)
	kept := out[:0]
	for _, key := range out {
		i := strings.LastIndex(key, "@")
		if i <= 0 || i == len(key)-1 {
			continue
		}
		kept = append(kept, key)
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

// cleanPluginGrants 只留下「插件名@grant」两段都非空、且 grant 在
// plugins.GrantList 白名单里的通道键。越界或手写的键既不会放行任何通道，
// 留着只会让下次启动的判定多一个分支。
func cleanPluginGrants(list []string) []string {
	out := cleanKeys(list)
	kept := out[:0]
	for _, key := range out {
		i := strings.LastIndex(key, "@")
		if i <= 0 || i == len(key)-1 {
			continue
		}
		if !pluginGrantKnown(key[i+1:]) {
			continue
		}
		kept = append(kept, key)
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

// pluginGrantKnown 报告 grant 是否在白名单里；比对前先去掉两端空白，与
// plugins.Authorize 的比对口径一致。
func pluginGrantKnown(grant string) bool {
	grant = strings.TrimSpace(grant)
	for _, known := range plugins.GrantList {
		if known == grant {
			return true
		}
	}
	return false
}

// writeSettings 保存偏好。
func WriteSettings(path string, s AppSettings) {
	if path == "" {
		logx.Warnf("settings", "no path to save")
		return
	}
	if err := config.WritePreferences(path, s); err != nil {
		logx.Errorf("settings", "write %s: %v", logx.SafePath(path), logx.SafeError(err))
		return
	}
	logx.Infof("settings", "saved theme=%s model=%d", s.Theme, s.Model)
}

// themeSource 返回原生窗口边框采用的外观。
func (a *App) ThemeSource() mygo.ThemeSource {
	if a.Appearance == appearance.Light {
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
		a.Appearance = appearance.Light
	} else {
		a.Appearance = appearance.Dark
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
	a.SubagentProvider, a.SubagentModel = a.ResolveSubagentModel(s.SubagentProvider, s.SubagentModel)
	a.VoiceLocale, a.VoiceDevice = s.VoiceLocale, s.VoiceDevice
	// 引擎只有两个值；认不出的值回落到系统识别，避免升级后卡在坏状态。
	switch s.VoiceEngine {
	case string(EngineSherpa):
		a.VoiceEngine = EngineSherpa
	default:
		a.VoiceEngine = EngineApple
	}
	a.VoiceMirror = s.VoiceMirror
	// 通话设置：判停阈值夹回可用区间——坏文件里的 0 或极大值会让判停要么
	// 立刻截断要么永远不收尾。
	a.VoiceCallBackend = normalizeCallBackend(s.VoiceCallBackend)
	a.VoiceCallLocalVoice = s.VoiceCallLocalVoice
	a.VoiceCallVoice = s.VoiceCallVoice
	a.VoiceCallGap = clampCallGap(s.VoiceCallGap)
	a.VoiceCallProvider, a.VoiceCallModel = a.ResolveSubagentModel(s.VoiceCallProvider, s.VoiceCallModel)
	a.VoiceCallSpeakWork = s.SpeakWorkEnabled()
	a.SuggestNext = s.SuggestNextEnabled()
	// 插件信任记录是「插件名@版本」的集合，只保留格式完整的键：坏文件里
	// 缺版本的记录无法对上任何插件，留着只会让降级判断多一个分支。
	a.PluginTrust = cleanPluginTrust(s.PluginTrust)
	a.PluginDeclined = cleanPluginTrust(s.PluginDeclined)
	// 通道批准记录是「插件名@grant」的集合；grant 必须在白名单里，否则
	// 那份记录永远不会被 Authorize 认可。
	a.PluginGrants = cleanPluginGrants(s.PluginGrants)
	a.PluginGrantDeclined = cleanPluginGrants(s.PluginGrantDeclined)
	// 停用记录只按插件名，去空去重即可。
	a.PluginDisabled = cleanKeys(s.PluginDisabled)
	// 这里只记用户选过的档位：真正的缩放要读屏幕工作区，而 mygo.Screen 只在
	// App.Run 之后可用，所以留给窗口创建时解析（root.Run）。没有保存过档位
	// 时复位为 0，表示按屏幕自动推导——不能沿用上一次 LoadSettings 留下的
	// 值，否则删掉 ui_zoom 字段后仍按旧档位启动。存过的档位吸到设置页步进
	// 滑杆的格子上：旧版本可能存过 125%、135% 这类已不存在的档位。
	if s.UIZoom != nil {
		a.UIScaleChoice = snapUIScaleChoice(clampUIScale(*s.UIZoom))
	} else {
		a.UIScaleChoice = 0
	}
	mygo.Theme.SetSource(a.ThemeSource())
	a.SavedWorkspace = s.Workspace
	if a.SavedWorkspace != "" {
		if !a.SetWorkspace(a.SavedWorkspace, false) {
			logx.Warnf("settings", "saved workspace %s is unavailable", logx.SafePath(a.SavedWorkspace))
		}
	}
	a.LastAppearance = a.Appearance
	logx.Infof("settings", "loaded theme=%s model=%d level=%d workspace=%s from %s",
		s.Theme, a.Model, a.Level, logx.SafePath(a.WorkspaceRoot), logx.SafePath(a.SettingsFile))
}

// saveSettings 在窗口存在后写出外观、模型和工作区；测试构建的视图没有窗口，
// 状态只留在内存中。子代理模型属于功能配置，用 savePreferences 单独落盘。
func (a *App) SaveSettings() {
	if a.Win == nil || a.SettingsFile == "" {
		return
	}
	a.savePreferences()
}

// savePreferences 写出全部偏好，不要求窗口存在。它每次按当前内存状态整份
// 重建 AppSettings，不读回旧文件：没被记住的字段会回到默认值，因此新增偏好
// 字段时必须同时接到这里。工作区始终写成当前值：退出时靠它记住最后所在的
// 项目，下次启动的新会话从这里开始。
func (a *App) savePreferences() {
	if a.SettingsFile == "" {
		return
	}
	theme := "dark"
	if a.Appearance == appearance.Light {
		theme = "light"
	}
	workspace := a.WorkspaceRoot
	suggestNext := a.SuggestNext
	speakWork := a.VoiceCallSpeakWork
	s := AppSettings{
		Theme:               theme,
		Model:               a.Model,
		Workspace:           workspace,
		SubagentProvider:    a.SubagentProvider,
		SubagentModel:       a.SubagentModel,
		VoiceLocale:         a.VoiceLocale,
		VoiceDevice:         a.VoiceDevice,
		VoiceEngine:         string(a.VoiceEngine),
		VoiceMirror:         a.VoiceMirror,
		VoiceCallBackend:    normalizeCallBackend(a.VoiceCallBackend),
		VoiceCallLocalVoice: a.VoiceCallLocalVoice,
		VoiceCallVoice:      a.VoiceCallVoice,
		VoiceCallGap:        a.VoiceCallGap,
		VoiceCallProvider:   a.VoiceCallProvider,
		VoiceCallModel:      a.VoiceCallModel,
		VoiceCallSpeakWork:  &speakWork,
		SuggestNext:         &suggestNext,
		PluginTrust:         a.PluginTrust,
		PluginDeclined:      a.PluginDeclined,
		PluginGrants:        a.PluginGrants,
		PluginGrantDeclined: a.PluginGrantDeclined,
		PluginDisabled:      a.PluginDisabled,
	}
	// 自动档位不写字段，让下次启动继续按屏幕推导：写死后换屏就不会再自动适配。
	if a.UIScaleChoice > 0 {
		choice := a.UIScaleChoice
		s.UIZoom = &choice
	}
	WriteSettings(a.SettingsFile, s)
}

// applyAppearance 让窗口采用所选外观。
func (a *App) ApplyAppearance() {
	if a.Win == nil {
		return
	}
	mygo.Theme.SetSource(a.ThemeSource())
	theme := "dark"
	if a.Appearance == appearance.Light {
		theme = "light"
	}
	logx.Infof("settings", "appearance=%s", theme)
	a.SaveSettings()
}

// ResolveSubagentModel 把保存的子代理模型与当前配置核对一遍：模型已经不
// 存在时返回空，表示跟随当前模型。它不改动应用状态，便于测试与启动复用。
func (a *App) ResolveSubagentModel(providerID, modelID string) (string, string) {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return "", ""
	}
	if _, m, ok := a.modelByIDs(strings.TrimSpace(providerID), modelID); ok {
		return strings.TrimSpace(providerID), m.ID
	}
	logx.Warnf("settings", "subagent model %q/%q no longer configured, falling back to current", providerID, modelID)
	return "", ""
}

// SetSubagentModel 选择子代理使用的模型；providerID 与 modelID 都为空表示
// 跟随当前模型。保存的是稳定 ID，配置变动不会指错模型。
func (a *App) SetSubagentModel(providerID, modelID string) {
	a.SubagentProvider = strings.TrimSpace(providerID)
	a.SubagentModel = strings.TrimSpace(modelID)
	if a.SubagentModel == "" {
		a.SubagentProvider = ""
	}
	a.SubagentModelLabel = ""
	if a.SubagentModel != "" {
		logx.Infof("settings", "subagent model=%s/%s", a.SubagentProvider, a.SubagentModel)
	} else {
		logx.Infof("settings", "subagent model follows current")
	}
	a.savePreferences()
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
	SettingsSkills
	SettingsPlugins
	SettingsModels
	SettingsVoice
	SettingsMCP
	SettingsVoiceCall
	SettingsIM
	SettingsArchived
)

// openSettings 显示设置对话框，并关闭输入框上打开的任何菜单。
func (a *App) OpenSettings() {
	a.OpenSettingsTab(a.SettingsTab)
}

// openSettingsTab 在指定分区上显示设置对话框。语音分区在打开时刷新设备与
// 语言资产状态，省得用户再点一次。
func (a *App) OpenSettingsTab(tab int) {
	a.SettingsTab = tab
	a.SettingsPlugin = ""
	a.SettingsOpen = true
	a.PlusOpen, a.PermissionOpen, a.ModelOpen, a.ContextOpen = false, false, false, false
	a.CloseCompletionForMenu()
	a.CloseConfigViews()
	if tab == SettingsVoice {
		a.RefreshVoiceDevices()
		a.RefreshVoiceStatus()
	}
	if tab == SettingsVoiceCall {
		a.SyncVoiceCallBackendPick()
		a.SyncVoiceCallLocalVoicePick()
		a.SyncVoiceCallVoicePick()
		a.SyncVoiceCallModelPick()
		a.VoiceCallGapValue = float64(a.VoiceCallGap)
		a.RefreshSherpaStatus()
	}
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
		logx.Warnf("settings", "workspace %s is not a directory: %v", logx.SafePath(root), logx.SafeError(err))
		return false
	}
	if root == a.WorkspaceRoot {
		return true
	}
	a.WorkspaceRoot = root
	a.Files = LoadWorkspaceFiles(root)
	// 工作区换了，工作区级插件也跟着换；插件必须先重扫，下面的技能与子代理
	// 发现才能拿到新的插件目录。
	a.LoadPlugins()
	a.LoadSkills()
	a.LoadAgentDefs()
	a.loadInstructions()
	// 当前会话属于当前文件夹：让会话、终端和文件树保持在同一目录上。
	if a.Chat != nil {
		a.Chat.Workspace = root
		// 尚未发过消息的新会话跟随新目录的项目归属，但只在该目录本身是一个
		// 项目、且会话在项目选项卡下时；聊天选项卡与沙箱目录都不归入项目，
		// 「不选择项目」是真实状态，不该被目录碰巧是项目根覆盖掉。
		if len(a.Chat.Messages) == 0 && a.Section == SidebarProject && !isChatSandbox(root) {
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
	// 运行中的插件进程绑定了旧工作区，切换后按新工作区重建；Boot 阶段尚未
	// 起进程且 reconnect=false 时留给后续 StartPlugins 统一启动。
	if reconnect || len(a.PluginProcs) > 0 {
		a.reconcilePluginProcs()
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
		defer a.Guard("settings", "选择工作区对话框")()
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "选择工作区",
			ButtonLabel: "选择",
			Directory:   true,
		})
		if err != nil {
			logx.Warnf("settings", "workspace dialog: %v", logx.SafeError(err))
			return
		}
		if len(paths) == 0 {
			return
		}
		win.Update(func() {
			defer a.Guard("settings", "切换工作区")()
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
