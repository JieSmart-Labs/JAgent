package root

import (
	"fmt"

	"jagent/internal/app"

	"github.com/egoist/mygo/ui"
)

// confirmDialog 是全局确认框：删除类操作与需要二次同意的语音操作共用它。
// 默认按钮是取消；删除标危险色，联网识别同意、下载与重新下载用普通主按钮。
// Escape 等于取消，点外部不会误关。
func confirmDialog(a *app.App, c *ui.Context) {
	if !a.ConfirmOpen {
		return
	}
	title, message := confirmCopy(a)
	destructive := a.ConfirmDestructive()
	confirm := ui.AlertButton{Label: confirmLabel(a)}
	if destructive {
		confirm.Destructive = true
	}
	choice := ui.AlertDialogWith(c, &a.ConfirmOpen, title, message,
		ui.AlertButton{Label: "取消"},
		confirm,
	)
	if choice == 1 {
		a.ConfirmDelete()
	}
}

// confirmLabel 返回确认按钮的措辞；删除类统一用「删除」，其余按动作命名。
func confirmLabel(a *app.App) string {
	switch a.ConfirmKind {
	case app.ConfirmRemoteLocale:
		return "仍然使用"
	case app.ConfirmSherpaRedownload, app.ConfirmSherpaInstall:
		return "下载"
	case app.ConfirmPlugin:
		return "卸载"
	default:
		return "删除"
	}
}

// confirmCopy 返回当前删除目标的标题与说明。
func confirmCopy(a *app.App) (string, string) {
	name := a.ConfirmName
	switch a.ConfirmKind {
	case app.ConfirmProject:
		return "删除项目？", "「" + name + "」及其全部会话会被永久删除；磁盘上的文件夹不会被删除。"
	case app.ConfirmArchivedConversation:
		return "删除会话？", "「" + name + "」及其消息将被永久删除，此操作不可撤销。"
	case app.ConfirmProvider:
		if a.ConfigNewProvider {
			return "删除提供商？", "「" + name + "」还没有保存，确认后不会写入配置。"
		}
		models := 0
		if a.ConfigEditing() {
			models = len(a.ConfigDraft.Models)
		} else if a.ConfirmIndex >= 0 && a.ConfirmIndex < len(a.Providers) {
			models = len(a.Providers[a.ConfirmIndex].Models)
		}
		return "删除提供商？", fmt.Sprintf(
			"「%s」及其 %d 个模型会从配置中移除，API Key 也会一并删除。此操作不可撤销。", name, models)
	case app.ConfirmModel:
		return "删除模型？", "「" + name + "」会从「" + app.DisplayProviderName(a.ConfigDraft) +
			"」的模型列表中移除。此操作不可撤销。"
	case app.ConfirmMCPServer:
		return "删除服务器？", "「" + name + "」会从配置中移除，模型将不再看到它提供的工具。此操作不可撤销。"
	case app.ConfirmPlugin:
		dir, scope, ok := a.PluginUninstallTarget(name)
		if !ok {
			return app.PluginUninstallTitle(), "「" + name + "」的插件目录会被移到废纸篓。"
		}
		return app.PluginUninstallTitle(), app.PluginUninstallMessage(name, dir, scope)
	case app.ConfirmIMChannel:
		return "删除通道？", "「" + name + "」会从配置中移除并断开连接，它的会话记录会留在侧栏。此操作不可撤销。"
	case app.ConfirmSherpa:
		return "删除语音引擎？", "「" + name + "」的引擎与模型约 200MB 会从磁盘删除，可以随时重新下载。"
	case app.ConfirmSherpaRedownload:
		return "重新下载语音引擎？", "会先删除现有的引擎与模型（约 392MB），再重新下载（约 211MB）。"
	case app.ConfirmSherpaInstall:
		return "下载语音引擎？", "引擎与中文模型合计约 200MB，安装后约 390MB，下载会访问 GitHub Release（配置了镜像时走镜像）。"
	case app.ConfirmRemoteLocale:
		return "「" + name + "」需要联网识别", "系统对本语言不支持本机识别，录音音频会发送给 Apple 完成转写。仍要使用这个语言吗？"
	default:
		return "删除会话？", "「" + name + "」及其消息将被永久删除，此操作不可撤销。"
	}
}

// trustPluginDialog 是插件可执行内容的信任确认框。默认按钮是「不运行」：
// 没被看着的时候不该有代码或 MCP 子进程跑起来。Escape 与点外部都按不运行
// 处理，与默认按钮一致。答完由 app 推进到下一个待确认插件。
//
// AlertDialogWith 在框还开着、尚未作答时返回 -1，它不是一个选择：若把它也
// 当成「不运行」，弹框会在画出的同一帧被关掉并记下拒绝，用户根本看不到
// 问题。只有点击（0/1）与 Escape（AlertDismissed）才是答案。
func trustPluginDialog(a *app.App, c *ui.Context) {
	if !a.TrustOpen {
		return
	}
	name, version, hasCode := a.PluginTrustTarget()
	if name == "" {
		a.ResolvePluginTrustChoice(false)
		return
	}
	choice := ui.AlertDialogWith(c, &a.TrustOpen, app.PluginTrustTitle(name, hasCode),
		app.PluginTrustMessage(name, version),
		ui.AlertButton{Label: "不运行"},
		ui.AlertButton{Label: "运行"},
	)
	switch choice {
	case 1:
		a.ResolvePluginTrustChoice(true)
	case 0, ui.AlertDismissed:
		a.ResolvePluginTrustChoice(false)
	}
}

// jatInstallDialog 是自动识别到 .jat 插件包时的安装确认框（来自双击打开、
// Dock 拖放、命令行启动或直接放进插件目录的 .jat 文件）。包校验失败时只给
// 「关闭」说明原因；有效包默认按钮为「取消」，用户确认后才解包安装。
func jatInstallDialog(a *app.App, c *ui.Context) {
	if !a.JatPromptOpen {
		return
	}
	if a.JatPromptErr != "" {
		choice := ui.AlertDialogWith(c, &a.JatPromptOpen, a.JatInstallTitle(), a.JatInstallMessage(),
			ui.AlertButton{Label: "关闭"},
		)
		if choice == 0 || choice == ui.AlertDismissed {
			a.ResolveJatInstall(false)
		}
		return
	}
	choice := ui.AlertDialogWith(c, &a.JatPromptOpen, a.JatInstallTitle(), a.JatInstallMessage(),
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: a.JatInstallConfirmLabel()},
	)
	switch choice {
	case 1:
		a.ResolveJatInstall(true)
	case 0, ui.AlertDismissed:
		a.ResolveJatInstall(false)
	}
}

// grantDialog 是插件宿主通道的授权确认框。默认按钮是「不允许」：没被看着
// 的时候不该有插件读到会话。Escape 与点外部都按不允许处理，与默认按钮一致。
// 文案由 app 层给出，按 spec 第 9 节写清 grants 只约束宿主通道。
//
// 与信任框同一个约束：-1 是「框还开着」，不是答案，必须忽略。
func grantDialog(a *app.App, c *ui.Context) {
	if !a.GrantOpen {
		return
	}
	plugin, grant := a.GrantPlugin, a.GrantName
	if plugin == "" || grant == "" {
		a.ResolvePluginGrantChoice(false)
		return
	}
	choice := ui.AlertDialogWith(c, &a.GrantOpen,
		app.PluginGrantTitle(plugin, grant), app.PluginGrantMessage(plugin, grant),
		ui.AlertButton{Label: "不允许"},
		ui.AlertButton{Label: "允许"},
	)
	switch choice {
	case 1:
		a.ResolvePluginGrantChoice(true)
	case 0, ui.AlertDismissed:
		a.ResolvePluginGrantChoice(false)
	}
}

// savePromptDialog 是在返回、切换提供商或关闭设置时遇到未保存输入弹出的
// 保存询问。默认按钮是保存，Escape 等于取消，「不保存」标为危险色。
func savePromptDialog(a *app.App, c *ui.Context) {
	if !a.ConfigPromptOpen {
		return
	}
	subject := app.DisplayProviderName(a.ConfigDraft)
	if a.ConfigPage == app.ConfigPageModel && a.ConfigModelDirty() {
		subject = app.DisplayModelName(a.ConfigDraftModel)
	}
	action := "直接返回会丢失这些修改。"
	third := "保存并返回"
	switch a.ConfigPromptPending {
	case app.ConfigPendingClose:
		action, third = "关闭设置会丢失这些修改。", "保存并关闭"
	case app.ConfigPendingSwitch:
		action, third = "切换提供商会丢失这些修改。", "保存并切换"
	case app.ConfigPendingNew:
		action, third = "新建提供商会丢失这些修改。", "保存并新建"
	}
	choice := ui.AlertDialogWith(c, &a.ConfigPromptOpen, "保存修改？",
		"「"+subject+"」有未保存的修改，"+action,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "不保存", Destructive: true},
		ui.AlertButton{Label: third},
	)
	switch choice {
	case 0:
		a.ResolveConfigPrompt(app.ConfigPromptCancel)
	case 1:
		a.ResolveConfigPrompt(app.ConfigPromptDiscard)
	case 2:
		a.ResolveConfigPrompt(app.ConfigPromptSave)
	case ui.AlertDismissed:
		// Escape 等于取消；清掉待办，把编辑页原样留在这里。
		a.ResolveConfigPrompt(app.ConfigPromptCancel)
	}
}
