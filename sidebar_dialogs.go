package main

import (
	"strings"

	"jagent/internal/logx"

	"github.com/egoist/mygo/ui"
)

// 删除确认对话框的目标类型。
const (
	confirmConversation = iota
	confirmProject
)

// renameDialog 是重命名会话的小对话框：输入新标题，Enter 或「保存」提交，
// Escape 或点击外部取消。
func (a *app) renameDialog(c *ui.Context) {
	if !a.renameOpen {
		return
	}
	t := c.Theme()
	ui.DialogBase(c, &a.renameOpen, func(_, panel ui.Element) {
		frostDialog(panel, t, 30).Width(380).Padding(20).Gap(12).Radius(18).
			Shadow(0, 24, 60, 0, ui.RGBA(0, 0, 0, 0.4))
		panel.Children(func() {
			ui.Text(c, "重命名会话").FontSize(textSection).FontWeight(600).TextColor(t.Text)
			in := configInput(c, "rename-conversation", "会话标题", "输入新的会话标题", &a.renameText)
			if a.renameFocus {
				in.Focus()
				a.renameFocus = false
			}
			if in.Submitted() {
				a.commitRename()
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if configButton(c, "取消", configNeutral, false).Clicked() {
					a.renameOpen = false
				}
				empty := strings.TrimSpace(a.renameText) == ""
				if configButton(c, "保存", configPrimary, empty).Clicked() {
					a.commitRename()
				}
			})
		})
	})
}

// commitRename 把对话框里的标题写进数据库，并同步当前会话。
func (a *app) commitRename() {
	id := a.renameID
	title := strings.TrimSpace(a.renameText)
	if a.chatStore == nil || id == "" || title == "" {
		return
	}
	if err := a.chatStore.RenameConversation(id, title); err != nil {
		a.setChatError(err)
		return
	}
	if a.chat != nil && a.chat.ID == id {
		a.chat.Title = title
	}
	a.projectsDirty = true
	a.renameOpen = false
	a.renameID = ""
	a.renameFocus = false
	logx.Noticef("chat", "renamed conversation=%s", id)
}

// confirmDialog 是删除会话或项目的确认框；删除不可撤销，因此先问一次。
func (a *app) confirmDialog(c *ui.Context) {
	if !a.confirmOpen {
		return
	}
	t := c.Theme()
	title, message := "删除会话？", "「"+a.confirmName+"」及其消息将被永久删除，此操作不可撤销。"
	if a.confirmKind == confirmProject {
		title = "删除项目？"
		message = "「" + a.confirmName + "」及其全部会话会被永久删除；磁盘上的文件夹不会被删除。"
	}
	ui.DialogBase(c, &a.confirmOpen, func(_, panel ui.Element) {
		frostDialog(panel, t, 30).Width(400).Padding(20).Gap(10).Radius(18).
			Shadow(0, 24, 60, 0, ui.RGBA(0, 0, 0, 0.4))
		panel.Children(func() {
			ui.Text(c, title).FontSize(textSection).FontWeight(600).TextColor(t.Text)
			ui.Text(c, message).FontSize(textSmall).TextColor(t.TextMuted)
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).MarginTop(4).Children(func() {
				if configButton(c, "取消", configNeutral, false).Clicked() {
					a.confirmOpen = false
				}
				if configButton(c, "删除", configDanger, false).Clicked() {
					a.confirmOpen = false
					switch a.confirmKind {
					case confirmProject:
						a.deleteProject(a.confirmID)
					default:
						a.deleteConversation(a.confirmID)
					}
				}
			})
		})
	})
}
