package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"jagent/internal/logx"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// projectGroup 是一个显式项目及其下存储的会话。项目由用户在侧栏新建，
// 会话在创建时按当前文件夹归入项目。
type projectGroup struct {
	ID            string
	Name          string
	Root          string
	Conversations []conversationSummary
}

// loadProjects 读取项目与未归档会话，按 project_id 归组；不归属任何项目
// （或项目已不存在）的会话放进 chatConversations，供侧栏「对话」列表。
// 项目与会话都保持存储层的更新时间倒序。
func (a *app) loadProjects() {
	a.projectsDirty = false
	a.chatConversations = nil
	if a.chatStore == nil {
		a.projects = nil
		return
	}
	projects, err := a.chatStore.ListProjects()
	if err != nil {
		a.setChatError(err)
		a.projects = nil
		return
	}
	list, err := a.chatStore.ListConversations()
	if err != nil {
		a.setChatError(err)
		a.projects = nil
		return
	}
	groups := make([]projectGroup, 0, len(projects))
	index := make(map[string]int, len(projects))
	for _, project := range projects {
		index[project.ID] = len(groups)
		groups = append(groups, projectGroup{ID: project.ID, Name: project.Name, Root: project.Root})
	}
	for _, conv := range list {
		if i, ok := index[conv.ProjectID]; ok && conv.ProjectID != "" {
			groups[i].Conversations = append(groups[i].Conversations, conv)
			continue
		}
		a.chatConversations = append(a.chatConversations, conv)
	}
	a.projects = groups
	logx.Infof("project", "loaded conversations=%d projects=%d loose=%d", len(list), len(groups), len(a.chatConversations))
}

// projectsView 是侧栏的「项目」页：逐个列出显式项目及其会话。
func (a *app) projectsView(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).FillWidth().Grow(1).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(768).Padding(12, 0).Gap(8).Children(func() {
				ui.Text(c, "项目").FontSize(textSection).FontWeight(600).TextColor(t.Text)
				if a.chatStore == nil {
					a.projectEmpty(c, "对话存储不可用，项目列表暂时无法读取。", true)
					return
				}
				if len(a.projects) == 0 {
					if a.chatError != "" {
						a.projectEmpty(c, "读取项目失败："+a.chatError, true)
					} else {
						a.projectEmpty(c, "还没有项目。点侧栏「项目」右侧的加号选择一个文件夹新建项目。", false)
					}
					return
				}
				if a.chatError != "" {
					ui.Text(c, a.chatError).FontSize(textMeta).TextColor(t.Danger)
				}
				for _, group := range a.projects {
					a.projectGroupView(c, group)
				}
			})
		})
	})
}

// projectEmpty 是页面在没有行时显示的框，存储失败时用红色。
func (a *app) projectEmpty(c *ui.Context, message string, failed bool) {
	t := c.Theme()
	color := t.TextMuted
	if failed {
		color = t.Danger
	}
	ui.Box(c).FillWidth().Padding(16, 14).Radius(radiusCard).
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.22)).Children(func() {
		ui.Text(c, message).FontSize(textSmall).TextColor(color)
	})
}

// projectGroupView 绘制一个项目：可折叠其会话的标题行，然后是会话本身。
func (a *app) projectGroupView(c *ui.Context, group projectGroup) {
	t := c.Theme()
	open := a.projectOpen(group.Root)
	name := group.Name
	if name == "" {
		name = filepath.Base(group.Root)
	}

	head := ui.ButtonBase(c).FillWidth().Padding(9, 10).Radius(10).
		AlignItems(ui.Center).Gap(8).Label(name).Cursor(ui.CursorPointer)
	head.Background(hoverTint(head, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	head.Children(func() {
		chev := appIcon(c, iconChevronDown, 11, t.TextMuted, head.Hovered())
		if !open {
			chev.Rotate(-90)
		}
		appIcon(c, iconFolder, 15, t.TextMuted, head.Hovered())
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, name).FontSize(textBody).FontWeight(500).TextColor(t.Text).SingleLine()
			ui.Text(c, group.Root).FontSize(textMeta).TextColor(t.TextMuted.Alpha(0.85)).
				SingleLine().Ellipsis("…").Tooltip(group.Root)
		})
		ui.Textf(c, "%d", len(group.Conversations)).FontSize(textMeta).TextColor(t.TextMuted)
	})
	if head.Clicked() {
		a.projectsOpen[group.Root] = !open
	}
	if !open {
		return
	}
	ui.Column(c).FillWidth().Padding(0, 0, 0, 30).Gap(2).Children(func() {
		for _, conv := range group.Conversations {
			a.projectConversationRow(c, conv)
		}
	})
}

// projectConversationRow 是一条已存储的会话，点击即可打开。
func (a *app) projectConversationRow(c *ui.Context, conv conversationSummary) {
	t := c.Theme()
	selected := a.chat != nil && a.chat.ID == conv.ID
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	row := ui.ButtonBase(c).FillWidth().Height(30).Padding(0, 10).Radius(8).
		AlignItems(ui.Center).Gap(8).Label(title).Cursor(ui.CursorPointer)
	if selected {
		row.Background(t.Accent.Alpha(0.12))
	} else {
		row.Background(hoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	}
	row.Children(func() {
		color, weight := t.TextMuted, 400
		if selected {
			color, weight = t.Text, 500
		}
		ui.Text(c, title).FontSize(textSmall).FontWeight(weight).TextColor(color).
			SingleLine().Ellipsis("…").Grow(1)
		ui.Text(c, relativeTime(conv.UpdatedAt, a.now)).FontSize(textMeta).TextColor(t.TextMuted)
	})
	if row.Clicked() {
		a.openConversation(conv.ID)
	}
}

// projectOpen 报告一个分组是否展开其会话；当前项目默认展开。
func (a *app) projectOpen(root string) bool {
	if open, ok := a.projectsOpen[root]; ok {
		return open
	}
	return root == a.workspaceRoot
}

// openConversation 加载一条已存储的会话，把它的文件夹设为当前项目，并在
// 对话分区中显示。正在进行的回复会先结束，让被留下的会话保住已有内容。
func (a *app) openConversation(id string) {
	if id == "" || a.chatStore == nil {
		return
	}
	if a.chat != nil && a.chat.ID == id {
		a.section = 0
		a.focusComposer = true
		return
	}
	conv, err := a.chatStore.ConversationByID(id)
	if err != nil {
		a.setChatError(err)
		return
	}
	if conv == nil {
		logx.Warnf("project", "conversation %s not found", id)
		return
	}

	a.settleStreamForReset()
	a.chatEpoch++
	a.busy, a.stopping = false, false
	a.streamMsg = nil
	a.chat = conv
	a.chatList = ui.ListState{}
	a.doc.SetText(richtext.NewText(""))
	a.completion = completion{}
	a.attachments = nil
	a.planMode = false
	a.editingKey, a.copiedKey = 0, 0

	root := conv.Workspace
	if root == "" {
		root = a.workspaceRoot
	}
	if !a.setWorkspace(root, true) {
		logx.Warnf("project", "workspace %s unavailable for conversation=%s, keeping %s", logx.SafePath(root), conv.ID, logx.SafePath(a.workspaceRoot))
		conv.Workspace = a.workspaceRoot
	}
	a.clearChatError()
	a.section = 0
	a.focusComposer = true
	logx.Noticef("chat", "opened conversation=%s workspace=%s messages=%d", conv.ID, logx.SafePath(conv.Workspace), len(conv.Messages))
}

// relativeTime 以页面的本地表述说明会话最后变更的时间。
func relativeTime(ms int64, now time.Time) string {
	if ms <= 0 {
		return ""
	}
	at := time.UnixMilli(ms)
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 48*time.Hour:
		return "昨天"
	case at.Year() == now.Year():
		return at.Format("01-02")
	default:
		return at.Format("2006-01-02")
	}
}
