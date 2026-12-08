package main

import (
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// projectGroup is one folder and the threads stored under it. Projects are
// derived from the conversations, so several threads share one folder.
type projectGroup struct {
	Root          string
	Conversations []conversationSummary
}

// loadProjects reads the stored threads and groups them by folder, the
// newest project first, as the rows were ordered.
func (a *app) loadProjects() {
	a.projectsDirty = false
	if a.chatStore == nil {
		a.projects = nil
		return
	}
	list, err := a.chatStore.listConversations()
	if err != nil {
		a.setChatError(err)
		a.projects = nil
		return
	}
	groups := make([]projectGroup, 0, len(list))
	index := map[string]int{}
	for _, conv := range list {
		root := conv.Workspace
		if root == "" {
			root = a.workspaceRoot
		}
		i, ok := index[root]
		if !ok {
			i = len(groups)
			index[root] = i
			groups = append(groups, projectGroup{Root: root})
		}
		groups[i].Conversations = append(groups[i].Conversations, conv)
	}
	a.projects = groups
	log.Printf("project: loaded conversations=%d projects=%d", len(list), len(groups))
}

// projectsView is the sidebar's 项目 page: threads grouped by folder.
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
						a.projectEmpty(c, "还没有会话。发送第一条消息后，当前工作区会成为一个项目。", false)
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

// projectEmpty is the page's box for no rows, red when storage failed.
func (a *app) projectEmpty(c *ui.Context, message string, failed bool) {
	t := c.Theme()
	color := t.TextMuted
	if failed {
		color = t.Danger
	}
	ui.Box(c).FillWidth().Padding(16, 14).Radius(12).
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.22)).Children(func() {
		ui.Text(c, message).FontSize(textSmall).TextColor(color)
	})
}

// projectGroupView is one folder: a header that folds its threads, then
// the threads themselves.
func (a *app) projectGroupView(c *ui.Context, group projectGroup) {
	t := c.Theme()
	open := a.projectOpen(group.Root)
	name := filepath.Base(group.Root)

	head := ui.ButtonBase(c).FillWidth().Padding(9, 10).Radius(10).
		AlignItems(ui.Center).Gap(8).Label(name).Cursor(ui.CursorPointer)
	if head.Hovered() {
		head.Background(t.SurfaceHover.Alpha(0.38))
	}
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

// projectConversationRow is one stored thread; a click opens it.
func (a *app) projectConversationRow(c *ui.Context, conv conversationSummary) {
	t := c.Theme()
	selected := a.chat != nil && a.chat.ID == conv.ID
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	row := ui.ButtonBase(c).FillWidth().Height(30).Padding(0, 10).Radius(8).
		AlignItems(ui.Center).Gap(8).Label(title).Cursor(ui.CursorPointer)
	switch {
	case selected:
		row.Background(t.Accent.Alpha(0.12))
	case row.Hovered():
		row.Background(t.SurfaceHover.Alpha(0.38))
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

// projectOpen says whether a group shows its threads; the active project
// starts open.
func (a *app) projectOpen(root string) bool {
	if open, ok := a.projectsOpen[root]; ok {
		return open
	}
	return root == a.workspaceRoot
}

// openConversation loads a stored thread, makes its folder the active
// project, and shows it in the chat section. A running reply is settled
// first, so the thread left behind keeps what it had.
func (a *app) openConversation(id string) {
	if id == "" || a.chatStore == nil {
		return
	}
	if a.chat != nil && a.chat.ID == id {
		a.section = 0
		a.focusComposer = true
		return
	}
	conv, err := a.chatStore.conversationByID(id)
	if err != nil {
		a.setChatError(err)
		return
	}
	if conv == nil {
		log.Printf("project: conversation %s not found", id)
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
		log.Printf("project: workspace %s unavailable for conversation=%s, keeping %s", root, conv.ID, a.workspaceRoot)
		conv.Workspace = a.workspaceRoot
	}
	a.clearChatError()
	a.section = 0
	a.focusComposer = true
	log.Printf("chat: opened conversation=%s workspace=%s messages=%d", conv.ID, conv.Workspace, len(conv.Messages))
}

// relativeTime names when a thread last changed, in the page's local
// terms.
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
