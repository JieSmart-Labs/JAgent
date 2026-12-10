package app

import (
	"fmt"
	"path/filepath"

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

// LandingProjectName 是落地页胶囊上的名字：会话所属项目名；不归属项目时用
// 工作区文件夹名。工作区是根目录或家目录时退回「聊天」，那两个位置当作没有
// 项目可言。
func (a *App) LandingProjectName() string {
	if name := a.ProjectName(); name != "" {
		return name
	}
	root := filepath.Clean(a.WorkspaceRoot)
	if root == "." || root == string(filepath.Separator) || (a.HomeDir != "" && root == filepath.Clean(a.HomeDir)) {
		return "聊天"
	}
	return filepath.Base(root)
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

// openConversation 加载一条已存储的会话，把它的文件夹设为当前项目，并在
// 对话分区中显示。正在进行的回复会先结束，让被留下的会话保住已有内容。
func (a *App) OpenConversation(id string) {
	if id == "" || a.ChatStore == nil {
		return
	}
	if a.Chat != nil && a.Chat.ID == id {
		a.Section = 0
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
	a.ChatList = ui.ListState{}
	a.Doc.SetText(richtext.NewText(""))
	a.Completion = Completion{}
	a.Attachments = nil
	a.PlanMode = false
	a.Permission = clampPermission(conv.Permission)
	conv.Permission = a.Permission
	a.EditingKey, a.CopiedKey = 0, 0
	a.ActivityOpen = false

	root := conv.Workspace
	if root == "" {
		root = a.WorkspaceRoot
	}
	if !a.SetWorkspace(root, true) {
		logx.Warnf("project", "workspace %s unavailable for Conversation=%s, keeping %s", logx.SafePath(root), conv.ID, logx.SafePath(a.WorkspaceRoot))
		conv.Workspace = a.WorkspaceRoot
	}
	a.clearChatError()
	a.Section = 0
	a.FocusComposer = true
	logx.Noticef("chat", "opened Conversation=%s workspace=%s messages=%d", conv.ID, logx.SafePath(conv.Workspace), len(conv.Messages))
}
