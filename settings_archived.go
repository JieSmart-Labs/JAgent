package main

import (
	"strings"

	"jagent/internal/logx"

	"github.com/egoist/mygo/ui"
)

// loadArchivedConversations 读取已归档会话，供设置的「归档」分区。
func (a *app) loadArchivedConversations() {
	a.archivedDirty = false
	if a.chatStore == nil {
		a.archivedConversations = nil
		return
	}
	list, err := a.chatStore.ListArchivedConversations()
	if err != nil {
		a.setChatError(err)
		a.archivedConversations = nil
		return
	}
	a.archivedConversations = list
}

// archivedSettings 是设置的「归档」分区：归档的会话在这里恢复或删除。
func (a *app) archivedSettings(c *ui.Context) {
	t := c.Theme()
	if a.archivedDirty {
		a.loadArchivedConversations()
	}
	ui.Text(c, "归档").FontSize(textSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "归档的会话不出现在侧栏的对话与项目列表中，可以在这里恢复或删除。").
		FontSize(textSmall).TextColor(t.TextMuted).MarginTop(2)

	if a.chatStore == nil {
		ui.Text(c, "对话存储不可用，归档列表暂时无法读取。").FontSize(textSmall).
			TextColor(t.Danger).MarginTop(16)
		return
	}
	if len(a.archivedConversations) == 0 {
		ui.Text(c, "还没有归档的会话。").FontSize(textSmall).TextColor(t.TextMuted).MarginTop(16)
		return
	}
	ui.Scroll(c).FillWidth().Grow(1).MarginTop(12).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for _, conv := range a.archivedConversations {
				a.archivedConversationRow(c, conv)
			}
		})
	})
}

// archivedConversationRow 是一条归档会话：标题、文件夹与归档时间，右侧
// 是恢复与删除；删除先变成行内二次确认。
func (a *app) archivedConversationRow(c *ui.Context, conv conversationSummary) {
	t := c.Theme()
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	row := ui.Row(c).FillWidth().Padding(10, 12).Radius(10).
		AlignItems(ui.Center).Gap(10).
		Background(t.Surface.Alpha(0.25)).Border(1, t.Border.Alpha(0.4))
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(textSmall).FontWeight(500).TextColor(t.Text).
				SingleLine().Ellipsis("…")
			meta := conv.Workspace
			if stamp := relativeTime(conv.UpdatedAt, a.now); stamp != "" {
				if meta != "" {
					meta += " · "
				}
				meta += stamp
			}
			ui.Text(c, meta).FontSize(textMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…").Tooltip(conv.Workspace)
		})
		if a.archiveConfirmID == conv.ID {
			if configButton(c, "取消", configNeutral, false).Clicked() {
				a.archiveConfirmID = ""
			}
			if configButton(c, "确认删除", configDanger, false).Clicked() {
				a.archiveConfirmID = ""
				a.deleteConversation(conv.ID)
			}
			return
		}
		if configButton(c, "恢复", configPrimary, false).Clicked() {
			a.restoreConversation(conv.ID)
		}
		if configButton(c, "删除", configDanger, false).Clicked() {
			a.archiveConfirmID = conv.ID
		}
	})
}

// restoreConversation 把会话移出归档，让它回到「对话」或项目树。
func (a *app) restoreConversation(id string) {
	if a.chatStore == nil || id == "" {
		return
	}
	if err := a.chatStore.SetConversationArchived(id, false); err != nil {
		a.setChatError(err)
		return
	}
	a.archivedDirty = true
	a.projectsDirty = true
	logx.Noticef("chat", "restored conversation=%s", id)
}
