package store

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"jagent/internal/chat"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

// storeMessage makes a message with the fields the store writes.
func storeMessage(key int, role chat.Role, text string, status chat.Status) *chat.Message {
	return &chat.Message{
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
	store, err := Open(path)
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
	conv := chat.NewConversation()
	user := storeMessage(1, chat.RoleUser, "你好 世界", chat.StatusDone)
	reply := storeMessage(2, chat.RoleAssistant, "", chat.StatusStreaming)

	if err := store.AppendExchange(conv, user, reply); err != nil {
		t.Fatal(err)
	}
	if user.ID == 0 || reply.ID == 0 {
		t.Fatalf("ids %d %d", user.ID, reply.ID)
	}

	reply.Thinking = "先想一想。"
	reply.Text = "你好，有什么可以帮你？"
	reply.Status = chat.StatusDone
	reply.Usage = chat.UsageInfo{InputTokens: 100, OutputTokens: 20, CacheReadTokens: 60, CacheWriteTokens: 10}
	if err := store.UpdateMessage(conv.ID, reply); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil {
		t.Fatal("no chat.Conversation")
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
	if got.Role != chat.RoleAssistant || got.Text != "你好，有什么可以帮你？" {
		t.Fatalf("reply %+v", got)
	}
	if got.Thinking != "先想一想。" || got.Status != chat.StatusDone {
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
	conv := chat.NewConversation()
	user := storeMessage(1, chat.RoleUser, "你好", chat.StatusDone)
	reply := storeMessage(2, chat.RoleAssistant, "半截回复", chat.StatusStreaming)
	if err := store.AppendExchange(conv, user, reply); err != nil {
		t.Fatal(err)
	}

	first, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if first.Messages[1].Status != chat.StatusStopped {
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
	if second.Messages[1].Status != chat.StatusStopped {
		t.Fatalf("stored status %q", second.Messages[1].Status)
	}
}

func TestChatStoreDeleteFrom(t *testing.T) {
	store := openTestStore(t)
	conv := chat.NewConversation()
	user1 := storeMessage(1, chat.RoleUser, "第一问", chat.StatusDone)
	reply1 := storeMessage(2, chat.RoleAssistant, "第一答", chat.StatusDone)
	if err := store.AppendExchange(conv, user1, reply1); err != nil {
		t.Fatal(err)
	}
	user2 := storeMessage(3, chat.RoleUser, "第二问", chat.StatusDone)
	reply2 := storeMessage(4, chat.RoleAssistant, "第二答", chat.StatusDone)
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
	first := chat.NewConversation()
	if err := store.AppendExchange(first,
		storeMessage(1, chat.RoleUser, "旧的", chat.StatusDone),
		storeMessage(2, chat.RoleAssistant, "旧的回复", chat.StatusDone)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	second := chat.NewConversation()
	if err := store.AppendExchange(second,
		storeMessage(1, chat.RoleUser, "新的", chat.StatusDone),
		storeMessage(2, chat.RoleAssistant, "新的回复", chat.StatusDone)); err != nil {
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
	conv := chat.NewConversation()
	user := storeMessage(1, chat.RoleUser, "读文件", chat.StatusDone)
	assistant := storeMessage(2, chat.RoleAssistant, "", chat.StatusStreaming)
	assistant.Parts = []chat.Part{
		{Kind: chat.PartThinking, Round: 0, Text: "先读", Signature: "sig"},
		{Kind: chat.PartText, Round: 0, Text: "我读一下。"},
		{Kind: chat.PartTool, Round: 0, Tool: &chat.ToolCall{
			ID: "call_1", Name: "read_file", Arguments: `{"path":"a.txt"}`,
			Result: "内容", Status: chat.ToolDone,
		}},
		{Kind: chat.PartText, Round: 1, Text: "读完了。"},
	}
	if err := store.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
	assistant.Text, assistant.Thinking = "我读一下。读完了。", "先读"
	assistant.Status = chat.StatusDone
	if err := store.UpdateMessage(conv.ID, assistant); err != nil {
		t.Fatal(err)
	}
	note := storeMessage(3, chat.RoleLocal, "## 帮助", chat.StatusDone)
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
	if loaded.Messages[2].Role != chat.RoleLocal || loaded.Messages[2].Text != "## 帮助" {
		t.Fatalf("local message %+v", loaded.Messages[2])
	}
}

func TestChatStoreSummaryRoundTrip(t *testing.T) {
	store := openTestStore(t)
	conv := chat.NewConversation()
	user := storeMessage(1, chat.RoleUser, "问", chat.StatusDone)
	assistant := storeMessage(2, chat.RoleAssistant, "答", chat.StatusDone)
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
	conv := chat.NewConversation()
	assistant := storeMessage(2, chat.RoleAssistant, "", chat.StatusStreaming)
	assistant.Parts = []chat.Part{{Kind: chat.PartTool, Round: 0, Tool: &chat.ToolCall{
		ID: "call_1", Name: "bash", Arguments: "{}", Status: chat.ToolRunning,
	}}}
	if err := store.AppendExchange(conv, storeMessage(1, chat.RoleUser, "跑", chat.StatusDone), assistant); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	tool := loaded.Messages[1].ToolPart(0, 0)
	if tool == nil || tool.Status != chat.ToolError || !tool.IsError {
		t.Fatalf("tool %+v", tool)
	}
	if loaded.Messages[1].Status != chat.StatusStopped {
		t.Fatalf("message status %q", loaded.Messages[1].Status)
	}
}

func TestStoreProjects(t *testing.T) {
	store := openTestStore(t)
	dir := t.TempDir()
	project, err := store.CreateProject("", dir)
	if err != nil {
		t.Fatal(err)
	}
	if project.Name != filepath.Base(dir) || project.Root != filepath.Clean(dir) {
		t.Fatalf("project %+v", project)
	}
	again, err := store.CreateProject("另一个名字", dir)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != project.ID {
		t.Fatalf("duplicate root made new project %s", again.ID)
	}
	list, err := store.ListProjects()
	if err != nil || len(list) != 1 {
		t.Fatalf("projects %+v err %v", list, err)
	}
	byRoot, err := store.ProjectByRoot(dir)
	if err != nil || byRoot == nil || byRoot.ID != project.ID {
		t.Fatalf("by root %+v err %v", byRoot, err)
	}
	byID, err := store.ProjectByID(project.ID)
	if err != nil || byID == nil || byID.Root != project.Root {
		t.Fatalf("by id %+v err %v", byID, err)
	}
}

func TestStoreProjectAssignmentAndArchive(t *testing.T) {
	store := openTestStore(t)
	project, err := store.CreateProject("P", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	conv := chat.NewConversation()
	conv.Workspace = project.Root
	conv.ProjectID = project.ID
	if err := store.AppendExchange(conv,
		storeMessage(1, chat.RoleUser, "问", chat.StatusDone),
		storeMessage(2, chat.RoleAssistant, "答", chat.StatusDone)); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListConversations()
	if err != nil || len(list) != 1 || list[0].ProjectID != project.ID {
		t.Fatalf("list %+v err %v", list, err)
	}
	if err := store.SetConversationArchived(conv.ID, true); err != nil {
		t.Fatal(err)
	}
	if list, err = store.ListConversations(); err != nil || len(list) != 0 {
		t.Fatalf("active after archive %+v err %v", list, err)
	}
	archived, err := store.ListArchivedConversations()
	if err != nil || len(archived) != 1 || !archived[0].Archived {
		t.Fatalf("archived %+v err %v", archived, err)
	}
	latest, err := store.LatestConversation()
	if err != nil || latest != nil {
		t.Fatalf("latest archived %+v err %v", latest, err)
	}
	if err := store.SetConversationArchived(conv.ID, false); err != nil {
		t.Fatal(err)
	}
	if list, err = store.ListConversations(); err != nil || len(list) != 1 {
		t.Fatalf("active after restore %+v err %v", list, err)
	}
}

func TestStoreRenameAndDeleteConversation(t *testing.T) {
	store := openTestStore(t)
	conv := chat.NewConversation()
	if err := store.AppendExchange(conv,
		storeMessage(1, chat.RoleUser, "问", chat.StatusDone),
		storeMessage(2, chat.RoleAssistant, "答", chat.StatusDone)); err != nil {
		t.Fatal(err)
	}
	if err := store.RenameConversation(conv.ID, "新标题"); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.ConversationByID(conv.ID)
	if err != nil || loaded.Title != "新标题" {
		t.Fatalf("title %q err %v", loaded.Title, err)
	}
	if err := store.RenameConversation(conv.ID, "  "); err == nil {
		t.Fatal("empty title accepted")
	}
	if err := store.DeleteConversation(conv.ID); err != nil {
		t.Fatal(err)
	}
	if loaded, err = store.ConversationByID(conv.ID); err != nil || loaded != nil {
		t.Fatalf("deleted conversation %+v err %v", loaded, err)
	}
}

func TestStoreDeleteProjectCascades(t *testing.T) {
	store := openTestStore(t)
	project, err := store.CreateProject("P", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inside := chat.NewConversation()
	inside.ProjectID = project.ID
	inside.Workspace = project.Root
	if err := store.AppendExchange(inside,
		storeMessage(1, chat.RoleUser, "项目内", chat.StatusDone),
		storeMessage(2, chat.RoleAssistant, "答", chat.StatusDone)); err != nil {
		t.Fatal(err)
	}
	if err := store.SetConversationArchived(inside.ID, true); err != nil {
		t.Fatal(err)
	}
	outside := chat.NewConversation()
	if err := store.AppendExchange(outside,
		storeMessage(1, chat.RoleUser, "项目外", chat.StatusDone),
		storeMessage(2, chat.RoleAssistant, "答", chat.StatusDone)); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteProject(project.ID); err != nil {
		t.Fatal(err)
	}
	if project, err = store.ProjectByID(project.ID); err != nil || project != nil {
		t.Fatalf("project survived %+v err %v", project, err)
	}
	if loaded, err := store.ConversationByID(inside.ID); err != nil || loaded != nil {
		t.Fatalf("project conversation survived %+v err %v", loaded, err)
	}
	if archived, err := store.ListArchivedConversations(); err != nil || len(archived) != 0 {
		t.Fatalf("archived survived %+v err %v", archived, err)
	}
	if loaded, err := store.ConversationByID(outside.ID); err != nil || loaded == nil {
		t.Fatalf("outside conversation removed %+v err %v", loaded, err)
	}
}

func TestStoreDuplicateConversation(t *testing.T) {
	store := openTestStore(t)
	project, err := store.CreateProject("P", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	conv := chat.NewConversation()
	conv.Workspace = project.Root
	conv.ProjectID = project.ID
	user := storeMessage(1, chat.RoleUser, "问", chat.StatusDone)
	assistant := storeMessage(2, chat.RoleAssistant, "答", chat.StatusDone)
	if err := store.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
	conv.Summary = "摘要"
	conv.SummaryAt = assistant.ID
	if err := store.SaveSummary(conv); err != nil {
		t.Fatal(err)
	}
	id, err := store.DuplicateConversation(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if id == conv.ID {
		t.Fatal("branch reused conversation id")
	}
	copy, err := store.ConversationByID(id)
	if err != nil {
		t.Fatal(err)
	}
	if copy.Title != "问（分支）" || copy.Workspace != conv.Workspace || copy.ProjectID != project.ID {
		t.Fatalf("copy %+v", copy)
	}
	if len(copy.Messages) != 2 || copy.Messages[0].Text != "问" || copy.Messages[1].Text != "答" {
		t.Fatalf("messages %+v", copy.Messages)
	}
	if copy.Summary != "摘要" || copy.SummaryAt != copy.Messages[1].ID {
		t.Fatalf("summary %q at %d, want message %d", copy.Summary, copy.SummaryAt, copy.Messages[1].ID)
	}
	if list, err := store.ListConversations(); err != nil || len(list) != 2 {
		t.Fatalf("list %+v err %v", list, err)
	}
}
