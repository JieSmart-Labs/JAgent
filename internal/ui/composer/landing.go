package composer

import (
	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// Landing 是空会话的落地页：大标题问候、项目胶囊（带 git 分支）与输入卡
// 竖直居中。有消息之后这些都不再显示，输入卡回到列表下方。
//
// 布局用两个等分的 Spacer 夹住中间一列来居中，而不是给整列挂 Center：输入卡
// 自己会长高（附件、多行草稿、补全列表），Center 会让它在长高时上下同时顶，
// 视线跟着抖；等分留白只让卡片向下扩展。
func Landing(a *app.App, c *ui.Context) (card, plus, permission, model, context, project ui.Element) {
	ui.Spacer(c).Grow(1)
	// 稳定 Key 与进出场动效：发送第一条消息后这一整块淡出上移，输入卡回到
	// 列表下方，而不是当场消失。
	ui.Column(c).Key("landing-page").FillWidth().
		Transition(ui.ElementTransition{
			Duration: kit.MotionDuration(a.Win != nil, kit.MotionEnter),
			Enter:    &ui.Motion{Opacity: 0, Y: 10},
			Exit:     &ui.Motion{Opacity: 0, Y: -6},
		}).Children(func() {
		// 问候与胶囊跟输入卡同宽、同左边缘，三者读成一列而不是各自居中。
		ui.Column(c).FillWidth().MaxWidth(768).Margin(0, ui.Auto).Gap(14).Children(func() {
			greeting(a, c)
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				project = projectChip(a, c)
				branchChip(a, c)
			})
			ui.Row(c).FillWidth().Children(func() {
				card, plus, permission, model, context = View(a, c)
			})
		})
	})
	ui.Spacer(c).Grow(1)
	return card, plus, permission, model, context, project
}

// greeting 是落地页的大标题。文案由 app 按时段与会话挑，这里只管排版；
// 它是纯文字不是控件，因此不受毛玻璃洞的点击影响。标题以窗口中线居中，
// 下面的胶囊行与输入卡仍靠左对齐。窄窗口下允许折行，而不是把半句话裁掉。
func greeting(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Text(c, a.Greeting()).FontSize(kit.TextDisplay).FontWeight(600).
		TextColor(t.Text).LineHeight(1.25).MarginBottom(2).
		FillWidth().TextAlign(ui.Center)
}

// projectChip 是项目胶囊：项目名（未归属项目时是工作区名）加倒三角，点开
// 可以给当前会话选另一个项目。胶囊本身是磨砂玻璃面，悬停时在材质里补一层
// 薄染色；菜单打开时用强调色染底。
func projectChip(a *app.App, c *ui.Context) ui.Element {
	t := c.Theme()
	chip := ui.ButtonBase(c).Key("landing-project").Height(26).Padding(0, 10).Gap(5).
		Radius(kit.RadiusPill(26)).
		Label("所属项目").Cursor(ui.CursorPointer).Tooltip(a.LandingProjectRoot())
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(hoverControl)
	if a.ProjectMenuOpen {
		base, hover = t.Accent.Alpha(0.12), t.Accent.Alpha(0.12)
	}
	chip.Material(kit.FrostTinted(t, 20, kit.HoverTint(chip, base, hover))).
		Border(1, kit.FrostEdge(t))
	chip.Children(func() {
		kit.AppIcon(c, kit.IconFolder, 13, t.TextMuted, chip.Hovered())
		ui.Text(c, a.LandingProjectName()).FontSize(kit.TextSmall).FontWeight(500).
			TextColor(t.Text).MaxWidth(180).SingleLine().Ellipsis("…")
		kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, chip.Hovered())
	})
	chip = kit.PressFeedback(chip)
	if chip.Clicked() {
		a.ProjectMenuOpen = !a.ProjectMenuOpen
		a.PlusOpen, a.PermissionOpen, a.ModelOpen, a.ContextOpen = false, false, false, false
		a.CloseCompletionForMenu()
	}
	return chip
}

// branchChip 显示当前工作区的 git 分支名，不在仓库里时整块不占位。它不可点：
// 切分支是仓库操作，应用不参与，胶囊只用来回答「现在在哪条分支上」。
func branchChip(a *app.App, c *ui.Context) {
	branch := a.BranchName()
	if branch == "" {
		return
	}
	t := c.Theme()
	row := ui.Row(c).Height(26).Padding(0, 10).Radius(kit.RadiusPill(26)).Center().
		Background(t.SurfaceHover.Alpha(0.28)).Tooltip("当前分支")
	row.Children(func() {
		ui.Text(c, branch).FontSize(kit.TextMeta).TextColor(t.TextMuted).
			MaxWidth(160).SingleLine().Ellipsis("…")
	})
}

// ProjectMenu 是项目胶囊的下拉：首项「不选择项目」让会话脱离项目，接着列出
// 全部项目，选中一个给当前会话指定项目；没有项目时说明去哪里建，并给一个
// 直接新建的入口。两种选择都会同步侧栏选项卡，让两边的状态始终一致。
//
// 选中态跟着会话的项目归属走：没有归属时「不选择项目」是当前项，否则归属的
// 那个项目是当前项。选中项用静态胶囊 SelectedCapsule：形状取行自身已设的
// RadiusRow，与侧栏当前项同一套质感，但不随行高变成全圆，也没有滑动形变。
func ProjectMenu(a *app.App, c *ui.Context, anchor ui.Element) {
	if anchor == (ui.Element{}) {
		return
	}
	t := c.Theme()
	ui.PopoverBase(c, anchor, &a.ProjectMenuOpen, func(p ui.Element) {
		// 与同包 menuPanel 的权限/模型/加号菜单同档：四者都是锚定在输入卡
		// 附近的一级浮层，取圆角阶梯最高的 RadiusOverlay。
		p = p.Width(248).Padding(6).Radius(kit.RadiusOverlay).
			AttachTo(anchor, ui.AnchorTopStart, ui.AnchorBottomStart).
			AttachEdgeMargin(8).MarginBottom(8).Key("landing-project-menu").
			Transition(ui.ElementTransition{
				Duration: kit.MotionDuration(a.Win != nil, kit.MotionEnter),
				Enter:    &ui.Motion{Opacity: 0, Scale: 0.96, Y: 4},
			})
		kit.FrostPanel(p, t, 26)
		p.Children(func() {
			ui.Row(c).FillWidth().Padding(4, 8).Children(func() {
				ui.Text(c, "选择项目").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted)
			})
			clear := kit.MenuRow(c, kit.IconX, "不选择项目", "", ui.Color{})
			// 没有项目归属时会话就在「不选择项目」这一项上。
			if a.Chat != nil && a.Chat.ProjectID == "" {
				kit.SelectedCapsule(clear, t)
			}
			if clear.Clicked() {
				a.MoveOutOfProject()
				a.Section = app.SidebarChat
				a.ProjectMenuOpen = false
				a.FocusComposer = true
			}
			groups := a.Projects
			ui.Scroll(c).FillWidth().MaxHeight(240).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for _, group := range groups {
						group := group
						// Label 让读屏与测试都能指认这一行：项目名同时出现在
						// 侧栏里，光靠文字无法区分是菜单项还是侧栏行。
						row := kit.MenuRow(c, kit.IconFolder, group.Name, group.Root, ui.Color{}).
							Label("选择 " + group.Name)
						// 会话已经在这个项目里时，这一行就是当前项。
						if selected := a.Chat != nil && a.Chat.ProjectID == group.ID; selected {
							kit.SelectedCapsule(row, t)
						}
						if row.Clicked() {
							a.MoveIntoProject(group)
							a.Section = app.SidebarProject
							a.ProjectMenuOpen = false
							a.FocusComposer = true
						}
					}
					if len(groups) == 0 {
						ui.Text(c, "还没有项目。下面可以直接选一个文件夹新建。").
							FontSize(kit.TextMeta).TextColor(t.TextMuted).
							Padding(6, 8).LineHeight(1.4)
					}
				})
			})
			ui.Divider(c).Margin(6, 4)
			add := ui.Row(c).Height(32).Padding(8, 10).Gap(8).Radius(kit.RadiusControl).
				AlignItems(ui.Center).Cursor(ui.CursorPointer)
			add.Background(kit.HoverTint(add, ui.Color{}, t.SurfaceHover.Alpha(hoverRow)))
			add.Children(func() {
				kit.AppIcon(c, kit.IconPlus, 15, t.TextMuted, add.Hovered())
				ui.Text(c, "新建项目").FontSize(kit.TextSmall).TextColor(t.Text)
			})
			if add.Clicked() {
				a.ProjectMenuOpen = false
				a.PickProjectFolder()
			}
		})
	})
}
