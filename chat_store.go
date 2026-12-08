package main

import "jagent/internal/store"

// 会话数据库的实现与类型在 internal/store；这里保留短名给 app 与测试。
type (
	chatStore           = store.Store
	conversationSummary = store.Summary
)

func openChatStore(path string) (*chatStore, error) { return store.Open(path) }
func chatDatabaseFile() string                      { return store.DatabaseFile() }
