package app

import (
	"jagent/internal/config"
	"jagent/internal/logx"
)

// 插件代码执行的信任门槛：含 main + runtime 的插件在首次加载时问一次，拒绝
// 就降级为仅声明式组件。三条事实必须出现在确认框里（spec 第 9 节），因此文案
// 放在 app 层，由界面直接读取，不在视图里另写一份。

// PluginTrustMessage 返回信任确认框的说明文案。三条事实按 spec 第 9 节的
// 顺序：同权限运行、grants 只约束宿主通道、授予会话权限即读写全部会话。
func PluginTrustMessage(name, version string) string {
	return "「" + name + "」" + version + " 带有可执行代码（进程）。运行之前请确认：\n\n" +
		"1. 插件进程以你的账号权限运行，能读写你能读写的任何文件，也能访问网络。宿主不做沙箱隔离。\n" +
		"2. 插件的 grants 只控制宿主提供的通道（读会话、发消息、系统通知）；没有声明就拿不到，声明了也要你同意。\n" +
		"3. 授予一个插件的会话权限，等于允许它读写你所有会话；插件也可以替你批准工具调用。\n\n" +
		"拒绝后，插件带来的技能、子代理与 MCP 服务器照常可用，只有它的代码不运行。"
}

// RequestPluginTrust 在启动或重扫后为待确认的插件打开信任弹框。UI 还没就绪
// （没有窗口）时不弹，等下一次界面帧再问。
func (a *App) RequestPluginTrust() {
	if a.Win == nil {
		return
	}
	a.advancePluginTrust()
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

// PluginTrustTarget 返回当前弹框对应的插件名与版本，供对话框拼文案；没有
// 待确认插件时返回空串。
func (a *App) PluginTrustTarget() (string, string) {
	if a.TrustPlugin == "" {
		return "", ""
	}
	for i := range a.Plugins {
		if a.Plugins[i].Name == a.TrustPlugin {
			return a.Plugins[i].Name, a.Plugins[i].Manifest.Version
		}
	}
	return "", ""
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

// RevokePluginTrust 撤销一个插件的运行许可并关掉它的进程，供设置页使用。
// 撤销写入拒绝列表，因此不会在下一次启动时重新询问。
func (a *App) RevokePluginTrust(name string) {
	key := pluginTrustKeyOfName(a, name)
	a.PluginTrust = removeKey(a.PluginTrust, key)
	a.PluginDeclined = appendUniqueKey(a.PluginDeclined, key)
	if rt := a.pluginProc(name); rt != nil {
		if err := rt.proc.Close(); err != nil {
			logx.Warnf("plugin", "%s close: %s", name, logx.SafeError(err))
		}
		kept := a.PluginProcs[:0]
		for _, item := range a.PluginProcs {
			if item.plugin.Name != name {
				kept = append(kept, item)
			}
		}
		a.PluginProcs = kept
		a.refreshPluginHookMask()
		a.syncPluginTools()
	}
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
