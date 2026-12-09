package app

import (
	"strings"

	"jagent/internal/logx"
)

// 删除确认的目标类型：会话、项目、归档会话、提供商、模型、MCP 服务器与
// 外挂语音引擎。
const (
	ConfirmConversation = iota
	ConfirmProject
	ConfirmArchivedConversation
	ConfirmProvider
	ConfirmModel
	ConfirmMCPServer
	ConfirmSherpa
)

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

// ConfirmDelete 执行已经确认的删除；弹框本身由视图层关闭。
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
	case ConfirmSherpa:
		a.RemoveSherpa()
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
