package app

import (
	"strings"

	"jagent/internal/logx"
)

// 删除确认的目标类型：会话或项目。
const (
	ConfirmConversation = iota
	ConfirmProject
)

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
