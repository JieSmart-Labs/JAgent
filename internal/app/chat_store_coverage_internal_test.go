package app

// 这组测试补齐 chat.go 的收尾、编辑、持久化与载入分支，chat_api.go 的三
// 种协议流（httptest SSE），chat_store.go 的默认路径，以及用量归一化的
// 薄封装。全部使用临时 home、内存或临时文件数据库，不访问外网。

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// zzMoreChatSSEServer 起一个只回一次 SSE 的测试服务器，处理函数按协议
// 写好响应体。
func zzMoreChatSSEServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(handler))
	t.Cleanup(server.Close)
	return server
}

// zzMoreChatSSE 写出若干 SSE 事件；每个事件自带换行。
func zzMoreChatSSE(w http.ResponseWriter, events ...string) {
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	for _, event := range events {
		io.WriteString(w, event)
		if flusher != nil {
			flusher.Flush()
		}
	}
}

// zzMoreChatProtocolProvider 构造指向测试服务器的提供商与模型。
func zzMoreChatProtocolProvider(protocol, baseURL string) (ProviderConfig, ModelConfig) {
	return ProviderConfig{
		Name:     "ZZ",
		ID:       "zz",
		Protocol: protocol,
		BaseURL:  baseURL,
		APIKey:   "sk-zz",
	}, ModelConfig{
		Name:    "ZZ Model",
		ID:      "zz-model",
		Context: 128000,
		Output:  4096,
	}
}

// TestChatStartExchangeWithoutChat 检查没有会话时发送会新建一条，
// 并在没有提供商时以可见错误收尾。
func TestChatStartExchangeWithoutChat(t *testing.T) {
	a := zzMoreChatApp(t)
	a.Chat = nil
	a.Providers = nil
	a.startExchange("你好", nil, nil, nil)
	if a.Chat == nil || len(a.Chat.Messages) != 2 {
		t.Fatalf("messages = %+v", a.Chat)
	}
	reply := a.Chat.Messages[1]
	if reply.Status != ChatFailed || !strings.Contains(reply.Error, "没有可用的模型提供商") {
		t.Fatalf("reply = %+v", reply)
	}
	if a.Busy || a.Stopping {
		t.Fatalf("busy = %v stopping = %v", a.Busy, a.Stopping)
	}
	if a.Chat.Workspace != a.WorkspaceRoot {
		t.Fatalf("workspace = %q, want %q", a.Chat.Workspace, a.WorkspaceRoot)
	}
}

// TestChatEndStreamGuards 检查回合序号不符时不改动消息，空回复被
// 判为失败。
func TestChatEndStreamGuards(t *testing.T) {
	a := zzMoreChatApp(t)
	_, m := zzMoreChatStreaming(t, a)
	a.EndStream(a.ChatEpoch+1, m, nil)
	if m.Status != ChatStreaming {
		t.Fatalf("stale epoch changed status to %q", m.Status)
	}

	a.EndStream(a.ChatEpoch, m, nil)
	if m.Status != ChatFailed || m.Error != "模型没有返回内容" {
		t.Fatalf("empty reply = %v / %q", m.Status, m.Error)
	}
	if a.Busy || a.Stopping {
		t.Fatalf("busy flags left on")
	}
	if a.StreamMsg != nil || a.StreamCancel != nil {
		t.Fatal("stream handles not cleared")
	}
}

// TestChatEndStreamStopsInterruptedTool 检查停止时在途工具被结算，
// 聚合文本随之刷新。
func TestChatEndStreamStopsInterruptedTool(t *testing.T) {
	a := zzMoreChatApp(t)
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "bash", Arguments: "{}", Status: ToolRunning})
	m.Parts = append([]ChatPart{{Kind: PartText, Round: 0, Text: "半截"}}, m.Parts...)
	a.EndStream(a.ChatEpoch, m, context.Canceled)
	if m.Status != ChatStopped {
		t.Fatalf("status = %q", m.Status)
	}
	tool := m.ToolPart(0, 0)
	if tool == nil || tool.Status != ToolError || tool.Result != "已中断。" {
		t.Fatalf("tool = %+v", tool)
	}
	if m.Text != "半截" {
		t.Fatalf("aggregated text = %q", m.Text)
	}
}

// TestChatFailAssistantStaleEpoch 检查迟到的失败收尾不覆盖新回合。
func TestChatFailAssistantStaleEpoch(t *testing.T) {
	a := zzMoreChatApp(t)
	_, m := zzMoreChatStreaming(t, a)
	a.Busy = true
	a.failAssistant(a.ChatEpoch+1, m, "旧错误")
	if m.Status != ChatStreaming || a.Busy != true {
		t.Fatalf("stale failure applied: %v busy %v", m.Status, a.Busy)
	}
}

// TestChatStopStates 检查停止入口的四种状态：空闲、已在停止、没有
// 取消函数、正常取消。
func TestChatStopStates(t *testing.T) {
	a := zzMoreChatApp(t)
	a.Stop() // 空闲：什么都不做

	a.Busy, a.Stopping = true, true
	a.Stop()
	if !a.Stopping || !a.Busy {
		t.Fatal("stop while already stopping changed flags")
	}

	// 没有取消函数：直接复位。
	a.Busy, a.Stopping = true, false
	a.StreamCancel = nil
	a.Stop()
	if a.Busy || a.Stopping {
		t.Fatalf("stop without a cancel left busy=%v stopping=%v", a.Busy, a.Stopping)
	}

	// 有取消函数：置为停止并调用它。
	canceled := 0
	a.Busy, a.Stopping = true, false
	a.StreamCancel = func() { canceled++ }
	a.Stop()
	if !a.Stopping || canceled != 1 {
		t.Fatalf("stopping=%v canceled=%d", a.Stopping, canceled)
	}
}

// TestChatCancelStream 检查取消函数只调用一次并被清空。
func TestChatCancelStream(t *testing.T) {
	a := zzMoreChatApp(t)
	a.cancelStream() // nil 时安全

	canceled := 0
	a.StreamCancel = func() { canceled++ }
	a.cancelStream()
	if canceled != 1 || a.StreamCancel != nil {
		t.Fatalf("canceled=%d handle=%v", canceled, a.StreamCancel)
	}
	a.cancelStream()
	if canceled != 1 {
		t.Fatalf("second cancel fired: %d", canceled)
	}
}

// TestChatBeginEditGuards 检查忙碌、没有会话与助手消息都不能进入
// 编辑，取消编辑清空草稿并复位焦点。
func TestChatBeginEditGuards(t *testing.T) {
	a := zzMoreChatApp(t)
	user := a.Chat.Add(ChatUser, "原文", ChatDone)
	assistant := a.Chat.Add(ChatAssistant, "回答", ChatDone)

	a.Busy = true
	a.BeginEdit(user)
	if a.EditingKey != 0 {
		t.Fatal("busy edit accepted")
	}
	a.Busy = false

	a.Chat = nil
	a.BeginEdit(user)
	if a.EditingKey != 0 {
		t.Fatal("edit without a conversation accepted")
	}

	a.Chat = NewConversation()
	assistant = a.Chat.Add(ChatAssistant, "回答", ChatDone)
	a.BeginEdit(assistant)
	if a.EditingKey != 0 {
		t.Fatal("assistant message entered edit mode")
	}

	// 取消编辑：清空草稿与编辑标记。
	user = a.Chat.Add(ChatUser, "原文", ChatDone)
	a.BeginEdit(user)
	if a.EditingKey != user.Key {
		t.Fatalf("editing key = %d", a.EditingKey)
	}
	a.CancelEdit()
	if a.EditingKey != 0 {
		t.Fatalf("editing key after cancel = %d", a.EditingKey)
	}
	if got := a.Doc.Text().PlainText(); got != "" {
		t.Fatalf("draft after cancel = %q", got)
	}
	if !a.FocusComposer {
		t.Fatal("cancel did not ask for focus")
	}
	a.CancelEdit() // 已经不在编辑：忽略
}

// TestChatTruncateForEditMissing 检查编辑键找不到时不动会话，也不
// 自增回合。
func TestChatTruncateForEditMissing(t *testing.T) {
	a := zzMoreChatApp(t)
	a.Chat = NewConversation()
	a.Chat.Add(ChatUser, "留下", ChatDone)
	a.ChatEpoch = 3
	a.TruncateForEdit(999)
	if len(a.Chat.Messages) != 1 || a.ChatEpoch != 3 {
		t.Fatalf("messages=%d epoch=%d", len(a.Chat.Messages), a.ChatEpoch)
	}
}

// TestChatTruncateForEditStoreErrors 检查删除消息与保存摘要失败都
// 留在 ChatError 上，同时内存里的对话照常截断。
func TestChatTruncateForEditStoreErrors(t *testing.T) {
	a := zzMoreChatApp(t)
	store := zzMoreChatStore(t)
	a.ChatStore = store
	a.Chat = NewConversation()
	user := a.Chat.Add(ChatUser, "第一问", ChatDone)
	assistant := a.Chat.Add(ChatAssistant, "第一答", ChatDone)
	if err := store.AppendExchange(a.Chat, user, assistant); err != nil {
		t.Fatal(err)
	}
	a.Chat.Summary, a.Chat.SummaryAt = "摘要", user.ID
	if err := store.SaveSummary(a.Chat); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	a.TruncateForEdit(user.Key)
	if a.ChatError == "" {
		t.Fatal("closed store should surface ChatError")
	}
	if len(a.Chat.Messages) != 0 {
		t.Fatalf("messages not truncated: %+v", a.Chat.Messages)
	}
	if a.Chat.Summary != "" || a.Chat.SummaryAt != 0 {
		t.Fatalf("summary kept: %q at %d", a.Chat.Summary, a.Chat.SummaryAt)
	}
	if a.Diffs != nil {
		t.Fatalf("diffs not cleared: %+v", a.Diffs)
	}
}

// TestChatPersistErrorsAndRecovery 检查写入失败留下提示条，随后的
// 成功写入把它清掉。
func TestChatPersistErrorsAndRecovery(t *testing.T) {
	a := zzMoreChatApp(t)
	closed := zzMoreChatStore(t)
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	a.ChatStore = closed
	a.Chat = NewConversation()
	user := a.Chat.Add(ChatUser, "问", ChatDone)
	assistant := a.Chat.Add(ChatAssistant, "", ChatStreaming)
	user.ID, assistant.ID = 1, 2

	a.persistExchange(user, assistant)
	if a.ChatError == "" {
		t.Fatal("append failure left no ChatError")
	}
	first := a.ChatError
	a.persistExchange(user, assistant)
	if a.ChatError != first {
		t.Fatalf("duplicate error changed the banner: %q -> %q", first, a.ChatError)
	}

	a.persistMessage(assistant)
	if a.ChatError == "" {
		t.Fatal("update failure cleared the banner")
	}

	// 换成可用的存储后写入成功，提示条消失，行号写回并标记项目需要刷新。
	working := zzMoreChatStore(t)
	a.ChatStore = working
	a.Chat = NewConversation()
	user = a.Chat.Add(ChatUser, "再问", ChatDone)
	assistant = a.Chat.Add(ChatAssistant, "", ChatStreaming)
	a.ProjectsDirty = false
	a.persistExchange(user, assistant)
	if a.ChatError != "" {
		t.Fatalf("ChatError not cleared after recovery: %q", a.ChatError)
	}
	if user.ID == 0 || assistant.ID == 0 {
		t.Fatalf("ids not written back: %d %d", user.ID, assistant.ID)
	}
	if !a.ProjectsDirty {
		t.Fatal("appending an exchange should mark projects dirty")
	}
	a.persistMessage(assistant)
	if a.ChatError != "" {
		t.Fatalf("update on a working store failed: %q", a.ChatError)
	}
}

// TestChatPersistSkips 检查没有存储或行号为零时写入是空操作。
func TestChatPersistSkips(t *testing.T) {
	a := zzMoreChatApp(t)
	a.Chat = NewConversation()
	user := a.Chat.Add(ChatUser, "问", ChatDone)
	assistant := a.Chat.Add(ChatAssistant, "", ChatStreaming)
	a.ChatStore = nil
	a.persistExchange(user, assistant)
	a.persistMessage(assistant)
	a.ChatStore = zzMoreChatStore(t)
	a.persistMessage(assistant) // ID 仍为零
	if user.ID != 0 || assistant.ID != 0 {
		t.Fatalf("ids changed without a store: %d %d", user.ID, assistant.ID)
	}
}

// TestChatSetChatErrorNil 检查 nil 错误不会写提示条。
func TestChatSetChatErrorNil(t *testing.T) {
	a := zzMoreChatApp(t)
	a.setChatError(nil)
	if a.ChatError != "" {
		t.Fatalf("nil error set the banner: %q", a.ChatError)
	}
}

// TestChatLoadChatMissingDatabase 检查数据库打不开时退化为仅内存
// 模式，并留下提示。
func TestChatLoadChatMissingDatabase(t *testing.T) {
	a := zzMoreChatApp(t)
	path := ChatDatabaseFile()
	if path == "" {
		t.Fatal("database path is empty")
	}
	// 用目录占住数据库文件的位置，Open 会失败。
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	a.loadChat()
	if a.ChatStore != nil {
		t.Fatal("store opened over a directory")
	}
	if a.ChatError == "" {
		t.Fatal("open failure left no ChatError")
	}
}

// TestChatLoadChatStartsNewConversation 检查保存过的会话有消息时，启动仍
// 开一条空会话，只沿用它的工作区，不恢复正文与审批模式。
func TestChatLoadChatStartsNewConversation(t *testing.T) {
	a := zzMoreChatApp(t)
	path := ChatDatabaseFile()
	workspace := t.TempDir()
	store, err := OpenChatStore(path)
	if err != nil {
		t.Fatal(err)
	}
	conv := NewConversation()
	conv.Workspace = workspace
	conv.Permission = 99 // 旧会话的审批模式不影响新会话
	user := &ChatMessage{Key: 1, Role: ChatUser, Text: "恢复我", Status: ChatDone, CreatedAt: 1}
	assistant := &ChatMessage{Key: 2, Role: ChatAssistant, Text: "好", Status: ChatDone, CreatedAt: 2}
	if err := store.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	a.ChatError = "旧提示"
	a.loadChat()
	if a.ChatStore == nil {
		t.Fatal("store not opened")
	}
	if a.Chat == nil || a.Chat.ID == conv.ID {
		t.Fatalf("startup restored the old chat: %+v", a.Chat)
	}
	if a.Permission != PermissionAsk {
		t.Fatalf("permission = %d, want clamped ask", a.Permission)
	}
	// 聊天选项卡下的新会话有自己的沙箱，不沿用旧会话的目录。
	want := ChatWorkspace(a.Chat.ID)
	if a.Chat.Workspace != want || a.WorkspaceRoot != want {
		t.Fatalf("workspace = %q root = %q, want sandbox %q", a.Chat.Workspace, a.WorkspaceRoot, want)
	}
	if a.Chat.ProjectID != "" {
		t.Fatalf("new chat joined project %q", a.Chat.ProjectID)
	}
	if a.ChatError != "" {
		t.Fatalf("banner kept after load: %q", a.ChatError)
	}
	if len(a.Chat.Messages) != 0 {
		t.Fatalf("new chat carries messages: %+v", a.Chat.Messages)
	}
}

// TestChatLoadChatInheritsProject 检查没有保存位置的老用户沿用的最后
// 会话项目：新会话归到该项目，工作区切到项目根目录。
func TestChatLoadChatInheritsProject(t *testing.T) {
	a := zzMoreChatApp(t)
	path := ChatDatabaseFile()
	root := t.TempDir()
	store, err := OpenChatStore(path)
	if err != nil {
		t.Fatal(err)
	}
	project, err := store.CreateProject("Demo", root)
	if err != nil {
		t.Fatal(err)
	}
	conv := NewConversation()
	conv.Workspace = root
	conv.ProjectID = project.ID
	user := &ChatMessage{Key: 1, Role: ChatUser, Text: "问", Status: ChatDone, CreatedAt: 1}
	assistant := &ChatMessage{Key: 2, Role: ChatAssistant, Text: "答", Status: ChatDone, CreatedAt: 2}
	if err := store.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	// loadChat 里 NewChat 时选项卡还是聊天，会先落沙箱；先切到项目选项卡再
	// 开一条，验证启动继承的项目能带进新会话。
	a.loadChat()
	if a.ProjectsDirty {
		a.LoadProjects()
	}
	a.SelectSidebarTab(SidebarProject)
	a.NewChat()
	if a.Chat == nil || a.Chat.ProjectID != project.ID {
		t.Fatalf("project = %+v, want %q", a.Chat, project.ID)
	}
	if a.WorkspaceRoot != root || a.Chat.Workspace != root {
		t.Fatalf("workspace = %q root = %q", a.Chat.Workspace, a.WorkspaceRoot)
	}
	if len(a.Chat.Messages) != 0 {
		t.Fatalf("new chat carries messages: %+v", a.Chat.Messages)
	}
}

// TestChatLoadChatPrefersSavedWorkspace 检查偏好里保存过工作区时以它为
// 准，最新会话只用来恢复项目归属。
func TestChatLoadChatPrefersSavedWorkspace(t *testing.T) {
	a := zzMoreChatApp(t)
	path := ChatDatabaseFile()
	oldRoot := t.TempDir()
	store, err := OpenChatStore(path)
	if err != nil {
		t.Fatal(err)
	}
	conv := NewConversation()
	conv.Workspace = oldRoot
	user := &ChatMessage{Key: 1, Role: ChatUser, Text: "旧", Status: ChatDone, CreatedAt: 1}
	if err := store.AppendMessage(conv, user); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	saved := t.TempDir()
	a.SavedWorkspace, a.WorkspaceRoot = saved, saved
	a.loadChat()
	// 已保存的工作区留给项目会话；聊天会话落在自己的沙箱里。
	want := ChatWorkspace(a.Chat.ID)
	if a.Chat == nil || a.Chat.Workspace != want || a.WorkspaceRoot != want {
		t.Fatalf("chat workspace = %+v root %q, want sandbox %q", a.Chat, a.WorkspaceRoot, want)
	}
	if len(a.Chat.Messages) != 0 {
		t.Fatalf("new chat carries messages: %+v", a.Chat.Messages)
	}
}

// TestChatLoadChatUnavailableWorkspace 检查会话记录的文件夹不存在
// 时退回当前工作区，而不是把工具指到空目录。
func TestChatLoadChatUnavailableWorkspace(t *testing.T) {
	a := zzMoreChatApp(t)
	path := ChatDatabaseFile()
	store, err := OpenChatStore(path)
	if err != nil {
		t.Fatal(err)
	}
	conv := NewConversation()
	conv.Workspace = filepath.Join(t.TempDir(), "gone")
	user := &ChatMessage{Key: 1, Role: ChatUser, Text: "问", Status: ChatDone, CreatedAt: 1}
	assistant := &ChatMessage{Key: 2, Role: ChatAssistant, Text: "答", Status: ChatDone, CreatedAt: 2}
	if err := store.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	a.loadChat()
	if a.Chat == nil || a.Chat.Workspace != a.WorkspaceRoot {
		t.Fatalf("chat workspace = %+v root %q", a.Chat, a.WorkspaceRoot)
	}
}

// TestChatLoadChatNoSavedConversation 检查空库时也开一条新会话，并归到
// 当前工作区。
func TestChatLoadChatNoSavedConversation(t *testing.T) {
	a := zzMoreChatApp(t)
	if _, err := OpenChatStore(ChatDatabaseFile()); err != nil {
		t.Fatal(err)
	}
	before := NewConversation()
	before.Workspace = ""
	a.Chat = before
	a.loadChat()
	if a.ChatStore == nil || !a.ProjectsDirty {
		t.Fatalf("store=%v dirty=%v", a.ChatStore, a.ProjectsDirty)
	}
	if a.Chat == nil || a.Chat.ID == before.ID || a.Chat.Workspace != a.WorkspaceRoot {
		t.Fatalf("chat workspace = %+v", a.Chat)
	}

	// 没有内存会话时同样开一条，而不是留空。
	a.Chat = nil
	a.loadChat()
	if a.Chat == nil {
		t.Fatal("load left no conversation")
	}
	if a.Chat.Workspace != a.WorkspaceRoot {
		t.Fatalf("chat workspace = %+v root %q", a.Chat, a.WorkspaceRoot)
	}
}

// TestChatCloseChat 检查关闭会结算在跑的回复、关闭存储并清空句柄，
// 重复调用安全。
func TestChatCloseChat(t *testing.T) {
	a := zzMoreChatApp(t)
	store := zzMoreChatStore(t)
	a.ChatStore = store
	a.Chat = NewConversation()
	m := a.Chat.Add(ChatAssistant, "", ChatStreaming)
	a.StreamMsg = m
	canceled := 0
	a.StreamCancel = func() { canceled++ }
	epoch := a.ChatEpoch

	a.closeChat()
	if canceled != 1 || a.StreamMsg != nil {
		t.Fatalf("canceled=%d stream msg=%+v", canceled, a.StreamMsg)
	}
	if m.Status != ChatStopped {
		t.Fatalf("status = %q", m.Status)
	}
	if a.ChatStore != nil {
		t.Fatal("store handle kept")
	}
	if a.ChatEpoch <= epoch {
		t.Fatalf("epoch not advanced: %d -> %d", epoch, a.ChatEpoch)
	}
	a.closeChat() // 再关一次不 panic
}

// TestChatAttachmentsText 检查附件正文的拼装：跳过空片段、带上
// 文件名与行号、补换行、多个片段之间空一行。
func TestChatAttachmentsText(t *testing.T) {
	if got := attachmentMessage(nil); got != "" {
		t.Fatalf("empty attachments = %q", got)
	}
	if got := attachmentMessage([]Attachment{{Name: "a.go", Snippet: "x"}}); got != "" {
		t.Fatalf("snippet-only message = %q", got)
	}
	if got := attachmentMessage([]Attachment{{Name: "a.go"}, {Name: "b.md", Snippet: "y"}}); got != "（附件：a.go）" {
		t.Fatalf("names = %q", got)
	}

	one := appendAttachedSnippets("", []Attachment{{
		Name: "main.go", LineFrom: 3, LineTo: 4, Snippet: "package main",
	}})
	if !strings.Contains(one, "`main.go` 第 3–4 行：") || !strings.Contains(one, "```go\npackage main\n```") {
		t.Fatalf("single snippet = %q", one)
	}
	if strings.HasPrefix(one, "\n\n") {
		t.Fatalf("leading blank line: %q", one)
	}

	two := appendAttachedSnippets("看看这两段", []Attachment{
		{Name: "a.md", LineFrom: 1, LineTo: 1, Snippet: "# 标题\n"},
		{Name: "b.txt", LineFrom: 2, LineTo: 2, Snippet: "正文"},
	})
	if !strings.HasPrefix(two, "看看这两段\n\n") {
		t.Fatalf("prefix = %q", two)
	}
	if strings.Count(two, "\n\n") < 2 {
		t.Fatalf("snippets not separated: %q", two)
	}
	if !strings.Contains(two, "```md\n# 标题\n```") {
		t.Fatalf("markdown fence = %q", two)
	}
	if !strings.Contains(two, "```txt\n正文\n```") {
		t.Fatalf("txt fence = %q", two)
	}
}

// TestChatDatabaseFile 检查默认数据库路径落在 home 的 .jagent 下。
func TestChatDatabaseFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := ChatDatabaseFile(); got != filepath.Join(home, ".jagent", "conversations.db") {
		t.Fatalf("ChatDatabaseFile() = %q", got)
	}
}

// TestChatUsageAliases 检查两套协议的用量归一化薄封装。
func TestChatUsageAliases(t *testing.T) {
	openai := usageFromOpenAI(100, 40, 7)
	if openai.InputTokens != 60 || openai.CacheReadTokens != 40 || openai.OutputTokens != 7 {
		t.Fatalf("openai = %+v", openai)
	}
	// 命中数超过输入时夹回，不出现负输入。
	if clamped := usageFromOpenAI(10, 50, 0); clamped.InputTokens != 0 || clamped.CacheReadTokens != 10 {
		t.Fatalf("clamped = %+v", clamped)
	}
	if negative := usageFromOpenAI(10, -5, 0); negative.CacheReadTokens != 0 {
		t.Fatalf("negative cache = %+v", negative)
	}
	anthropic := usageFromAnthropic(8, 2, 3, 9)
	if anthropic.InputTokens != 8 || anthropic.CacheReadTokens != 2 || anthropic.CacheWriteTokens != 3 || anthropic.OutputTokens != 9 {
		t.Fatalf("anthropic = %+v", anthropic)
	}
}

// TestChatToolArgumentsEmpty 检查空参数写成 {}。
func TestChatToolArgumentsEmpty(t *testing.T) {
	if got := ToolArguments(&ToolCall{}); got != "{}" {
		t.Fatalf("empty arguments = %q", got)
	}
	if got := ToolArguments(&ToolCall{Arguments: "  "}); got != "{}" {
		t.Fatalf("blank arguments = %q", got)
	}
	if got := ToolArguments(&ToolCall{Arguments: `{"a":1}`}); got != `{"a":1}` {
		t.Fatalf("arguments = %q", got)
	}
}

// TestChatStreamProviderOpenAIChat 用 httptest 的 SSE 驱动 Chat
// Completions 协议，检查文本、思考、工具与用量都从薄封装透传出来。
func TestChatStreamProviderOpenAIChat(t *testing.T) {
	server := zzMoreChatSSEServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		zzMoreChatSSE(w,
			"data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"想\"}}]}\n\n",
			"data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n",
			"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"function\":{\"name\":\"bash\",\"arguments\":\"{}\"}}]}}]}\n\n",
			"data: {\"usage\":{\"prompt_tokens\":30,\"completion_tokens\":5,\"prompt_tokens_details\":{\"cached_tokens\":10}}}\n\n",
			"data: [DONE]\n\n",
		)
	})
	provider, model := zzMoreChatProtocolProvider(ProtocolOpenAIChat, server.URL)
	sink := &zzMoreChatSink{}
	err := StreamProvider(context.Background(), StreamRequest{
		Provider: provider,
		Model:    model,
		History:  []ChatMessage{{Role: ChatUser, Text: "问"}},
	}, sink.emit)
	if err != nil {
		t.Fatal(err)
	}
	zzMoreChatAssertStream(t, sink, "你好", "想")
}

// TestChatStreamProviderResponses 用 httptest 驱动 Responses 协议：
// 文本、推理摘要、函数调用开始与参数、用量。
func TestChatStreamProviderResponses(t *testing.T) {
	server := zzMoreChatSSEServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			t.Errorf("path = %q", r.URL.Path)
		}
		zzMoreChatSSE(w,
			"event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"回答\"}\n\n",
			"event: response.reasoning_summary_text.delta\ndata: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"分析\"}\n\n",
			"event: response.output_item.added\ndata: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"function_call\",\"id\":\"item-1\",\"call_id\":\"call-1\",\"name\":\"bash\"}}\n\n",
			"event: response.function_call_arguments.delta\ndata: {\"type\":\"response.function_call_arguments.delta\",\"output_index\":0,\"delta\":\"{}\"}\n\n",
			"event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"output_index\":1,\"item\":{\"type\":\"reasoning\",\"id\":\"rs-1\"}}\n\n",
			"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":20,\"output_tokens\":4,\"input_tokens_details\":{\"cached_tokens\":5}}}}\n\n",
		)
	})
	provider, model := zzMoreChatProtocolProvider(ProtocolOpenAIResponses, server.URL)
	sink := &zzMoreChatSink{}
	err := StreamProvider(context.Background(), StreamRequest{
		Provider: provider,
		Model:    model,
		System:   "系统提示",
		History:  []ChatMessage{{Role: ChatUser, Text: "问"}},
	}, sink.emit)
	if err != nil {
		t.Fatal(err)
	}
	zzMoreChatAssertStream(t, sink, "回答", "分析")
	if len(sink.raw) == 0 {
		t.Fatal("reasoning item was not passed through")
	}
	if got := sink.usage; got.InputTokens != 15 || got.CacheReadTokens != 5 || got.OutputTokens != 4 {
		t.Fatalf("usage = %+v", got)
	}
}

// TestChatStreamProviderAnthropic 用 httptest 驱动 Messages 协议：
// 思考、签名、文本、工具调用与用量。
func TestChatStreamProviderAnthropic(t *testing.T) {
	server := zzMoreChatSSEServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/messages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		zzMoreChatSSE(w,
			"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":11,\"cache_read_input_tokens\":3,\"cache_creation_input_tokens\":2}}}\n\n",
			"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\"}}\n\n",
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"推理\"}}\n\n",
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"sig\"}}\n\n",
			"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"text\"}}\n\n",
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"答复\"}}\n\n",
			"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":2,\"content_block\":{\"type\":\"tool_use\",\"id\":\"tool-1\",\"name\":\"bash\"}}\n\n",
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":2,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{}\"}}\n\n",
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":6}}\n\n",
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		)
	})
	provider, model := zzMoreChatProtocolProvider(ProtocolAnthropicMessages, server.URL)
	sink := &zzMoreChatSink{}
	err := StreamProvider(context.Background(), StreamRequest{
		Provider: provider,
		Model:    model,
		History:  []ChatMessage{{Role: ChatUser, Text: "问"}},
	}, sink.emit)
	if err != nil {
		t.Fatal(err)
	}
	zzMoreChatAssertStream(t, sink, "答复", "推理")
	if sink.signature.String() != "sig" {
		t.Fatalf("signature = %q", sink.signature.String())
	}
	if got := sink.usage; got.InputTokens != 11 || got.CacheReadTokens != 3 || got.CacheWriteTokens != 2 || got.OutputTokens != 6 {
		t.Fatalf("usage = %+v", got)
	}
}

// zzMoreChatSink 收集一次流的事件。
type zzMoreChatSink struct {
	text      strings.Builder
	thinking  strings.Builder
	signature strings.Builder
	starts    []StreamEvent
	args      string
	raw       [][]byte
	usage     UsageInfo
}

func (s *zzMoreChatSink) emit(ev StreamEvent) {
	switch ev.Kind {
	case StreamText:
		s.text.WriteString(ev.Text)
	case StreamThinking:
		s.thinking.WriteString(ev.Text)
	case StreamSignature:
		s.signature.WriteString(ev.Text)
	case StreamToolStart:
		s.starts = append(s.starts, ev)
	case StreamToolArguments:
		s.args += ev.Text
	case StreamRawItem:
		s.raw = append(s.raw, append([]byte(nil), ev.Raw...))
	case StreamUsage:
		s.usage = s.usage.Add(ev.Usage)
	}
}

// zzMoreChatAssertStream 检查正文与思考文本，以及至少一次工具开始与参数。
func zzMoreChatAssertStream(t *testing.T, sink *zzMoreChatSink, text, thinking string) {
	t.Helper()
	if got := sink.text.String(); got != text {
		t.Fatalf("text = %q, want %q", got, text)
	}
	if got := sink.thinking.String(); got != thinking {
		t.Fatalf("thinking = %q, want %q", got, thinking)
	}
	if len(sink.starts) == 0 {
		t.Fatal("no tool call started")
	}
	if sink.args != "{}" {
		t.Fatalf("tool arguments = %q", sink.args)
	}
}

// TestChatStreamProviderError 检查协议层把上游错误原样带回。
func TestChatStreamProviderError(t *testing.T) {
	server := zzMoreChatSSEServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":{"message":"额度不足"}}`)
	})
	provider, model := zzMoreChatProtocolProvider(ProtocolOpenAIChat, server.URL)
	err := StreamProvider(context.Background(), StreamRequest{
		Provider: provider,
		Model:    model,
		History:  []ChatMessage{{Role: ChatUser, Text: "问"}},
	}, func(StreamEvent) {})
	if err == nil || !strings.Contains(err.Error(), "额度不足") {
		t.Fatalf("error = %v", err)
	}
}

// TestChatStreamProviderCanceled 检查取消上下文时流以取消错误结束。
func TestChatStreamProviderCanceled(t *testing.T) {
	server := zzMoreChatSSEServer(t, func(w http.ResponseWriter, r *http.Request) {
		zzMoreChatSSE(w, "data: {\"choices\":[{\"delta\":{\"content\":\"慢\"}}]}\n\n")
	})
	provider, model := zzMoreChatProtocolProvider(ProtocolOpenAIChat, server.URL)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := StreamProvider(ctx, StreamRequest{
		Provider: provider,
		Model:    model,
		History:  []ChatMessage{{Role: ChatUser, Text: "问"}},
	}, func(StreamEvent) {})
	if err == nil {
		t.Fatal("canceled stream reported success")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

// TestChatStartExchangeReplacesEdit 检查编辑态发送会先截断被编辑
// 消息之后的内容，并收起旧回合的展开状态。
func TestChatStartExchangeReplacesEdit(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	a.Chat = NewConversation()
	user := a.Chat.Add(ChatUser, "旧问题", ChatDone)
	old := a.Chat.Add(ChatAssistant, "旧回答", ChatDone)
	old.SetWorkOpen(0, true)
	old.SetThinkingOpen(0, true)
	a.EditingKey = user.Key
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		emit(StreamEvent{Kind: StreamText, Text: "新回答"})
		return nil
	}

	a.startExchange("新问题", nil, nil, nil)

	if a.EditingKey != 0 {
		t.Fatalf("editing key survived the send: %d", a.EditingKey)
	}
	if len(a.Chat.Messages) != 2 {
		t.Fatalf("messages = %d", len(a.Chat.Messages))
	}
	if got := a.Chat.Messages[0].Text; got != "新问题" {
		t.Fatalf("first message = %q", got)
	}
	if got := a.Chat.Messages[1].Text; got != "新回答" {
		t.Fatalf("reply = %q", got)
	}
}

// TestChatEndStreamCancelsHandle 检查收尾时先取消并清空流句柄，
// 最终错误文本原样保留。
func TestChatEndStreamCancelsHandle(t *testing.T) {
	a := zzMoreChatApp(t)
	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "bash", Status: ToolRunning})
	canceled := 0
	a.StreamCancel = func() { canceled++ }
	a.Busy, a.Stopping = true, true

	a.EndStream(a.ChatEpoch, m, errors.New("连接被重置"))
	if canceled != 1 || a.StreamCancel != nil {
		t.Fatalf("canceled=%d handle=%v", canceled, a.StreamCancel)
	}
	if m.Status != ChatFailed || m.Error != "连接被重置" {
		t.Fatalf("status = %q error = %q", m.Status, m.Error)
	}
	if a.Busy || a.Stopping {
		t.Fatal("busy flags left on")
	}
}

// TestChatEndStreamTimeout 检查超时错误映射成“请求超时”。
func TestChatEndStreamTimeout(t *testing.T) {
	a := zzMoreChatApp(t)
	_, m := zzMoreChatStreaming(t, a)
	a.EndStream(a.ChatEpoch, m, context.DeadlineExceeded)
	if m.Status != ChatFailed || m.Error != "请求超时" {
		t.Fatalf("status = %q error = %q", m.Status, m.Error)
	}
}

// TestChatCopyText 检查剪贴板为空时安全，非空时收到文本。
func TestChatCopyText(t *testing.T) {
	a := zzMoreChatApp(t)
	a.Clipboard = nil
	a.CopyText("忽略")

	var copied string
	a.Clipboard = func(text string) { copied = text }
	a.CopyText("复制我")
	if copied != "复制我" {
		t.Fatalf("clipboard = %q", copied)
	}
}

// TestChatLoadChatEmptyWorkspace 检查最后一条会话没有记录文件夹时，新
// 会话仍归到当前工作区。
func TestChatLoadChatEmptyWorkspace(t *testing.T) {
	a := zzMoreChatApp(t)
	store, err := OpenChatStore(ChatDatabaseFile())
	if err != nil {
		t.Fatal(err)
	}
	conv := NewConversation()
	user := &ChatMessage{Key: 1, Role: ChatUser, Text: "问", Status: ChatDone, CreatedAt: 1}
	assistant := &ChatMessage{Key: 2, Role: ChatAssistant, Text: "答", Status: ChatDone, CreatedAt: 2}
	if err := store.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	a.loadChat()
	if a.Chat == nil || a.Chat.ID == conv.ID {
		t.Fatalf("startup restored the old chat: %+v", a.Chat)
	}
	if a.Chat.Workspace != a.WorkspaceRoot {
		t.Fatalf("chat workspace = %+v, want %q", a.Chat, a.WorkspaceRoot)
	}
}

// TestChatStartExchangeClosesOldWork 检查发送时旧助手消息的展开状态
// 被收起，新回复仍是流式占位。
func TestChatStartExchangeClosesOldWork(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	a.Chat = NewConversation()
	old := a.Chat.Add(ChatAssistant, "旧回答", ChatDone)
	old.SetWorkOpen(0, true)
	old.SetThinkingOpen(0, true)
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		emit(StreamEvent{Kind: StreamText, Text: "新回答"})
		return nil
	}

	a.startExchange("新问题", nil, nil, nil)

	if len(old.WorkOpen) != 0 || len(old.ThinkingOpen) != 0 {
		t.Fatalf("old work stayed open: %+v / %+v", old.WorkOpen, old.ThinkingOpen)
	}
	if len(a.Chat.Messages) != 3 {
		t.Fatalf("messages = %d", len(a.Chat.Messages))
	}
	if reply := a.Chat.Messages[2]; reply.Text != "新回答" || reply.Status != ChatDone {
		t.Fatalf("reply = %+v", reply)
	}
}

// TestChatCloneAndSummaryHistory 检查深拷贝不共享视图状态，以及
// 带摘要的历史会打印分支但不改变内容。
func TestChatCloneAndSummaryHistory(t *testing.T) {
	original := &ChatMessage{
		Key:          1,
		Role:         ChatAssistant,
		Text:         "回答",
		Parts:        []ChatPart{{Kind: PartTool, Round: 0, Tool: &ToolCall{Name: "bash", Annotations: map[string]bool{"a": true}}}},
		WorkOpen:     map[int]bool{0: true},
		ThinkingOpen: map[int]bool{0: true},
	}
	clone := chatCloneMessage(original)
	if clone.Parts[0].Tool == original.Parts[0].Tool {
		t.Fatal("tool pointer shared between the clone and the original")
	}
	if len(clone.WorkOpen) != 0 || len(clone.ThinkingOpen) != 0 {
		t.Fatalf("view state copied: %+v", clone)
	}
	clone.Parts[0].Tool.Annotations["b"] = true
	if original.Parts[0].Tool.Annotations["b"] {
		t.Fatal("annotations map shared")
	}

	a := zzMoreChatApp(t)
	a.Chat = NewConversation()
	user := a.Chat.Add(ChatUser, "问", ChatDone)
	reply := a.Chat.Add(ChatAssistant, "答", ChatDone)
	// 摘要覆盖到被压缩的那条消息：它的行号必须非零才会被替换。
	user.ID = 1
	reply.ID = 2
	a.Chat.Summary, a.Chat.SummaryAt = "之前聊过", user.ID
	history := a.RequestHistory(nil)
	// 摘要替换了被覆盖的用户回合，只剩摘要与尚未覆盖的助手回复。
	if len(history) != 2 {
		t.Fatalf("history = %+v", history)
	}
	if !strings.Contains(history[0].Text, "之前聊过") {
		t.Fatalf("summary not first: %+v", history[0])
	}
	if history[1].Text != "答" || reply.Role != ChatAssistant {
		t.Fatalf("history reply = %+v", history[1])
	}
}

// TestChatAppendSnippetsSkipsEmpty 检查没有正文的附件在拼接时被跳过，
// 不会留下孤立的分隔行。
func TestChatAppendSnippetsSkipsEmpty(t *testing.T) {
	got := appendAttachedSnippets("正文", []Attachment{
		{Name: "whole.go"},
		{Name: "part.go", LineFrom: 2, LineTo: 3, Snippet: "x := 1"},
	})
	if !strings.Contains(got, "part.go") || strings.Contains(got, "whole.go") {
		t.Fatalf("snippets = %q", got)
	}
	if strings.Contains(got, "\n\n\n\n") {
		t.Fatalf("orphan separators: %q", got)
	}
}

// TestChatConversationUsage 检查会话用量汇总对空会话返回零值。
func TestChatConversationUsage(t *testing.T) {
	if got := ConversationUsage(nil); got != (UsageInfo{}) {
		t.Fatalf("nil conversation usage = %+v", got)
	}
	conv := NewConversation()
	m := conv.Add(ChatAssistant, "答", ChatDone)
	m.Usage = UsageInfo{InputTokens: 5, OutputTokens: 2}
	if got := ConversationUsage(conv); got.InputTokens != 5 || got.OutputTokens != 2 {
		t.Fatalf("usage = %+v", got)
	}
}
