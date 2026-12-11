package store

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"jagent/internal/chat"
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
	// 思考与工作段一律默认收起：展开只是视图状态，不跨重启保存。
	if len(got.ThinkingOpen) != 0 || len(got.WorkOpen) != 0 {
		t.Fatalf("view state leaked from storage: %+v", got)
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
			DiffOld: "旧内容", DiffNew: "新内容",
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
	if tool.DiffOld != "旧内容" || tool.DiffNew != "新内容" {
		t.Fatalf("diff %q -> %q", tool.DiffOld, tool.DiffNew)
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

// TestStoreConversationPermission 检查审批模式随会话创建、更新，并在分支
// 复制时一并沿用。
func TestStoreConversationPermission(t *testing.T) {
	store := openTestStore(t)
	conv := chat.NewConversation()
	conv.Permission = 2
	user := storeMessage(1, chat.RoleUser, "问", chat.StatusDone)
	assistant := storeMessage(2, chat.RoleAssistant, "答", chat.StatusDone)
	if err := store.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.ConversationByID(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Permission != 2 {
		t.Fatalf("created permission %d", loaded.Permission)
	}
	if err := store.UpdatePermission(conv.ID, 1); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.ConversationByID(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Permission != 1 {
		t.Fatalf("updated permission %d", loaded.Permission)
	}
	id, err := store.DuplicateConversation(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	branch, err := store.ConversationByID(id)
	if err != nil {
		t.Fatal(err)
	}
	if branch.Permission != 1 {
		t.Fatalf("branch permission %d", branch.Permission)
	}
}

// TestStoreSubagentConversation 验证子代理会话的归属字段能往返，且不会
// 被 LatestConversation 当成主会话恢复。
func TestStoreSubagentConversation(t *testing.T) {
	store := openTestStore(t)
	parent := chat.NewConversation()
	if err := store.AppendExchange(parent,
		storeMessage(1, chat.RoleUser, "帮我调研", chat.StatusDone),
		storeMessage(2, chat.RoleAssistant, "好的", chat.StatusDone)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)

	child := chat.NewConversation()
	child.ParentID = parent.ID
	child.AgentName = "explore"
	child.AgentType = "explore"
	child.AgentTask = "摸清 agent 循环"
	if err := store.AppendExchange(child,
		storeMessage(1, chat.RoleUser, "摸清 agent 循环", chat.StatusDone),
		storeMessage(2, chat.RoleAssistant, "结论", chat.StatusDone)); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.ConversationByID(child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ParentID != parent.ID || loaded.AgentName != "explore" || loaded.AgentType != "explore" || loaded.AgentTask != "摸清 agent 循环" {
		t.Fatalf("child = %+v", loaded)
	}
	if !loaded.IsSubagent() {
		t.Fatalf("IsSubagent = false")
	}

	// 子代理最后更新，但主会话仍应被恢复。
	latest, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if latest == nil || latest.ID != parent.ID {
		t.Fatalf("latest = %+v, want parent %q", latest, parent.ID)
	}

	// 列表里两条都在，且带得上归属信息，好让侧栏分流。
	list, err := store.ListConversations()
	if err != nil {
		t.Fatal(err)
	}
	var foundChild bool
	for _, conv := range list {
		if conv.ID == child.ID {
			foundChild = true
			if conv.ParentID != parent.ID || conv.AgentName != "explore" {
				t.Fatalf("summary = %+v", conv)
			}
		}
	}
	if !foundChild {
		t.Fatalf("subagent conversation missing from list")
	}
}

// TestStoreMessageSourceRoundTrip 验证子代理汇报消息的来源字段能往返。
func TestStoreMessageSourceRoundTrip(t *testing.T) {
	store := openTestStore(t)
	conv := chat.NewConversation()
	if err := store.AppendExchange(conv,
		storeMessage(1, chat.RoleUser, "开始", chat.StatusDone),
		storeMessage(2, chat.RoleAssistant, "好", chat.StatusDone)); err != nil {
		t.Fatal(err)
	}
	report := storeMessage(3, chat.RoleUser, "子代理结论", chat.StatusDone)
	report.Source = "agent"
	report.AgentName = "explore"
	report.AgentConvID = "child-1"
	if err := store.AppendMessage(conv, report); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.ConversationByID(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Messages) != 3 {
		t.Fatalf("messages = %d", len(loaded.Messages))
	}
	got := loaded.Messages[2]
	if got.Source != "agent" || got.AgentName != "explore" || got.AgentConvID != "child-1" {
		t.Fatalf("report = %+v", got)
	}
}

// TestStoreConcurrentWrites 验证主会话与子代理会话同时写入时不互相干扰：
// 这是子代理后台运行的前提。
func TestStoreConcurrentWrites(t *testing.T) {
	store := openTestStore(t)
	parent := chat.NewConversation()
	mainMsg := storeMessage(2, chat.RoleAssistant, "主回复", chat.StatusStreaming)
	if err := store.AppendExchange(parent,
		storeMessage(1, chat.RoleUser, "主", chat.StatusDone),
		mainMsg); err != nil {
		t.Fatal(err)
	}
	child := chat.NewConversation()
	child.ParentID = parent.ID
	childMsg := storeMessage(2, chat.RoleAssistant, "子回复", chat.StatusStreaming)
	if err := store.AppendExchange(child,
		storeMessage(1, chat.RoleUser, "子", chat.StatusDone),
		childMsg); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	write := func(conv *chat.Conversation, m *chat.Message, text string) {
		for i := 0; i < 40; i++ {
			m.Text += text
			if err := store.UpdateMessage(conv.ID, m); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}
	go write(parent, mainMsg, "甲")
	go write(child, childMsg, "乙")
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatalf("concurrent write: %v", err)
		}
	}

	reloadedParent, err := store.ConversationByID(parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	reloadedChild, err := store.ConversationByID(child.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 两边各自累加 40 次，且没有写串到对方。
	if got := strings.Count(reloadedParent.Messages[1].Text, "甲"); got != 40 {
		t.Fatalf("parent 甲 count = %d text=%q", got, reloadedParent.Messages[1].Text)
	}
	if strings.Contains(reloadedParent.Messages[1].Text, "乙") {
		t.Fatalf("parent text contains child writes: %q", reloadedParent.Messages[1].Text)
	}
	if got := strings.Count(reloadedChild.Messages[1].Text, "乙"); got != 40 {
		t.Fatalf("child 乙 count = %d text=%q", got, reloadedChild.Messages[1].Text)
	}
	if strings.Contains(reloadedChild.Messages[1].Text, "甲") {
		t.Fatalf("child text contains parent writes: %q", reloadedChild.Messages[1].Text)
	}
}

// TestStoreImagesRoundTrip 验证随消息发送的图片写进数据库再读回来仍在，并且
// 纯图片的会话有可辨认的标题。
func TestStoreImagesRoundTrip(t *testing.T) {
	store := openTestStore(t)
	conv := chat.NewConversation()
	conv.Workspace = t.TempDir()
	user := storeMessage(1, chat.RoleUser, "", chat.StatusDone)
	user.Images = []chat.Image{
		{Name: "a.png", Media: "image/png", Data: "QUJD"},
		{Name: "b.jpg", Media: "image/jpeg", Data: "REVG"},
	}
	assistant := storeMessage(2, chat.RoleAssistant, "看图", chat.StatusDone)
	if err := store.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.ConversationByID(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil || len(loaded.Messages) != 2 {
		t.Fatalf("loaded = %+v", loaded)
	}
	got := loaded.Messages[0].Images
	if len(got) != 2 {
		t.Fatalf("images = %+v", got)
	}
	if got[0].Media != "image/png" || got[0].Data != "QUJD" || got[1].Name != "b.jpg" {
		t.Fatalf("images = %+v", got)
	}
	if loaded.Title != "2 张图片" {
		t.Fatalf("title = %q", loaded.Title)
	}
}
