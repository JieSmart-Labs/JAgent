package sidebar

import (
	"path/filepath"
	"strings"

	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// 侧栏各行的行高。它们同时决定行的胶囊圆角（见 kit.RadiusPill），所以收成
// 常量放在一处，不在调用点上重写数字。
const (
	rowHAction  = float32(36) // 顶部动作按钮
	rowHConv    = float32(28) // 会话行
	rowHProject = float32(30) // 项目行、新建项目行
)

// Sidebar 绘制左侧的磨砂栏：从上到下是动作按钮、「聊天 / 项目」选项卡、搜索框、
// 会话或项目列表，底部是设置入口。它从窗口控件下方开始并为其留出空间，可以
// 像标题栏一样拖动窗口。外层容器在用户收起它时负责裁剪和淡出。
func Sidebar(a *app.App, c *ui.Context) {
	top := kit.TitleBand(c.TitleBar())

	rail := ui.Column(c).Absolute().Left(0).Top(0).Bottom(0).Width(a.SidebarW).
		Padding(top+10, 10, 12, 10).Gap(6).DragWindow()
	rail.Children(func() {
		sidebarAction(a, c)
		sidebarTabs(a, c)
		sidebarSearch(a, c)

		// 列表可能比窗口高，中间部分单独滚动；上面的控件与设置保持固定。
		// 当前项胶囊画在这一列的 Draw 里，跟着列表一起滚动。
		ui.Scroll(c).FillWidth().Grow(1).Children(func() {
			list := ui.Column(c.Key("sidebar-list")).FillWidth().Gap(2)
			var current ui.Element
			list.Children(func() {
				if a.Section == app.SidebarProject {
					current = sidebarProjectList(a, c)
				} else {
					current = sidebarChatList(a, c)
				}
			})
			kit.PaneUnder(c, list, "sidebar-current", current)
		})

		ui.Divider(c).Margin(4, 6)
		sidebarPluginEntries(a, c)
		sidebarSettingsRow(a, c)
	})
}

// sidebarTabs 是「聊天 / 项目」选项卡，按胶囊做：轨道不带底色，当前项是
// 一块浮动的磨砂胶囊，切换时滑向新的一项。切换由 SelectSidebarTab 决定空会
// 话的项目归属，下面的列表也随之换成对话或项目树。
func sidebarTabs(a *app.App, c *ui.Context) {
	track := kit.PillSegmented(c, "sidebar-tabs", &a.Section, "聊天", "项目")
	if track.Changed() {
		a.SelectSidebarTab(a.Section)
	}
}

// sidebarSearch 是会话搜索框。它也做成胶囊，与上面的选项卡同一套材质；输入
// 的内容按标题过滤当前列表。
func sidebarSearch(a *app.App, c *ui.Context) {
	t := c.Theme()
	field := ui.SearchField(c, &a.SidebarQuery).
		Key("sidebar-search").Height(28).Padding(0, 9).Radius(kit.RadiusPill(28))
	kit.FrostSurface(field, t, 20)
	field.Label("搜索会话").Tooltip("按标题搜索当前列表")
}

// sidebarAction 是选项卡下方的动作按钮：聊天时「发起聊天」开一条不属于项目
// 的会话，项目时「新建对话」在当前项目里开一条。
func sidebarAction(a *app.App, c *ui.Context) {
	t := c.Theme()
	label, icon := "发起聊天", kit.IconPlus
	if a.Section == app.SidebarProject {
		label, icon = "新建对话", kit.IconSparkles
	}
	b := ui.ButtonBase(c).FillWidth().Height(rowHAction).
		Padding(0, 10).Gap(8).Radius(kit.RadiusPill(rowHAction)).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Cursor(ui.CursorPointer)
	b.Background(kit.HoverFilmTint(b, t, ui.Color{}))
	b.Children(func() {
		kit.AppIcon(c, icon, 13, t.TextMuted, b.Hovered())
		ui.Text(c, label).FontSize(kit.TextBody).FontWeight(500).TextColor(t.Text)
	})
	b = kit.PressFeedback(b)
	if b.Clicked() {
		a.StartChatFromSidebar()
		a.FocusComposer = true
	}
}

// sidebarChatList 是「聊天」选项卡下的一列会话：不归属任何项目的散会话，
// 平铺展开，没有分区标题；有搜索词时只留标题匹配的。它返回当前会话那一行，
// 供调用方把胶囊画到它下面；没有当前会话时返回零值元素。
func sidebarChatList(a *app.App, c *ui.Context) ui.Element {
	convs := a.ChatListShown()
	if len(convs) == 0 {
		if strings.TrimSpace(a.SidebarQuery) != "" {
			sidebarEmptyLine(a, c, "没有标题匹配的对话")
			return ui.Element{}
		}
		sidebarEmptyLine(a, c, "还没有不归属项目的对话")
		return ui.Element{}
	}
	var current ui.Element
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		for _, conv := range convs {
			row := sidebarConversationRow(a, c, conv)
			if a.Chat != nil && a.Chat.ID == conv.ID {
				current = row
			}
		}
	})
	return current
}

// sidebarProjectList 是「项目」选项卡下的文件夹列表：每个项目一个可折叠的
// 行，展开后是它的会话；末尾给一个新建项目的入口。搜索时只保留有匹配会话的
// 项目，并只列出匹配的那些会话。与聊天列表一样返回当前会话那一行。
func sidebarProjectList(a *app.App, c *ui.Context) ui.Element {
	groups := a.ProjectListShown()
	var current ui.Element
	switch {
	case len(groups) == 0 && strings.TrimSpace(a.SidebarQuery) != "":
		sidebarEmptyLine(a, c, "没有标题匹配的对话")
	case len(groups) == 0:
		sidebarEmptyLine(a, c, "还没有项目，点下面的新建项目选一个文件夹")
	default:
		for _, group := range groups {
			if row := sidebarProjectRow(a, c, group); row.Valid() {
				current = row
			}
		}
	}
	sidebarAddProjectRow(a, c)
	return current
}

// sidebarAddProjectRow 是项目列表末尾的「新建项目」入口：选一个文件夹登记
// 成项目，之后它的会话都归在这个文件夹下。
func sidebarAddProjectRow(a *app.App, c *ui.Context) {
	t := c.Theme()
	row := ui.ButtonBase(c).FillWidth().Height(rowHProject).Padding(0, 8).
		Radius(kit.RadiusPill(rowHProject)).
		Gap(6).AlignItems(ui.Center).Justify(ui.Start).
		Label("新建项目").Cursor(ui.CursorPointer).MarginTop(2)
	row.Background(kit.HoverFilmTint(row, t, ui.Color{}))
	row.Children(func() {
		kit.AppIcon(c, kit.IconPlus, 14, t.TextMuted, row.Hovered())
		ui.Text(c, "新建项目").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.TextMuted)
	})
	if row.Clicked() {
		a.PickProjectFolder()
	}
}

// sidebarPluginEntries 渲染在左侧导航栏注册了入口的插件项。点选后直接打开
// 该插件的设置页；未声明 sidebar 入口的插件不占位。
func sidebarPluginEntries(a *app.App, c *ui.Context) {
	entries := a.PluginEntries(app.PluginEntrySidebar)
	if len(entries) == 0 {
		return
	}
	for _, entry := range entries {
		selected := a.SettingsOpen && a.SettingsPlugin == entry.Name
		row := kit.NavRow(c.Key("sidebar-plugin-"+entry.Name), kit.PluginIcon(entry.Icon), entry.Title, selected)
		if row.Clicked() {
			a.OpenPluginSettings(entry.Name)
		}
	}
}

// sidebarSettingsRow 是侧栏底部的设置入口。
func sidebarSettingsRow(a *app.App, c *ui.Context) {
	selected := a.SettingsOpen && a.SettingsPlugin == ""
	row := kit.NavRow(c, kit.IconSettings, "设置", selected)
	if row.Clicked() {
		a.OpenSettings()
	}
}

// sidebarToggle 收起或展开侧栏。它位于窗口控件右侧，也就是系统放置侧栏按钮
// 的位置；侧栏收起时它仍留在原处。
func SidebarToggle(a *app.App, c *ui.Context) {
	bar := c.TitleBar()
	band := kit.TitleBand(bar)
	const size = float32(26)

	label, icon := "收起侧边栏", kit.IconPanelLeftClose
	if a.SidebarCollapsed {
		label, icon = "展开侧边栏", kit.IconPanelLeftOpen
	}
	b := kit.IconButtonKeyed(c, "sidebar-toggle", icon, size, kit.RadiusChip, label)
	b.Absolute().Left(bar.Left + 8).Top((band - size) / 2)
	if b.Clicked() {
		a.SidebarCollapsed = !a.SidebarCollapsed
	}
}

// sidebarConversationRow 是一条侧栏会话行：左侧在任务进行中显示转圈，
// 右侧悬停时把时间换成归档入口；右键菜单提供重命名、分支与删除。当前会话
// 不再自己铺底色，那块底由列表外层的磨砂胶囊负责，返回的元素就是胶囊要
// 贴住的外框；不是当前会话时也照常返回，由调用方判断。
func sidebarConversationRow(a *app.App, c *ui.Context, conv app.ConversationSummary) ui.Element {
	t := c.Theme()
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	selected := a.Chat != nil && a.Chat.ID == conv.ID
	busy := a.Chat != nil && a.Chat.ID == conv.ID && a.Busy

	// 圆角取行高的一半，与选中项的胶囊同一形状：悬停时是这颗胶囊的淡影，
	// 选中时同一位置换成磨砂胶囊，轮廓不跳。
	row := ui.Row(c).FillWidth().Height(rowHConv).Padding(0, 6).Radius(kit.RadiusPill(rowHConv)).
		AlignItems(ui.Center).Gap(4)
	if !selected {
		row.Background(kit.HoverFilmTint(row, t, ui.Color{}))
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
			archive := ui.ButtonBase(c).Height(22).Padding(0, 6).
				Radius(kit.RadiusMicro).
				Label("归档会话：" + title).Tooltip("归档会话").Cursor(ui.CursorPointer)
			archive.Background(kit.HoverFilmTint(archive, t, ui.Color{}))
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
	return row
}

// sidebarProjectRow 是一个项目：点击行内任意位置（新建会话加号除外）展开
// 或收起，右侧常态显示会话数、悬停换成展开标记；右键可以删除整个项目。返回
// 该项目里当前会话那一行，供列表外的胶囊定位；没有当前会话时为零值元素。
func sidebarProjectRow(a *app.App, c *ui.Context, group app.ProjectGroup) ui.Element {
	t := c.Theme()
	name := group.Name
	if name == "" {
		name = filepath.Base(group.Root)
	}
	open := a.ProjectOpen(group.Root)

	row := ui.Row(c).FillWidth().Height(rowHProject).Radius(kit.RadiusPill(rowHProject)).
		AlignItems(ui.Center).Gap(2)
	row.Background(kit.HoverFilmTint(row, t, ui.Color{}))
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
		plus := kit.IconButtonKeyed(c, "project-plus-"+group.Root, kit.IconPlus, 22,
			kit.RadiusMicro, "在 "+name+" 中新建会话")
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
		return ui.Element{}
	}
	var current ui.Element
	ui.Column(c).FillWidth().Gap(2).Padding(0, 0, 0, 24).Children(func() {
		if len(group.Conversations) == 0 {
			sidebarEmptyLine(a, c, "还没有会话")
			return
		}
		for _, conv := range group.Conversations {
			row := sidebarConversationRow(a, c, conv)
			if a.Chat != nil && a.Chat.ID == conv.ID {
				current = row
			}
		}
	})
	return current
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
		kit.FrostDialog(panel, t, 30).Width(380).Padding(20).Gap(12).Radius(kit.RadiusDialog)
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
