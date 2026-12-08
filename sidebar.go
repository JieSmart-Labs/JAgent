package main

import (
	"jagent/internal/logx"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// navItem 是侧栏导航中的一项。
type navItem struct {
	Label string
	Icon  *ui.SVG
}

var navItems = []navItem{
	{Label: "对话", Icon: iconMessage},
	{Label: "项目", Icon: iconFolder},
	{Label: "技能", Icon: iconSparkles},
}

// titleBand 返回窗口顶部留给窗口控件的高度。没有窗口控件时（例如全屏或
// 视图测试），侧栏开关仍会保留自己的高度。
func titleBand(bar ui.TitleBar) float32 {
	band := max(bar.Height, bar.Bottom)
	if band <= 0 {
		band = 34
	}
	return band
}

// sidebar 绘制左侧的磨砂栏：新对话按钮、可展开的对话与项目树、技能入口，
// 以及底部的设置入口。它从窗口控件下方开始并为其留出空间，可以像标题栏
// 一样拖动窗口。外层容器在用户收起它时负责裁剪和淡出。
func (a *app) sidebar(c *ui.Context) {
	top := titleBand(c.TitleBar())

	rail := ui.Column(c).Absolute().Left(0).Top(0).Bottom(0).Width(a.sidebarW).
		Padding(top+10, 10, 12, 10).Gap(2).DragWindow()
	rail.Children(func() {
		a.sidebarNewChat(c)

		// 会话树可能比窗口高，中间部分单独滚动；新对话与设置保持固定。
		ui.Scroll(c).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				a.sidebarChatSection(c)
				a.sidebarProjectSection(c)
				a.sidebarNavRow(c, 2)
			})
		})

		ui.Divider(c).Margin(4, 6)
		a.sidebarSettingsRow(c)
	})
}

// sidebarNewChat 是侧栏顶部的「新对话」按钮。
func (a *app) sidebarNewChat(c *ui.Context) {
	t := c.Theme()
	newChat := ui.ButtonBase(c).FillWidth().Height(36).
		Padding(0, 10).Gap(8).Radius(10).
		AlignItems(ui.Center).Justify(ui.Start).Label("新对话").Cursor(ui.CursorPointer)
	newChat.Background(hoverTint(newChat, t.SurfaceHover.Alpha(0.5), t.SurfaceHover.Alpha(0.85)))
	newChat.Children(func() {
		appIcon(c, iconPlus, 13, t.TextMuted, newChat.Hovered())
		ui.Text(c, "新对话").FontSize(textBody).FontWeight(500).TextColor(t.Text)
	})
	newChat = pressFeedback(newChat)
	if newChat.Clicked() {
		a.newChat()
		a.focusComposer = true
	}
}

// sidebarNavRow 是侧栏里的普通导航项；目前用于「技能」。
func (a *app) sidebarNavRow(c *ui.Context, i int) {
	t := c.Theme()
	item := navItems[i]
	selected := a.section == i && !a.settingsOpen
	row := ui.ButtonBase(c).FillWidth().Height(34).
		Padding(0, 10).Gap(10).Radius(9).
		AlignItems(ui.Center).Justify(ui.Start).Label(item.Label).Cursor(ui.CursorPointer)
	if selected {
		selectedPane(row, t)
	} else {
		row.Background(hoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	}
	row.Children(func() {
		color, weight := t.TextMuted, 400
		if selected {
			color, weight = t.Text, 500
		}
		appIcon(c, item.Icon, 16, color, row.Hovered())
		ui.Text(c, item.Label).FontSize(textBody).FontWeight(weight).
			TextColor(color).SingleLine()
	})
	if row.Clicked() {
		a.section = i
	}
}

// sidebarSettingsRow 是侧栏底部的设置入口。
func (a *app) sidebarSettingsRow(c *ui.Context) {
	t := c.Theme()
	settings := ui.ButtonBase(c).FillWidth().Height(34).
		Padding(0, 10).Gap(10).Radius(9).
		AlignItems(ui.Center).Justify(ui.Start).Label("设置").Cursor(ui.CursorPointer)
	if a.settingsOpen {
		selectedPane(settings, t)
	} else {
		settings.Background(hoverTint(settings, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	}
	settings.Children(func() {
		color, weight := t.TextMuted, 400
		if a.settingsOpen {
			color, weight = t.Text, 500
		}
		appIcon(c, iconGear, 16, color, settings.Hovered())
		ui.Text(c, "设置").FontSize(textBody).FontWeight(weight).
			TextColor(color).SingleLine()
	})
	if settings.Clicked() {
		a.openSettings()
	}
}

// newChat 结束正在进行的回复并开始一条新会话。被留下的会话已经保存。
// 新会话沿用当前工作区；若该目录是一个项目，则归入该项目。
func (a *app) newChat() {
	previous, previousCount := "", 0
	if a.chat != nil {
		previous, previousCount = a.chat.ID, len(a.chat.Messages)
	}
	a.settleStreamForReset()
	a.chatEpoch++
	a.busy, a.stopping = false, false
	a.doc.SetText(richtext.NewText(""))
	a.completion = completion{}
	a.attachments = nil
	a.planMode = false
	a.section = 0
	a.chat = newConversation()
	a.chat.Workspace = a.workspaceRoot
	a.chat.ProjectID = a.projectIDForRoot(a.workspaceRoot)
	a.chatList = ui.ListState{}
	a.editingKey = 0
	a.copiedKey = 0
	logx.Noticef("chat", "new conversation=%s previous=%s messages=%d project=%s", a.chat.ID, previous, previousCount, a.chat.ProjectID)
}

// sidebarToggle 收起或展开侧栏。它位于窗口控件右侧，也就是系统放置侧栏按钮
// 的位置；侧栏收起时它仍留在原处。
func (a *app) sidebarToggle(c *ui.Context) {
	t := c.Theme()
	bar := c.TitleBar()
	band := titleBand(bar)
	const size = float32(26)

	label, icon := "收起侧边栏", iconPanelLeftClose
	if a.sidebarCollapsed {
		label, icon = "展开侧边栏", iconPanelLeftOpen
	}
	b := ui.ButtonBase(c).Key("sidebar-toggle").Absolute().
		Left(bar.Left+8).Top((band-size)/2).
		Size(size, size).Radius(7).Center().
		Label(label).Cursor(ui.CursorPointer).Tooltip(label)
	b.Background(hoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
	b.Children(func() {
		appIcon(c, icon, 16, t.TextMuted, b.Hovered())
	})
	if b.Clicked() {
		a.sidebarCollapsed = !a.sidebarCollapsed
	}
}
