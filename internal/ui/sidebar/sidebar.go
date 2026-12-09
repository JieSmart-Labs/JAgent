package sidebar

import (
	"path/filepath"
	"strings"

	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// sidebar 绘制左侧的磨砂栏：新对话按钮、可展开的对话与项目树、技能入口，
// 以及底部的设置入口。它从窗口控件下方开始并为其留出空间，可以像标题栏
// 一样拖动窗口。外层容器在用户收起它时负责裁剪和淡出。
func Sidebar(a *app.App, c *ui.Context) {
	top := kit.TitleBand(c.TitleBar())

	rail := ui.Column(c).Absolute().Left(0).Top(0).Bottom(0).Width(a.SidebarW).
		Padding(top+10, 10, 12, 10).Gap(2).DragWindow()
	rail.Children(func() {
		sidebarNewChat(a, c)

		// 会话树可能比窗口高，中间部分单独滚动；新对话与设置保持固定。
		ui.Scroll(c).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				sidebarChatSection(a, c)
				sidebarProjectSection(a, c)
				sidebarAgentSection(a, c)
				sidebarNavRow(a, c, 2)
			})
		})

		ui.Divider(c).Margin(4, 6)
		sidebarSettingsRow(a, c)
	})
}

// sidebarNewChat 是侧栏顶部的「新对话」按钮。
func sidebarNewChat(a *app.App, c *ui.Context) {
	t := c.Theme()
	newChat := ui.ButtonBase(c).FillWidth().Height(36).
		Padding(0, 10).Gap(8).Radius(10).
		AlignItems(ui.Center).Justify(ui.Start).Label("新对话").Cursor(ui.CursorPointer)
	newChat.Background(kit.HoverTint(newChat, t.SurfaceHover.Alpha(0.5), t.SurfaceHover.Alpha(0.85)))
	newChat.Children(func() {
		kit.AppIcon(c, kit.IconPlus, 13, t.TextMuted, newChat.Hovered())
		ui.Text(c, "新对话").FontSize(kit.TextBody).FontWeight(500).TextColor(t.Text)
	})
	newChat = kit.PressFeedback(newChat)
	if newChat.Clicked() {
		a.NewChat()
		a.FocusComposer = true
	}
}

// sidebarNavRow 是侧栏里的普通导航项；目前用于「技能」。
func sidebarNavRow(a *app.App, c *ui.Context, i int) {
	t := c.Theme()
	item := navItems[i]
	selected := a.Section == i && !a.SettingsOpen
	row := ui.ButtonBase(c).FillWidth().Height(34).
		Padding(0, 10).Gap(10).Radius(9).
		AlignItems(ui.Center).Justify(ui.Start).Label(item.Label).Cursor(ui.CursorPointer)
	if selected {
		kit.SelectedPane(row, t)
	} else {
		row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	}
	row.Children(func() {
		color, weight := t.TextMuted, 400
		if selected {
			color, weight = t.Text, 500
		}
		kit.AppIcon(c, item.Icon, 16, color, row.Hovered())
		ui.Text(c, item.Label).FontSize(kit.TextBody).FontWeight(weight).
			TextColor(color).SingleLine()
	})
	if row.Clicked() {
		a.Section = i
	}
}

// sidebarSettingsRow 是侧栏底部的设置入口。
func sidebarSettingsRow(a *app.App, c *ui.Context) {
	t := c.Theme()
	settings := ui.ButtonBase(c).FillWidth().Height(34).
		Padding(0, 10).Gap(10).Radius(9).
		AlignItems(ui.Center).Justify(ui.Start).Label("设置").Cursor(ui.CursorPointer)
	if a.SettingsOpen {
		kit.SelectedPane(settings, t)
	} else {
		settings.Background(kit.HoverTint(settings, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	}
	settings.Children(func() {
		color, weight := t.TextMuted, 400
		if a.SettingsOpen {
			color, weight = t.Text, 500
		}
		kit.AppIcon(c, kit.IconGear, 16, color, settings.Hovered())
		ui.Text(c, "设置").FontSize(kit.TextBody).FontWeight(weight).
			TextColor(color).SingleLine()
	})
	if settings.Clicked() {
		a.OpenSettings()
	}
}

// sidebarToggle 收起或展开侧栏。它位于窗口控件右侧，也就是系统放置侧栏按钮
// 的位置；侧栏收起时它仍留在原处。
func SidebarToggle(a *app.App, c *ui.Context) {
	t := c.Theme()
	bar := c.TitleBar()
	band := kit.TitleBand(bar)
	const size = float32(26)

	label, icon := "收起侧边栏", kit.IconPanelLeftClose
	if a.SidebarCollapsed {
		label, icon = "展开侧边栏", kit.IconPanelLeftOpen
	}
	b := ui.ButtonBase(c).Key("sidebar-toggle").Absolute().
		Left(bar.Left+8).Top((band-size)/2).
		Size(size, size).Radius(7).Center().
		Label(label).Cursor(ui.CursorPointer).Tooltip(label)
	b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
	b.Children(func() {
		kit.AppIcon(c, icon, 16, t.TextMuted, b.Hovered())
	})
	if b.Clicked() {
		a.SidebarCollapsed = !a.SidebarCollapsed
	}
}

// sidebarChatSection 是侧栏的「对话」分区：标题行加上不归属任何项目的
// 会话。点击标题行展开/收起，并切回对话页。
func sidebarChatSection(a *app.App, c *ui.Context) {
	t := c.Theme()
	head := ui.ButtonBase(c).FillWidth().Height(34).
		Padding(0, 10).Gap(8).Radius(9).
		AlignItems(ui.Center).Justify(ui.Start).Label("对话").Cursor(ui.CursorPointer)
	selected := a.Section == 0 && !a.SettingsOpen
	if selected {
		kit.SelectedPane(head, t)
	} else {
		head.Background(kit.HoverTint(head, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	}
	head.Children(func() {
		// 分区标题是分类，不是内容：字号与列表一致，颜色再压一档，把重量
		// 完全留给下面的会话。
		ui.Text(c, "对话").FontSize(kit.TextSmall).FontWeight(400).TextColor(sectionInk(t)).
			SingleLine().Grow(1)
		// 展开/折叠标记跟在文字后面，只在鼠标进入这一行时出现。
		if head.Hovered() {
			chev := kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, true)
			if !a.ChatsExpanded {
				chev.Rotate(-90)
			}
		}
	})
	if head.Clicked() {
		a.ChatsExpanded = !a.ChatsExpanded
		a.Section = 0
	}
	if !a.ChatsExpanded {
		return
	}
	ui.Column(c).FillWidth().Gap(2).Padding(0, 0, 0, 24).Children(func() {
		if len(a.ChatConversations) == 0 {
			sidebarEmptyLine(a, c, "还没有不归属项目的对话")
			return
		}
		for _, conv := range a.ChatConversations {
			sidebarConversationRow(a, c, conv)
		}
	})
}

// sidebarAgentSection 是侧栏的「子代理」分区：主模型委派出去的会话单独
// 成组，带所属子代理名与运行状态。点开是它的只读过程页。
func sidebarAgentSection(a *app.App, c *ui.Context) {
	if len(a.AgentConversations) == 0 {
		return
	}
	t := c.Theme()
	head := ui.ButtonBase(c).FillWidth().Height(34).
		Padding(0, 10).Gap(8).Radius(9).
		AlignItems(ui.Center).Justify(ui.Start).Label("子代理").Cursor(ui.CursorPointer)
	head.Background(kit.HoverTint(head, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	head.Children(func() {
		ui.Text(c, "子代理").FontSize(kit.TextSmall).FontWeight(400).TextColor(sectionInk(t)).
			SingleLine().Grow(1)
		ui.Textf(c, "%d", len(a.AgentConversations)).FontSize(kit.TextMeta).TextColor(t.TextMuted)
		if head.Hovered() {
			chev := kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, true)
			if !a.AgentsExpanded {
				chev.Rotate(-90)
			}
		}
	})
	if head.Clicked() {
		a.AgentsExpanded = !a.AgentsExpanded
	}
	if !a.AgentsExpanded {
		return
	}
	ui.Column(c).FillWidth().Gap(2).Padding(0, 0, 0, 12).Children(func() {
		for _, conv := range a.AgentConversations {
			sidebarAgentRow(a, c, conv)
		}
	})
}

// agentRowTooltip 给子代理行一句说明：所属子代理与工作区。
func agentRowTooltip(conv app.ConversationSummary) string {
	name := conv.AgentName
	if name == "" {
		name = "子代理"
	}
	if conv.Workspace != "" {
		return name + " · " + conv.Workspace
	}
	return name
}

// sidebarAgentRow 是一条子代理会话行：所属子代理名作为前缀，运行中显示
// 转圈，等待批准时说明有人在等答复。
func sidebarAgentRow(a *app.App, c *ui.Context, conv app.ConversationSummary) {
	t := c.Theme()
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = conv.AgentName
	}
	sub := a.SubagentByID(conv.ID)
	selected := a.SubagentView == conv.ID

	row := ui.Row(c).FillWidth().Height(28).Padding(0, 6).Radius(8).
		AlignItems(ui.Center).Gap(4)
	if selected {
		row.Background(t.Accent.Alpha(0.12))
	} else {
		row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	}
	row.Children(func() {
		open := ui.ButtonBase(c).Grow(1).Height(28).Padding(0, 4).Gap(6).
			AlignItems(ui.Center).Justify(ui.Start).Label(title).Cursor(ui.CursorPointer)
		open.Children(func() {
			switch {
			case sub != nil && sub.Status == app.SubagentWaiting:
				kit.AppIcon(c, kit.IconHand, 12, ui.Hex("#b45309"), false)
			case sub != nil && sub.Active():
				ui.Spinner(c).Size(12, 12).Label("子代理运行中")
			default:
				kit.AppIcon(c, kit.IconSparkles, 12, t.TextMuted, false)
			}
			ui.Text(c, title).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).
				SingleLine().Ellipsis("…").Grow(1).Tooltip(agentRowTooltip(conv))
		})
		if open.Clicked() {
			if a.SubagentView == conv.ID {
				a.CloseSubagent()
			} else {
				a.OpenSubagent(conv.ID)
			}
		}
		if row.Hovered() {
			del := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(6).
				Label("删除子代理会话：" + title).Tooltip("删除").Cursor(ui.CursorPointer)
			del.Background(kit.HoverTint(del, ui.Color{}, t.SurfaceHover.Alpha(0.7)))
			del.Children(func() {
				kit.AppIcon(c, kit.IconArchive, 13, t.TextMuted, del.Hovered())
			})
			if del.Clicked() {
				a.DeleteSubagentConversation(conv.ID)
			}
		} else {
			ui.Text(c, kit.RelativeTime(conv.UpdatedAt, a.Now)).FontSize(kit.TextMeta).TextColor(t.TextMuted)
		}
	})
}

// sidebarProjectSection 是侧栏的「项目」分区：标题行（右侧带新建项目
// 入口）下是项目，项目再展开会话。
func sidebarProjectSection(a *app.App, c *ui.Context) {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Height(34).Radius(9).AlignItems(ui.Center)
	row.Children(func() {
		head := ui.ButtonBase(c).Grow(1).Height(34).
			Padding(0, 10).Gap(8).Radius(9).
			AlignItems(ui.Center).Justify(ui.Start).Label("项目").Cursor(ui.CursorPointer)
		selected := a.Section == 1 && !a.SettingsOpen
		if selected {
			kit.SelectedPane(head, t)
		} else {
			head.Background(kit.HoverTint(head, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
		}
		head.Children(func() {
			ui.Text(c, "项目").FontSize(kit.TextSmall).FontWeight(400).TextColor(sectionInk(t)).
				SingleLine().Grow(1)
			if row.Hovered() {
				chev := kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, true)
				if !a.ProjectsExpanded {
					chev.Rotate(-90)
				}
			}
		})
		if head.Clicked() {
			a.ProjectsExpanded = !a.ProjectsExpanded
			a.Section = 1
		}
		plus := ui.ButtonBase(c).Size(26, 26).Radius(7).Center().
			Label("新建项目").Tooltip("新建项目").Cursor(ui.CursorPointer).MarginRight(4)
		plus.Background(kit.HoverTint(plus, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
		plus.Children(func() {
			kit.AppIcon(c, kit.IconPlus, 13, t.TextMuted, plus.Hovered())
		})
		if plus.Clicked() {
			a.PickProjectFolder()
		}
	})
	if !a.ProjectsExpanded {
		return
	}
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		if len(a.Projects) == 0 {
			sidebarEmptyLine(a, c, "还没有项目")
			return
		}
		for _, group := range a.Projects {
			sidebarProjectRow(a, c, group)
		}
	})
}

// sidebarConversationRow 是一条侧栏会话行：左侧在任务进行中显示转圈，
// 右侧悬停时把时间换成归档入口；右键菜单提供重命名、分支与删除。
func sidebarConversationRow(a *app.App, c *ui.Context, conv app.ConversationSummary) {
	t := c.Theme()
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	selected := a.Chat != nil && a.Chat.ID == conv.ID
	busy := a.Chat != nil && a.Chat.ID == conv.ID && a.Busy

	row := ui.Row(c).FillWidth().Height(28).Padding(0, 6).Radius(8).
		AlignItems(ui.Center).Gap(4)
	if selected {
		row.Background(t.Accent.Alpha(0.12))
	} else {
		row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	}
	row.Children(func() {
		open := ui.ButtonBase(c).Grow(1).Height(28).Padding(0, 4).Gap(6).
			AlignItems(ui.Center).Justify(ui.Start).Label(title).Cursor(ui.CursorPointer)
		open.Children(func() {
			if busy {
				ui.Spinner(c).Size(12, 12).Label("任务进行中")
			}
			// 会话是分类下的内容，比分区标题更强：正文墨色、中粗。
			weight := 500
			if selected {
				weight = 600
			}
			ui.Text(c, title).FontSize(kit.TextSmall).FontWeight(weight).TextColor(t.Text).
				SingleLine().Ellipsis("…").Grow(1).Tooltip(conv.Workspace)
		})
		if open.Clicked() {
			a.OpenConversation(conv.ID)
		}
		if row.Hovered() {
			archive := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(6).
				Label("归档会话：" + title).Tooltip("归档会话").Cursor(ui.CursorPointer)
			archive.Background(kit.HoverTint(archive, ui.Color{}, t.SurfaceHover.Alpha(0.7)))
			archive.Children(func() {
				kit.AppIcon(c, kit.IconArchive, 13, t.TextMuted, archive.Hovered())
			})
			if archive.Clicked() {
				a.ArchiveConversation(conv.ID)
			}
		} else {
			ui.Text(c, kit.RelativeTime(conv.UpdatedAt, a.Now)).FontSize(kit.TextMeta).TextColor(t.TextMuted)
		}
	})
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("重命名").Chosen() {
			a.BeginRename(conv)
		}
		if m.Item("创建分支").Chosen() {
			a.BranchConversation(conv.ID)
		}
		m.Separator()
		if m.Item("删除…").Danger().Chosen() {
			a.BeginDeleteConversation(conv)
		}
	})
}

// sidebarProjectRow 是一个项目：点击行内任意位置（新建会话加号除外）展开
// 或收起，右侧常态显示会话数、悬停换成展开标记；右键可以删除整个项目。
func sidebarProjectRow(a *app.App, c *ui.Context, group app.ProjectGroup) {
	t := c.Theme()
	name := group.Name
	if name == "" {
		name = filepath.Base(group.Root)
	}
	open := a.ProjectOpen(group.Root)

	row := ui.Row(c).FillWidth().Height(30).Radius(8).
		AlignItems(ui.Center).Gap(2)
	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	row.Children(func() {
		head := ui.ButtonBase(c).Grow(1).Height(30).Padding(0, 8, 0, 10).Gap(6).
			AlignItems(ui.Center).Justify(ui.Start).Label(name).Cursor(ui.CursorPointer)
		head.Children(func() {
			kit.AppIcon(c, kit.IconFolder, 15, t.TextMuted, head.Hovered())
			// 项目是分类层，弱化颜色；会话数随行内嵌，点击它也整行折叠。
			ui.Text(c, name).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…").Grow(1).Tooltip(group.Root)
			if row.Hovered() {
				chev := kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, true)
				if !open {
					chev.Rotate(-90)
				}
			} else {
				ui.Textf(c, "%d", len(group.Conversations)).FontSize(kit.TextMeta).TextColor(t.TextMuted)
			}
		})
		if head.Clicked() {
			a.ProjectsOpen[group.Root] = !open
		}
		plus := ui.ButtonBase(c).Size(22, 22).Radius(6).Center().
			Label("在 " + name + " 中新建会话").Tooltip("新建会话").Cursor(ui.CursorPointer)
		plus.Background(kit.HoverTint(plus, ui.Color{}, t.SurfaceHover.Alpha(0.7)))
		plus.Children(func() {
			kit.AppIcon(c, kit.IconPlus, 12, t.TextMuted, plus.Hovered())
		})
		if plus.Clicked() {
			a.NewProjectChat(group)
		}
	})
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("删除项目…").Danger().Chosen() {
			a.BeginDeleteProject(group)
		}
	})
	if !open {
		return
	}
	ui.Column(c).FillWidth().Gap(2).Padding(0, 0, 0, 24).Children(func() {
		if len(group.Conversations) == 0 {
			sidebarEmptyLine(a, c, "还没有会话")
			return
		}
		for _, conv := range group.Conversations {
			sidebarConversationRow(a, c, conv)
		}
	})
}

// sectionInk 是分区标题的颜色：比列表里的次要文字再淡一档，让分类退到
// 内容之后。字号与列表一致，弱化只靠颜色。
func sectionInk(t *ui.Theme) ui.Color {
	return t.TextMuted.Alpha(0.7)
}

// sidebarEmptyLine 是展开后没有内容时的一行浅色说明。
func sidebarEmptyLine(a *app.App, c *ui.Context, label string) {
	ui.Text(c, label).FontSize(kit.TextMeta).TextColor(c.Theme().TextMuted).Padding(3, 4)
}

// renameDialog 是重命名会话的小对话框：输入新标题，Enter 或「保存」提交，
// Escape 或点击外部取消。
func RenameDialog(a *app.App, c *ui.Context) {
	if !a.RenameOpen {
		return
	}
	t := c.Theme()
	ui.DialogBase(c, &a.RenameOpen, func(_, panel ui.Element) {
		kit.FrostDialog(panel, t, 30).Width(380).Padding(20).Gap(12).Radius(18).
			Shadow(0, 24, 60, 0, ui.RGBA(0, 0, 0, 0.4))
		panel.Children(func() {
			ui.Text(c, "重命名会话").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
			in := kit.ConfigInput(c, "rename-Conversation", "会话标题", "输入新的会话标题", &a.RenameText)
			if a.RenameFocus {
				in.Focus()
				a.RenameFocus = false
			}
			if in.Submitted() {
				a.CommitRename()
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if kit.ConfigButton(c, "取消", kit.ConfigNeutral, false).Clicked() {
					a.RenameOpen = false
				}
				empty := strings.TrimSpace(a.RenameText) == ""
				if kit.ConfigButton(c, "保存", kit.ConfigPrimary, empty).Clicked() {
					a.CommitRename()
				}
			})
		})
	})
}

// ConfirmDialog 是删除会话或项目的确认框；删除不可撤销，因此先问一次。
func ConfirmDialog(a *app.App, c *ui.Context) {
	if !a.ConfirmOpen {
		return
	}
	t := c.Theme()
	title, message := "删除会话？", "「"+a.ConfirmName+"」及其消息将被永久删除，此操作不可撤销。"
	if a.ConfirmKind == app.ConfirmProject {
		title = "删除项目？"
		message = "「" + a.ConfirmName + "」及其全部会话会被永久删除；磁盘上的文件夹不会被删除。"
	}
	ui.DialogBase(c, &a.ConfirmOpen, func(_, panel ui.Element) {
		kit.FrostDialog(panel, t, 30).Width(400).Padding(20).Gap(10).Radius(18).
			Shadow(0, 24, 60, 0, ui.RGBA(0, 0, 0, 0.4))
		panel.Children(func() {
			ui.Text(c, title).FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
			ui.Text(c, message).FontSize(kit.TextSmall).TextColor(t.TextMuted)
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).MarginTop(4).Children(func() {
				if kit.ConfigButton(c, "取消", kit.ConfigNeutral, false).Clicked() {
					a.ConfirmOpen = false
				}
				if kit.ConfigButton(c, "删除", kit.ConfigDanger, false).Clicked() {
					a.ConfirmOpen = false
					switch a.ConfirmKind {
					case app.ConfirmProject:
						a.DeleteProject(a.ConfirmID)
					default:
						a.DeleteConversation(a.ConfirmID)
					}
				}
			})
		})
	})
}

// ProjectsView 是侧栏的「项目」页：逐个列出显式项目及其会话。
func ProjectsView(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).FillWidth().Grow(1).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(768).Padding(12, 0).Gap(8).Children(func() {
				ui.Text(c, "项目").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
				if a.ChatStore == nil {
					projectEmpty(a, c, "对话存储不可用，项目列表暂时无法读取。", true)
					return
				}
				if len(a.Projects) == 0 {
					if a.ChatError != "" {
						projectEmpty(a, c, "读取项目失败："+a.ChatError, true)
					} else {
						projectEmpty(a, c, "还没有项目。点侧栏「项目」右侧的加号选择一个文件夹新建项目。", false)
					}
					return
				}
				if a.ChatError != "" {
					ui.Text(c, a.ChatError).FontSize(kit.TextMeta).TextColor(t.Danger)
				}
				for _, group := range a.Projects {
					projectGroupView(a, c, group)
				}
			})
		})
	})
}

// projectEmpty 是页面在没有行时显示的框，存储失败时用红色。
func projectEmpty(a *app.App, c *ui.Context, message string, failed bool) {
	t := c.Theme()
	color := t.TextMuted
	if failed {
		color = t.Danger
	}
	ui.Box(c).FillWidth().Padding(16, 14).Radius(kit.RadiusCard).
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.22)).Children(func() {
		ui.Text(c, message).FontSize(kit.TextSmall).TextColor(color)
	})
}

// projectGroupView 绘制一个项目：可折叠其会话的标题行，然后是会话本身。
func projectGroupView(a *app.App, c *ui.Context, group app.ProjectGroup) {
	t := c.Theme()
	open := a.ProjectOpen(group.Root)
	name := group.Name
	if name == "" {
		name = filepath.Base(group.Root)
	}

	head := ui.ButtonBase(c).FillWidth().Padding(9, 10).Radius(10).
		AlignItems(ui.Center).Gap(8).Label(name).Cursor(ui.CursorPointer)
	head.Background(kit.HoverTint(head, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	head.Children(func() {
		chev := kit.AppIcon(c, kit.IconChevronDown, 11, t.TextMuted, head.Hovered())
		if !open {
			chev.Rotate(-90)
		}
		kit.AppIcon(c, kit.IconFolder, 15, t.TextMuted, head.Hovered())
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, name).FontSize(kit.TextBody).FontWeight(500).TextColor(t.Text).SingleLine()
			ui.Text(c, group.Root).FontSize(kit.TextMeta).TextColor(t.TextMuted.Alpha(0.85)).
				SingleLine().Ellipsis("…").Tooltip(group.Root)
		})
		ui.Textf(c, "%d", len(group.Conversations)).FontSize(kit.TextMeta).TextColor(t.TextMuted)
	})
	if head.Clicked() {
		a.ProjectsOpen[group.Root] = !open
	}
	if !open {
		return
	}
	ui.Column(c).FillWidth().Padding(0, 0, 0, 30).Gap(2).Children(func() {
		for _, conv := range group.Conversations {
			projectConversationRow(a, c, conv)
		}
	})
}

// projectConversationRow 是一条已存储的会话，点击即可打开。
func projectConversationRow(a *app.App, c *ui.Context, conv app.ConversationSummary) {
	t := c.Theme()
	selected := a.Chat != nil && a.Chat.ID == conv.ID
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	row := ui.ButtonBase(c).FillWidth().Height(30).Padding(0, 10).Radius(8).
		AlignItems(ui.Center).Gap(8).Label(title).Cursor(ui.CursorPointer)
	if selected {
		row.Background(t.Accent.Alpha(0.12))
	} else {
		row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	}
	row.Children(func() {
		color, weight := t.TextMuted, 400
		if selected {
			color, weight = t.Text, 500
		}
		ui.Text(c, title).FontSize(kit.TextSmall).FontWeight(weight).TextColor(color).
			SingleLine().Ellipsis("…").Grow(1)
		ui.Text(c, kit.RelativeTime(conv.UpdatedAt, a.Now)).FontSize(kit.TextMeta).TextColor(t.TextMuted)
	})
	if row.Clicked() {
		a.OpenConversation(conv.ID)
	}
}

// NavItem 是侧栏导航中的一项。
type NavItem struct {
	Label string
	Icon  *ui.SVG
}

var navItems = []NavItem{
	{Label: "对话", Icon: kit.IconMessage},
	{Label: "项目", Icon: kit.IconFolder},
	{Label: "技能", Icon: kit.IconSparkles},
}
