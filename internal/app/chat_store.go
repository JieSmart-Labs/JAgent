package app

import (
	"jagent/internal/plugins"
	"jagent/internal/store"
)

// 会话数据库的实现与类型在 internal/store；这里保留短名给 app 与测试。
type (
	ChatStore           = store.Store
	ConversationSummary = store.Summary
)

// OpenChatStore 打开 path 处的会话数据库。
func OpenChatStore(path string) (*ChatStore, error) { return store.Open(path) }

// ChatDatabaseFile 返回会话数据库的默认路径。
func ChatDatabaseFile() string { return store.DatabaseFile() }

// 插件设置项的类型定义在 internal/plugins；这里留短名给视图用，避免 UI 直接
// import plugins 包（依赖方向只允许 app 引它）。
type SettingType = plugins.SettingType

// 设置项类型常量，供设置页按类型分支渲染控件。
const (
	SettingString = plugins.SettingString
	SettingBool   = plugins.SettingBool
	SettingInt    = plugins.SettingInt
	SettingPath   = plugins.SettingPath
	SettingModel  = plugins.SettingModel
)

// 插件设置入口的三个宿主位置，供界面包按位置查询入口而不直接 import plugins。
const (
	PluginEntrySettings = string(plugins.EntrySettings)
	PluginEntrySidebar  = string(plugins.EntrySidebar)
	PluginEntryTopRight = string(plugins.EntryTopRight)
)
