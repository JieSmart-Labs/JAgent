package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"jagent/internal/logx"

	"github.com/egoist/mygo"
)

// projectIDForRoot 返回当前工作区对应的项目 ID；没有匹配项目时为空。
func (a *App) projectIDForRoot(root string) string {
	if a.ChatStore == nil {
		return ""
	}
	project, err := a.ChatStore.ProjectByRoot(root)
	if err != nil {
		logx.Warnf("project", "lookup root %s: %v", logx.SafePath(root), logx.SafeError(err))
		return ""
	}
	if project == nil {
		return ""
	}
	return project.ID
}

// newProjectChat 在项目文件夹里开始一条归属该项目的新会话。
func (a *App) NewProjectChat(group ProjectGroup) {
	// 先切工作区再开会话：NewChat 会给新会话按目录定归属，顺序反了会让
	// 会话先落在旧目录上。切目录失败时仍然开会话，只是留在原工作区。
	ok := a.SetWorkspace(group.Root, true)
	a.Section = SidebarProject
	a.NewChat()
	if !ok {
		a.setChatError(fmt.Errorf("项目文件夹不可用：%s", group.Root))
		a.Chat.ProjectID = group.ID
		return
	}
	a.Chat.ProjectID = group.ID
	a.Chat.Workspace = group.Root
	a.FocusComposer = true
	logx.Noticef("project", "new Conversation in project=%s root=%s", group.ID, logx.SafePath(group.Root))
}

// NewChatProject 返回「新建对话」该落在哪个项目：当前会话所属的项目，没有
// 归属时退回最近一次有会话的项目（见 currentProject）。它只做选择、不开会
// 话——开会话由调用方调 NewProjectChat 完成，免得两处都开、点一次出来两条。
// 一个项目都没有时返回 false，调用方退回普通的新会话。
func (a *App) NewChatProject() (ProjectGroup, bool) {
	return a.currentProject()
}

// StartChatFromSidebar 是侧栏动作按钮点击后的全部后果，两个选项卡分流：
//
//   - 聊天选项卡先走 NewChat，让新会话落在它自己的沙箱、清掉项目归属。这里
//     不能先试 NewChatProject：它在会话没有归属时会兜底选最近一次会话所在的
//     项目，只要有项目就会命中，选项卡跟着跳到项目——与按钮上写的「发起聊
//     天」相反。
//   - 项目选项卡走 NewChatProject + NewProjectChat。NewChatProject 只挑项目、
//     不开会话，所以这里必须显式调 NewProjectChat 一次；反过来，调用方不能再
//     自己开一遍，否则点一次会连续开两条会话。
func (a *App) StartChatFromSidebar() {
	if a.Section == SidebarProject {
		if group, ok := a.NewChatProject(); ok {
			a.NewProjectChat(group)
			return
		}
	}
	a.NewChat()
}

// addProject 登记一个文件夹作为项目并展开它；同一文件夹重复选择时只展开
// 已有项目。
func (a *App) AddProject(root string) {
	if a.ChatStore == nil || strings.TrimSpace(root) == "" {
		return
	}
	project, err := a.ChatStore.CreateProject(filepath.Base(root), root)
	if err != nil {
		a.setChatError(err)
		return
	}
	a.Section = SidebarProject
	a.ProjectsOpen[project.Root] = true
	a.ProjectsDirty = true
	logx.Noticef("project", "created project=%s root=%s", project.ID, logx.SafePath(project.Root))
}

// pickProjectFolder 在 UI 线程之外打开系统文件夹选择器，回到主线程登记
// 项目。
func (a *App) PickProjectFolder() {
	win := a.Win
	if win == nil {
		return
	}
	go func() {
		defer a.Guard("project", "新建项目对话框")()
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            win,
			Title:             "新建项目",
			ButtonLabel:       "选择",
			Directory:         true,
			CreateDirectories: true,
		})
		if err != nil {
			logx.Warnf("project", "open folder dialog: %v", logx.SafeError(err))
			return
		}
		if len(paths) == 0 {
			return
		}
		win.Update(func() {
			defer a.Guard("project", "登记项目")()
			a.AddProject(paths[0])
		})
	}()
}

// archiveConversation 把会话移出「对话」与项目树；归档当前会话后开始一条
// 新会话，避免界面上留着一个不在列表里的会话。
func (a *App) ArchiveConversation(id string) {
	if a.ChatStore == nil || id == "" {
		return
	}
	current := a.Chat != nil && a.Chat.ID == id
	if current {
		a.settleStreamForReset()
		a.ChatEpoch++
	}
	if err := a.ChatStore.SetConversationArchived(id, true); err != nil {
		a.setChatError(err)
		return
	}
	a.ProjectsDirty = true
	a.ArchivedDirty = true
	logx.Noticef("chat", "archived conversation=%s", id)
	if current {
		a.NewChat()
		a.FocusComposer = true
	}
}

// branchConversation 复制一条会话为新 ID 并打开副本。复制前先结算当前
// 回复，避免把流式中的半条消息写进分支。
func (a *App) BranchConversation(id string) {
	if a.ChatStore == nil || id == "" {
		return
	}
	a.settleStreamForReset()
	a.ChatEpoch++
	newID, err := a.ChatStore.DuplicateConversation(id)
	if err != nil {
		a.setChatError(err)
		return
	}
	a.ProjectsDirty = true
	a.OpenConversation(newID)
	a.FocusComposer = true
}

// beginRename 打开重命名对话框并预填当前标题。
func (a *App) BeginRename(conv ConversationSummary) {
	a.RenameID = conv.ID
	a.RenameText = strings.TrimSpace(conv.Title)
	a.RenameFocus = true
	a.RenameOpen = true
}

// beginDeleteConversation 打开删除会话的确认对话框。
func (a *App) BeginDeleteConversation(conv ConversationSummary) {
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	a.ConfirmKind = ConfirmConversation
	a.ConfirmID = conv.ID
	a.ConfirmName = title
	a.ConfirmIndex = -1
	a.ConfirmOpen = true
}

// beginDeleteProject 打开删除项目的确认对话框。
func (a *App) BeginDeleteProject(group ProjectGroup) {
	name := group.Name
	if name == "" {
		name = filepath.Base(group.Root)
	}
	a.ConfirmKind = ConfirmProject
	a.ConfirmID = group.ID
	a.ConfirmName = name
	a.ConfirmIndex = -1
	a.ConfirmOpen = true
}

// deleteConversation 删除会话；删的是当前会话时先结算回复并换一条新会话。
func (a *App) DeleteConversation(id string) {
	if a.ChatStore == nil || id == "" {
		return
	}
	current := a.Chat != nil && a.Chat.ID == id
	if current {
		a.settleStreamForReset()
		a.ChatEpoch++
	}
	if err := a.ChatStore.DeleteConversation(id); err != nil {
		a.setChatError(err)
		return
	}
	a.ProjectsDirty = true
	a.ArchivedDirty = true
	logx.Noticef("chat", "deleted conversation=%s", id)
	if current {
		a.NewChat()
		a.FocusComposer = true
	}
}

// deleteProject 删除项目及其全部会话，磁盘文件夹不动。当前会话属于该项目
// 时，删除后换一条不归属项目的新会话。
func (a *App) DeleteProject(id string) {
	if a.ChatStore == nil || id == "" {
		return
	}
	project, err := a.ChatStore.ProjectByID(id)
	if err != nil {
		a.setChatError(err)
		return
	}
	current := a.Chat != nil && a.Chat.ProjectID != "" && a.Chat.ProjectID == id
	if current {
		a.settleStreamForReset()
		a.ChatEpoch++
	}
	if err := a.ChatStore.DeleteProject(id); err != nil {
		a.setChatError(err)
		return
	}
	if project != nil {
		delete(a.ProjectsOpen, project.Root)
	}
	a.ProjectsDirty = true
	a.ArchivedDirty = true
	logx.Noticef("project", "deleted project=%s", id)
	if current {
		// 先刷新项目列表再开新会话：NewChat 在项目选项卡下按列表挑归属，
		// 缓存里还留着刚删掉的项目会让新会话又挂回去。
		a.LoadProjects()
		a.NewChat()
		a.FocusComposer = true
	}
}
