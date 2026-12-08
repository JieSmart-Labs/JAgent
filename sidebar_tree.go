package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"jagent/internal/logx"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// sidebarChatSection 是侧栏的「对话」分区：标题行加上不归属任何项目的
// 会话。点击标题行展开/收起，并切回对话页。
func (a *app) sidebarChatSection(c *ui.Context) {
	t := c.Theme()
	head := ui.ButtonBase(c).FillWidth().Height(34).
		Padding(0, 10).Gap(8).Radius(9).
		AlignItems(ui.Center).Justify(ui.Start).Label("对话").Cursor(ui.CursorPointer)
	selected := a.section == 0 && !a.settingsOpen
	if selected {
		selectedPane(head, t)
	} else {
		head.Background(hoverTint(head, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	}
	head.Children(func() {
		// 分区标题是分类，不是内容：字号与列表一致，颜色再压一档，把重量
		// 完全留给下面的会话。
		ui.Text(c, "对话").FontSize(textSmall).FontWeight(400).TextColor(sectionInk(t)).
			SingleLine().Grow(1)
		// 展开/折叠标记跟在文字后面，只在鼠标进入这一行时出现。
		if head.Hovered() {
			chev := appIcon(c, iconChevronDown, 10, t.TextMuted, true)
			if !a.chatsExpanded {
				chev.Rotate(-90)
			}
		}
	})
	if head.Clicked() {
		a.chatsExpanded = !a.chatsExpanded
		a.section = 0
	}
	if !a.chatsExpanded {
		return
	}
	ui.Column(c).FillWidth().Gap(2).Padding(0, 0, 0, 24).Children(func() {
		if len(a.chatConversations) == 0 {
			a.sidebarEmptyLine(c, "还没有不归属项目的对话")
			return
		}
		for _, conv := range a.chatConversations {
			a.sidebarConversationRow(c, conv)
		}
	})
}

// sidebarProjectSection 是侧栏的「项目」分区：标题行（右侧带新建项目
// 入口）下是项目，项目再展开会话。
func (a *app) sidebarProjectSection(c *ui.Context) {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Height(34).Radius(9).AlignItems(ui.Center)
	row.Children(func() {
		head := ui.ButtonBase(c).Grow(1).Height(34).
			Padding(0, 10).Gap(8).Radius(9).
			AlignItems(ui.Center).Justify(ui.Start).Label("项目").Cursor(ui.CursorPointer)
		selected := a.section == 1 && !a.settingsOpen
		if selected {
			selectedPane(head, t)
		} else {
			head.Background(hoverTint(head, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
		}
		head.Children(func() {
			ui.Text(c, "项目").FontSize(textSmall).FontWeight(400).TextColor(sectionInk(t)).
				SingleLine().Grow(1)
			if row.Hovered() {
				chev := appIcon(c, iconChevronDown, 10, t.TextMuted, true)
				if !a.projectsExpanded {
					chev.Rotate(-90)
				}
			}
		})
		if head.Clicked() {
			a.projectsExpanded = !a.projectsExpanded
			a.section = 1
		}
		plus := ui.ButtonBase(c).Size(26, 26).Radius(7).Center().
			Label("新建项目").Tooltip("新建项目").Cursor(ui.CursorPointer).MarginRight(4)
		plus.Background(hoverTint(plus, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
		plus.Children(func() {
			appIcon(c, iconPlus, 13, t.TextMuted, plus.Hovered())
		})
		if plus.Clicked() {
			a.pickProjectFolder()
		}
	})
	if !a.projectsExpanded {
		return
	}
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		if len(a.projects) == 0 {
			a.sidebarEmptyLine(c, "还没有项目")
			return
		}
		for _, group := range a.projects {
			a.sidebarProjectRow(c, group)
		}
	})
}

// sidebarConversationRow 是一条侧栏会话行：左侧在任务进行中显示转圈，
// 右侧悬停时把时间换成归档入口；右键菜单提供重命名、分支与删除。
func (a *app) sidebarConversationRow(c *ui.Context, conv conversationSummary) {
	t := c.Theme()
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	selected := a.chat != nil && a.chat.ID == conv.ID
	busy := a.chat != nil && a.chat.ID == conv.ID && a.busy

	row := ui.Row(c).FillWidth().Height(28).Padding(0, 6).Radius(8).
		AlignItems(ui.Center).Gap(4)
	if selected {
		row.Background(t.Accent.Alpha(0.12))
	} else {
		row.Background(hoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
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
			ui.Text(c, title).FontSize(textSmall).FontWeight(weight).TextColor(t.Text).
				SingleLine().Ellipsis("…").Grow(1).Tooltip(conv.Workspace)
		})
		if open.Clicked() {
			a.openConversation(conv.ID)
		}
		if row.Hovered() {
			archive := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(6).
				Label("归档会话：" + title).Tooltip("归档会话").Cursor(ui.CursorPointer)
			archive.Background(hoverTint(archive, ui.Color{}, t.SurfaceHover.Alpha(0.7)))
			archive.Children(func() {
				appIcon(c, iconArchive, 13, t.TextMuted, archive.Hovered())
			})
			if archive.Clicked() {
				a.archiveConversation(conv.ID)
			}
		} else {
			ui.Text(c, relativeTime(conv.UpdatedAt, a.now)).FontSize(textMeta).TextColor(t.TextMuted)
		}
	})
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("重命名").Chosen() {
			a.beginRename(conv)
		}
		if m.Item("创建分支").Chosen() {
			a.branchConversation(conv.ID)
		}
		m.Separator()
		if m.Item("删除…").Danger().Chosen() {
			a.beginDeleteConversation(conv)
		}
	})
}

// sidebarProjectRow 是一个项目：点击行内任意位置（新建会话加号除外）展开
// 或收起，右侧常态显示会话数、悬停换成展开标记；右键可以删除整个项目。
func (a *app) sidebarProjectRow(c *ui.Context, group projectGroup) {
	t := c.Theme()
	name := group.Name
	if name == "" {
		name = filepath.Base(group.Root)
	}
	open := a.projectOpen(group.Root)

	row := ui.Row(c).FillWidth().Height(30).Radius(8).
		AlignItems(ui.Center).Gap(2)
	row.Background(hoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.38)))
	row.Children(func() {
		head := ui.ButtonBase(c).Grow(1).Height(30).Padding(0, 8, 0, 10).Gap(6).
			AlignItems(ui.Center).Justify(ui.Start).Label(name).Cursor(ui.CursorPointer)
		head.Children(func() {
			appIcon(c, iconFolder, 15, t.TextMuted, head.Hovered())
			// 项目是分类层，弱化颜色；会话数随行内嵌，点击它也整行折叠。
			ui.Text(c, name).FontSize(textSmall).FontWeight(500).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…").Grow(1).Tooltip(group.Root)
			if row.Hovered() {
				chev := appIcon(c, iconChevronDown, 10, t.TextMuted, true)
				if !open {
					chev.Rotate(-90)
				}
			} else {
				ui.Textf(c, "%d", len(group.Conversations)).FontSize(textMeta).TextColor(t.TextMuted)
			}
		})
		if head.Clicked() {
			a.projectsOpen[group.Root] = !open
		}
		plus := ui.ButtonBase(c).Size(22, 22).Radius(6).Center().
			Label("在 " + name + " 中新建会话").Tooltip("新建会话").Cursor(ui.CursorPointer)
		plus.Background(hoverTint(plus, ui.Color{}, t.SurfaceHover.Alpha(0.7)))
		plus.Children(func() {
			appIcon(c, iconPlus, 12, t.TextMuted, plus.Hovered())
		})
		if plus.Clicked() {
			a.newProjectChat(group)
		}
	})
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("删除项目…").Danger().Chosen() {
			a.beginDeleteProject(group)
		}
	})
	if !open {
		return
	}
	ui.Column(c).FillWidth().Gap(2).Padding(0, 0, 0, 24).Children(func() {
		if len(group.Conversations) == 0 {
			a.sidebarEmptyLine(c, "还没有会话")
			return
		}
		for _, conv := range group.Conversations {
			a.sidebarConversationRow(c, conv)
		}
	})
}

// sectionInk 是分区标题的颜色：比列表里的次要文字再淡一档，让分类退到
// 内容之后。字号与列表一致，弱化只靠颜色。
func sectionInk(t *ui.Theme) ui.Color {
	return t.TextMuted.Alpha(0.7)
}

// sidebarEmptyLine 是展开后没有内容时的一行浅色说明。
func (a *app) sidebarEmptyLine(c *ui.Context, label string) {
	ui.Text(c, label).FontSize(textMeta).TextColor(c.Theme().TextMuted).Padding(3, 4)
}

// projectIDForRoot 返回当前工作区对应的项目 ID；没有匹配项目时为空。
func (a *app) projectIDForRoot(root string) string {
	if a.chatStore == nil {
		return ""
	}
	project, err := a.chatStore.ProjectByRoot(root)
	if err != nil {
		logx.Warnf("project", "lookup root %s: %v", logx.SafePath(root), err)
		return ""
	}
	if project == nil {
		return ""
	}
	return project.ID
}

// newProjectChat 在项目文件夹里开始一条归属该项目的新会话。
func (a *app) newProjectChat(group projectGroup) {
	a.newChat()
	if !a.setWorkspace(group.Root, true) {
		a.setChatError(fmt.Errorf("项目文件夹不可用：%s", group.Root))
		return
	}
	a.chat.ProjectID = group.ID
	a.chat.Workspace = group.Root
	a.section = 0
	a.focusComposer = true
	logx.Noticef("project", "new conversation in project=%s root=%s", group.ID, logx.SafePath(group.Root))
}

// addProject 登记一个文件夹作为项目并展开它；同一文件夹重复选择时只展开
// 已有项目。
func (a *app) addProject(root string) {
	if a.chatStore == nil || strings.TrimSpace(root) == "" {
		return
	}
	project, err := a.chatStore.CreateProject(filepath.Base(root), root)
	if err != nil {
		a.setChatError(err)
		return
	}
	a.projectsExpanded = true
	a.projectsOpen[project.Root] = true
	a.projectsDirty = true
	logx.Noticef("project", "created project=%s root=%s", project.ID, logx.SafePath(project.Root))
}

// pickProjectFolder 在 UI 线程之外打开系统文件夹选择器，回到主线程登记
// 项目。
func (a *app) pickProjectFolder() {
	win := a.win
	if win == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            win,
			Title:             "新建项目",
			ButtonLabel:       "选择",
			Directory:         true,
			CreateDirectories: true,
		})
		if err != nil {
			logx.Warnf("project", "open folder dialog: %v", err)
			return
		}
		if len(paths) == 0 {
			return
		}
		win.Update(func() { a.addProject(paths[0]) })
	}()
}

// archiveConversation 把会话移出「对话」与项目树；归档当前会话后开始一条
// 新会话，避免界面上留着一个不在列表里的会话。
func (a *app) archiveConversation(id string) {
	if a.chatStore == nil || id == "" {
		return
	}
	current := a.chat != nil && a.chat.ID == id
	if current {
		a.settleStreamForReset()
		a.chatEpoch++
	}
	if err := a.chatStore.SetConversationArchived(id, true); err != nil {
		a.setChatError(err)
		return
	}
	a.projectsDirty = true
	a.archivedDirty = true
	logx.Noticef("chat", "archived conversation=%s", id)
	if current {
		a.newChat()
		a.focusComposer = true
	}
}

// branchConversation 复制一条会话为新 ID 并打开副本。复制前先结算当前
// 回复，避免把流式中的半条消息写进分支。
func (a *app) branchConversation(id string) {
	if a.chatStore == nil || id == "" {
		return
	}
	a.settleStreamForReset()
	a.chatEpoch++
	newID, err := a.chatStore.DuplicateConversation(id)
	if err != nil {
		a.setChatError(err)
		return
	}
	a.projectsDirty = true
	a.openConversation(newID)
	a.focusComposer = true
}

// beginRename 打开重命名对话框并预填当前标题。
func (a *app) beginRename(conv conversationSummary) {
	a.renameID = conv.ID
	a.renameText = strings.TrimSpace(conv.Title)
	a.renameFocus = true
	a.renameOpen = true
}

// beginDeleteConversation 打开删除会话的确认对话框。
func (a *app) beginDeleteConversation(conv conversationSummary) {
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	a.confirmKind = confirmConversation
	a.confirmID = conv.ID
	a.confirmName = title
	a.confirmOpen = true
}

// beginDeleteProject 打开删除项目的确认对话框。
func (a *app) beginDeleteProject(group projectGroup) {
	name := group.Name
	if name == "" {
		name = filepath.Base(group.Root)
	}
	a.confirmKind = confirmProject
	a.confirmID = group.ID
	a.confirmName = name
	a.confirmOpen = true
}

// deleteConversation 删除会话；删的是当前会话时先结算回复并换一条新会话。
func (a *app) deleteConversation(id string) {
	if a.chatStore == nil || id == "" {
		return
	}
	current := a.chat != nil && a.chat.ID == id
	if current {
		a.settleStreamForReset()
		a.chatEpoch++
	}
	if err := a.chatStore.DeleteConversation(id); err != nil {
		a.setChatError(err)
		return
	}
	a.projectsDirty = true
	a.archivedDirty = true
	logx.Noticef("chat", "deleted conversation=%s", id)
	if current {
		a.newChat()
		a.focusComposer = true
	}
}

// deleteProject 删除项目及其全部会话，磁盘文件夹不动。当前会话属于该项目
// 时，删除后换一条不归属项目的新会话。
func (a *app) deleteProject(id string) {
	if a.chatStore == nil || id == "" {
		return
	}
	project, err := a.chatStore.ProjectByID(id)
	if err != nil {
		a.setChatError(err)
		return
	}
	current := a.chat != nil && a.chat.ProjectID != "" && a.chat.ProjectID == id
	if current {
		a.settleStreamForReset()
		a.chatEpoch++
	}
	if err := a.chatStore.DeleteProject(id); err != nil {
		a.setChatError(err)
		return
	}
	if project != nil {
		delete(a.projectsOpen, project.Root)
	}
	a.projectsDirty = true
	a.archivedDirty = true
	logx.Noticef("project", "deleted project=%s", id)
	if current {
		a.newChat()
		a.focusComposer = true
	}
}
