package app

// 这组测试补齐 agent.go、chat.go、chat_api.go、chat_store.go 与 usage_alias.go
// 的未覆盖分支。没有窗口时 onMain 直接在当前线程执行，因此这里不需要事件
// 循环；所有目录都是 t.TempDir()，协议层用 httptest，不访问网络。

import "testing"

// zzMoreChatApp 构造隔离应用：HOME 与工作区都是临时目录，退出时统一收尾。
func zzMoreChatApp(t *testing.T) *App {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := NewApp()
	a.SuggestNext = false
	a.HomeDir = home
	a.WorkspaceRoot = t.TempDir()
	a.LaunchRoot = a.WorkspaceRoot
	a.Files = nil
	a.Skills = nil
	a.Agents = nil
	t.Cleanup(a.Shutdown)
	return a
}

// zzMoreChatStore 打开一个内存会话库，测试结束关闭。
func zzMoreChatStore(t *testing.T) *ChatStore {
	t.Helper()
	store, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

// zzMoreChatStreaming 建一条会话与流式占位消息，并把回合序号置 1。
func zzMoreChatStreaming(t *testing.T, a *App) (*ChatMessage, *ChatMessage) {
	t.Helper()
	a.Chat = NewConversation()
	user := a.Chat.Add(ChatUser, "问", ChatDone)
	m := a.Chat.Add(ChatAssistant, "", ChatStreaming)
	a.ChatEpoch = 1
	return user, m
}

// zzMoreChatProvider 给应用配一个可发送的假提供商。
func zzMoreChatProvider(a *App) {
	a.Providers = []ProviderConfig{{
		Name:     "ZZ",
		ID:       "zz",
		Protocol: ProtocolOpenAIChat,
		APIKey:   "sk-zz",
		Models: []ModelConfig{{
			Name:    "ZZ Model",
			ID:      "zz-model",
			Context: 128000,
			Output:  4096,
		}},
	}}
	a.Model = 0
}

// zzMoreChatToolMessage 建一条带指定工具卡的流式助手消息。
func zzMoreChatToolMessage(t *testing.T, a *App, call *ToolCall) *ChatMessage {
	t.Helper()
	a.Chat = NewConversation()
	a.Chat.Add(ChatUser, "跑", ChatDone)
	m := a.Chat.Add(ChatAssistant, "", ChatStreaming)
	m.Parts = []ChatPart{{Kind: PartTool, Round: 0, Tool: call}}
	a.ChatEpoch = 1
	return m
}
