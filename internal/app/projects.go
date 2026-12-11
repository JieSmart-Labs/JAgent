package app

import (
	"fmt"
	"strings"

	"jagent/internal/logx"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// ProjectGroup 是一个显式项目及其下存储的会话。项目由用户在侧栏新建，
// 会话在创建时按当前文件夹归入项目。
type ProjectGroup struct {
	ID            string
	Name          string
	Root          string
	Conversations []ConversationSummary
}

// loadProjects 读取项目与未归档会话，按 project_id 归组；不归属任何项目
// （或项目已不存在）的会话放进 chatConversations，供侧栏「对话」列表。
// 项目与会话都保持存储层的更新时间倒序。
func (a *App) LoadProjects() {
	a.ProjectsDirty = false
	a.ChatConversations = nil
	if a.ChatStore == nil {
		a.Projects = nil
		return
	}
	projects, err := a.ChatStore.ListProjects()
	if err != nil {
		a.setChatError(err)
		a.Projects = nil
		return
	}
	list, err := a.ChatStore.ListConversations()
	if err != nil {
		a.setChatError(err)
		a.Projects = nil
		return
	}
	groups := make([]ProjectGroup, 0, len(projects))
	index := make(map[string]int, len(projects))
	for _, project := range projects {
		index[project.ID] = len(groups)
		groups = append(groups, ProjectGroup{ID: project.ID, Name: project.Name, Root: project.Root})
	}
	for _, conv := range list {
		// 子代理会话属于它发起的那条会话，不混进「对话」或项目树；它们由
		// 输入卡上方的状态胶囊与对话里的 task 卡片进入。
		if conv.ParentID != "" {
			continue
		}
		if i, ok := index[conv.ProjectID]; ok && conv.ProjectID != "" {
			groups[i].Conversations = append(groups[i].Conversations, conv)
			continue
		}
		a.ChatConversations = append(a.ChatConversations, conv)
	}
	a.Projects = groups
	// 侧栏列表刚换过，# 引用的候选会话随之一并重算。
	a.rebuildSessionRefs()
	logx.Infof("project", "loaded conversations=%d projects=%d loose=%d", len(list), len(groups), len(a.ChatConversations))
}

// ProjectName 返回会话所属项目的显示名；不归属任何项目时返回空串。
func (a *App) ProjectName() string {
	if a.Chat == nil || a.Chat.ProjectID == "" {
		return ""
	}
	for _, group := range a.Projects {
		if group.ID == a.Chat.ProjectID {
			return group.Name
		}
	}
	return ""
}

// ProjectRoot 返回会话所属项目的根目录；不归属任何项目时返回空串。
func (a *App) ProjectRoot() string {
	if a.Chat == nil || a.Chat.ProjectID == "" {
		return ""
	}
	for _, group := range a.Projects {
		if group.ID == a.Chat.ProjectID {
			return group.Root
		}
	}
	return ""
}

// LandingProjectName 是落地页胶囊上的名字：会话所属项目名；不归属项目时
// 显示「不选择项目」，与胶囊菜单里的同名首项对齐。工作区路径仍留在提示里。
func (a *App) LandingProjectName() string {
	if name := a.ProjectName(); name != "" {
		return name
	}
	return "不选择项目"
}

// LandingProjectRoot 是胶囊的提示文字：项目根目录，或当前工作区。
func (a *App) LandingProjectRoot() string {
	if root := a.ProjectRoot(); root != "" {
		return root
	}
	return a.WorkspaceRoot
}

// MoveIntoProject 给当前会话指定一个已有项目：会话归属与工作区一起换到这个
// 项目的根目录，效果等同于在侧栏项目页里新建会话。已经发过消息的会话也允许
// 换项目——胶囊在任何会话里都在，用户改主意时不该被拒绝。项目胶囊只负责
// 选项目，不改变侧栏项目树的折叠状态：切换前把旧、新项目当前的展开状态
// 记下来，切完工作区后侧栏仍按原样显示。
func (a *App) MoveIntoProject(group ProjectGroup) {
	if a.Chat == nil || a.ChatStore == nil {
		return
	}
	if a.ProjectsOpen == nil {
		a.ProjectsOpen = map[string]bool{}
	}
	a.ProjectsOpen[a.WorkspaceRoot] = a.ProjectOpen(a.WorkspaceRoot)
	a.ProjectsOpen[group.Root] = a.ProjectOpen(group.Root)
	if !a.SetWorkspace(group.Root, true) {
		a.setChatError(fmt.Errorf("项目文件夹不可用：%s", group.Root))
		return
	}
	previous := a.Chat.ProjectID
	a.Chat.ProjectID = group.ID
	a.Chat.Workspace = group.Root
	if err := a.ChatStore.UpdateProject(a.Chat.ID, group.ID); err != nil {
		// 写库失败时回滚内存里的归属，免得界面显示的状态和库里对不上。
		a.Chat.ProjectID = previous
		a.setChatError(err)
		return
	}
	a.ProjectsDirty = true
	logx.Noticef("project", "moved Conversation=%s project=%s from=%s", a.Chat.ID, group.ID, previous)
}

// projectOpen 报告一个分组是否展开其会话；当前项目默认展开。
func (a *App) ProjectOpen(root string) bool {
	if open, ok := a.ProjectsOpen[root]; ok {
		return open
	}
	return root == a.WorkspaceRoot
}

// SidebarMatches 报告一条会话是否匹配侧栏搜索框的内容。空查询全部通过；
// 有查询时按标题做忽略大小写的包含匹配，标题为空的新会话按「新对话」比对。
func (a *App) SidebarMatches(conv ConversationSummary) bool {
	query := strings.ToLower(strings.TrimSpace(a.SidebarQuery))
	if query == "" {
		return true
	}
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	return strings.Contains(strings.ToLower(title), query)
}

// ChatListShown 返回聊天选项卡下要显示的会话：不归属项目的散会话，按搜索框
// 过滤。过滤只影响显示，a.ChatConversations 本身不动。
func (a *App) ChatListShown() []ConversationSummary {
	out := make([]ConversationSummary, 0, len(a.ChatConversations))
	for _, conv := range a.ChatConversations {
		if a.SidebarMatches(conv) {
			out = append(out, conv)
		}
	}
	return out
}

// ProjectListShown 返回项目选项卡下要显示的项目：每个项目只保留匹配搜索的
// 会话，会话全部被过滤掉的项目整个隐藏。
func (a *App) ProjectListShown() []ProjectGroup {
	query := strings.TrimSpace(a.SidebarQuery)
	if query == "" {
		return a.Projects
	}
	out := make([]ProjectGroup, 0, len(a.Projects))
	for _, group := range a.Projects {
		kept := make([]ConversationSummary, 0, len(group.Conversations))
		for _, conv := range group.Conversations {
			if a.SidebarMatches(conv) {
				kept = append(kept, conv)
			}
		}
		if len(kept) == 0 {
			continue
		}
		group.Conversations = kept
		out = append(out, group)
	}
	return out
}

// LastProject 返回最近一次有会话的项目：Projects 由 LoadProjects 按更新时间
// 倒序排好，第一个就是。没有项目时返回 false。
func (a *App) LastProject() (ProjectGroup, bool) {
	if len(a.Projects) == 0 {
		return ProjectGroup{}, false
	}
	return a.Projects[0], true
}

// currentProject 返回当前会话所属项目；会话不属于项目时退回最近一次有会话
// 的项目，都没有才返回 false。侧栏的「新建对话」用它决定新会话落在哪。
func (a *App) currentProject() (ProjectGroup, bool) {
	if a.Chat != nil && a.Chat.ProjectID != "" {
		for _, group := range a.Projects {
			if group.ID == a.Chat.ProjectID {
				return group, true
			}
		}
	}
	return a.LastProject()
}

// MoveOutOfProject 让当前会话脱离项目，回到「聊天」选项卡下的散会话。工作区
// 一起挪到这条会话自己的沙箱：脱离项目之后不该还读写那个项目的文件。写库
// 失败时回滚内存里的归属，免得界面和库里对不上。
func (a *App) MoveOutOfProject() {
	if a.Chat == nil || a.ChatStore == nil || a.Chat.ProjectID == "" {
		return
	}
	previous := a.Chat.ProjectID
	a.Chat.ProjectID = ""
	if err := a.ChatStore.UpdateProject(a.Chat.ID, ""); err != nil {
		a.Chat.ProjectID = previous
		a.setChatError(err)
		return
	}
	// 已经在这个会话的沙箱里就不用再切，免得白重置终端与文件树。
	if root := a.ensureChatWorkspace(a.Chat.ID); root != "" && root != a.WorkspaceRoot {
		a.SetWorkspace(root, true)
		a.Chat.ProjectID = ""
	}
	a.ProjectsDirty = true
	logx.Noticef("project", "moved Conversation=%s out of project=%s", a.Chat.ID, previous)
}

// syncSidebarTab 让侧栏选项卡对上当前会话的归属：会话属于项目就停在项目
// 选项卡，否则回聊天。它只换列表，不动归属——切换会话时不该改这条会话
// 自己的工作区。
func (a *App) syncSidebarTab() {
	if a.Chat != nil && a.Chat.ProjectID != "" {
		a.Section = SidebarProject
		return
	}
	a.Section = SidebarChat
}

// SelectSidebarTab 切换侧栏选项卡，并让空会话跟着换项目归属：切到项目时
// 进入最近一次会话所在的项目，切回聊天时脱离项目。已经发过消息的会话只换
// 列表、不动归属——中途换工作区会让后续工具调用跑进别的目录。
func (a *App) SelectSidebarTab(tab int) {
	if tab != SidebarProject {
		tab = SidebarChat
	}
	a.Section = tab
	if a.Chat == nil || len(a.Chat.Messages) > 0 {
		return
	}
	switch tab {
	case SidebarProject:
		if group, ok := a.LastProject(); ok && a.Chat.ProjectID != group.ID {
			a.MoveIntoProject(group)
		}
	case SidebarChat:
		a.MoveOutOfProject()
	}
}

// openConversation 加载一条已存储的会话，把它的文件夹设为当前项目，并在
// 对话分区中显示。正在进行的回复会先结束，让被留下的会话保住已有内容。
func (a *App) OpenConversation(id string) {
	if id == "" || a.ChatStore == nil {
		return
	}
	if a.Chat != nil && a.Chat.ID == id {
		a.syncSidebarTab()
		a.FocusComposer = true
		return
	}
	conv, err := a.ChatStore.ConversationByID(id)
	if err != nil {
		a.setChatError(err)
		return
	}
	if conv == nil {
		logx.Warnf("project", "Conversation %s not found", id)
		return
	}

	a.settleStreamForReset()
	a.clearSuggestion()
	// 录音属于打开前的草稿：切会话时停止并丢弃，不插进目标会话。
	a.discardVoice()
	a.ChatEpoch++
	a.Busy, a.Stopping = false, false
	a.StreamMsg = nil
	a.Chat = conv
	a.Diffs = nil
	a.clearMessageImages()
	a.ChatList = ui.ListState{}
	a.Doc.SetText(richtext.NewText(""))
	a.Completion = Completion{}
	a.Attachments = nil
	a.PlanMode = false
	a.Permission = clampPermission(conv.Permission)
	conv.Permission = a.Permission
	a.EditingKey, a.CopiedKey = 0, 0
	a.ActivityOpen = ActivityPaneNone

	root := conv.Workspace
	if root == "" {
		root = a.WorkspaceRoot
	}
	if !a.SetWorkspace(root, true) {
		logx.Warnf("project", "workspace %s unavailable for Conversation=%s, keeping %s", logx.SafePath(root), conv.ID, logx.SafePath(a.WorkspaceRoot))
		conv.Workspace = a.WorkspaceRoot
	}
	a.clearChatError()
	a.syncSidebarTab()
	a.FocusComposer = true
	logx.Noticef("chat", "opened Conversation=%s workspace=%s messages=%d", conv.ID, logx.SafePath(conv.Workspace), len(conv.Messages))
}
