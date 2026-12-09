package root

import (
	"fmt"

	"jagent/internal/app"

	"github.com/egoist/mygo/ui"
)

// confirmDialog 是全局删除确认：会话、项目、归档会话、提供商、模型与
// MCP 服务器共用同一个弹框。默认按钮是取消，删除按钮为危险色；Escape
// 等于取消，点外部不会误关。
func confirmDialog(a *app.App, c *ui.Context) {
	if !a.ConfirmOpen {
		return
	}
	title, message := confirmCopy(a)
	choice := ui.AlertDialogWith(c, &a.ConfirmOpen, title, message,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "删除", Destructive: true},
	)
	if choice == 1 {
		a.ConfirmDelete()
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
	case app.ConfirmSherpa:
		return "删除语音引擎？", "「" + name + "」的引擎与模型约 200MB 会从磁盘删除，可以随时重新下载。"
	default:
		return "删除会话？", "「" + name + "」及其消息将被永久删除，此操作不可撤销。"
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
