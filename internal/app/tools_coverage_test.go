package app_test

// 这组测试覆盖需要构造跨帧状态的分支：输入卡发送、右栏标签生命周期、
// 项目会话打开与归档读写。全部用内存数据库与临时目录，不启动窗口，也不
// 启动真实 shell（终端只验证状态机本身）。

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// zzMoreStateApp 构造一个隔离应用：home 与工作区都是临时目录，预测关闭。
func zzMoreStateApp(t *testing.T) *App {
	t.Helper()
	// HOME 必须在 NewApp 之前指向临时目录：构造期会按 home 扫插件、技能与
	// 指令文件，晚设会先读真实 ~/.jagent。
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := NewApp()
	a.SuggestNext = false
	a.HomeDir = home
	a.WorkspaceRoot = t.TempDir()
	a.LaunchRoot = a.WorkspaceRoot
	a.Files = nil
	a.Skills = nil
	return a
}

// TestSendRefusedWhileBusy 检查回复进行中 Send 直接返回 false，且草稿
// 与消息都不变。
func TestSendRefusedWhileBusy(t *testing.T) {
	a := zzMoreStateApp(t)
	useTestProvider(a)
	a.Stream = fakeStream(nil, streamText, "回复")
	before := len(a.Chat.Messages)
	a.Busy = true
	a.Doc.SetText(richtext.NewText("你好"))
	if a.Send() {
		t.Fatal("send accepted while busy")
	}
	if got := a.Doc.Text().PlainText(); got != "你好" {
		t.Fatalf("draft changed while busy: %q", got)
	}
	if len(a.Chat.Messages) != before {
		t.Fatalf("messages changed while busy: %+v", a.Chat.Messages)
	}
}

// TestSendByAgentMention 检查以 @子代理 开头的草稿不进主回合，而是走
// 手动委派；没有可用模型时留下可见说明并消费草稿。
func TestSendByAgentMention(t *testing.T) {
	a := zzMoreStateApp(t)
	a.SuggestNext = false
	a.Agents = nil
	a.LoadAgentDefs()
	if _, ok := a.AgentByName("explore"); !ok {
		t.Fatal("builtin explore agent missing")
	}
	a.Providers = nil
	a.Doc.SetText(richtext.NewText("@explore 看看 main.go"))
	if !a.Send() {
		t.Fatal("agent mention send refused")
	}
	if got := a.Doc.Text().PlainText(); got != "" {
		t.Fatalf("draft survived delegation: %q", got)
	}
	if a.Busy {
		t.Fatal("delegation should not start a main-stream turn")
	}
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	if last.Role != chatLocal || !strings.Contains(last.Text, "没能启动子代理") {
		t.Fatalf("delegation message = %+v", last)
	}
	// 一次手动委派不出现在请求历史里：没有用户回合被追加。
	for _, m := range a.Chat.Messages {
		if m.Role == chatUser {
			t.Fatalf("delegation leaked a user turn: %+v", m)
		}
	}
}

// TestPermissionNameAndSet 检查审批模式下标的边界与写入：越界下标回落
// 第一个模式，越界的 SetPermission 不改状态，存储关闭时错误留在 ChatError。
func TestPermissionNameAndSet(t *testing.T) {
	a := zzMoreStateApp(t)
	a.Permission = -1
	if got := a.PermissionName(); got != "请求批准" {
		t.Fatalf("negative index name = %q", got)
	}
	a.Permission = 99
	if got := a.PermissionName(); got != "请求批准" {
		t.Fatalf("oversized index name = %q", got)
	}
	a.Permission = permissionFull
	if got := a.PermissionName(); got != "完全访问权限" {
		t.Fatalf("valid index name = %q", got)
	}

	a.SetPermission(-1)
	a.SetPermission(99)
	if a.Permission != permissionFull {
		t.Fatalf("out-of-range set changed the mode: %d", a.Permission)
	}

	// 没有会话：只记录日志，不写存储。
	a.Chat = nil
	a.SetPermission(permissionAuto)
	if a.Permission != permissionAuto {
		t.Fatalf("permission without chat = %d", a.Permission)
	}

	// 会话存在但存储已关闭：UpdatePermission 失败，错误出现在 ChatError。
	store := openTestStore(t)
	a.ChatStore = store
	a.Chat = NewConversation()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	a.ChatError = ""
	a.SetPermission(permissionAsk)
	if a.Chat.Permission != permissionAsk {
		t.Fatalf("chat permission = %d", a.Chat.Permission)
	}
	if a.ChatError == "" {
		t.Fatal("store failure was swallowed")
	}
}

// TestProjectOpenFallbacks 检查 ProjectOpen 的默认值与 ProjectsOpen
// 覆盖，以及缺根路径时按当前工作区判断。
func TestProjectOpenFallbacks(t *testing.T) {
	a := zzMoreStateApp(t)
	a.WorkspaceRoot = "/tmp/zz-more-root"
	if !a.ProjectOpen(a.WorkspaceRoot) {
		t.Fatal("current workspace should default to open")
	}
	if a.ProjectOpen("/tmp/zz-more-other") {
		t.Fatal("other root should default to closed")
	}
	a.ProjectsOpen["/tmp/zz-more-other"] = true
	if !a.ProjectOpen("/tmp/zz-more-other") {
		t.Fatal("explicit open ignored")
	}
	a.ProjectsOpen[a.WorkspaceRoot] = false
	if a.ProjectOpen(a.WorkspaceRoot) {
		t.Fatal("explicit closed ignored for the current workspace")
	}
}

// TestLoadProjectsNoStore 检查没有存储或存储不可用时不残留旧项目，
// 并把错误留在 ChatError。
func TestLoadProjectsNoStore(t *testing.T) {
	a := zzMoreStateApp(t)
	a.Projects = []ProjectGroup{{ID: "stale"}}
	a.ChatStore = nil
	a.LoadProjects()
	if a.Projects != nil || a.ChatConversations != nil {
		t.Fatalf("projects without store = %+v loose=%+v", a.Projects, a.ChatConversations)
	}

	store := openTestStore(t)
	a.ChatStore = store
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	a.Projects = []ProjectGroup{{ID: "stale"}}
	a.ChatError = ""
	a.LoadProjects()
	if a.Projects != nil {
		t.Fatalf("projects after store error = %+v", a.Projects)
	}
	if a.ChatError == "" {
		t.Fatal("store error not surfaced")
	}
}

// TestOpenConversationGuards 检查打开会话的提前返回：空 id、无存储、
// 已打开同一条、找不到、存储报错。
func TestOpenConversationGuards(t *testing.T) {
	a := zzMoreStateApp(t)
	conv := NewConversation()

	// 空 id 与没有存储：不改当前会话。
	a.OpenConversation("")
	if a.Chat == conv && conv.ID != a.Chat.ID {
		t.Fatal("empty id changed the chat")
	}
	a.ChatStore = nil
	a.OpenConversation("whatever")

	store := openTestStore(t)
	a.ChatStore = store
	current := NewConversation()
	current.Workspace = a.WorkspaceRoot
	a.Chat = current
	a.Section = SidebarProject
	a.FocusComposer = false
	a.OpenConversation(current.ID)
	if a.Section != 0 || !a.FocusComposer {
		t.Fatalf("same-conversation open: section=%d focus=%v", a.Section, a.FocusComposer)
	}

	// 存储里不存在的 id：保留当前会话，不报错。
	a.OpenConversation("missing-conversation")
	if a.Chat != current {
		t.Fatal("missing conversation replaced the current one")
	}

	// 存储报错：错误留在 ChatError，当前会话不变。
	broken := openTestStore(t)
	if err := broken.Close(); err != nil {
		t.Fatal(err)
	}
	a.ChatStore = broken
	a.ChatError = ""
	a.OpenConversation("any")
	if a.Chat != current {
		t.Fatal("store error replaced the current conversation")
	}
	if a.ChatError == "" {
		t.Fatal("store error not surfaced")
	}
}

// TestOpenConversationWorkspace 检查打开会话时工作区跟随：空 workspace
// 落到当前目录，不可用的目录保留原工作区并写回会话。
func TestOpenConversationWorkspace(t *testing.T) {
	store := openTestStore(t)
	a := zzMoreStateApp(t)
	a.ChatStore = store
	a.Chat = NewConversation()

	// workspace 为空：沿用当前目录。
	empty := NewConversation()
	if err := store.AppendExchange(empty, storeMessage(1, chatUser, "空目录", chatDone), storeMessage(2, chatAssistant, "好", chatDone)); err != nil {
		t.Fatal(err)
	}
	before := a.WorkspaceRoot
	a.OpenConversation(empty.ID)
	if a.Chat.ID != empty.ID {
		t.Fatalf("chat = %s", a.Chat.ID)
	}
	// 落库时空的 workspace 保持为空，工作区沿用当前目录。
	if a.WorkspaceRoot != before {
		t.Fatalf("empty workspace moved the app: %q", a.WorkspaceRoot)
	}

	// 目录已被删除：工作区保持不变，会话写回当前目录。
	gone := NewConversation()
	gone.Workspace = filepath.Join(t.TempDir(), "deleted")
	if err := store.AppendExchange(gone, storeMessage(1, chatUser, "没目录", chatDone), storeMessage(2, chatAssistant, "好", chatDone)); err != nil {
		t.Fatal(err)
	}
	a.OpenConversation(gone.ID)
	if a.WorkspaceRoot != before {
		t.Fatalf("workspace moved to a missing dir: %q", a.WorkspaceRoot)
	}
	if a.Chat.Workspace != before {
		t.Fatalf("chat workspace not restored: %q", a.Chat.Workspace)
	}
}

// TestLoadArchivedBranches 检查归档列表在无存储与存储报错时清空。
func TestLoadArchivedBranches(t *testing.T) {
	a := zzMoreStateApp(t)
	a.ArchivedConversations = []ConversationSummary{{ID: "stale"}}
	a.ArchivedDirty = true
	a.ChatStore = nil
	a.LoadArchivedConversations()
	if a.ArchivedConversations != nil || a.ArchivedDirty {
		t.Fatalf("archived without store = %+v dirty=%v", a.ArchivedConversations, a.ArchivedDirty)
	}

	store := openTestStore(t)
	a.ChatStore = store
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	a.ArchivedConversations = []ConversationSummary{{ID: "stale"}}
	a.ChatError = ""
	a.LoadArchivedConversations()
	if a.ArchivedConversations != nil {
		t.Fatalf("archived after store error = %+v", a.ArchivedConversations)
	}
	if a.ChatError == "" {
		t.Fatal("store error not surfaced")
	}
}

// TestRestoreConversationBranches 检查恢复归档的提前返回与失败，以及
// 成功时标记两个列表为脏。
func TestRestoreConversationBranches(t *testing.T) {
	a := zzMoreStateApp(t)
	a.RestoreConversation("")
	a.ChatStore = nil
	a.RestoreConversation("c1")

	store := openTestStore(t)
	conv := NewConversation()
	conv.Workspace = a.WorkspaceRoot
	conv.Archived = true
	if err := store.AppendExchange(conv, storeMessage(1, chatUser, "归档", chatDone), storeMessage(2, chatAssistant, "好", chatDone)); err != nil {
		t.Fatal(err)
	}
	if err := store.SetConversationArchived(conv.ID, true); err != nil {
		t.Fatal(err)
	}
	a.ChatStore = store
	a.ArchivedDirty = false
	a.ProjectsDirty = false
	a.RestoreConversation(conv.ID)
	if !a.ArchivedDirty || !a.ProjectsDirty {
		t.Fatalf("restore flags archived=%v projects=%v", a.ArchivedDirty, a.ProjectsDirty)
	}
	archived, err := store.ListArchivedConversations()
	if err != nil || len(archived) != 0 {
		t.Fatalf("archived after restore %+v err %v", archived, err)
	}

	// 存储关闭：错误留在 ChatError，脏标记不变。
	broken := openTestStore(t)
	if err := broken.Close(); err != nil {
		t.Fatal(err)
	}
	a.ChatStore = broken
	a.ArchivedDirty = false
	a.ProjectsDirty = false
	a.ChatError = ""
	a.RestoreConversation(conv.ID)
	if a.ChatError == "" {
		t.Fatal("store error not surfaced")
	}
	if a.ArchivedDirty || a.ProjectsDirty {
		t.Fatalf("failed restore marked dirty: archived=%v projects=%v", a.ArchivedDirty, a.ProjectsDirty)
	}
}

// TestRailTabLifecycle 覆盖标签的下标守卫、活动标签的跟随、终端名编号、
// 重置与退出时关闭终端。
func TestRailTabLifecycle(t *testing.T) {
	a := zzMoreStateApp(t)
	a.WorkspaceRoot = t.TempDir()

	// 越界下标是空操作。
	a.CloseRailTab(-1)
	a.CloseRailTab(5)
	a.ActivateRailTab(-1)
	a.ActivateRailTab(3)
	if len(a.RailTabs) != 0 {
		t.Fatalf("guards created tabs: %+v", a.RailTabs)
	}

	// 两个终端标签得到 rail / rail-2；第三张标签是文件。
	a.OpenRailTab(RailTabTerminal)
	a.OpenRailTab(RailTabTerminal)
	a.OpenRailTab(RailTabFiles)
	if len(a.RailTabs) != 3 {
		t.Fatalf("tabs = %+v", a.RailTabs)
	}
	if !a.RailTabs[1].Term.Focus {
		t.Fatal("new terminal tab should request focus")
	}

	// 切到已选中的标签是空操作；切到终端标签重新请求焦点。
	a.RailActive = 2
	a.ActivateRailTab(2)
	if a.RailTabs[2].Term.Focus {
		t.Fatal("re-activating the active tab changed focus")
	}
	a.ActivateRailTab(0)
	if a.RailActive != 0 || !a.RailTabs[0].Term.Focus {
		t.Fatalf("activate terminal: active=%d focus=%v", a.RailActive, a.RailTabs[0].Term.Focus)
	}

	// 关掉活动标签之前的标签时，活动下标跟随前移。
	a.RailActive = 1
	a.CloseRailTab(0)
	if a.RailActive != 0 || len(a.RailTabs) != 2 {
		t.Fatalf("after closing an earlier tab: active=%d tabs=%d", a.RailActive, len(a.RailTabs))
	}
	if a.RailTabs[0].Kind != RailTabTerminal {
		t.Fatalf("left tabs = %+v", a.RailTabs)
	}

	// 重置：文件标签内容清空，终端标签的错误清空以便下一帧重启，滚动复位。
	tab := &a.RailTabs[0]
	tab.Term.Err = "上次启动失败"
	tab.Term.Focus = true
	tab.Scroll = ui.ScrollState{Y: 42}
	if a.RailTabs[1].Kind != RailTabFiles {
		t.Fatalf("second tab kind = %d", a.RailTabs[1].Kind)
	}
	if err := os.WriteFile(filepath.Join(a.WorkspaceRoot, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.ActivateRailTab(1)
	a.OpenRailFile("main.go")
	if a.RailTabs[1].File == nil {
		t.Fatal("file tab did not load the file")
	}
	a.ResetRailTabs()
	if tab.Term.Err != "" {
		t.Fatalf("terminal error survived reset: %q", tab.Term.Err)
	}
	if a.RailTabs[1].File != nil {
		t.Fatal("file tab kept its file across a workspace reset")
	}
	if tab.Scroll != (ui.ScrollState{}) {
		t.Fatalf("scroll not reset: %+v", tab.Scroll)
	}

	// 退出时关闭所有终端标签；没有 shell 时是安全空操作。
	a.CloseRailTerminals()
	if len(a.RailTabs) != 2 {
		t.Fatalf("closing terminals removed tabs: %+v", a.RailTabs)
	}
}

// TestTerminalSessionStateMachine 检查终端会话在无 shell 时的状态机：
// Ensure/Close 幂等，Restart 清错误并请求焦点，CheckExit 对空会话无害。
func TestTerminalSessionStateMachine(t *testing.T) {
	var s TerminalSession
	s.CheckExit()
	s.Close()

	// 已有启动错误时 Ensure 不再尝试启动。
	s.Err = "缺少 libghostty-vt"
	s.Ensure(t.TempDir())
	if s.Term != nil || s.Err != "缺少 libghostty-vt" {
		t.Fatalf("ensure retried over an existing error: %+v", s)
	}

	s.Restart()
	if s.Err != "" || !s.Focus || s.Term != nil || s.Exited {
		t.Fatalf("restart state = %+v", s)
	}

	// 应用级重置同时重置底部终端与右栏标签。
	a := zzMoreStateApp(t)
	a.Term.Err = "占位"
	a.OpenRailTab(RailTabTerminal)
	a.RailTabs[0].Term.Err = "占位"
	a.ResetTerminal()
	if a.Term.Err != "" || a.RailTabs[0].Term.Err != "" {
		t.Fatalf("reset terminal: bottom=%q rail=%q", a.Term.Err, a.RailTabs[0].Term.Err)
	}
}

// zzMoreConn 是一个不接程序的终端连接：Read 阻塞到 Close，Write 丢弃。
// 这样能在不启动真实 shell 的情况下测出终端的退出与关闭分支。
type zzMoreConn struct {
	closed chan struct{}
	once   sync.Once
}

func newZZMoreConn() *zzMoreConn { return &zzMoreConn{closed: make(chan struct{})} }

func (c *zzMoreConn) Read(p []byte) (int, error) {
	<-c.closed
	return 0, io.EOF
}

func (c *zzMoreConn) Write(p []byte) (int, error) { return len(p), nil }

func (c *zzMoreConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

// zzMoreTerminal 用连接构造一个不跑程序、但真正带终端对象的会话；平台
// 缺少 libghostty-vt 时跳过。
func zzMoreTerminal(t *testing.T) (*TerminalSession, *zzMoreConn) {
	t.Helper()
	conn := newZZMoreConn()
	term, err := terminal.New(terminal.Options{Conn: conn})
	if err != nil {
		t.Skipf("终端库不可用：%v", err)
	}
	s := &TerminalSession{Term: term}
	t.Cleanup(s.Close)
	return s, conn
}

// TestTerminalCheckExitAndClose 覆盖真实终端对象的退出检测与关闭：
// 程序结束时标记 Exited，Close 释放终端并清掉标记，重复 Close 无害。
func TestTerminalCheckExitAndClose(t *testing.T) {
	s, conn := zzMoreTerminal(t)

	// 连接还开着：CheckExit 保持运行中。
	s.CheckExit()
	if s.Exited {
		t.Fatal("running session marked exited")
	}

	// Ensure 在已有终端时不再启动。
	s.Ensure(t.TempDir())
	if s.Term == nil {
		t.Fatal("Ensure dropped the existing terminal")
	}

	// 关闭连接让程序结束，Done 关闭后 CheckExit 标记退出。
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.Term.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("terminal did not finish after the connection closed")
	}
	s.CheckExit()
	if !s.Exited {
		t.Fatal("finished session not marked exited")
	}

	s.Close()
	if s.Term != nil || s.Exited {
		t.Fatalf("close left term=%v exited=%v", s.Term, s.Exited)
	}
	s.Close()
}

// TestTerminalRestartClosesSession 检查 Restart 结束已有终端、清掉错误
// 并请求焦点。
func TestTerminalRestartClosesSession(t *testing.T) {
	s, _ := zzMoreTerminal(t)
	s.Err = "旧错误"
	s.Restart()
	if s.Term != nil {
		t.Fatal("restart kept the old terminal")
	}
	if s.Err != "" || !s.Focus {
		t.Fatalf("restart state err=%q focus=%v", s.Err, s.Focus)
	}
}

// TestRailTabClosesTerminalSession 检查关闭终端标签会结束它自己的
// shell，且活动下标随之收敛。
func TestRailTabClosesTerminalSession(t *testing.T) {
	a := zzMoreStateApp(t)
	a.WorkspaceRoot = t.TempDir()
	a.OpenRailTab(RailTabTerminal)
	s, _ := zzMoreTerminal(t)
	a.RailTabs[0].Term = *s

	a.CloseRailTab(0)
	if len(a.RailTabs) != 0 || a.ExplorerOpen {
		t.Fatalf("closing the only tab: tabs=%d open=%v", len(a.RailTabs), a.ExplorerOpen)
	}
	if a.RailActive != 0 {
		t.Fatalf("active index = %d", a.RailActive)
	}
}

// TestCloseRailTabActiveClamp 检查关掉最后一个活动标签后，活动下标收敛
// 到新的末位，而不是越界。
func TestCloseRailTabActiveClamp(t *testing.T) {
	a := zzMoreStateApp(t)
	a.OpenRailTab(RailTabFiles)
	a.OpenRailTab(RailTabFiles)
	a.RailActive = 1
	a.CloseRailTab(1)
	if len(a.RailTabs) != 1 {
		t.Fatalf("tabs = %d", len(a.RailTabs))
	}
	if a.RailActive != 0 {
		t.Fatalf("active index = %d, want 0", a.RailActive)
	}
}
