package app

import "jagent/internal/store"

// 会话数据库的实现与类型在 internal/store；这里保留短名给 app 与测试。
type (
	ChatStore           = store.Store
	ConversationSummary = store.Summary
)

// OpenChatStore 打开 path 处的会话数据库。
func OpenChatStore(path string) (*ChatStore, error) { return store.Open(path) }

// ChatDatabaseFile 返回会话数据库的默认路径。
func ChatDatabaseFile() string { return store.DatabaseFile() }
