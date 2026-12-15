package app

import (
	"strings"

	"jagent/internal/config"
	"jagent/internal/logx"
)

// 插件代码执行的信任门槛：含 main + runtime 的插件在首次加载时问一次，拒绝
// 就降级为仅声明式组件。三条事实必须出现在确认框里（spec 第 9 节），因此文案
// 放在 app 层，由界面直接读取，不在视图里另写一份。

// PluginTrustMessage 返回信任确认框的说明文案。三条事实按 spec 第 9 节的
// 顺序：同权限运行、grants 只约束宿主通道、授予会话权限即读写全部会话。
func PluginTrustMessage(name, version string) string {
	return "「" + name + "」" + version + " 带有可执行内容（插件进程或 MCP 服务器）。运行之前请确认：\n\n" +
		"1. 插件进程与它声明的 MCP 服务器都以你的账号权限运行，能读写你能读写的任何文件，也能访问网络。宿主不做沙箱隔离。\n" +
		"2. 插件的 grants 只控制宿主提供的通道（读会话、发消息、系统通知）；没有声明就拿不到，声明了也要你同意。\n" +
		"3. 授予一个插件的会话权限，等于允许它读写你所有会话；插件也可以替你批准工具调用。\n\n" +
		"拒绝后，插件带来的技能、子代理照常可用，只有它的代码与 MCP 服务器不运行。"
}

// PluginTrustTitle 返回信任确认框的标题。只有 MCP 服务器、没有代码组件的插件
// 不该被说成「运行代码」，标题按实际内容分开写。
func PluginTrustTitle(name string, hasCode bool) string {
	if hasCode {
		return "运行「" + name + "」的代码？"
	}
	return "连接「" + name + "」的 MCP 服务器？"
}

// RequestPluginTrust 在启动或重扫后为待确认的插件打开信任弹框。UI 还没就绪
// （没有窗口）时不弹，等下一次界面帧再问。
func (a *App) RequestPluginTrust() {
	if a.Win == nil {
		return
	}
	a.advancePluginTrust()
}

// OfferPluginTrust 让设置页为一个指定插件直接打开信任弹框，不必等下一次
// 启动。插件没有可执行内容或已经信任过时什么也不做。
func (a *App) OfferPluginTrust(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	for i := range a.Plugins {
		if a.Plugins[i].Name != name {
			continue
		}
		if !a.pluginNeedsTrust(a.Plugins[i]) {
			return
		}
		a.TrustPlugin = name
		a.TrustOpen = true
		return
	}
}

// advancePluginTrust 找出下一个待确认插件并打开弹框；没有待确认的就关框。
func (a *App) advancePluginTrust() {
	p := a.PendingTrustPlugin()
	if p == nil {
		a.TrustOpen = false
		a.TrustPlugin = ""
		return
	}
	a.TrustPlugin = p.Name
	a.TrustOpen = true
}

// PluginTrustTarget 返回当前弹框对应的插件名、版本与是否有代码组件，供对话框
// 拼文案；没有待确认插件时都返回零值。
func (a *App) PluginTrustTarget() (name, version string, hasCode bool) {
	if a.TrustPlugin == "" {
		return "", "", false
	}
	for i := range a.Plugins {
		if a.Plugins[i].Name == a.TrustPlugin {
			return a.Plugins[i].Name, a.Plugins[i].Manifest.Version, a.Plugins[i].HasCode()
		}
	}
	return "", "", false
}

// ResolvePluginTrustChoice 记录用户对当前弹框里插件的选择并推进到下一个。
// allow 为真表示信任并立即起进程；否则降级为仅声明式组件。
func (a *App) ResolvePluginTrustChoice(allow bool) {
	name := a.TrustPlugin
	a.TrustOpen = false
	a.TrustPlugin = ""
	if name == "" {
		return
	}
	a.ResolvePluginTrust(name, allow)
	a.advancePluginTrust()
}

// DeclineAllPendingTrust 把当前发现结果里所有待确认插件一次拒绝掉。用在
// 用户明确「全部不运行」的场景（关设置页时不静默累积多个弹框）。
func (a *App) DeclineAllPendingTrust() {
	for {
		p := a.PendingTrustPlugin()
		if p == nil {
			break
		}
		a.ResolvePluginTrust(p.Name, false)
	}
	a.TrustOpen = false
	a.TrustPlugin = ""
}

// stopPluginProc 关掉一个插件的进程并从进程表摘除，随后刷新 hook 位图与
// 工具注册表。进程本来就没在跑时什么也不做。
//
// 信任被撤销、用户拒绝运行、插件被停用、插件被卸载四处共用它：这些动作都必须
// 让已经在跑的代码真正停下来，而不是只改记录。仅主线程调用（会改 PluginProcs）。
func (a *App) stopPluginProc(name string) {
	rt := a.pluginProc(name)
	if rt == nil {
		return
	}
	if err := rt.proc.Close(); err != nil {
		logx.Warnf("plugin", "%s close: %s", name, logx.SafeError(err))
	}
	kept := a.PluginProcs[:0]
	for _, item := range a.PluginProcs {
		if item.plugin.Name != name {
			kept = append(kept, item)
		}
	}
	if len(kept) == 0 {
		a.PluginProcs = nil
	} else {
		a.PluginProcs = kept
	}
	a.refreshPluginHookMask()
	a.refreshPluginTools()
	logx.Infof("plugin", "%s process stopped", name)
}

// RevokePluginTrust 撤销一个插件的运行许可并关掉它的进程，供设置页使用。
// 撤销写入拒绝列表，因此不会在下一次启动时重新询问。
func (a *App) RevokePluginTrust(name string) {
	key := pluginTrustKeyOfName(a, name)
	a.PluginTrust = removeKey(a.PluginTrust, key)
	a.PluginDeclined = appendUniqueKey(a.PluginDeclined, key)
	a.stopPluginProc(name)
	a.ReloadMCP()
	a.savePreferences()
	logx.Noticef("plugin", "revoked execution for %s", name)
}

// pluginTrustKeyOfName 按插件名找到它的信任键；插件不在发现结果里时退回
// 名字加 0.0.0，让撤销仍能清掉一条记录。
func pluginTrustKeyOfName(a *App, name string) string {
	for i := range a.Plugins {
		if a.Plugins[i].Name == name {
			return config.PluginTrustKey(a.Plugins[i].Name, a.Plugins[i].Manifest.Version)
		}
	}
	return config.PluginTrustKey(name, "")
}

// SetPluginDisabled 停用或启用一个插件。停用是整套不生效：技能、子代理、MCP
// 服务器、代码进程、hook 与插件工具都不会再加载，进程立即关掉；启用后重新
// 扫描并起进程。信任与授权记录保留，启用时不必重新授权。
//
// 停用时同时撤掉宿主通道授权：通道权限是「插件能读你的会话」，在停用期间
// 留着它没有意义，重新启用后第一次访问会再问一次。
func (a *App) SetPluginDisabled(name string, disabled bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if disabled {
		if !containsString(a.PluginDisabled, name) {
			a.PluginDisabled = append(a.PluginDisabled, name)
		}
	} else {
		a.PluginDisabled = removeKey(a.PluginDisabled, name)
	}
	// 先关进程，再做重扫：重扫时停用的插件已不可用，StartPlugins 会跳过它。
	if disabled {
		a.stopPluginProc(name)
		a.RevokePluginGrants(name)
		if a.SettingsPlugin == name {
			a.SettingsPlugin = ""
		}
		delete(a.PluginSettingsExpanded, name)
	}
	// 重扫走完整链路：技能、子代理、MCP、进程表一起对齐。
	a.LoadPlugins()
	a.LoadSkills()
	a.LoadAgentDefs()
	a.ReloadMCP()
	a.reconcilePluginProcs()
	a.savePreferences()
	if disabled {
		logx.Noticef("plugin", "disabled %s", name)
	} else {
		logx.Noticef("plugin", "enabled %s", name)
	}
}

// containsString 报告切片是否包含 target。
func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
