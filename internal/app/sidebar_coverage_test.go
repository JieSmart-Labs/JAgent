package app_test

import (
	"path/filepath"
	"testing"

	"jagent/internal/app"
)

// zzSidebarApp 准备一个带会话库的应用，home 指向临时目录，避免投影到真实
// ~/.jagent。
func zzSidebarApp(t *testing.T) (*App, *ChatStore) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	store := openTestStore(t)
	a := NewApp()
	a.SuggestNext = false
	a.ChatStore = store
	a.HomeDir = home
	a.WorkspaceRoot = t.TempDir()
	a.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	a.SettingsFile = ""
	return a, store
}

// TestBeginDeleteArchivedConversation 检查归档会话的确认框：空标题回落到
// 「新对话」，并记下会话 ID。
func TestBeginDeleteArchivedConversation(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.BeginDeleteArchivedConversation(ConversationSummary{ID: "c1", Title: "  已归档  "})
	if !a.ConfirmOpen || a.ConfirmKind != app.ConfirmArchivedConversation {
		t.Fatalf("没有打开确认：open=%v kind=%d", a.ConfirmOpen, a.ConfirmKind)
	}
	if a.ConfirmID != "c1" || a.ConfirmName != "已归档" || a.ConfirmIndex != -1 {
		t.Fatalf("确认状态 id=%q name=%q index=%d", a.ConfirmID, a.ConfirmName, a.ConfirmIndex)
	}

	a.BeginDeleteArchivedConversation(ConversationSummary{ID: "c2", Title: "  "})
	if a.ConfirmName != "新对话" || a.ConfirmID != "c2" {
		t.Fatalf("空标题回退 %q id=%q", a.ConfirmName, a.ConfirmID)
	}
}

// TestConfirmDestructive 检查删除类操作与普通确认的区分。
func TestConfirmDestructive(t *testing.T) {
	a, _ := zzSidebarApp(t)
	cases := []struct {
		kind int
		want bool
	}{
		{app.ConfirmConversation, true},
		{app.ConfirmProject, true},
		{app.ConfirmArchivedConversation, true},
		{app.ConfirmProvider, true},
		{app.ConfirmModel, true},
		{app.ConfirmMCPServer, true},
		{app.ConfirmSherpa, true},
		{app.ConfirmSherpaRedownload, false},
		{app.ConfirmRemoteLocale, false},
	}
	for _, c := range cases {
		a.ConfirmKind = c.kind
		if got := a.ConfirmDestructive(); got != c.want {
			t.Errorf("kind %d destructive=%v want %v", c.kind, got, c.want)
		}
	}
}

// TestBeginRedownloadSherpa 检查重新下载的确认框字段。
func TestBeginRedownloadSherpa(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.BeginRedownloadSherpa()
	if !a.ConfirmOpen || a.ConfirmKind != app.ConfirmSherpaRedownload {
		t.Fatalf("没有打开确认：open=%v kind=%d", a.ConfirmOpen, a.ConfirmKind)
	}
	if a.ConfirmID != "" || a.ConfirmName != "" || a.ConfirmIndex != -1 {
		t.Fatalf("确认状态 id=%q name=%q index=%d", a.ConfirmID, a.ConfirmName, a.ConfirmIndex)
	}
	if a.ConfirmDestructive() {
		t.Fatal("重新下载被当成删除")
	}
}

// TestBeginDeleteProviderOutsideEditor 检查不在提供商编辑页时不弹确认框。
func TestBeginDeleteProviderOutsideEditor(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.BeginDeleteProvider()
	if a.ConfirmOpen {
		t.Fatal("列表页弹出了提供商删除确认")
	}
}

// TestBeginDeleteModelOutsideEditor 检查不在模型页时不弹确认框。
func TestBeginDeleteModelOutsideEditor(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.BeginDeleteModel()
	if a.ConfirmOpen {
		t.Fatal("非模型页弹出了模型删除确认")
	}
}

// TestBeginDeleteMCPServer 检查 MCP 服务器确认框：越界忽略，空名称回落。
func TestBeginDeleteMCPServer(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.McpServers = []McpServerConfig{{}, {Name: "  idea  "}}
	a.BeginDeleteMCPServer(-1)
	a.BeginDeleteMCPServer(2)
	if a.ConfirmOpen {
		t.Fatal("越界下标弹出了确认框")
	}
	a.BeginDeleteMCPServer(1)
	if !a.ConfirmOpen || a.ConfirmKind != app.ConfirmMCPServer || a.ConfirmName != "idea" || a.ConfirmIndex != 1 {
		t.Fatalf("确认状态 open=%v name=%q index=%d", a.ConfirmOpen, a.ConfirmName, a.ConfirmIndex)
	}
	a.ConfirmOpen = false
	a.BeginDeleteMCPServer(0)
	if a.ConfirmName != "未命名服务器" {
		t.Fatalf("空名称回退 %q", a.ConfirmName)
	}
}

// TestConfirmDeleteProjectAndConversation 检查确认框按 kind 执行删除，并在
// 执行后关闭自己。
func TestConfirmDeleteProjectAndConversation(t *testing.T) {
	a, store := zzSidebarApp(t)
	root := t.TempDir()
	project, err := store.CreateProject("项目", root)
	if err != nil {
		t.Fatal(err)
	}
	conv := storeThreadIn(t, store, root, project.ID, "项目会话")

	a.BeginDeleteProject(ProjectGroup{ID: project.ID, Root: root})
	if a.ConfirmName != filepath.Base(root) || a.ConfirmID != project.ID {
		t.Fatalf("项目确认 name=%q id=%q", a.ConfirmName, a.ConfirmID)
	}
	a.ConfirmDelete()
	if a.ConfirmOpen || a.ConfirmIndex != -1 {
		t.Fatalf("确认框没有关：open=%v index=%d", a.ConfirmOpen, a.ConfirmIndex)
	}
	if got, err := store.ProjectByID(project.ID); err != nil || got != nil {
		t.Fatalf("项目没有被删：%+v err=%v", got, err)
	}
	if got, err := store.ConversationByID(conv.ID); err != nil || got != nil {
		t.Fatalf("项目会话没有被删：%+v err=%v", got, err)
	}

	loose := storeThread(t, store, t.TempDir(), "散会话")
	a.BeginDeleteArchivedConversation(ConversationSummary{ID: loose.ID, Title: "散会话"})
	a.ConfirmDelete()
	if got, err := store.ConversationByID(loose.ID); err != nil || got != nil {
		t.Fatalf("归档会话删除没有生效：%+v err=%v", got, err)
	}

	plain := storeThread(t, store, t.TempDir(), "普通会话")
	a.ConfirmKind = app.ConfirmConversation
	a.ConfirmID = plain.ID
	a.ConfirmDelete()
	if got, err := store.ConversationByID(plain.ID); err != nil || got != nil {
		t.Fatalf("普通会话删除没有生效：%+v err=%v", got, err)
	}
}

// TestConfirmDeleteProviderAndModel 检查确认分支直接调用草稿删除。
func TestConfirmDeleteProviderAndModel(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.Providers = []ProviderConfig{{
		Name: "P", ID: "p", Protocol: protocolOpenAIChat, APIKey: "k",
		Models: []ModelConfig{{Name: "M", ID: "m", Efforts: defaultEfforts()}},
	}}
	a.OpenProvider(0)
	a.OpenModel(0)
	a.BeginDeleteModel()
	if a.ConfirmName != "M" || a.ConfirmIndex != 0 {
		t.Fatalf("模型确认 name=%q index=%d", a.ConfirmName, a.ConfirmIndex)
	}
	a.ConfirmDelete()
	if len(a.Providers[0].Models) != 0 {
		t.Fatalf("确认后模型还在：%d", len(a.Providers[0].Models))
	}

	a.BeginDeleteProvider()
	if a.ConfirmName != "P" || a.ConfirmIndex != 0 {
		t.Fatalf("提供商确认 name=%q index=%d", a.ConfirmName, a.ConfirmIndex)
	}
	a.ConfirmDelete()
	if len(a.Providers) != 0 || a.ConfigPage != ConfigPageList {
		t.Fatalf("确认后提供商还在：%d page=%d", len(a.Providers), a.ConfigPage)
	}
}

// TestConfirmDeleteMCPServer 检查 MCP 服务器删除分支。
func TestConfirmDeleteMCPServer(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.McpServers = []McpServerConfig{{Name: "one", Enabled: true}, {Name: "two", Enabled: true}}
	a.BeginDeleteMCPServer(0)
	a.ConfirmDelete()
	if len(a.McpServers) != 1 || a.McpServers[0].Name != "two" {
		t.Fatalf("MCP 服务器删除结果 %+v", a.McpServers)
	}
	if a.ConfirmOpen {
		t.Fatal("确认框没有关")
	}
}

// TestConfirmDeleteSherpa 检查删除外挂引擎与重新下载两个分支都不联网：
// 重新下载分支先置「安装中」，安装入口直接返回。
func TestConfirmDeleteSherpa(t *testing.T) {
	a, _ := zzSidebarApp(t)

	a.ConfirmKind = app.ConfirmSherpa
	a.ConfirmDelete()
	if a.SherpaNote != "已删除。" {
		t.Fatalf("删除提示 %q", a.SherpaNote)
	}

	a.SherpaInstalling = true
	a.ConfirmKind = app.ConfirmSherpaRedownload
	a.ConfirmDelete()
	if !a.SherpaInstalling {
		t.Fatal("重新下载分支改了安装状态")
	}
	if a.ConfirmOpen || a.ConfirmIndex != -1 {
		t.Fatalf("确认框没有关：open=%v index=%d", a.ConfirmOpen, a.ConfirmIndex)
	}
}

// TestConfirmDeleteRemoteLocale 检查用户同意联网识别后直接写入语言。
func TestConfirmDeleteRemoteLocale(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.VoiceLocale = ""
	a.ConfirmKind = app.ConfirmRemoteLocale
	a.ConfirmID = "en-US"
	a.ConfirmDelete()
	if a.VoiceLocale != "en-US" {
		t.Fatalf("语言没有写入：%q", a.VoiceLocale)
	}
}

// TestCommitRenameGuards 检查重命名的各种提前返回：没有存储、没有 ID、
// 空标题、重命名失败。
func TestCommitRenameGuards(t *testing.T) {
	a, store := zzSidebarApp(t)
	conv := storeThread(t, store, t.TempDir(), "原标题")

	a.ChatStore = nil
	a.RenameID = conv.ID
	a.RenameText = "新标题"
	a.CommitRename()

	a.ChatStore = store
	a.RenameID = ""
	a.RenameText = "新标题"
	a.CommitRename()

	a.RenameID = conv.ID
	a.RenameText = "   "
	a.CommitRename()

	a.RenameID = "missing"
	a.RenameText = "新标题"
	a.CommitRename()
	// 不存在的会话在存储层是一次零行更新：不报错，也不写任何东西。
	if a.ChatError != "" {
		t.Fatalf("重命名不存在的会话报错：%q", a.ChatError)
	}
	if a.RenameOpen {
		t.Fatal("重命名不存在的会话仍打开了对话框状态")
	}
	if loaded, err := store.ConversationByID(conv.ID); err != nil || loaded.Title != "原标题" {
		t.Fatalf("重命名不存在的会话写了别的行：%+v err=%v", loaded, err)
	}

	a.ChatError = ""
	a.RenameID = conv.ID
	a.RenameText = "  有效标题  "
	a.RenameOpen = true
	chatTitle := a.Chat.Title
	a.CommitRename()
	if a.RenameOpen || a.RenameID != "" || a.RenameFocus {
		t.Fatalf("成功后状态 open=%v id=%q focus=%v", a.RenameOpen, a.RenameID, a.RenameFocus)
	}
	if !a.ProjectsDirty {
		t.Fatal("重命名没有标脏项目树")
	}
	loaded, err := store.ConversationByID(conv.ID)
	if err != nil || loaded.Title != "有效标题" {
		t.Fatalf("存储标题 %q err=%v", loaded.Title, err)
	}
	if a.Chat.Title != chatTitle {
		t.Fatalf("重命名了别的会话却改了当前标题：%q", a.Chat.Title)
	}

	a.Chat.ID = conv.ID
	a.RenameID = conv.ID
	a.RenameText = "同步当前会话"
	a.RenameOpen = true
	a.CommitRename()
	if a.Chat.Title != "同步当前会话" {
		t.Fatalf("当前会话标题没有同步：%q", a.Chat.Title)
	}

	a.Chat = nil
	a.RenameID = conv.ID
	a.RenameText = "再改一次"
	a.CommitRename()
	if a.ChatError != "" {
		t.Fatalf("没有当前会话时重命名报错：%q", a.ChatError)
	}
	if loaded, err := store.ConversationByID(conv.ID); err != nil || loaded.Title != "再改一次" {
		t.Fatalf("没有当前会话时没有写入：%+v err=%v", loaded, err)
	}
}

// TestAddProjectRegistersAndExpands 检查登记项目：切到项目选项卡、展开该项目，
// 同一文件夹重复登记只保留一条记录。
func TestAddProjectRegistersAndExpands(t *testing.T) {
	a, store := zzSidebarApp(t)
	root := t.TempDir()
	a.Section = SidebarChat

	a.AddProject(root)
	if a.Section != SidebarProject || !a.ProjectsOpen[root] || !a.ProjectsDirty {
		t.Fatalf("登记后 section=%d open=%v dirty=%v", a.Section, a.ProjectsOpen[root], a.ProjectsDirty)
	}
	project, err := store.ProjectByRoot(root)
	if err != nil || project == nil {
		t.Fatalf("项目没有落库：%+v err=%v", project, err)
	}
	if project.Name != filepath.Base(root) {
		t.Fatalf("项目名 %q", project.Name)
	}

	a.AddProject(root)
	projects, err := store.ListProjects()
	if err != nil || len(projects) != 1 {
		t.Fatalf("重复登记产生了多条：%+v err=%v", projects, err)
	}
}

// TestAddProjectGuards 检查没有存储或空路径时不登记。
func TestAddProjectGuards(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.ChatStore = nil
	a.AddProject(t.TempDir())
	if a.ProjectsDirty {
		t.Fatal("没有存储时登记了项目")
	}

	a.ChatStore = openTestStore(t)
	a.ProjectsDirty = false
	a.AddProject("   ")
	if a.ProjectsDirty {
		t.Fatal("空路径登记了项目")
	}
}

// TestAddProjectError 检查登记失败时错误写进提示条：用一个已关闭的存储
// 制造写入失败。
func TestAddProjectError(t *testing.T) {
	a, _ := zzSidebarApp(t)
	closed := openTestStore(t)
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	a.ChatStore = closed
	a.ChatError = ""
	a.AddProject(t.TempDir())
	if a.ChatError == "" {
		t.Fatal("存储不可用时没有报错")
	}
}

// TestProjectIDForRoot 经 NewChat 观察工作区到项目 ID 的查找：匹配项目时
// 新会话归属它，无关目录或没有存储时保持不归属，查找失败也只回落为空。
func TestProjectIDForRoot(t *testing.T) {
	a, store := zzSidebarApp(t)
	root := t.TempDir()
	project, err := store.CreateProject("项目", root)
	if err != nil {
		t.Fatal(err)
	}
	if !a.SetWorkspace(root, false) {
		t.Fatal("切换工作区失败")
	}
	a.Section = SidebarProject
	a.NewChat()
	if a.Chat.ProjectID != project.ID {
		t.Fatalf("项目选项卡下新会话归属 %q，想要 %q", a.Chat.ProjectID, project.ID)
	}

	loose := t.TempDir()
	if !a.SetWorkspace(loose, false) {
		t.Fatal("切换工作区失败")
	}
	a.Section = SidebarChat
	a.NewChat()
	if a.Chat.ProjectID != "" {
		t.Fatalf("聊天选项卡下的会话归属了 %q", a.Chat.ProjectID)
	}

	a.ChatStore = nil
	if !a.SetWorkspace(root, false) {
		t.Fatal("切换工作区失败")
	}
	a.NewChat()
	if a.Chat.ProjectID != "" {
		t.Fatalf("没有存储时会话归属了 %q", a.Chat.ProjectID)
	}

	// 关闭后的存储让查找报错：只记日志，仍然按不归属处理。
	closed := openTestStore(t)
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	a.ChatStore = closed
	a.NewChat()
	if a.Chat.ProjectID != "" {
		t.Fatalf("查找失败时会话归属了 %q", a.Chat.ProjectID)
	}
}

// TestNewProjectChat 检查在项目文件夹里新建会话：切到项目目录并归属项目；
// 文件夹不可用时给出错误并且不留会话。
func TestNewProjectChat(t *testing.T) {
	a, store := zzSidebarApp(t)
	root := t.TempDir()
	project, err := store.CreateProject("项目", root)
	if err != nil {
		t.Fatal(err)
	}
	group := ProjectGroup{ID: project.ID, Name: project.Name, Root: root}
	a.NewProjectChat(group)
	if a.Chat.ProjectID != project.ID || a.Chat.Workspace != root || a.WorkspaceRoot != root {
		t.Fatalf("会话 chat=%+v workspace=%q", a.Chat, a.WorkspaceRoot)
	}
	if a.Section != SidebarProject || !a.FocusComposer {
		t.Fatalf("section=%d focus=%v", a.Section, a.FocusComposer)
	}

	missing := filepath.Join(t.TempDir(), "gone")
	a.ChatError = ""
	a.NewProjectChat(ProjectGroup{ID: project.ID, Name: "项目", Root: missing})
	if a.ChatError == "" {
		t.Fatal("不可用的项目文件夹没有报错")
	}
	if a.WorkspaceRoot != root || a.Chat.Workspace != root {
		t.Fatalf("失败后工作区改成了 workspace=%q chat=%q", a.WorkspaceRoot, a.Chat.Workspace)
	}
	if a.Chat.ProjectID != project.ID {
		t.Fatalf("失败后会话的项目归属 %q", a.Chat.ProjectID)
	}
}

// TestArchiveConversationBranches 检查归档非当前会话与当前会话：后者会结算
// 回复并换一条新会话。
func TestArchiveConversationBranches(t *testing.T) {
	a, store := zzSidebarApp(t)
	other := storeThread(t, store, t.TempDir(), "别的会话")
	epoch := a.ChatEpoch
	a.ArchiveConversation(other.ID)
	if !a.ProjectsDirty || !a.ArchivedDirty {
		t.Fatal("归档没有标脏列表")
	}
	if a.ChatEpoch != epoch || a.Chat.ID == other.ID {
		t.Fatalf("归档非当前会话动了当前会话：epoch=%d", a.ChatEpoch)
	}
	archived, err := store.ListArchivedConversations()
	if err != nil || len(archived) != 1 || archived[0].ID != other.ID {
		t.Fatalf("归档结果 %+v err=%v", archived, err)
	}

	current := storeThread(t, store, t.TempDir(), "当前会话")
	a.OpenConversation(current.ID)
	if a.Chat.ID != current.ID {
		t.Fatalf("没有打开当前会话：%q", a.Chat.ID)
	}
	streaming := a.Chat.Add(chatAssistant, "进行中", chatStreaming)
	a.StreamMsg = streaming
	epoch = a.ChatEpoch
	a.ArchiveConversation(current.ID)
	if a.ChatEpoch == epoch {
		t.Fatal("归档当前会话没有推进 epoch")
	}
	if a.Chat.ID == current.ID || !a.FocusComposer {
		t.Fatalf("归档当前会话后仍是它：%q", a.Chat.ID)
	}
	if streaming.Status != chatStopped {
		t.Fatalf("被归档的流式消息没有结算：%q", streaming.Status)
	}
	if a.StreamMsg != nil {
		t.Fatal("归档后仍挂着流句柄")
	}

	before := a.Chat.ID
	a.ArchiveConversation("missing")
	a.ArchiveConversation("")
	if a.Chat.ID != before {
		t.Fatalf("归档不存在的会话换了当前会话：%q", a.Chat.ID)
	}
	if _, err := store.ConversationByID(current.ID); err != nil {
		t.Fatal(err)
	}

	a.ChatStore = nil
	a.ArchiveConversation("anything")
}

// TestBranchConversationSettlesStream 检查分支先结算当前回复再打开副本，
// 并对空 ID 与空存储提前返回。
func TestBranchConversationSettlesStream(t *testing.T) {
	a, store := zzSidebarApp(t)
	conv := storeThread(t, store, t.TempDir(), "要分支的会话")
	a.OpenConversation(conv.ID)
	a.Chat.Add(chatUser, "进行中", chatStreaming)
	epoch := a.ChatEpoch

	a.BranchConversation(conv.ID)
	if a.ChatEpoch == epoch {
		t.Fatal("分支没有推进 epoch")
	}
	if a.Chat.ID == conv.ID || a.Chat.Title != "要分支的会话（分支）" {
		t.Fatalf("分支结果 id=%q title=%q", a.Chat.ID, a.Chat.Title)
	}
	if !a.FocusComposer || !a.ProjectsDirty {
		t.Fatalf("分支后 focus=%v dirty=%v", a.FocusComposer, a.ProjectsDirty)
	}
	if list, err := store.ListConversations(); err != nil || len(list) != 2 {
		t.Fatalf("分支后的会话数 %+v err=%v", list, err)
	}

	a.BranchConversation("")
	a.BranchConversation("missing")
	if a.ChatError == "" {
		t.Fatal("分支不存在的会话没有报错")
	}

	a.ChatStore = nil
	a.BranchConversation(conv.ID)
}

// TestDeleteConversationBranches 检查删除普通会话与当前会话，以及对空值
// 的提前返回。
func TestDeleteConversationBranches(t *testing.T) {
	a, store := zzSidebarApp(t)
	other := storeThread(t, store, t.TempDir(), "别的会话")
	a.DeleteConversation(other.ID)
	if got, err := store.ConversationByID(other.ID); err != nil || got != nil {
		t.Fatalf("删除没有生效：%+v err=%v", got, err)
	}
	if !a.ProjectsDirty || !a.ArchivedDirty {
		t.Fatal("删除没有标脏列表")
	}

	current := storeThread(t, store, t.TempDir(), "当前会话")
	a.OpenConversation(current.ID)
	epoch := a.ChatEpoch
	a.DeleteConversation(current.ID)
	if a.ChatEpoch == epoch || a.Chat.ID == current.ID {
		t.Fatalf("删除当前会话后 state epoch=%d chat=%q", a.ChatEpoch, a.Chat.ID)
	}
	if !a.FocusComposer {
		t.Fatal("删除当前会话后没有聚焦输入")
	}

	a.DeleteConversation("")
	a.DeleteConversation("missing")
	a.ChatStore = nil
	a.DeleteConversation(current.ID)
}

// TestDeleteProjectBranches 检查删除项目：清除展开状态、当前会话属于它时
// 换一条新会话；项目不存在与空 ID 时安全返回。
func TestDeleteProjectBranches(t *testing.T) {
	a, store := zzSidebarApp(t)
	root := t.TempDir()
	project, err := store.CreateProject("项目", root)
	if err != nil {
		t.Fatal(err)
	}
	conv := storeThreadIn(t, store, root, project.ID, "项目会话")
	a.ProjectsOpen[root] = true
	a.OpenConversation(conv.ID)
	if a.Chat.ProjectID != project.ID {
		t.Fatalf("当前会话不属于项目：%q", a.Chat.ProjectID)
	}
	epoch := a.ChatEpoch

	a.DeleteProject(project.ID)
	if a.ChatEpoch == epoch {
		t.Fatal("删除当前项目没有推进 epoch")
	}
	if a.Chat.ProjectID == project.ID || !a.FocusComposer {
		t.Fatalf("删除后会话仍归属项目：%q", a.Chat.ProjectID)
	}
	if _, ok := a.ProjectsOpen[root]; ok {
		t.Fatal("项目展开状态没有清掉")
	}
	if got, err := store.ProjectByID(project.ID); err != nil || got != nil {
		t.Fatalf("项目没有删除：%+v err=%v", got, err)
	}

	a.DeleteProject("")
	a.DeleteProject("missing")

	// 当前会话不属于被删项目时，当前会话保持不变。
	kept := storeThread(t, store, t.TempDir(), "保留会话")
	a.OpenConversation(kept.ID)
	other, err := store.CreateProject("另一个", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.DeleteProject(other.ID)
	if a.Chat.ID != kept.ID {
		t.Fatalf("删除无关项目换了当前会话：%q", a.Chat.ID)
	}

	a.ChatStore = nil
	a.DeleteProject(other.ID)
}

// TestBeginInstallSherpa 检查首次下载的确认框与它的「非删除」分类，以及
// 确认后走安装分支（已置安装中时安装入口直接返回，不联网）。
func TestBeginInstallSherpa(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.BeginInstallSherpa()
	if !a.ConfirmOpen || a.ConfirmKind != app.ConfirmSherpaInstall {
		t.Fatalf("没有打开确认：open=%v kind=%d", a.ConfirmOpen, a.ConfirmKind)
	}
	if a.ConfirmID != "" || a.ConfirmName != "" || a.ConfirmIndex != -1 {
		t.Fatalf("确认状态 id=%q name=%q index=%d", a.ConfirmID, a.ConfirmName, a.ConfirmIndex)
	}
	if a.ConfirmDestructive() {
		t.Fatal("首次下载被当成删除")
	}

	a.SherpaInstalling = true
	a.ConfirmDelete()
	if !a.SherpaInstalling {
		t.Fatal("安装分支改了安装状态")
	}
	if a.ConfirmOpen || a.ConfirmIndex != -1 {
		t.Fatalf("确认框没有关：open=%v index=%d", a.ConfirmOpen, a.ConfirmIndex)
	}
}

// TestBeginRenameAndDeleteConversation 检查重命名与删除会话的对话框预填：
// 标题去空白，空标题回落到「新对话」。
func TestBeginRenameAndDeleteConversation(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.BeginRename(ConversationSummary{ID: "c1", Title: "  标题  "})
	if !a.RenameOpen || !a.RenameFocus || a.RenameID != "c1" || a.RenameText != "标题" {
		t.Fatalf("重命名状态 open=%v focus=%v id=%q text=%q", a.RenameOpen, a.RenameFocus, a.RenameID, a.RenameText)
	}

	a.BeginDeleteConversation(ConversationSummary{ID: "c2", Title: "  "})
	if !a.ConfirmOpen || a.ConfirmKind != app.ConfirmConversation || a.ConfirmName != "新对话" {
		t.Fatalf("删除会话确认 open=%v kind=%d name=%q", a.ConfirmOpen, a.ConfirmKind, a.ConfirmName)
	}
	if a.ConfirmID != "c2" || a.ConfirmIndex != -1 {
		t.Fatalf("删除会话确认 id=%q index=%d", a.ConfirmID, a.ConfirmIndex)
	}

	a.BeginDeleteProject(ProjectGroup{ID: "p1", Root: "/tmp/某个项目"})
	if a.ConfirmName != "某个项目" || a.ConfirmKind != app.ConfirmProject {
		t.Fatalf("空名称项目回落到文件夹名 %q kind=%d", a.ConfirmName, a.ConfirmKind)
	}
}

// TestStoreErrorsSurfaced 检查存储不可用时归档、分支、删除与重命名都把
// 错误留在 ChatError 上，而不是静默失败。
func TestStoreErrorsSurfaced(t *testing.T) {
	a, store := zzSidebarApp(t)
	conv := storeThread(t, store, t.TempDir(), "会话")
	root := t.TempDir()
	project, err := store.CreateProject("项目", root)
	if err != nil {
		t.Fatal(err)
	}
	closed := openTestStore(t)
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	a.ChatStore = closed

	cases := []struct {
		name string
		call func()
	}{
		{"archive", func() { a.ArchiveConversation(conv.ID) }},
		{"branch", func() { a.BranchConversation(conv.ID) }},
		{"delete conversation", func() { a.DeleteConversation(conv.ID) }},
		{"delete project", func() { a.DeleteProject(project.ID) }},
		{"rename", func() {
			a.RenameID = conv.ID
			a.RenameText = "新标题"
			a.CommitRename()
		}},
	}
	for _, c := range cases {
		a.ChatError = ""
		c.call()
		if a.ChatError == "" {
			t.Errorf("%s 没有报告存储错误", c.name)
		}
	}
}

// TestPickProjectFolderWithoutWindow 检查没有窗口时选择文件夹直接返回，
// 不启动系统对话框。
func TestPickProjectFolderWithoutWindow(t *testing.T) {
	a, _ := zzSidebarApp(t)
	a.Win = nil
	a.ProjectsDirty = false
	a.PickProjectFolder()
	if a.ProjectsDirty {
		t.Fatal("没有窗口时登记了项目")
	}
}
