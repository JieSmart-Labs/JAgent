package app

import (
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
	a.AgentConversations = nil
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
		// 子代理会话单独成组，不混进「对话」或项目树，否则用户会在自己的
		// 会话里看到一堆工具人。
		if conv.ParentID != "" {
			a.AgentConversations = append(a.AgentConversations, conv)
			continue
		}
		if i, ok := index[conv.ProjectID]; ok && conv.ProjectID != "" {
			groups[i].Conversations = append(groups[i].Conversations, conv)
			continue
		}
		a.ChatConversations = append(a.ChatConversations, conv)
	}
	a.Projects = groups
	logx.Infof("project", "loaded conversations=%d projects=%d loose=%d agents=%d", len(list), len(groups), len(a.ChatConversations), len(a.AgentConversations))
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
