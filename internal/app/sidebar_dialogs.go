package app

import (
	"strings"

	"jagent/internal/logx"
)

// 确认框的目标类型：会话、项目、归档会话、提供商、模型、MCP 服务器、
// 外挂语音引擎的删除与安装、需要二次同意的语音语言，以及插件卸载。
const (
	ConfirmConversation = iota
	ConfirmProject
	ConfirmArchivedConversation
	ConfirmProvider
	ConfirmModel
	ConfirmMCPServer
	ConfirmIMChannel
	ConfirmSherpa
	ConfirmSherpaRedownload
	ConfirmSherpaInstall
	ConfirmRemoteLocale
	ConfirmPlugin
)

// ConfirmDestructive 报告当前确认是不是删除类操作，视图据此决定按钮措辞与
// 配色：删除用危险色，其余（联网识别同意、下载或重新下载）用普通主按钮。
func (a *App) ConfirmDestructive() bool {
	switch a.ConfirmKind {
	case ConfirmSherpaRedownload, ConfirmSherpaInstall, ConfirmRemoteLocale:
		return false
	default:
		return true
	}
}

// BeginDeleteArchivedConversation 打开删除归档会话的确认弹框。
func (a *App) BeginDeleteArchivedConversation(conv ConversationSummary) {
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	a.ConfirmKind = ConfirmArchivedConversation
	a.ConfirmID = conv.ID
	a.ConfirmName = title
	a.ConfirmIndex = -1
	a.ConfirmOpen = true
}

// BeginDeleteProvider 打开删除当前提供商草稿的确认弹框；尚未保存的新提供商
// 也会问一次，确认后等于丢弃这份草稿。
func (a *App) BeginDeleteProvider() {
	if !a.ConfigEditing() {
		return
	}
	a.ConfirmKind = ConfirmProvider
	a.ConfirmID = ""
	a.ConfirmName = DisplayProviderName(a.ConfigDraft)
	a.ConfirmIndex = a.ConfigProvider
	a.ConfirmOpen = true
}

// BeginDeleteModel 打开删除当前模型草稿的确认弹框。
func (a *App) BeginDeleteModel() {
	if a.ConfigPage != ConfigPageModel {
		return
	}
	a.ConfirmKind = ConfirmModel
	a.ConfirmID = ""
	a.ConfirmName = DisplayModelName(a.ConfigDraftModel)
	a.ConfirmIndex = a.ConfigModel
	a.ConfirmOpen = true
}

// BeginDeleteMCPServer 打开删除 MCP 服务器的确认弹框。
func (a *App) BeginDeleteMCPServer(i int) {
	if i < 0 || i >= len(a.McpServers) {
		return
	}
	name := strings.TrimSpace(a.McpServers[i].Name)
	if name == "" {
		name = "未命名服务器"
	}
	a.ConfirmKind = ConfirmMCPServer
	a.ConfirmID = ""
	a.ConfirmName = name
	a.ConfirmIndex = i
	a.ConfirmOpen = true
}

// BeginInstallSherpa 打开首次下载的确认弹框：说明体积与下载来源，确认后
// 才开始联网下载。
func (a *App) BeginInstallSherpa() {
	a.ConfirmKind = ConfirmSherpaInstall
	a.ConfirmID = ""
	a.ConfirmName = ""
	a.ConfirmIndex = -1
	a.ConfirmOpen = true
}

// BeginRedownloadSherpa 打开重新下载的确认弹框：先删掉现有引擎与模型再下载。
func (a *App) BeginRedownloadSherpa() {
	a.ConfirmKind = ConfirmSherpaRedownload
	a.ConfirmID = ""
	a.ConfirmName = ""
	a.ConfirmIndex = -1
	a.ConfirmOpen = true
}

// ConfirmDelete 执行已经确认的操作；弹框本身由视图层关闭。
func (a *App) ConfirmDelete() {
	kind := a.ConfirmKind
	id := a.ConfirmID
	index := a.ConfirmIndex
	a.ConfirmOpen = false
	a.ConfirmIndex = -1
	switch kind {
	case ConfirmProject:
		a.DeleteProject(id)
	case ConfirmArchivedConversation, ConfirmConversation:
		a.DeleteConversation(id)
	case ConfirmProvider:
		a.RemoveProvider()
	case ConfirmModel:
		a.RemoveModel()
	case ConfirmMCPServer:
		a.RemoveMCPServer(index)
	case ConfirmPlugin:
		a.UninstallPlugin(id)
	case ConfirmIMChannel:
		a.DeleteIMChannel(index)
	case ConfirmSherpa:
		a.RemoveSherpa()
	case ConfirmSherpaRedownload:
		a.RemoveSherpa()
		a.InstallSherpa()
	case ConfirmSherpaInstall:
		a.InstallSherpa()
	case ConfirmRemoteLocale:
		// 用户已经同意联网识别，直接写入，不再问一次。
		a.applyVoiceLocale(id)
	}
}

// commitRename 把对话框里的标题写进数据库，并同步当前会话。
func (a *App) CommitRename() {
	id := a.RenameID
	title := strings.TrimSpace(a.RenameText)
	if a.ChatStore == nil || id == "" || title == "" {
		return
	}
	if err := a.ChatStore.RenameConversation(id, title); err != nil {
		a.setChatError(err)
		return
	}
	if a.Chat != nil && a.Chat.ID == id {
		a.Chat.Title = title
	}
	a.ProjectsDirty = true
	a.RenameOpen = false
	a.RenameID = ""
	a.RenameFocus = false
	logx.Noticef("chat", "renamed Conversation=%s", id)
}
