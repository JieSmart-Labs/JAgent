package app_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *ChatStore {
	t.Helper()
	store, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

// storeMessage makes a message with the fields the store writes.
func storeMessage(key int, role ChatRole, text string, status ChatStatus) *ChatMessage {
	return &ChatMessage{
		Key:       key,
		Role:      role,
		Text:      text,
		Status:    status,
		CreatedAt: time.Now().UnixMilli(),
	}
}

func TestChatStoreFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix file modes")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "conversations.db")
	store, err := OpenChatStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("database mode %o", got)
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("directory mode %o", got)
	}
}

func TestChatStoreRoundTrip(t *testing.T) {
	store := openTestStore(t)
	conv := NewConversation()
	user := storeMessage(1, chatUser, "你好 世界", chatDone)
	reply := storeMessage(2, chatAssistant, "", chatStreaming)

	if err := store.AppendExchange(conv, user, reply); err != nil {
		t.Fatal(err)
	}
	if user.ID == 0 || reply.ID == 0 {
		t.Fatalf("ids %d %d", user.ID, reply.ID)
	}

	reply.Thinking = "先想一想。"
	reply.Text = "你好，有什么可以帮你？"
	reply.Status = chatDone
	reply.Usage = UsageInfo{InputTokens: 100, OutputTokens: 20, CacheReadTokens: 60, CacheWriteTokens: 10}
	if err := store.UpdateMessage(conv.ID, reply); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil {
		t.Fatal("no Conversation")
	}
	if loaded.ID != conv.ID {
		t.Fatalf("id %q, want %q", loaded.ID, conv.ID)
	}
	if loaded.Title != "你好 世界" {
		t.Fatalf("title %q", loaded.Title)
	}
	if len(loaded.Messages) != 2 {
		t.Fatalf("messages %d", len(loaded.Messages))
	}
	got := loaded.Messages[1]
	if got.Role != chatAssistant || got.Text != "你好，有什么可以帮你？" {
		t.Fatalf("reply %+v", got)
	}
	if got.Thinking != "先想一想。" || got.Status != chatDone {
		t.Fatalf("reply thinking %q status %q", got.Thinking, got.Status)
	}
	if got.Usage != reply.Usage {
		t.Fatalf("reply usage %+v, want %+v", got.Usage, reply.Usage)
	}
	if !got.ThinkingOpen {
		t.Fatal("latest thinking did not open on load")
	}
	if loaded.Messages[0].ThinkingOpen {
		t.Fatal("user message has a thinking fold")
	}
}

func TestChatStoreInterrupted(t *testing.T) {
	store := openTestStore(t)
	conv := NewConversation()
	user := storeMessage(1, chatUser, "你好", chatDone)
	reply := storeMessage(2, chatAssistant, "半截回复", chatStreaming)
	if err := store.AppendExchange(conv, user, reply); err != nil {
		t.Fatal(err)
	}

	first, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if first.Messages[1].Status != chatStopped {
		t.Fatalf("status %q", first.Messages[1].Status)
	}
	if first.Messages[1].Text != "半截回复" {
		t.Fatalf("text %q", first.Messages[1].Text)
	}

	// The database was repaired too.
	second, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if second.Messages[1].Status != chatStopped {
		t.Fatalf("stored status %q", second.Messages[1].Status)
	}
}

func TestChatStoreDeleteFrom(t *testing.T) {
	store := openTestStore(t)
	conv := NewConversation()
	user1 := storeMessage(1, chatUser, "第一问", chatDone)
	reply1 := storeMessage(2, chatAssistant, "第一答", chatDone)
	if err := store.AppendExchange(conv, user1, reply1); err != nil {
		t.Fatal(err)
	}
	user2 := storeMessage(3, chatUser, "第二问", chatDone)
	reply2 := storeMessage(4, chatAssistant, "第二答", chatDone)
	if err := store.AppendExchange(conv, user2, reply2); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteFrom(conv.ID, user2.ID); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Messages) != 2 {
		t.Fatalf("messages %d", len(loaded.Messages))
	}
	if loaded.Messages[0].Text != "第一问" || loaded.Messages[1].Text != "第一答" {
		t.Fatalf("messages %+v", loaded.Messages)
	}
}

func TestChatStoreLatestConversation(t *testing.T) {
	store := openTestStore(t)
	first := NewConversation()
	if err := store.AppendExchange(first,
		storeMessage(1, chatUser, "旧的", chatDone),
		storeMessage(2, chatAssistant, "旧的回复", chatDone)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	second := NewConversation()
	if err := store.AppendExchange(second,
		storeMessage(1, chatUser, "新的", chatDone),
		storeMessage(2, chatAssistant, "新的回复", chatDone)); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil || loaded.ID != second.ID {
		t.Fatalf("loaded %+v, want %q", loaded, second.ID)
	}
}

// TestChatStorePartsRoundTrip checks a tool turn survives the database with
// its structure, and that a local command note reads back as one.
func TestChatStorePartsRoundTrip(t *testing.T) {
	store := openTestStore(t)
	conv := NewConversation()
	user := storeMessage(1, chatUser, "读文件", chatDone)
	assistant := storeMessage(2, chatAssistant, "", chatStreaming)
	assistant.Parts = []ChatPart{
		{Kind: partThinking, Round: 0, Text: "先读", Signature: "sig"},
		{Kind: partText, Round: 0, Text: "我读一下。"},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "call_1", Name: "read_file", Arguments: `{"path":"a.txt"}`,
			Result: "内容", Status: toolDone,
		}},
		{Kind: partText, Round: 1, Text: "读完了。"},
	}
	if err := store.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
	assistant.Text, assistant.Thinking = "我读一下。读完了。", "先读"
	assistant.Status = chatDone
	if err := store.UpdateMessage(conv.ID, assistant); err != nil {
		t.Fatal(err)
	}
	note := storeMessage(3, chatLocal, "## 帮助", chatDone)
	if err := store.AppendMessage(conv, note); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Messages) != 3 {
		t.Fatalf("messages %d", len(loaded.Messages))
	}
	reply := loaded.Messages[1]
	if reply.Text != "我读一下。读完了。" || reply.Thinking != "先读" {
		t.Fatalf("aggregates text %q thinking %q", reply.Text, reply.Thinking)
	}
	if len(reply.Parts) != 4 {
		t.Fatalf("parts %+v", reply.Parts)
	}
	tool := reply.ToolPart(0, 0)
	if tool == nil || tool.Result != "内容" || tool.Name != "read_file" {
		t.Fatalf("tool %+v", tool)
	}
	if reply.Parts[0].Signature != "sig" {
		t.Fatalf("signature %q", reply.Parts[0].Signature)
	}
	if loaded.Messages[2].Role != chatLocal || loaded.Messages[2].Text != "## 帮助" {
		t.Fatalf("local message %+v", loaded.Messages[2])
	}
}

func TestChatStoreSummaryRoundTrip(t *testing.T) {
	store := openTestStore(t)
	conv := NewConversation()
	user := storeMessage(1, chatUser, "问", chatDone)
	assistant := storeMessage(2, chatAssistant, "答", chatDone)
	if err := store.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
	conv.Summary = "之前聊了问与答。"
	conv.SummaryAt = assistant.ID
	if err := store.SaveSummary(conv); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Summary != conv.Summary || loaded.SummaryAt != conv.SummaryAt {
		t.Fatalf("summary %q at %d", loaded.Summary, loaded.SummaryAt)
	}
}

// TestChatStoreInterruptsTools checks a tool left running by a quit reads as
// an error instead of spinning forever.
func TestChatStoreInterruptsTools(t *testing.T) {
	store := openTestStore(t)
	conv := NewConversation()
	assistant := storeMessage(2, chatAssistant, "", chatStreaming)
	assistant.Parts = []ChatPart{{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "call_1", Name: "bash", Arguments: "{}", Status: toolRunning,
	}}}
	if err := store.AppendExchange(conv, storeMessage(1, chatUser, "跑", chatDone), assistant); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	tool := loaded.Messages[1].ToolPart(0, 0)
	if tool == nil || tool.Status != toolError || !tool.IsError {
		t.Fatalf("tool %+v", tool)
	}
	if loaded.Messages[1].Status != chatStopped {
		t.Fatalf("message status %q", loaded.Messages[1].Status)
	}
}
