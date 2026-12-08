package app

import (
	"jagent/internal/logx"
)

// loadArchivedConversations 读取已归档会话，供设置的「归档」分区。
func (a *App) LoadArchivedConversations() {
	a.ArchivedDirty = false
	if a.ChatStore == nil {
		a.ArchivedConversations = nil
		return
	}
	list, err := a.ChatStore.ListArchivedConversations()
	if err != nil {
		a.setChatError(err)
		a.ArchivedConversations = nil
		return
	}
	a.ArchivedConversations = list
}

// restoreConversation 把会话移出归档，让它回到「对话」或项目树。
func (a *App) RestoreConversation(id string) {
	if a.ChatStore == nil || id == "" {
		return
	}
	if err := a.ChatStore.SetConversationArchived(id, false); err != nil {
		a.setChatError(err)
		return
	}
	a.ArchivedDirty = true
	a.ProjectsDirty = true
	logx.Noticef("chat", "restored Conversation=%s", id)
}
