package rail

import (
	"path/filepath"
	"strings"

	"jagent/internal/app"
	"jagent/internal/logx"
	uiexplorer "jagent/internal/ui/explorer"
	"jagent/internal/ui/kit"
	uiterminal "jagent/internal/ui/terminal"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// rightTabBar 是右栏顶部的多标签栏：标签放不下时整行横向滚动，末尾的新建
// 按钮固定在栏内，任何时候都能点到。活动标签用强调色染底。
func rightTabBar(a *app.App, c *ui.Context) {
	ui.Row(c).FillWidth().Height(26).Gap(4).AlignItems(ui.Center).
		PaddingRight(app.RailTabRightInset).Children(func() {
		ui.ScrollHorizontal(c).Grow(1).Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				for i := range a.RailTabs {
					railTabChip(a, c, i)
				}
			})
		})
		railPlusButton(a, c)
	})
}

// railTabChip 画一个标签：图标、标题与关闭。整块可点，点中切换标签。
func railTabChip(a *app.App, c *ui.Context, i int) {
	t := c.Theme()
	tab := a.RailTabs[i]
	active := i == a.RailActive
	chip := ui.ButtonBase(c).Key(tab.Key).Height(26).Radius(8).Gap(5).
		AlignItems(ui.Center).PaddingLeft(9).PaddingRight(4).
		Label(tab.Label()).Tooltip(tab.Label()).Cursor(ui.CursorPointer)
	base := ui.Color{}
	if active {
		base = t.Accent.Alpha(0.16)
	}
	chip.Background(kit.HoverTint(chip, base, t.SurfaceHover.Alpha(0.55)))
	icon := t.TextMuted
	if active {
		icon = t.Accent
	}
	closed := false
	chip.Children(func() {
		kit.AppIcon(c, railTabIcon(tab.Kind), 14, icon, chip.Hovered())
		ui.Text(c, tab.Label()).FontSize(kit.TextSmall).FontWeight(500).
			TextColor(t.Text).SingleLine().Ellipsis("…").MaxWidth(140)

		close := ui.ButtonBase(c).Size(18, 18).Radius(5).Center().
			Label("关闭标签页").Tooltip("关闭标签页").Cursor(ui.CursorPointer)
		close.Background(kit.HoverTint(close, ui.Color{}, t.SurfaceHover.Alpha(0.8)))
		close.Children(func() {
			kit.AppIcon(c, kit.IconX, 10, t.TextMuted, close.Hovered())
		})
		if close.Clicked() {
			// 先记下来再关：关门后索引会挪位，后面不能再按旧下标激活。
			closed = true
			a.CloseRailTab(i)
		}
	})
	if chip.Clicked() && !closed {
		a.ActivateRailTab(i)
	}
}

// railPlusButton 是标签栏末尾的新建按钮：追加一个选择页标签。
func railPlusButton(a *app.App, c *ui.Context) {
	t := c.Theme()
	plus := ui.ButtonBase(c).Size(24, 24).Radius(7).Center().
		Label("新建标签页").Tooltip("新建标签页").Cursor(ui.CursorPointer)
	plus.Background(kit.HoverTint(plus, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
	plus.Children(func() {
		kit.AppIcon(c, kit.IconPlus, 14, t.TextMuted, plus.Hovered())
	})
	if plus.Clicked() {
		a.OpenRailTab(app.RailTabChooser)
	}
}

// railChooserView 是选择页：把能打开的视图做成整块可点的卡片。
func railChooserView(a *app.App, c *ui.Context, width float32) {
	t := c.Theme()
	compact := width-24 < 190
	ui.Text(c, "打开").FontSize(kit.TextHeading).FontWeight(600).
		TextColor(t.Text).MarginTop(14)
	ui.Column(c).FillWidth().MarginTop(12).Gap(8).Children(func() {
		railViewCard(a, c, kit.IconFolder, "文件", "浏览目录并查看文件内容", compact, func() {
			a.OpenRailTab(app.RailTabFiles)
		})
		railViewCard(a, c, kit.IconTerminal, "终端", "运行命令并查看输出", compact, func() {
			a.OpenRailTab(app.RailTabTerminal)
		})
	})
}

// railViewCard 是一张打开视图的卡片：图标格、标题与说明、右侧「打开」
// 胶囊。整张卡片都是按钮，点胶囊与点卡片其余部分效果一致。
func railViewCard(a *app.App, c *ui.Context, icon *ui.SVG, title, subtitle string, compact bool, open func()) {
	t := c.Theme()
	card := ui.ButtonBase(c).FillWidth().Padding(10, 10).Gap(10).Radius(12).
		AlignItems(ui.Center).Border(1, t.Border.Alpha(0.5)).
		Label("打开" + title).Tooltip("打开" + title).Cursor(ui.CursorPointer)
	card.Background(kit.HoverTint(card, t.Surface.Alpha(0.30), t.SurfaceHover.Alpha(0.55)))
	card = kit.PressFeedback(card)
	card.Children(func() {
		ui.Box(c).Width(36).Height(36).Radius(10).Center().
			Background(t.SurfaceHover.Alpha(0.5)).Children(func() {
			kit.AppIcon(c, icon, 18, t.Text, card.Hovered())
		})
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(kit.TextSmall).FontWeight(500).
				TextColor(t.Text).SingleLine().Ellipsis("…")
			ui.Text(c, subtitle).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…")
		})
		if compact {
			return
		}

		pill := ui.Box(c).Height(26).Padding(0, 10).Radius(13).Center().
			Border(1, t.Border.Alpha(0.45))
		pill.Background(kit.HoverTintKey(card, "pill-hover",
			t.SurfaceHover.Alpha(0.55), t.SurfaceHover.Alpha(0.9)))
		pill.Children(func() {
			ui.Text(c, "打开").FontSize(kit.TextSmall).FontWeight(500).
				TextColor(t.Text).SingleLine()
		})
	})
	if card.Clicked() {
		open()
	}
}

// filesView 是文件标签：左边目录树，右边文件内容。两列各自滚动，中间一条
// 可拖动的分隔带调整左树宽度；双击分隔带复位。
func filesView(a *app.App, c *ui.Context, tab *app.RailTab, width float32) {
	tree := railTreeWidth(a, width)
	const band = app.ResizeBand
	ui.Row(c).FillWidth().Grow(1).Children(func() {
		ui.Box(c).Width(tree).FillHeight().Children(func() {
			uiexplorer.Tree(a, c, &tab.Tree)
		})
		railSplitBand(a, c, width, band)
		ui.Box(c).Grow(1).FillHeight().PaddingLeft(10).Children(func() {
			railFileView(a, c, tab)
		})
	})
}

// railTreeWidth 返回左树列当前该占的宽度：用户的设定值，但给内容区留下
// 至少 RailContentMinWidth，窄栏时按比例收缩。
func railTreeWidth(a *app.App, width float32) float32 {
	want := a.RailTreeWidth()
	room := width - app.RailContentMinWidth - app.ResizeBand
	if room < app.RailTreeMinWidth {
		// 栏本身已经窄到放不下最小树宽，按比例让两列各占一份。
		return max(80, width*0.42)
	}
	return min(want, room)
}

// railSplitBand 是树与内容之间的拖动带：按住左右拖改左树宽度，悬停或拖动
// 时浮出一条两端淡出的强调色细线，指针变成左右箭头。
func railSplitBand(a *app.App, c *ui.Context, width, thickness float32) {
	t := c.Theme()
	el := ui.Box(c).Width(thickness).FillHeight().Cursor(ui.CursorResizeEW)
	dx, _, held := el.Dragged()
	double := el.DoubleClicked()
	active := held || el.Hovered()
	el.Children(func() {
		line := ui.Box(c).FillHeight().Width(1).AlignSelf(ui.Stretch)
		if active {
			line.LinearGradient(ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: t.Accent.Alpha(0), At: 0},
					{Color: t.Accent.Alpha(0.55), At: 0.12},
					{Color: t.Accent.Alpha(0.55), At: 0.88},
					{Color: t.Accent.Alpha(0), At: 1},
				},
			}).PassThrough()
			return
		}
		line.Background(t.Border.Alpha(0.35))
	})
	if double {
		a.SetRailTreeWidth(app.DefaultRailTreeWidth)
		return
	}
	if !held || dx == 0 {
		return
	}
	next := railTreeWidth(a, width) + dx
	if room := width - app.RailContentMinWidth - thickness; room > 0 {
		next = min(next, room)
	}
	a.SetRailTreeWidth(next)
}

// railFileView 画右侧内容区：没选文件时给提示，读失败时说明原因，图片、
// Markdown 预览与代码各有自己的画法。
func railFileView(a *app.App, c *ui.Context, tab *app.RailTab) {
	t := c.Theme()
	file := tab.File
	if file == nil {
		ui.Box(c).Fill().Center().Children(func() {
			ui.Column(c).MaxWidth(240).Gap(6).AlignItems(ui.Center).Children(func() {
				kit.AppIcon(c, kit.IconFileLines, 20, t.TextMuted.Alpha(0.7), false)
				ui.Text(c, "从左侧选择文件").FontSize(kit.TextSmall).TextColor(t.TextMuted)
			})
		})
		return
	}
	railFileName(c, file)
	if file.Err != "" {
		ui.Box(c).FillWidth().PaddingTop(8).Children(func() {
			ui.Text(c, file.Err).FontSize(kit.TextSmall).TextColor(t.TextMuted)
		})
		return
	}
	switch {
	case file.Image != nil:
		ui.Scroll(c).FillWidth().Grow(1).PaddingTop(6).TrackScroll(&tab.Scroll).Children(func() {
			ui.Image(c, file.Image).MaxWidth(640)
		})
	case file.Diff != nil && file.Mode == app.RailFileDiff:
		ui.Scroll(c).FillWidth().Grow(1).PaddingTop(4).TrackScroll(&tab.Scroll).Children(func() {
			editor.DiffView(c, file.Diff).FillWidth()
		})
	case file.Editor != nil && file.Mode == app.RailFileSource:
		file.Editor.Theme = railCodeTheme(a, c)
		editor.View(c, file.Editor).FillWidth().Grow(1).PaddingTop(4)
	case file.Editor != nil && file.Mode == app.RailFilePreview:
		ensureRailMarkdown(a, c)
		if file.Preview.Theme == nil {
			// 建好样式之后才打开的文件要单独接上，免得一直用默认字号。
			file.Preview.Theme = a.MdRail.Theme
		}
		ui.Scroll(c).FillWidth().Grow(1).PaddingTop(6).TrackScroll(&tab.Scroll).Children(func() {
			markdown.View(c, file.Text, file.Preview)
		})
	}
}

// railFileName 是内容区顶部的一行：文件名与 Markdown 的预览/源码开关。
func railFileName(c *ui.Context, file *app.RailFile) {
	t := c.Theme()
	ui.Row(c).FillWidth().Height(28).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, file.Name).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).
			SingleLine().Ellipsis("…").Grow(1).Tooltip(file.Path)
		if file.Mode == app.RailFileDiff && file.Diff != nil {
			ui.Text(c, "差异").FontSize(kit.TextMeta).FontWeight(500).
				TextColor(t.TextMuted).Padding(2, 6).Radius(kit.RadiusChip).
				Background(t.SurfaceHover.Alpha(0.6))
			return
		}
		if file.Editor == nil || !isMarkdownName(file.Name) {
			return
		}
		// 分段的第一项是预览，与 Mode 的取值相反，来回换算一次。
		mode := 0
		if file.Mode == app.RailFilePreview {
			mode = 0
		} else {
			mode = 1
		}
		if kit.SlidingSegmented(c, "rail-file-mode", &mode, "预览", "源码").
			Width(110).Changed() {
			file.Mode = app.RailFileSource
			if mode == 0 {
				file.Mode = app.RailFilePreview
			}
		}
	})
}

// railCodeTheme 返回右栏代码视图的配色。底板是半透明的主题底色：既不像
// 默认那样盖一块实心板，也不至于让场景的亮色压过代码文字。只在亮暗切换时
// 重建。
func railCodeTheme(a *app.App, c *ui.Context) *editor.Theme {
	t := c.Theme()
	if a.CodeRail != nil && a.CodeRailDark == t.Dark {
		return a.CodeRail
	}
	theme := editor.DefaultTheme(t)
	// 纯零值的颜色会被主题解析回默认的不透明背景，所以给一个明确的小透
	// 明值：足够压暗场景，又留着玻璃的透光。
	theme.Background = t.Background.Alpha(0.55)
	a.CodeRail, a.CodeRailDark = theme, t.Dark
	return theme
}

// ensureRailMarkdown 在每次外观切换时重建一次右栏的 Markdown 样式，并把它
// 挂到每个已打开文件的预览上；图片解析在打开文件时已按文件所在目录设好。
func ensureRailMarkdown(a *app.App, c *ui.Context) {
	t := c.Theme()
	if a.MdRailOK && a.MdRailDark == t.Dark {
		return
	}
	theme := markdown.DefaultTheme(t)
	theme.FontSize = kit.TextSmall
	a.MdRail.Theme = theme
	a.MdRailOK, a.MdRailDark = true, t.Dark
	for i := range a.RailTabs {
		if f := a.RailTabs[i].File; f != nil && f.Preview != nil {
			f.Preview.Theme = theme
		}
	}
}

// railTerminalView 是终端标签页：独立会话占满剩余高度，顶部只保留工作区
// 路径，以及 shell 退出后的重新启动。
func railTerminalView(a *app.App, c *ui.Context, tab *app.RailTab) {
	t := c.Theme()
	sess := &tab.Term
	sess.Ensure(a.WorkspaceRoot)
	sess.CheckExit()
	ui.Row(c).FillWidth().Height(26).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.WorkspaceRoot).FontSize(kit.TextMeta).TextColor(t.TextMuted.Alpha(0.85)).
			SingleLine().Ellipsis("…").Grow(1).Tooltip(a.WorkspaceRoot)
		if sess.Exited {
			if b := kit.ChatAction(c, "重新启动", true); b.Clicked() {
				sess.Restart()
			}
		}
	})
	ui.Box(c).FillWidth().Grow(1).PaddingTop(6).Children(func() {
		if sess.Err != "" {
			uiterminal.TerminalErrorView(c, sess.Err, func() {
				logx.Noticef("terminal", "right rail retry")
				sess.Err = ""
				sess.Focus = true
			})
			return
		}
		if sess.Term == nil {
			return
		}
		terminal.View(c, sess.Term).Fill().Bind(&sess.Handle)
	})
}

// isMarkdownName 判断文件名的扩展名是不是 Markdown。
func isMarkdownName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown":
		return true
	}
	return false
}

// View 绘制右侧栏：顶部标签栏、文件标签的路径行与打开方式，然后是当前标签
// 的内容。width 是栏的完整宽度，用于在窄窗口里给选择页做紧凑排版、并决定
// 左树的宽度。
func View(a *app.App, c *ui.Context, width float32) {
	rightTabBar(a, c)
	tab := a.ActiveRailTab()
	if tab == nil {
		return
	}
	switch tab.Kind {
	case app.RailTabFiles:
		railPathBar(a, c, tab, width)
		filesView(a, c, tab, width)
	case app.RailTabTerminal:
		railTerminalView(a, c, tab)
	default:
		railChooserView(a, c, width)
	}
}

// railPathBar 是文件标签在标签栏下面的一行：左边是从工作区到打开文件的面包
// 屑，最后一段是文件名并高亮；右边是当前文件的打开方式，第一项是系统默认
// 程序，后面是系统注册的其它应用。没有打开文件时整行不画。
func railPathBar(a *app.App, c *ui.Context, tab *app.RailTab, width float32) {
	file := tab.File
	if file == nil {
		return
	}
	ui.Row(c).FillWidth().Height(26).Gap(6).AlignItems(ui.Center).Children(func() {
		railBreadcrumb(c, a.RailBreadcrumb(file.Path), width)
		railOpenerButton(a, c, file.Path)
	})
}

// railBreadcrumb 画路径段，用 > 分隔；最后一段是文件名，用正文色与加粗，
// 其余段弱化。放不下时从前面截断，文件名始终可见。
func railBreadcrumb(c *ui.Context, parts []string, width float32) {
	t := c.Theme()
	ui.Row(c).Grow(1).Gap(4).AlignItems(ui.Center).Clip().Children(func() {
		// 窄栏只留最后两段，否则文件名会被挤掉。
		show := parts
		if width < 300 && len(parts) > 2 {
			show = parts[len(parts)-2:]
		} else if len(parts) > 4 {
			show = parts[len(parts)-4:]
		}
		for i, part := range show {
			if i > 0 {
				ui.Text(c, ">").FontSize(kit.TextMeta).TextColor(t.TextMuted.Alpha(0.55))
			}
			last := i == len(show)-1
			color := t.TextMuted.Alpha(0.8)
			weight := 400
			if last {
				color = t.Text
				weight = 500
			}
			ui.Text(c, part).FontSize(kit.TextMeta).FontWeight(weight).TextColor(color).
				SingleLine().Ellipsis("…").Tooltip(part)
		}
	})
}

// railOpenerButton 是打开方式按钮：系统默认程序在最前，其余注册的应用在
// 后面；系统还没有结果时显示「打开…」。菜单在窗口内自绘，与右栏其它弹层
// 用同一套材质，和右键菜单看起来是一套。
func railOpenerButton(a *app.App, c *ui.Context, path string) {
	t := c.Theme()
	openers := a.RailOpenersFor(path)
	label := "打开"
	switch {
	case openers.Loading:
		label = "打开…"
	case len(openers.Items) > 0:
		label = "打开方式"
	}
	b := ui.ButtonBase(c).Height(22).Padding(0, 8).Gap(4).Radius(6).
		AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer)
	b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.5)))
	b.Children(func() {
		kit.AppIcon(c, kit.IconFileLines, 12, t.TextMuted, b.Hovered())
		ui.Text(c, label).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("默认程序").Chosen() {
			a.OpenRailFileWith(path, "")
		}
		if len(openers.Items) == 0 {
			return
		}
		m.Separator()
		for _, opener := range openers.Items {
			opener := opener
			item := m.Item(opener.Name)
			if opener.Default {
				item = item.Checked(true)
			}
			if item.Chosen() {
				a.OpenRailFileWith(path, opener.Path)
			}
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
}

// railTabIcon 返回标签种类对应的图标。
func railTabIcon(kind int) *ui.SVG {
	switch kind {
	case app.RailTabFiles:
		return kit.IconFolder
	case app.RailTabTerminal:
		return kit.IconTerminal
	default:
		return kit.IconFile
	}
}
