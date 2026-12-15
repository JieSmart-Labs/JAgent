package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"jagent/internal/logx"
	"jagent/internal/plugins"

	"github.com/egoist/mygo"
)

// pendingJatRequest 是一条待询问用户是否安装的 .jat 插件包请求。
type pendingJatRequest struct {
	Path           string
	FromPluginsDir bool
}

// 插件包（.jat）的安装与打包编排：
//   - 安装落到用户级插件目录 ~/.jagent/plugins/<插件名>，安装完成后立即重扫
//     技能、子代理、MCP 服务器与插件进程，并对带可执行内容的插件弹出信任确认，
//     让其他设备收到 .jat 后导入就能直接运行。
//   - 打包把本地已安装插件导出为以 .jat 结尾的独立包，保留目录结构与可执行位。

// IsPluginPackageFile 报告路径是否以 .jat 结尾，供界面层识别插件包而不直接
// import internal/plugins。
func IsPluginPackageFile(path string) bool {
	return plugins.IsPackageFile(path)
}

// PluginInstallRoot 返回安装 .jat 插件包的目标目录（~/.jagent/plugins）。
func (a *App) PluginInstallRoot() string {
	home := strings.TrimSpace(a.HomeDir)
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".jagent", "plugins")
}

// InstallPluginPackage 校验并安装一个 .jat 插件包，然后刷新插件、技能、子代理、
// MCP 与插件进程，并对带可执行内容的新包触发信任确认。
func (a *App) InstallPluginPackage(jatPath string) (plugins.InstallResult, error) {
	jatPath = strings.TrimSpace(jatPath)
	if jatPath == "" {
		return plugins.InstallResult{}, errors.New("插件包路径为空")
	}
	targetRoot := a.PluginInstallRoot()
	if targetRoot == "" {
		return plugins.InstallResult{}, errors.New("用户目录不可用，无法安装插件")
	}

	// 先检视包内清单，拿到插件名后把可能正在运行的旧进程停掉，避免替换目录时
	// 文件被占用。
	info, err := plugins.InspectPackage(jatPath)
	if err != nil {
		a.setPluginNotice(err.Error(), true)
		return plugins.InstallResult{}, err
	}
	if info.State != plugins.StateOK {
		err = fmt.Errorf("插件包校验未通过：%s", firstDiagnosticText(info.Diagnostics, info.State))
		a.setPluginNotice(err.Error(), true)
		return plugins.InstallResult{}, err
	}
	if info.Manifest.Name != "" {
		a.stopPluginProc(info.Manifest.Name)
	}

	res, err := plugins.InstallPackage(jatPath, targetRoot)
	if err != nil {
		logx.Warnf("plugin", "install %s failed: %s", logx.SafePath(jatPath), logx.SafeError(err))
		a.setPluginNotice("安装失败："+err.Error(), true)
		return plugins.InstallResult{}, err
	}

	// 覆盖同版本重装时清掉旧的信任与拒绝记录，确保新包的代码会重新征求确认；
	// 启用停用态由用户自行决定，但重装已停用插件时顺手恢复启用，符合直觉。
	if res.Replaced {
		a.invalidatePluginTrust(res.Name, res.Version)
	}
	a.PluginDisabled = removeKey(a.PluginDisabled, res.Name)
	a.savePreferences()

	a.reloadPluginsPipeline()
	action := "已安装"
	if res.Replaced {
		action = "已更新"
	}
	a.setPluginNotice(fmt.Sprintf("%s插件「%s」%s", action, res.Name, res.Version), false)
	logx.Noticef("plugin", "installed %s@%s replaced=%v", res.Name, res.Version, res.Replaced)
	return res, nil
}

// PackPlugin 把指定名称的已安装插件打包成以 .jat 结尾的插件包写到 outPath。
func (a *App) PackPlugin(name, outPath string) (plugins.PackageInfo, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return plugins.PackageInfo{}, errors.New("请提供插件名")
	}
	var target *plugins.Plugin
	for i := range a.Plugins {
		if a.Plugins[i].Name == name {
			target = &a.Plugins[i]
			break
		}
	}
	if target == nil {
		err := fmt.Errorf("未找到插件「%s」", name)
		a.setPluginNotice(err.Error(), true)
		return plugins.PackageInfo{}, err
	}
	if target.State != plugins.StateOK {
		err := fmt.Errorf("插件「%s」状态不是正常，无法打包", name)
		a.setPluginNotice(err.Error(), true)
		return plugins.PackageInfo{}, err
	}
	outPath = ensureJatExt(outPath)
	info, err := plugins.Pack(target.Dir, outPath)
	if err != nil {
		logx.Warnf("plugin", "pack %s failed: %s", name, logx.SafeError(err))
		a.setPluginNotice("打包失败："+err.Error(), true)
		return plugins.PackageInfo{}, err
	}
	a.setPluginNotice(fmt.Sprintf("已打包插件「%s」到 %s（%d 个文件）", name, filepath.Base(outPath), info.Files), false)
	logx.Noticef("plugin", "packed %s@%s files=%d", name, target.Manifest.Version, info.Files)
	return info, nil
}

// ReloadPluginsNow 立即重扫全部插件目录并同步技能、子代理、MCP 与插件进程，
// 供设置页「重新扫描」按钮使用；目录里发现新的 .jat 插件包时排队询问安装。
func (a *App) ReloadPluginsNow() {
	a.reloadPluginsPipeline()
	a.ScanPendingJatInRoots()
	a.setPluginNotice(fmt.Sprintf("已重新扫描：发现 %d 个插件", len(a.Plugins)), false)
}

// QueueJatInstall 把一个自动识别到的 .jat 插件包加入待安装询问队列。
// fromPluginsDir 为真表示该文件直接位于插件目录下；窗口已就绪且当前没有
// 正在显示的安装框时立刻弹出确认，否则保留在队列里等 FlushPendingJat。
func (a *App) QueueJatInstall(path string, fromPluginsDir bool) {
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "" || !plugins.IsPackageFile(path) {
		return
	}
	if fromPluginsDir && a.jatDeclined[path] {
		return
	}
	if a.JatPromptOpen && a.JatPromptPath == path {
		return
	}
	for _, item := range a.pendingJatQueue {
		if item.Path == path {
			return
		}
	}
	a.pendingJatQueue = append(a.pendingJatQueue, pendingJatRequest{
		Path:           path,
		FromPluginsDir: fromPluginsDir,
	})
	if a.Win != nil {
		a.FlushPendingJat()
	}
}

// FlushPendingJat 尝试从队列取出下一条待处理的 .jat 并在主界面打开安装确认框。
// 当前已有安装框打开时什么也不做，等用户答完再由 ResolveJatInstall 推进。
func (a *App) FlushPendingJat() {
	if a.JatPromptOpen || len(a.pendingJatQueue) == 0 {
		return
	}
	req := a.pendingJatQueue[0]
	a.pendingJatQueue = a.pendingJatQueue[1:]

	a.JatPromptPath = req.Path
	a.JatPromptFromDir = req.FromPluginsDir
	a.JatPromptName = ""
	a.JatPromptVersion = ""
	a.JatPromptDescription = ""
	a.JatPromptFiles = 0
	a.JatPromptReplace = false
	a.JatPromptHasExec = false
	a.JatPromptErr = ""

	info, err := plugins.InspectPackage(req.Path)
	if err != nil {
		a.JatPromptErr = err.Error()
		a.JatPromptOpen = true
		return
	}
	if info.State != plugins.StateOK {
		a.JatPromptErr = firstDiagnosticText(info.Diagnostics, info.State)
		a.JatPromptOpen = true
		return
	}
	a.JatPromptName = info.Manifest.Name
	a.JatPromptVersion = info.Manifest.Version
	a.JatPromptDescription = info.Manifest.Description
	a.JatPromptFiles = info.Files
	a.JatPromptHasExec = (info.Manifest.Main != "" && info.Manifest.Runtime != "") || len(info.Manifest.MCPServers) > 0
	if targetRoot := a.PluginInstallRoot(); targetRoot != "" {
		if _, statErr := os.Stat(filepath.Join(targetRoot, info.Manifest.Name)); statErr == nil {
			a.JatPromptReplace = true
		}
	}
	a.JatPromptOpen = true
}

// ScanPendingJatInRoots 扫描工作区与用户插件目录顶层的 .jat 文件，把尚未被
// 本次会话拒绝过的包加入询问队列，提示用户是否安装。
func (a *App) ScanPendingJatInRoots() {
	var found []string
	seen := make(map[string]bool)
	for _, root := range a.pluginDirs() {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || !plugins.IsPackageFile(name) {
				continue
			}
			full := filepath.Clean(filepath.Join(root, name))
			if seen[full] || a.jatDeclined[full] {
				continue
			}
			seen[full] = true
			found = append(found, full)
		}
	}
	sort.Strings(found)
	for _, full := range found {
		a.QueueJatInstall(full, true)
	}
}

// JatInstallTitle 返回 .jat 安装确认框的标题。
func (a *App) JatInstallTitle() string {
	if a.JatPromptErr != "" {
		return "无法安装插件包"
	}
	if a.JatPromptReplace {
		return "更新插件「" + a.JatPromptName + "」？"
	}
	return "安装插件「" + a.JatPromptName + "」？"
}

// JatInstallConfirmLabel 返回 .jat 安装确认框主按钮的文案。
func (a *App) JatInstallConfirmLabel() string {
	if a.JatPromptReplace {
		return "更新"
	}
	return "安装"
}

// JatInstallMessage 返回 .jat 安装确认框的正文说明。
func (a *App) JatInstallMessage() string {
	if a.JatPromptErr != "" {
		return fmt.Sprintf("文件 %s 无法作为 JAgent 插件包安装：\n\n%s",
			filepath.Base(a.JatPromptPath), a.JatPromptErr)
	}
	var b strings.Builder
	if a.JatPromptFromDir {
		fmt.Fprintf(&b, "在插件目录中发现了插件包 %s。\n\n", filepath.Base(a.JatPromptPath))
	} else {
		fmt.Fprintf(&b, "准备从 %s 安装插件包：\n\n", filepath.Base(a.JatPromptPath))
	}
	fmt.Fprintf(&b, "名称：%s\n版本：%s\n文件数：%d 个", a.JatPromptName, a.JatPromptVersion, a.JatPromptFiles)
	if a.JatPromptDescription != "" {
		b.WriteString("\n说明：" + a.JatPromptDescription)
	}
	if a.JatPromptReplace {
		b.WriteString("\n\n检测到本机已安装同名插件，确认后将覆盖为这个版本。")
	}
	if a.JatPromptHasExec {
		b.WriteString("\n\n该插件包含可执行代码或 MCP 服务器，安装完成后还会另行请你确认是否信任运行。")
	}
	if a.JatPromptFromDir {
		b.WriteString("\n\n安装成功后，目录里的源 .jat 文件会移至废纸篓，避免下次启动重复提示。")
	}
	return b.String()
}

// ResolveJatInstall 处理用户对当前 .jat 安装确认框的答复，并推进到队列下一项。
func (a *App) ResolveJatInstall(allow bool) {
	path := a.JatPromptPath
	fromDir := a.JatPromptFromDir
	hadErr := a.JatPromptErr != ""
	a.JatPromptOpen = false
	a.JatPromptPath = ""
	a.JatPromptErr = ""

	if path == "" || hadErr {
		a.FlushPendingJat()
		return
	}
	if !allow {
		if fromDir {
			if a.jatDeclined == nil {
				a.jatDeclined = make(map[string]bool)
			}
			a.jatDeclined[path] = true
		}
		logx.Infof("plugin", "declined jat install %s", logx.SafePath(path))
		a.FlushPendingJat()
		return
	}
	res, err := a.InstallPluginPackage(path)
	if err != nil {
		a.addLocalMessage("安装插件包失败：" + err.Error())
		a.FlushPendingJat()
		return
	}
	if fromDir {
		if trashErr := trashPluginDir(path); trashErr != nil {
			logx.Warnf("plugin", "trash installed jat %s: %s", logx.SafePath(path), logx.SafeError(trashErr))
		}
	}
	verb := "已安装"
	if res.Replaced {
		verb = "已更新"
	}
	a.addLocalMessage(fmt.Sprintf("%s插件 **%s** `%s`。", verb, res.Name, res.Version))
	a.FlushPendingJat()
}

// reloadPluginsPipeline 是安装、重新扫描等操作共用的插件全量刷新链路。
func (a *App) reloadPluginsPipeline() {
	a.LoadPlugins()
	a.LoadSkills()
	a.LoadAgentDefs()
	a.ReloadMCP()
	a.reconcilePluginProcs()
	a.RequestPluginTrust()
}

// PickInstallPlugin 在 UI 线程之外打开系统文件选择器挑选 .jat 插件包，选中后
// 回到主线程安装。没有窗口时直接返回。
func (a *App) PickInstallPlugin() {
	win := a.Win
	if win == nil {
		return
	}
	go func() {
		defer a.Guard("plugin", "安装插件对话框")()
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "安装插件（.jat）",
			ButtonLabel: "安装",
			Filters: []mygo.FileFilter{{
				Name:       "JAgent 插件包 (.jat)",
				Extensions: []string{"jat"},
			}},
		})
		if err != nil {
			logx.Warnf("plugin", "open install dialog: %v", logx.SafeError(err))
			return
		}
		if len(paths) == 0 {
			return
		}
		win.Update(func() {
			defer a.Guard("plugin", "安装插件包")()
			_, _ = a.InstallPluginPackage(paths[0])
		})
	}()
}

// PickPackPlugin 打开系统保存对话框，把指定插件导出为 .jat 插件包。
func (a *App) PickPackPlugin(name string) {
	win := a.Win
	if win == nil {
		return
	}
	version := "0.0.0"
	for _, p := range a.Plugins {
		if p.Name == name && p.Manifest.Version != "" {
			version = p.Manifest.Version
			break
		}
	}
	defaultName := fmt.Sprintf("%s-%s%s", name, version, plugins.PackageExt)
	defaultPath := defaultName
	if a.WorkspaceRoot != "" {
		defaultPath = filepath.Join(a.WorkspaceRoot, defaultName)
	}
	go func() {
		defer a.Guard("plugin", "打包插件对话框")()
		outPath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       "打包插件为 .jat",
			ButtonLabel: "打包",
			DefaultPath: defaultPath,
			Filters: []mygo.FileFilter{{
				Name:       "JAgent 插件包 (.jat)",
				Extensions: []string{"jat"},
			}},
		})
		if err != nil {
			logx.Warnf("plugin", "open pack dialog: %v", logx.SafeError(err))
			return
		}
		if strings.TrimSpace(outPath) == "" {
			return
		}
		win.Update(func() {
			defer a.Guard("plugin", "打包插件")()
			_, _ = a.PackPlugin(name, outPath)
		})
	}()
}

// HandleDroppedFiles 处理拖放到窗口上的文件：.jat 文件直接作为插件包安装，
// 其余文件按原有逻辑添加为聊天附件。
func (a *App) HandleDroppedFiles(paths []string) {
	var jatFiles, otherFiles []string
	for _, p := range paths {
		if plugins.IsPackageFile(p) {
			jatFiles = append(jatFiles, p)
		} else {
			otherFiles = append(otherFiles, p)
		}
	}
	for _, jat := range jatFiles {
		res, err := a.InstallPluginPackage(jat)
		if err != nil {
			a.addLocalMessage("安装插件包失败：" + err.Error())
		} else {
			verb := "已安装"
			if res.Replaced {
				verb = "已更新"
			}
			a.addLocalMessage(fmt.Sprintf("%s插件 **%s** `%s`。", verb, res.Name, res.Version))
		}
	}
	if len(otherFiles) > 0 {
		a.AddAttachmentPaths(otherFiles)
	}
}

// setPluginNotice 更新插件设置页的反馈提示。
func (a *App) setPluginNotice(text string, bad bool) {
	a.PluginNotice = strings.TrimSpace(text)
	a.PluginNoticeBad = bad
}

// ClearPluginNotice 清空插件设置页的反馈提示。
func (a *App) ClearPluginNotice() {
	a.PluginNotice = ""
	a.PluginNoticeBad = false
}

// ensureJatExt 在保存对话框未自动补后缀时把 .jat 补上。
func ensureJatExt(outPath string) string {
	outPath = strings.TrimSpace(outPath)
	if outPath == "" || plugins.IsPackageFile(outPath) {
		return outPath
	}
	return outPath + plugins.PackageExt
}

// firstDiagnosticText 提取第一条非警告诊断，供错误提示使用。
func firstDiagnosticText(diags []plugins.Diagnostic, state plugins.State) string {
	for _, d := range diags {
		if !d.Warning {
			return d.String()
		}
	}
	return PluginStateLabel(string(state))
}
