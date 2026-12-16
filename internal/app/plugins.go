package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"jagent/internal/logx"
	"jagent/internal/plugins"
	"jagent/internal/textutil"
)

// 插件编排：发现 ~/.jagent/plugins 与工作区 .jagent/plugins 下的目录，把
// 清单里的技能、子代理与 MCP 服务器并进应用。前期只加载声明式组件，不起
// 插件进程；插件点目录不存在是正常情况。

// PluginInfo 是 /plugins 与设置页共用的插件摘要。
type PluginInfo struct {
	Name        string
	Version     string
	Description string
	Scope       string
	State       string
	Skills      int
	Agents      int
	Servers     int
	// ProcState 是插件进程状态；没有代码组件或用户没信任时为空串。
	ProcState string
	// Trusted 报告这个插件的可执行内容是否已获信任。没有可执行内容的插件
	// （纯技能、子代理）恒为真，因为没有什么要放行。
	Trusted bool
	// HasCode 报告插件是否带代码组件，界面据此把「未信任」说成代码还是 MCP。
	HasCode bool
	// HasExecutable 报告插件是否有需要信任的内容（代码或 MCP 服务器）。
	HasExecutable bool
	// Disabled 报告插件是否被用户停用。停用插件仍然出现在列表里，组件与
	// 进程都不加载。
	Disabled bool
	// Builtin 报告插件是否是随应用自带的内置插件（不可卸载，可停用与打包）。
	Builtin bool
	// Diagnostics 是给人看的诊断行；DiagnosticWarnings 标记其中哪些是不阻止
	// 加载的警告（拼错的字段名之类），界面用不同颜色画。
	Diagnostics        []string
	DiagnosticWarnings []bool
	// Settings 是插件声明的设置项及其当前生效值，供设置页按类型渲染控件。
	// 值已经与默认值合并过：每个声明项都有值，可以直接显示。
	Settings []PluginSetting
	// SettingsTitle / SettingsIcon / SettingsEntries / InlineSettings 来自清单的
	// settingsUI 字段，决定设置入口的位置、标题、图标以及插件项是否可展开设置。
	SettingsTitle   string
	SettingsIcon    string
	SettingsEntries []string
	InlineSettings  bool
}

// PluginEntryInfo 描述一个插件在宿主界面注册的设置入口（设置页左栏、侧栏或
// 右上角图标区）。只包含可用插件。
type PluginEntryInfo struct {
	Name    string
	Title   string
	Icon    string
	Version string
}

// PluginModelFollowLabel 是插件模型类设置项里「跟随默认模型」的选项文字。
const PluginModelFollowLabel = "跟随默认模型"

// PluginSetting 是渲染设置页用的一个设置项：清单里的声明加上当前生效值。
type PluginSetting struct {
	plugins.SettingSpec
	// Value 是当前生效值，已按类型规范化（bool / int / string）。String 类型
	// 的路径也在这里以字符串形式给出。
	Value any
}

// pluginDirs 返回插件根目录，工作区在前。
func (a *App) pluginDirs() []string {
	return plugins.Roots(a.WorkspaceRoot, a.HomeDir)
}

// pluginDisabledSet 把停用记录转成集合，供插件扫描与进程编排使用。
func (a *App) pluginDisabledSet() map[string]bool {
	if len(a.PluginDisabled) == 0 {
		return nil
	}
	set := make(map[string]bool, len(a.PluginDisabled))
	for _, name := range a.PluginDisabled {
		set[name] = true
	}
	return set
}

// EnsureBuiltinPlugins 把随二进制内嵌的内置插件同步释放到
// <HomeDir>/.jagent/builtin-plugins，并记录 BuiltinPluginRoot 供 LoadPlugins 扫描。
// 同步失败只记警告，不阻止应用启动。
func (a *App) EnsureBuiltinPlugins() {
	home := strings.TrimSpace(a.HomeDir)
	if home == "" {
		return
	}
	dir, err := plugins.EnsureBuiltinPlugins(filepath.Join(home, ".jagent"))
	if err != nil {
		logx.Warnf("plugin", "ensure builtin plugins: %s", logx.SafeError(err))
		return
	}
	a.BuiltinPluginRoot = dir
}

// LoadPlugins 重新扫描插件目录，刷新 App.Plugins 并返回状态正常且未停用的
// 插件。停用的插件仍然进 a.Plugins（供设置页列出与重新启用），只是 Usable
// 为假，组件与进程都不会加载。它只改内存状态，不触发 MCP 重连；调用方在
// 需要时自行 ReloadMCP。
func (a *App) LoadPlugins() []plugins.Plugin {
	a.Plugins = plugins.DiscoverWithBuiltin(a.WorkspaceRoot, a.BuiltinPluginRoot, a.pluginDirs(), a.pluginDisabledSet())
	ok := plugins.OK(a.Plugins)
	valid, invalid, incompatible, disabled := 0, 0, 0, 0
	for _, p := range a.Plugins {
		if p.Disabled {
			disabled++
		}
		switch p.State {
		case plugins.StateOK:
			valid++
		case plugins.StateInvalid:
			invalid++
		case plugins.StateIncompatible:
			incompatible++
		}
	}
	logx.Infof("plugin", "discovered %d plugins (ok=%d invalid=%d incompatible=%d disabled=%d)",
		len(a.Plugins), valid, invalid, incompatible, disabled)
	return ok
}

// trustedPlugins 返回可以按清单执行外部内容的插件：没有可执行内容（纯技能、
// 子代理）的插件原样保留，其余必须是「插件名@版本」已被用户信任的。
//
// MCP 服务器与代码组件共用这个闸门：插件在清单里写的 command 会由宿主起成
// 子进程，未信任的插件不能借 mcpServers 绕开确认。技能与子代理不走这里，它们
// 只是文本，被拒绝代码执行的插件照样能用。
func (a *App) trustedPlugins() []plugins.Plugin {
	out := make([]plugins.Plugin, 0, len(a.Plugins))
	for _, p := range a.Plugins {
		if p.Disabled {
			continue
		}
		if p.HasExecutable() && !a.isPluginTrusted(p) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// pluginSkills 返回插件带来的技能目录，追加在应用自带技能目录之后，因此
// 同名技能由工作区或用户目录先到先得，插件最弱。
func (a *App) pluginSkills() []string {
	return plugins.Skills(a.trustedPlugins())
}

// pluginAgents 返回插件带来的子代理目录。
func (a *App) pluginAgents() []string {
	return plugins.Agents(a.trustedPlugins())
}

// mergedMCPServers 返回配置里的服务器在前、插件带来的在后，并给出被跳过的
// 同名服务器诊断。插件服务器只在本进程内合并，不写回 config.json。
//
// 插件部分只取已信任的：未信任或已拒绝的插件声明的 MCP 服务器不并入。
func (a *App) mergedMCPServers() ([]McpServerConfig, []plugins.Diagnostic) {
	merge := plugins.MergeMCP(a.McpServers, a.trustedPlugins())
	return merge.Servers, merge.Diagnostics
}

// mcpServersForReload 是 StartMCP、ReloadMCP 与 /reload 共用的入口：合并插件
// 服务器，并把被同名的配置服务器挡掉的条目记进调试日志后交给管理器。
func (a *App) mcpServersForReload() []McpServerConfig {
	servers, diags := a.mergedMCPServers()
	for _, diag := range diags {
		logx.Verbosef("plugin", "mcp %s", diag.String())
	}
	return servers
}

// PluginServerSource 返回插件带来的 MCP 服务器名到插件名的映射，设置页据此
// 标出来源；配置里的服务器不在返回结果里。
func (a *App) PluginServerSource() map[string]string {
	return plugins.PluginMCPServerNames(a.trustedPlugins())
}

// PluginServers 返回真正生效的插件 MCP 服务器，按名字排序，供设置页只读
// 展示。与配置同名的服务器由配置胜出，不算插件带来的，否则 MCP 分区会把它
// 再提一次。未信任或已拒绝的插件声明的服务器不算「生效」。
func (a *App) PluginServers() []McpServerConfig {
	configured := make(map[string]bool, len(a.McpServers))
	for _, srv := range a.McpServers {
		configured[srv.Name] = true
	}
	var out []McpServerConfig
	for _, p := range a.Plugins {
		if !p.Usable() {
			continue
		}
		if p.HasExecutable() && !a.isPluginTrusted(p) {
			continue
		}
		for name, srv := range p.Manifest.MCPServers {
			if configured[name] {
				continue
			}
			srv.Name = name
			out = append(out, srv)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// PluginList 返回 /plugins 与设置页展示用的插件摘要，含诊断。
func (a *App) PluginList() []PluginInfo {
	out := make([]PluginInfo, 0, len(a.Plugins))
	for _, p := range a.Plugins {
		skills, agents, servers := plugins.ComponentCount(p)
		executable := p.HasExecutable()
		info := PluginInfo{
			Name:          p.Name,
			Version:       p.Manifest.Version,
			Description:   p.Manifest.Description,
			Scope:         string(p.Scope),
			State:         string(p.State),
			Skills:        skills,
			Agents:        agents,
			Servers:       servers,
			ProcState:     a.PluginProcState(p.Name),
			Trusted:       a.isPluginTrusted(p),
			HasCode:       p.HasCode(),
			HasExecutable: executable,
			Disabled:      p.Disabled,
			Builtin:       p.Scope == plugins.ScopeBuiltin,
		}
		for _, diag := range p.Diagnostics {
			info.Diagnostics = append(info.Diagnostics, diag.String())
			info.DiagnosticWarnings = append(info.DiagnosticWarnings, diag.Warning)
		}
		info.Settings = a.pluginSettingViews(p)
		info.SettingsTitle = p.Manifest.SettingsDisplayTitle()
		info.SettingsIcon = p.Manifest.SettingsUI.Icon
		info.InlineSettings = p.Manifest.HasInlineSettings()
		if len(p.Manifest.SettingsUI.Entries) > 0 {
			info.SettingsEntries = make([]string, len(p.Manifest.SettingsUI.Entries))
			for i, slot := range p.Manifest.SettingsUI.Entries {
				info.SettingsEntries[i] = string(slot)
			}
		}
		out = append(out, info)
	}
	return out
}

// PluginByName 按插件名返回单条展示摘要，供插件独立设置页使用；找不到返回 false。
func (a *App) PluginByName(name string) (PluginInfo, bool) {
	for _, info := range a.PluginList() {
		if info.Name == name {
			return info, true
		}
	}
	return PluginInfo{}, false
}

// PluginEntries 返回在指定位置（settings / sidebar / topRight）声明了入口的
// 全部可用插件。清单非法或已停用的插件不会出现，避免入口点开后看到失效页。
func (a *App) PluginEntries(slot string) []PluginEntryInfo {
	target := plugins.SettingsEntrySlot(slot)
	var out []PluginEntryInfo
	for _, p := range a.Plugins {
		if !p.Usable() || !p.Manifest.HasSettingsEntry(target) {
			continue
		}
		out = append(out, PluginEntryInfo{
			Name:    p.Name,
			Title:   p.Manifest.SettingsDisplayTitle(),
			Icon:    p.Manifest.SettingsUI.Icon,
			Version: p.Manifest.Version,
		})
	}
	return out
}

// PluginHasSettingsTab 报告指定插件是否在设置页左栏注册了自己的独立入口。
func (a *App) PluginHasSettingsTab(name string) bool {
	for _, p := range a.Plugins {
		if p.Name == name && p.Usable() && p.Manifest.HasSettingsEntry(plugins.EntrySettings) {
			return true
		}
	}
	return false
}

// OpenPluginSettings 打开设置对话框并直接切到指定插件的设置页。如果插件没有
// 注册设置页左栏的独立入口，则左侧高亮停留在「插件」分区，右侧顶部提供返回
// 插件列表的入口。
func (a *App) OpenPluginSettings(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	var found *plugins.Plugin
	for i := range a.Plugins {
		if a.Plugins[i].Name == name && a.Plugins[i].Usable() {
			found = &a.Plugins[i]
			break
		}
	}
	if found == nil {
		return
	}
	a.SettingsOpen = true
	a.SettingsPlugin = found.Name
	if !found.Manifest.HasSettingsEntry(plugins.EntrySettings) {
		a.SettingsTab = SettingsPlugins
	}
	a.PlusOpen, a.PermissionOpen, a.ModelOpen, a.ContextOpen = false, false, false, false
	a.CloseCompletionForMenu()
	a.CloseConfigViews()
}

// ClosePluginSettings 离开插件独立设置页，回到「设置 → 插件」列表。
func (a *App) ClosePluginSettings() {
	a.SettingsPlugin = ""
	a.SettingsTab = SettingsPlugins
}

// PluginSettingsOpen 报告某个插件在「设置 → 插件」列表里的设置区是否已展开。
func (a *App) PluginSettingsOpen(name string) bool {
	return a.PluginSettingsExpanded[name]
}

// TogglePluginSettingsExpanded 切换某个插件在「设置 → 插件」列表里的设置展开态。
func (a *App) TogglePluginSettingsExpanded(name string) {
	if a.PluginSettingsExpanded == nil {
		a.PluginSettingsExpanded = make(map[string]bool)
	}
	a.PluginSettingsExpanded[name] = !a.PluginSettingsExpanded[name]
}

// PluginModelRef 生成插件保存与 API 传递用的稳定模型引用「提供商ID/模型ID」。
// 提供商没有 ID 时退回模型 ID，避免产生以斜杠开头的引用。
func PluginModelRef(providerID, modelID string) string {
	providerID = strings.TrimSpace(providerID)
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return ""
	}
	if providerID == "" {
		return modelID
	}
	return providerID + "/" + modelID
}

// pluginModelOption 对应插件模型下拉框里的一项：显示文字与存储引用。
type pluginModelOption struct {
	label string
	ref   string
}

// pluginModelOptionList 枚举当前配置里的全部模型，首项固定为「跟随默认模型」。
// 同名模型并存时在括号里补上稳定引用，保证下拉文字一一对应不歧义。
func (a *App) pluginModelOptionList() []pluginModelOption {
	out := []pluginModelOption{{label: PluginModelFollowLabel, ref: ""}}
	counts := make(map[string]int)
	type rawOpt struct {
		base string
		ref  string
	}
	var raws []rawOpt
	for _, p := range a.Providers {
		pName := DisplayProviderName(p)
		for _, m := range p.Models {
			ref := PluginModelRef(p.ID, m.ID)
			if ref == "" {
				continue
			}
			base := pName + " · " + DisplayModelName(m)
			counts[base]++
			raws = append(raws, rawOpt{base: base, ref: ref})
		}
	}
	for _, item := range raws {
		label := item.base
		if counts[item.base] > 1 {
			label = item.base + " (" + item.ref + ")"
		}
		out = append(out, pluginModelOption{label: label, ref: item.ref})
	}
	return out
}

// PluginModelOptions 返回插件模型类设置项的下拉选项，首项为「跟随默认模型」。
func (a *App) PluginModelOptions() []string {
	opts := a.pluginModelOptionList()
	labels := make([]string, len(opts))
	for i, o := range opts {
		labels[i] = o.label
	}
	return labels
}

// PluginModelPick 返回插件模型设置下拉框的稳定选中指针，并同步当前生效值对应的
// 显示文字。空串或已删除的旧模型均平滑回落到「跟随默认模型」。
func (a *App) PluginModelPick(pluginName, key, currentRef string) *string {
	k := pluginName + "/" + key
	if a.PluginSettingPick == nil {
		a.PluginSettingPick = make(map[string]*string, 8)
	}
	ptr, ok := a.PluginSettingPick[k]
	if !ok {
		ptr = new(string)
		a.PluginSettingPick[k] = ptr
	}
	label := PluginModelFollowLabel
	if ref := strings.TrimSpace(currentRef); ref != "" {
		for _, opt := range a.pluginModelOptionList() {
			if opt.ref == ref {
				label = opt.label
				break
			}
		}
	}
	*ptr = label
	return ptr
}

// SetPluginModelPick 把下拉框选中的文字转回模型引用（跟随默认则为空串）并保存。
func (a *App) SetPluginModelPick(pluginName, key, label string) {
	if label == PluginModelFollowLabel {
		a.SetPluginSettingValue(pluginName, key, "")
		return
	}
	for _, opt := range a.pluginModelOptionList() {
		if opt.label == label {
			a.SetPluginSettingValue(pluginName, key, opt.ref)
			return
		}
	}
}

// PluginSettingText 返回一个文本类设置项在设置页里的编辑缓冲区。视图每帧
// 重建，输入框必须绑定稳定地址，所以指针按「插件名/设置key」缓存在 App 上：
// 第一次取时用 initial 填入，此后以用户输入为准，保存时由
// syncPluginSettingDraft 回填规范化的值。
func (a *App) PluginSettingText(pluginName, key, initial string) *string {
	k := pluginName + "/" + key
	if a.PluginSettingDraft == nil {
		a.PluginSettingDraft = make(map[string]*string, 8)
	}
	if ptr, ok := a.PluginSettingDraft[k]; ok {
		return ptr
	}
	ptr := new(string)
	*ptr = initial
	a.PluginSettingDraft[k] = ptr
	return ptr
}

// SetPluginSettingValue 是设置页的保存入口。它按声明类型规范化值、写文件、
// 让设置页的编辑缓冲区与保存值对齐，并重启插件进程让新值生效。普通视图代码
// 用它；测试与内部路径用 SetPluginSetting（返回 error）。
func (a *App) SetPluginSettingValue(pluginName, key string, value any) {
	if err := a.SetPluginSetting(pluginName, key, value); err != nil {
		logx.Warnf("plugin", "%s setting %s: %s", pluginName, key, logx.SafeError(err))
		return
	}
	// 保存后把缓冲区同步成落盘的值：数字项可能是 "3 " 这种带空格的输入。
	a.syncPluginSettingDraft(pluginName, key, fmt.Sprintf("%v", value))
}

// syncPluginSettingDraft 让编辑缓冲区跟上刚刚保存的值。
func (a *App) syncPluginSettingDraft(pluginName, key, text string) {
	k := pluginName + "/" + key
	if ptr, ok := a.PluginSettingDraft[k]; ok {
		*ptr = text
	}
}

// pluginSettingsFor 返回一个插件设置项的合并结果（声明 + 已存值），供激活
// 时交给插件。没有声明设置项的插件返回 nil。读取失败只记日志并回落到默认
// 值：插件启动不该因为一个坏掉的设置文件而失败。
func (a *App) pluginSettingsFor(p plugins.Plugin) map[string]any {
	if len(p.Manifest.Settings) == 0 {
		return nil
	}
	saved, err := plugins.ReadSettings(plugins.SettingsFile(a.HomeDir, p.Name))
	if err != nil {
		logx.Warnf("plugin", "%s settings: %s", p.Name, logx.SafeError(err))
		saved = map[string]any{}
	}
	return plugins.ResolveSettings(p.Manifest.Settings, saved)
}

// restartPluginForSettings 在设置改变后重启插件进程，让它用新值重新激活。
// 只重启真正在跑的进程：没起的（未信任、已停用）不必为了设置去起。重启走
// 完整链路，插件在 activate 里拿到新值。
func (a *App) restartPluginForSettings(name string) {
	rt := a.pluginProc(name)
	if rt == nil {
		return
	}
	if err := rt.proc.Close(); err != nil {
		logx.Warnf("plugin", "%s close for settings: %s", name, logx.SafeError(err))
	}
	// 从进程表摘掉后整批重建，让新设置随激活一起进插件。
	kept := a.PluginProcs[:0]
	for _, item := range a.PluginProcs {
		if item.plugin.Name != name {
			kept = append(kept, item)
		}
	}
	a.PluginProcs = kept
	a.refreshPluginHookMask()
	a.refreshPluginTools()
	a.reconcilePluginProcs()
	logx.Noticef("plugin", "%s restarted to apply settings", name)
}

// pluginSettingViews 把插件声明的设置项与已存值合并成可渲染的视图。读取失败
// （文件损坏）时记一条警告并全部回落到默认值：一份坏掉的小文件不该让整个
// 设置页打不开，但也不能静默——警告让用户知道有东西没读进来。
func (a *App) pluginSettingViews(p plugins.Plugin) []PluginSetting {
	specs := p.Manifest.Settings
	if len(specs) == 0 {
		return nil
	}
	path := plugins.SettingsFile(a.HomeDir, p.Name)
	saved, err := plugins.ReadSettings(path)
	if err != nil {
		logx.Warnf("plugin", "%s settings: %s", p.Name, logx.SafeError(err))
		saved = map[string]any{}
	}
	resolved := plugins.ResolveSettings(specs, saved)
	out := make([]PluginSetting, 0, len(specs))
	for _, spec := range specs {
		out = append(out, PluginSetting{SettingSpec: spec, Value: resolved[spec.Key]})
	}
	return out
}

// SetPluginSetting 改一个插件设置项的值并落盘。值会先按声明类型规范化，写
// 失败原样返回错误（调用方把错误显示出来，不假装保存成功）。
func (a *App) SetPluginSetting(name, key string, value any) error {
	path := plugins.SettingsFile(a.HomeDir, name)
	if path == "" {
		return errors.New("插件设置路径不可用")
	}
	// 声明必须存在且类型匹配，避免写入插件永远不会读的键。
	var spec *plugins.SettingSpec
	for _, p := range a.Plugins {
		if p.Name != name {
			continue
		}
		for i := range p.Manifest.Settings {
			if p.Manifest.Settings[i].Key == key {
				spec = &p.Manifest.Settings[i]
				break
			}
		}
	}
	if spec == nil {
		return fmt.Errorf("插件 %s 没有声明设置项 %q", name, key)
	}
	values, err := plugins.ReadSettings(path)
	if err != nil {
		logx.Warnf("plugin", "%s settings read: %s", name, logx.SafeError(err))
		values = map[string]any{}
	}
	// 先按声明类型校验输入本身：类型不对直接报错，不要悄悄回落默认值——否则
	// 用户改了设置、界面显示成功，实际什么都没存。越界的 int 是合法输入，
	// 由 NormalizeSetting 夹到区间内。
	normalized, ok := plugins.NormalizeSetting(*spec, value)
	if !ok {
		return fmt.Errorf("设置项 %q 的值类型不对", key)
	}
	values[key] = normalized
	if err := plugins.WriteSettings(path, values); err != nil {
		return err
	}
	logx.Noticef("plugin", "%s setting %s saved", name, key)
	a.restartPluginForSettings(name)
	return nil
}

// pluginsText 是 /plugins 的 Markdown 输出。
func (a *App) pluginsText() string {
	var b strings.Builder
	b.WriteString("## 插件\n\n")
	if len(a.Plugins) == 0 {
		b.WriteString("没有发现插件。把插件目录放进工作区的 `.jagent/plugins` 或 `~/.jagent/plugins`，每个目录需要有 `plugin.json`。\n")
		return b.String()
	}
	infos := a.PluginList()
	for _, info := range infos {
		fmt.Fprintf(&b, "- **%s** %s（%s，%s）", info.Name, info.Version,
			PluginScopeLabel(info.Scope), PluginStateLabel(info.State))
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
		if len(parts) > 0 {
			b.WriteString("：" + strings.Join(parts, "、"))
		}
		if label := pluginProcLabel(info.ProcState); label != "" {
			b.WriteString("；" + label)
		} else if info.HasExecutable && !info.Trusted && info.State == PluginStateOK {
			// 没有进程状态、但带可执行内容且未信任：说明为什么它没跑。
			if info.HasCode {
				b.WriteString("；代码未获信任，进程未启动")
			} else {
				b.WriteString("；MCP 服务器未获信任，未连接")
			}
		}
		if info.ProcState == string(plugins.ProcRunning) && a.PluginToolCount() > 0 {
			fmt.Fprintf(&b, "（%d 个插件工具）", a.PluginToolCount())
		}
		if info.Description != "" {
			b.WriteString(" — " + info.Description)
		}
		b.WriteString("\n")
		for _, diag := range info.Diagnostics {
			b.WriteString("  - " + diag + "\n")
		}
	}
	b.WriteString("\n放进或改完插件后运行 `/plugins reload` 重新扫描。\n")
	return b.String()
}

// PluginStateLabel 把状态翻成中文，供命令与设置页共用。
func PluginStateLabel(state string) string {
	switch plugins.State(state) {
	case plugins.StateOK:
		return "正常"
	case plugins.StateInvalid:
		return "清单非法"
	case plugins.StateIncompatible:
		return "版本不兼容"
	}
	return state
}

// pluginTag 返回一个技能或子代理路径的插件来源标注，形如「（插件 demo）」；
// 不属于任何插件时返回空串。
func (a *App) pluginTag(path string) string {
	if name, ok := plugins.NameForPath(a.Plugins, path); ok {
		return "（插件 " + name + "）"
	}
	return ""
}

// PluginInfo.State 的取值，供界面层比较与上色。
const (
	PluginStateOK           = string(plugins.StateOK)
	PluginStateInvalid      = string(plugins.StateInvalid)
	PluginStateIncompatible = string(plugins.StateIncompatible)
)

// NamedPluginsFromDoc 返回用户在输入框里通过 @ 明确点名的插件列表（按插件真名
// 去重并保持首次出现顺序）。优先读取补全插入的 PluginTag，再用纯文本分词兜底；
// 只有清单声明了 mention 且当前可用的插件才会被认出。
func (a *App) NamedPluginsFromDoc() []string {
	var names []string
	seen := make(map[string]bool)
	add := func(raw string) {
		token := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
		if token == "" {
			return
		}
		p, ok := a.mentionablePlugin(token)
		if !ok || seen[p.Name] {
			return
		}
		seen[p.Name] = true
		names = append(names, p.Name)
	}
	text := a.Doc.Text()
	for _, run := range text.Runs(0, text.Len()) {
		if run.Attributes.Tag == PluginTag {
			add(run.Text)
		}
	}
	for _, name := range a.NamedPluginsFromText(text.String()) {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

// NamedPluginsFromText 从纯文本中提取通过 @ 点名的可用插件名。复用
// textutil.Tokenize 处理围栏代码块、邮箱与中文标点边界，保证与胶囊高亮同口径。
func (a *App) NamedPluginsFromText(text string) []string {
	if strings.TrimSpace(text) == "" || len(a.Plugins) == 0 {
		return nil
	}
	var names []string
	seen := make(map[string]bool)
	for _, tok := range textutil.Tokenize(text, nil) {
		if tok.Kind != textutil.TokenFile || !strings.HasPrefix(tok.Text, "@") {
			continue
		}
		candidate := strings.TrimPrefix(tok.Text, "@")
		p, ok := a.mentionablePlugin(candidate)
		if !ok || seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		names = append(names, p.Name)
	}
	return names
}

// mentionablePlugin 按 @ 唤出名（或插件真名）查找已声明 mention 且可用的插件。
func (a *App) mentionablePlugin(name string) (plugins.Plugin, bool) {
	for _, p := range a.Plugins {
		if !p.Usable() || !p.Manifest.Mention.Enabled {
			continue
		}
		if p.Manifest.MentionName() == name || p.Name == name {
			return p, true
		}
	}
	return plugins.Plugin{}, false
}

// mergePluginSkills 把被 @ 点名插件自带的技能并进本轮点名技能列表，让模型直接
// 读到插件的 SKILL.md 正文而无需再多跑一轮加载。
func (a *App) mergePluginSkills(namedSkills, pluginNames []string) []string {
	if len(pluginNames) == 0 {
		return namedSkills
	}
	want := make(map[string]bool, len(pluginNames))
	for _, name := range pluginNames {
		want[name] = true
	}
	seen := make(map[string]bool, len(namedSkills))
	out := make([]string, 0, len(namedSkills)+4)
	for _, s := range namedSkills {
		key := strings.ToLower(strings.TrimSpace(s))
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, s)
		}
	}
	trusted := a.trustedPlugins()
	for _, sk := range a.Skills {
		owner, ok := plugins.NameForPath(trusted, sk.Path)
		key := strings.ToLower(strings.TrimSpace(sk.Name))
		if !ok || !want[owner] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, sk.Name)
	}
	return out
}

// PluginMentionPrompt 为本轮被 @ 点名的插件拼出追加到系统提示末尾的说明段，
// 告诉模型插件的职责、声明的 prompt 提示及已注册的工具名。没有点名插件时返回空串。
func (a *App) PluginMentionPrompt(pluginNames []string) string {
	if len(pluginNames) == 0 {
		return ""
	}
	var b strings.Builder
	wrote := false
	for _, name := range pluginNames {
		p, ok := a.mentionablePlugin(name)
		if !ok {
			continue
		}
		if !wrote {
			b.WriteString("\n\n## 用户通过 @ 点名的插件\n\n用户在本轮消息中明确指定使用以下插件，请优先借助其提供的技能与工具完成任务：\n")
			wrote = true
		}
		fmt.Fprintf(&b, "- **@%s**（插件 `%s` %s）", p.Manifest.MentionName(), p.Name, p.Manifest.Version)
		desc := p.Manifest.Mention.Description
		if desc == "" {
			desc = p.Manifest.Description
		}
		if desc != "" {
			b.WriteString("：" + desc)
		}
		b.WriteString("\n")
		if p.HasExecutable() && !a.isPluginTrusted(p) {
			b.WriteString("  - 状态：该插件尚未获得用户信任授权，其提示、技能与工具当前均未启用，请勿调用其工具。\n")
			continue
		}
		if p.Manifest.Mention.Prompt != "" {
			b.WriteString("  - 使用要求：" + p.Manifest.Mention.Prompt + "\n")
		}
		if tools := a.pluginToolNamesFor(p.Name); len(tools) > 0 {
			b.WriteString("  - 可用工具：`" + strings.Join(tools, "`、`") + "`\n")
		} else if p.HasExecutable() {
			b.WriteString("  - 可用工具：（当前未就绪，插件进程可能未运行或已熔断，请勿猜测调用插件工具）\n")
		}
		var loadedSkills []string
		trusted := a.trustedPlugins()
		for _, sk := range a.Skills {
			if owner, ok := plugins.NameForPath(trusted, sk.Path); ok && owner == p.Name {
				loadedSkills = append(loadedSkills, sk.Name)
			}
		}
		if len(loadedSkills) > 0 {
			b.WriteString("  - 已自动加载技能：`" + strings.Join(loadedSkills, "`、`") + "`（无需再调 skill 工具）\n")
		}
	}
	return b.String()
}

// pluginToolNamesFor 返回指定插件当前已注册进工具注册表的完整工具名。
func (a *App) pluginToolNamesFor(pluginName string) []string {
	if a.toolReg == nil {
		return nil
	}
	wantOwner, _, ok := plugins.SplitPluginToolName(plugins.PluginToolName(pluginName, "x"))
	if !ok {
		return nil
	}
	var names []string
	for _, spec := range a.toolReg.Specs(false) {
		if owner, _, ok := plugins.SplitPluginToolName(spec.Name); ok && owner == wantOwner {
			names = append(names, spec.Name)
		}
	}
	sort.Strings(names)
	return names
}

// PluginScopeLabel 把来源层级翻成中文。
func PluginScopeLabel(scope string) string {
	switch plugins.Scope(scope) {
	case plugins.ScopeWorkspace:
		return "工作区"
	case plugins.ScopeBuiltin:
		return "内置"
	default:
		return "用户"
	}
}
