package main

import (
	"log"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// navItem is one entry of the sidebar's navigation.
type navItem struct {
	Label string
	Icon  *ui.SVG
}

var navItems = []navItem{
	{Label: "对话", Icon: iconMessage},
	{Label: "项目", Icon: iconFolder},
	{Label: "技能", Icon: iconSparkles},
}

// titleBand is the strip the window controls take at the top of the
// window. Without them, as in full screen or a view test, the sidebar
// toggle keeps a strip of its own.
func titleBand(bar ui.TitleBar) float32 {
	band := max(bar.Height, bar.Bottom)
	if band <= 0 {
		band = 34
	}
	return band
}

// sidebar is the frosted rail on the left: a new chat button, the sections,
// and the settings entry at its bottom. It starts under the window
// controls, which it leaves room for, and drags the window as a title bar
// does. Its wrapper clips and fades it as the user collapses it.
func (a *app) sidebar(c *ui.Context) {
	t := c.Theme()
	top := titleBand(c.TitleBar())

	rail := ui.Column(c).Absolute().Left(0).Top(0).Bottom(0).Width(sidebarWidth).
		Padding(top+10, 10, 12, 10).Gap(2).DragWindow()
	frost(rail, t, 30, func() {
		newChat := ui.ButtonBase(c).FillWidth().Height(36).
			Padding(0, 10).Gap(8).Radius(10).
			AlignItems(ui.Center).Justify(ui.Start).Label("新对话").Cursor(ui.CursorPointer)
		newChat.Background(t.SurfaceHover.Alpha(0.5))
		if newChat.Hovered() {
			newChat.Background(t.SurfaceHover.Alpha(0.85))
		}
		newChat.Children(func() {
			appIcon(c, iconPlus, 13, t.TextMuted, newChat.Hovered())
			ui.Text(c, "新对话").FontSize(textBody).FontWeight(500).TextColor(t.Text)
		})
		if newChat.Clicked() {
			a.newChat()
			a.focusComposer = true
		}

		ui.Box(c).Height(10)

		for i, item := range navItems {
			selected := a.section == i
			row := ui.ButtonBase(c).FillWidth().Height(34).
				Padding(0, 10).Gap(10).Radius(9).
				AlignItems(ui.Center).Justify(ui.Start).Label(item.Label).Cursor(ui.CursorPointer)
			switch {
			case selected:
				selectedPane(row, t)
			case row.Hovered():
				row.Background(t.SurfaceHover.Alpha(0.38))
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

		ui.Spacer(c)
		ui.Divider(c).Margin(4, 6)

		settings := ui.ButtonBase(c).FillWidth().Height(34).
			Padding(0, 10).Gap(10).Radius(9).
			AlignItems(ui.Center).Justify(ui.Start).Label("设置").Cursor(ui.CursorPointer)
		switch {
		case a.settingsOpen:
			selectedPane(settings, t)
		case settings.Hovered():
			settings.Background(t.SurfaceHover.Alpha(0.38))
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
	})
}

// newChat cancels a running reply and starts a fresh thread. The one left
// behind is already stored.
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
	a.chatList = ui.ListState{}
	a.editingKey = 0
	a.copiedKey = 0
	log.Printf("chat: new conversation=%s previous=%s messages=%d", a.chat.ID, previous, previousCount)
}

// sidebarToggle collapses or shows the rail. It sits right of the window
// controls, where the system puts a sidebar button, and stays there while
// the rail is away.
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
	if b.Hovered() {
		b.Background(t.SurfaceHover.Alpha(0.6))
	}
	b.Children(func() {
		appIcon(c, icon, 16, t.TextMuted, b.Hovered())
	})
	if b.Clicked() {
		a.sidebarCollapsed = !a.sidebarCollapsed
	}
}
