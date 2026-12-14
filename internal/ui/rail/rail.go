package rail

import (
	"fmt"
	"path/filepath"
	"strings"

	"jagent/internal/app"
	"jagent/internal/logx"
	uiexplorer "jagent/internal/ui/explorer"
	"jagent/internal/ui/kit"
	uisubagent "jagent/internal/ui/subagent"
	uiterminal "jagent/internal/ui/terminal"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// railBandHeight 是标签胶囊与路径栏那行的高度。两处用同一个值，路径栏看
// 上去才是标签栏下面的一条，而不是另一种尺寸。
const railBandHeight = float32(26)

// rightTabBar 是右栏顶部的多标签栏：标签与末尾的新建 ＋ 排在同一行，不滚动。
// 每个标签的宽度按自己的标题实测宽度决定（短标题就窄，长文件名就宽），
// 不再按标签数等分撑满；总宽超出可用空间时一起按比例收窄，标题走省略号，
// ＋ 始终在最后。
//
// 标签的关闭与新建会改动 a.RailTabs，而视图是在构建过程中逐个子元素调用的：
// 在循环里直接改切片会让后续下标越界。所以这一帧只快照一份标签，动作挂到
// 构建结束后执行，见 pendingRail。
func rightTabBar(a *app.App, c *ui.Context, width float32) {
	tabs := a.RailTabSnapshot()
	labels := make([]string, len(tabs))
	for i := range tabs {
		labels[i] = tabs[i].Label()
	}
	widths := tabWidths(labels, measureTabLabel(c), railBarRoom(width, len(tabs)))
	pending := newPendingRail()
	ui.Row(c).FillWidth().Height(railBandHeight).Gap(tabGap).AlignItems(ui.Center).
		PaddingRight(app.RailTabRightInset).Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(tabGap).AlignItems(ui.Center).
			Clip().Children(func() {
			for i, tab := range tabs {
				railTabChip(a, c, tab, i, widths[i], pending)
			}
		})
		railPlusButton(a, c, pending)
	})
	pending.apply(a)
}

// pendingRail 收集本帧标签栏上发生的结构变更，构建结束后统一执行。在构建
// 中途改 a.RailTabs 会让这一帧剩余的下标失效。
type pendingRail struct {
	// closeIndex 是要关闭的标签下标，-1 表示不关。一帧内最多关一个：用户
	// 一次只点得中一个关闭钮。
	closeIndex int
	open       bool
	activate   int
}

// newPendingRail 返回一个什么都不做的 pendingRail。
func newPendingRail() *pendingRail { return &pendingRail{closeIndex: -1, activate: -1} }

// apply 依次执行本帧挂起的变更：先关（可能连带收起右栏），再新建，最后
// 激活。顺序保证下标都按执行时刻的切片解释，互不串位。
func (p *pendingRail) apply(a *app.App) {
	if p.closeIndex >= 0 {
		a.CloseRailTab(p.closeIndex)
	}
	if p.open {
		a.OpenRailTab(app.RailTabChooser)
	}
	if p.activate >= 0 {
		a.ActivateRailTab(p.activate)
	}
}

// railBarRoom 返回标签区可用的宽度：整栏宽度扣掉外层 Column 的左右内边距、
// 右侧给开关按钮让出的内衬、末尾的 ＋ 与标签之间的间隔。漏掉 Column 的
// 24 内边距会让标签算得过宽，把 ＋ 顶到右上角按钮下面。
func railBarRoom(width float32, tabs int) float32 {
	room := width - railColumnPadding - float32(app.RailTabRightInset) - railPlusSize
	if tabs > 1 {
		room -= float32(tabs-1) * tabGap
	}
	return max(room, 0)
}

// tabWidths 按每个标题的实测宽度给出标签宽度，总宽超出可用空间时整体等比
// 收缩，但每项不低于 railTabMinWidth。仍放不下时保持下限交给外层裁剪：
// 标题本来就会省略，宁可挤一点也不能窄到点不中关闭钮。
//
// measure 返回标题的文本宽度；标签里除文字外还有图标、关闭钮、左右内边距
// 与两处间距，见 railTabChrome。
func tabWidths(labels []string, measure func(string) float32, available float32) []float32 {
	widths := make([]float32, len(labels))
	var total float32
	for i, label := range labels {
		want := measure(label) + railTabChrome + railTabTextSlack
		if want < railTabMinWidth {
			want = railTabMinWidth
		}
		if want > railTabMaxWidth {
			want = railTabMaxWidth
		}
		widths[i] = want
		total += want
	}
	if total <= available || total <= 0 {
		return widths
	}
	// 先按比例收缩；收缩会把某些项压到下限以下时，按“下限 + 剩余部分按比例”
	// 再分一次，避免反复迭代。
	scale := available / total
	var fixed float32
	var flexibleTotal float32
	for i, w := range widths {
		if w*scale < railTabMinWidth {
			widths[i] = railTabMinWidth
			fixed += railTabMinWidth
		} else {
			flexibleTotal += w
		}
	}
	if flexibleTotal <= 0 {
		return widths
	}
	flexRoom := available - fixed
	if flexRoom < 0 {
		flexRoom = 0
	}
	for i, w := range widths {
		if w == railTabMinWidth {
			continue
		}
		shrunk := w * flexRoom / flexibleTotal
		if shrunk < railTabMinWidth {
			shrunk = railTabMinWidth
		}
		widths[i] = shrunk
	}
	return widths
}

// measureTabLabel 用标签实际渲染的字号与字重测标题宽度；两者与
// railTabChip 里的 ui.Text 保持一致，否则算出的宽度与画出来的对不上。
func measureTabLabel(c *ui.Context) func(string) float32 {
	return func(label string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: label, Size: kit.TextSmall, Weight: 500})
		return w
	}
}

// railTabMaxWidth 是单个标签的宽度上限；没有它时标签会按标题撑得过宽。
const railTabMaxWidth = float32(140)

// railTabMinWidth 是标签的宽度下限：必须容得下图标、关闭钮、内边距与间距，
// 否则关闭钮会被挤出胶囊。等于 railTabChrome 再加一点文字余量。
const railTabMinWidth = railTabChrome + railTabTextSlack

// railTabChrome 是标签里文字以外的固定宽度：图标 14、关闭钮 18、左右内边距
// 9+4、两处间距 5+5。
const railTabChrome = float32(55)

// railTabTextSlack 是给文字测量留的取整余量。标签宽度恰好等于实测文字宽
// 时，亚像素误差就会让它走省略号——哪怕整条栏还空着。
const railTabTextSlack = float32(4)

// tabGap 是标签之间的间隔。
const tabGap = float32(4)

// railPlusSize 是新建 ＋ 按钮的边长，算可用宽度时要从栏里扣掉。
const railPlusSize = float32(24)

// railColumnPadding 是右栏 Column 的左右内边距之和，标签栏嵌在它里面。
const railColumnPadding = float32(24)

// railTabChip 画一个标签：图标、标题与关闭。整块可点，点中切换标签。tab 是
// 本帧快照里的一项，它的下标 i 只用于读选中态与挂起动作；width 由栏按标题
// 宽度给出，标题按它省略。
func railTabChip(a *app.App, c *ui.Context, tab app.RailTab, i int, width float32, pending *pendingRail) {
	t := c.Theme()
	active := i == a.RailActive
	chip := ui.ButtonBase(c).Key(tab.Key).Height(railBandHeight).Width(width).
		Radius(8 /* TODO(kit): 换 kit.RadiusField(8) */).Gap(5).AlignItems(ui.Center).PaddingLeft(9).PaddingRight(4).
		Label(tab.Label()).Tooltip(tab.Label()).Cursor(ui.CursorPointer)
	base := ui.Color{}
	if active {
		base = t.Accent.Alpha(0.16)
	}
	// 右栏内容区是玻璃洞，洞里是清晰壁纸；胶囊自己得是磨砂面才看得出玻璃感。
	// 选中与悬停的染色走材质本身：磨砂会顶掉 Background，在外面铺色不生效。
	chip = kit.FrostInteractive(chip, t, 20, base, t.SurfaceHover.Alpha(0.55), t.SurfaceHover)
	icon := t.TextMuted
	if active {
		icon = t.Accent
	}
	closed := false
	chip.Children(func() {
		kit.AppIcon(c, railTabIcon(tab.Kind), 14, icon, chip.Hovered())
		// 标题吃掉图标与关闭钮之外的全部宽度，标签变窄时先省略它。
		ui.Text(c, tab.Label()).FontSize(kit.TextSmall).FontWeight(500).
			TextColor(t.Text).SingleLine().Ellipsis("…").Shrink(1)

		// 关闭钮不收缩，否则压到点不中。
		close := ui.ButtonBase(c).Size(18, 18).
			Radius(5 /* TODO(kit): 换 kit.RadiusMicro(6)，可见略变圆 */).Center().Shrink(0).
			Label("关闭标签页").Tooltip("关闭标签页").Cursor(ui.CursorPointer)
		close.Background(kit.HoverTint(close, ui.Color{}, t.SurfaceHover.Alpha(0.8)))
		close.Children(func() {
			kit.AppIcon(c, kit.IconX, 10, t.TextMuted, close.Hovered())
		})
		if close.Clicked() {
			closed = true
			pending.closeIndex = i
		}
	})
	if chip.Clicked() && !closed {
		pending.activate = i
	}
	// 中键（滚轮按下）关闭这个标签。mygo 只把主键与次键的释放算作点击，
	// 中键只有按下状态可读，所以在按下时关；按住指针挪到别处也不会改到
	// 别的标签，它始终属于按下的那一张。
	if button, ok := chip.PressedButton(); ok && button == 2 {
		pending.closeIndex = i
	}
}

// railPlusButton 是标签栏末尾的新建按钮：追加一个选择页标签。新建同样挂到
// 构建结束后执行，避免在构建中途追加切片。
func railPlusButton(a *app.App, c *ui.Context, pending *pendingRail) {
	t := c.Theme()
	plus := ui.ButtonBase(c).Key("rail-plus").Size(railPlusSize, railPlusSize).Radius(kit.RadiusChip).Center().
		Label("新建标签页").Tooltip("新建标签页").Cursor(ui.CursorPointer)
	// 与标签胶囊同理：磨砂自带染色，不能再叠 Background。
	plus = kit.FrostInteractive(plus, t, 20, ui.Color{}, t.SurfaceHover.Alpha(0.6), t.SurfaceHover)
	plus.Children(func() {
		kit.AppIcon(c, kit.IconPlus, 14, t.TextMuted, plus.Hovered())
	})
	if plus.Clicked() {
		pending.open = true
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
func railViewCard(a *app.App, c *ui.Context, icon kit.Icon, title, subtitle string, compact bool, open func()) {
	t := c.Theme()
	card := ui.ButtonBase(c).Key("rail-view-"+title).FillWidth().Padding(10, 10).Gap(10).
		Radius(12 /* TODO(kit): 换 kit.RadiusRow(12) */).
		AlignItems(ui.Center).Border(1, t.Border.Alpha(0.5)).
		Label("打开" + title).Tooltip("打开" + title).Cursor(ui.CursorPointer)
	// 卡片落在玻璃洞里，磨砂自带状态染色：常态压一层淡 Surface，悬停提亮。
	card = kit.FrostInteractive(card, t, 20, t.Surface.Alpha(0.30),
		t.SurfaceHover.Alpha(0.55), t.SurfaceHover)
	card = kit.PressFeedback(card)
	card.Children(func() {
		ui.Box(c).Width(36).Height(36).Radius(kit.RadiusControl).Center().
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

		pill := ui.Box(c).Height(26).Padding(0, 10).Radius(kit.RadiusPill(26)).Center().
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
// 可拖动的分隔带调整左树宽度；双击分隔带复位。两列紧贴分隔带，不再各留
// 内边距 —— 树本身的行首缩进已经给了呼吸，代码视图的 gutter 也有。
func filesView(a *app.App, c *ui.Context, tab *app.RailTab, width float32) {
	tree := railTreeWidth(a, width)
	const band = app.ResizeBand
	ui.Row(c).FillWidth().Grow(1).Children(func() {
		ui.Box(c).Width(tree).FillHeight().Children(func() {
			uiexplorer.Tree(a, c, &tab.Tree)
		})
		railSplitBand(a, c, width, band)
		ui.Box(c).Grow(1).FillHeight().Children(func() {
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
				kit.AppIcon(c, kit.IconFileText, 20, t.TextMuted.Alpha(0.7), false)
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
		// 左移 4 DIP 吃掉编辑器给自己留的 gutter 外边距，行号贴着分隔带。
		// 悬停加号与选区气泡叠在同一个定位盒里，坐标才好按编辑器的行算。
		box := ui.Box(c).FillWidth().Grow(1)
		box.Children(func() {
			editor.View(c, file.Editor).FillWidth().FillHeight().PaddingTop(4).MarginStart(-4)
			railLineActions(a, c, file, box)
		})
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

// railLineActions 在代码视图上叠两层交互：鼠标停在行号槽时，那一行的行号
// 位置换成「＋」，点一下把这一行加进下一条消息；选中一段正文时，选区上方
// 浮出「添加到对话」气泡，点了把这几个行加进去。两层都用绝对定位叠在编辑
// 器之上，位置由 editor.State 的 TextX 与 Rect 算出来 —— 坐标是编辑器框内
// 的，所以直接叠在同一个父盒里。
//
// 悬停行用行高反推：逐行调 Rect 太贵，而软换行关闭时行高是固定的。
func railLineActions(a *app.App, c *ui.Context, file *app.RailFile, box ui.Element) {
	ed := file.Editor
	if ed == nil {
		return
	}
	// MarginStart(-4) 让编辑器整体左移了 4 DIP，行号槽右沿随之左移。
	gutterX := ed.TextX() - 4
	if x, y, inside := box.PointerPosition(); inside && x < gutterX {
		if r, ok := ed.Rect(0); ok && r.H > 0 {
			// 4 是编辑器自己的 PaddingTop。
			line := int((y - 4) / r.H)
			if line >= 0 && line < ed.Buffer.LineCount() {
				railAddLineButton(a, c, ed, file, line, gutterX)
			}
		}
	}
	if sel := ed.Selection(); sel.Anchor != sel.Head {
		from, to := sel.Anchor, sel.Head
		if from > to {
			from, to = to, from
		}
		railAddSelectionBubble(a, c, ed, file, from, to)
	}
}

// railAddLineButton 把第 line 行（从 0 开始）的行号换成一个可点的 ＋。
func railAddLineButton(a *app.App, c *ui.Context, ed *editor.State, file *app.RailFile, line int, gutterX float32) {
	t := c.Theme()
	r, ok := ed.Rect(ed.Buffer.Offset(editor.Pos{Line: line}))
	if !ok {
		return
	}
	el := ui.ButtonBase(c).Key(fmt.Sprintf("rail-add-line-%d", line)).
		Absolute().Left(0).Top(r.Y).Width(gutterX).Height(r.H).
		Radius(4 /* TODO(kit): 无 4 档，待 kit 定档后再换 */).Center().
		Label(fmt.Sprintf("把第 %d 行添加到对话", line+1)).
		Tooltip("添加到对话").Cursor(ui.CursorPointer)
	// 底色随悬停加深：指针本来就在这一行上，常态也该看得出这是可点的加号。
	el.Background(kit.HoverTint(el, t.Accent.Alpha(0.22), t.Accent.Alpha(0.42)))
	el.Children(func() {
		kit.AppIcon(c, kit.IconPlus, 13, t.AccentText, el.Hovered())
	})
	if el.Clicked() {
		a.AddRailSnippetToChat(file.Path, line+1, line+1)
	}
}

// railAddSelectionBubble 在选区上方浮一个「添加到对话」气泡。
func railAddSelectionBubble(a *app.App, c *ui.Context, ed *editor.State, file *app.RailFile, from, to int) {
	t := c.Theme()
	r, ok := ed.Rect(from)
	if !ok {
		return
	}
	fromLine := ed.Buffer.Pos(from).Line + 1
	toLine := ed.Buffer.Pos(to).Line + 1
	el := ui.ButtonBase(c).Key("rail-add-selection").
		Absolute().Right(8).Top(max(0, r.Y-30)).Height(24).Padding(0, 10).Gap(5).
		Radius(12 /* TODO(kit): 换 kit.RadiusRow(12) */).AlignItems(ui.Center).Cursor(ui.CursorPointer).
		Label(fmt.Sprintf("把第 %d–%d 行添加到对话", fromLine, toLine)).
		Tooltip("添加到对话")
	// 气泡浮在玻璃洞上，磨砂自带常态染色与悬停提亮。
	el = kit.FrostInteractive(el, t, 20, t.Accent.Alpha(0.10), t.Accent.Alpha(0.22), t.Accent.Alpha(0.30))
	el.Children(func() {
		kit.AppIcon(c, kit.IconMessageSquareDot, 12, t.Accent, el.Hovered())
		ui.Text(c, "添加到对话").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Text)
	})
	if el.Clicked() {
		a.AddRailSnippetToChat(file.Path, fromLine, toLine)
	}
}

// railFileName 是内容区顶部的一行，只给 Markdown 留预览与源码的开关：
// 文件名已经由上一行面包屑的末段给出，差异也由路径栏的「查看源码」说明，
// 题头不再重复。没有开关可画时整行不占高度。
func railFileName(c *ui.Context, file *app.RailFile) {
	if file.Editor == nil || file.Mode == app.RailFileDiff || !isMarkdownName(file.Name) {
		return
	}
	ui.Row(c).FillWidth().Height(28).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Spacer(c)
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
	ui.Row(c).FillWidth().Height(railBandHeight).Gap(6).AlignItems(ui.Center).Children(func() {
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

// railSubagentView 是子代理标签页：一行身份与运行状态，下面是只读过程。
// 过程复用子代理页的对话列表，这样两处看到的内容与折叠状态完全一致。
//
// 这条复用让本包 import 了 internal/ui/subagent，超出根 AGENTS.md 里
// 「rail → {explorer, terminal}」的白名单。替代方案都要动别的包：把
// subagent.Conversation 下沉到 kit 会让 kit 认识 app.Conversation；下沉到
// ui/chat 只是把这条边换成 rail → chat，同样跨域。因此保留这条单向依赖
// （rail → subagent → chat，不成环）；白名单应扩成
// 「rail → {explorer, subagent, terminal}」，由文档工作树处理。
func railSubagentView(a *app.App, c *ui.Context, tab *app.RailTab) {
	t := c.Theme()
	sub := a.SubagentByID(tab.Sub)
	// 外层 rail 是 Column：这一页要 Grow 才有剩余高度，FillHeight 在列里
	// 只会取内容高度，过程列表会塌成一行。
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(8).Children(func() {
		ui.Row(c).FillWidth().Height(railBandHeight).Gap(7).AlignItems(ui.Center).Children(func() {
			kit.AppIcon(c, kit.IconSparkles, 13, subagentRailTint(sub, t), false)
			ui.Text(c, subagentRailName(sub, tab)).FontSize(kit.TextMeta).FontWeight(600).
				TextColor(t.Accent).SingleLine().Shrink(0)
			ui.Text(c, subagentRailTask(sub)).FontSize(kit.TextMeta).TextColor(t.Text).
				SingleLine().Ellipsis("…").Grow(1)
			if sub != nil && sub.Active() {
				if stop := kit.ChatAction(c, "停止", true); stop.Clicked() {
					a.StopSubagent(tab.Sub)
				}
			}
		})
		uisubagent.Conversation(a, c, a.SubagentConversationByID(tab.Sub))
	})
}

// subagentRailName 返回子代理名：运行状态里没有时退回标签标题里的名字段。
func subagentRailName(sub *app.Subagent, tab *app.RailTab) string {
	if sub != nil && sub.Name != "" {
		return sub.Name
	}
	if label := tab.Label(); label != "" {
		return label
	}
	return "子代理"
}

// subagentRailTask 返回任务标题；取不到时给一句说明，不留空白。
func subagentRailTask(sub *app.Subagent) string {
	if sub != nil && sub.Task != "" {
		return sub.Task
	}
	return "过程"
}

// subagentRailTint 按子代理状态给图标上色。
func subagentRailTint(sub *app.Subagent, t *ui.Theme) ui.Color {
	if sub == nil {
		return t.TextMuted
	}
	switch sub.Status {
	case app.SubagentFailed:
		return t.Danger
	case app.SubagentDone:
		return t.Success
	case app.SubagentWaiting:
		return t.Warning
	}
	return t.Accent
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
	rightTabBar(a, c, width)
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
	case app.RailTabSubagent:
		railSubagentView(a, c, tab)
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
	// 行高与标签胶囊一致（26），打开按钮填满这一行。
	ui.Row(c).FillWidth().Height(railBandHeight).Gap(6).AlignItems(ui.Center).Children(func() {
		railBreadcrumb(a, c, file, width)
		if file.Mode == app.RailFileDiff && file.Diff != nil && file.Editor != nil {
			railViewSourceButton(a, c)
		}
		railOpenerButton(a, c, file.Path)
	})
}

// railViewSourceButton 是路径栏里差异视图旁的入口：收起差异，把内容切到
// 源码并停到这次改动的位置；文件树展开到同一文件，选中行自己滚进视口。
// 只有正在看差异时才有意义，所以由调用方按模式决定是否画它。
func railViewSourceButton(a *app.App, c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c).Key("rail-view-source").Height(railBandHeight).Padding(0, 9).
		Radius(8 /* TODO(kit): 换 kit.RadiusField(8) */).AlignItems(ui.Center).Shrink(0).Label("查看源码").
		Tooltip("切回源码并跳到这次改动的位置").Cursor(ui.CursorPointer)
	b = kit.FrostInteractive(b, t, 20, ui.Color{}, t.SurfaceHover.Alpha(0.55), t.SurfaceHover)
	b.Children(func() {
		ui.Text(c, "查看源码").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).SingleLine()
	})
	if b.Clicked() {
		a.ShowRailFileSource()
	}
}

// railBreadcrumb 画路径：用 MyGo 的 ui.Breadcrumbs，chevron 分隔、末段是当前
// 文件（正文色、加粗、不可点），其余段弱化，点它在文件树里展开到那一层。
// 放不下时由 Breadcrumbs 自己省略，文件名始终可见。
func railBreadcrumb(a *app.App, c *ui.Context, file *app.RailFile, width float32) {
	parts := a.RailBreadcrumb(file.Path)
	// 选中下标每帧从「末段」起算：用户点了中间某段，就在树里展开到那里，
	// 然后把 -1 写回，免得下一次重绘还带着旧的选中。
	a.RailCrumbPick = -1
	crumb := ui.Breadcrumbs(c, parts, &a.RailCrumbPick).Grow(1).Clip().Label("路径")
	if crumb.Changed() && a.RailCrumbPick >= 0 && a.RailCrumbPick < len(parts)-1 {
		a.RevealRailCrumb(parts[:a.RailCrumbPick+1])
	}
}

// railOpenerButton 是路径栏右端的打开控件，用 MyGo 的 ui.SplitButton：左段
// 画系统默认应用的图标，点一下就用它打开；右段是箭头，点开能用这个文件的
// 应用清单 —— 每项带自己的图标，末尾「其他方式打开」弹系统的应用选择框。
// 分隔线、圆角、两段各自的悬停态都由 SplitButton 负责。图标慢一拍到：清单
// 先出，图标取回后逐个补上。
func railOpenerButton(a *app.App, c *ui.Context, path string) {
	openers := a.RailOpenersFor(path)
	def := railDefaultOpener(openers)
	// 行高与标签胶囊一致（26），打开按钮整组撑满这一行。右栏内容区是玻璃洞，
	// 洞里没有玻璃打底，按钮自己得是磨砂面才看得出玻璃感。
	split := ui.SplitButton(c, "")
	split.Group.Height(railBandHeight)
	split.Group = kit.FrostSurface(split.Group, c.Theme(), 20)
	split.Button.Key("rail-opener-open").Height(railBandHeight).Padding(0, 8).
		Radius(8 /* TODO(kit): 换 kit.RadiusField(8) */).
		Label(railOpenerLabel(def, openers)).Tooltip(railOpenerTooltip(def, openers))
	split.Arrow.Key("rail-opener-menu").Height(railBandHeight).
		Radius(8 /* TODO(kit): 换 kit.RadiusField(8) */).
		Label("选择打开方式").Tooltip("选择打开方式")
	split.Button.Children(func() {
		railOpenerIcon(a, c, def, 18)
	})
	if split.Button.Clicked() {
		if def != nil {
			a.OpenRailFileWith(path, def.Path)
		} else {
			a.OpenRailFileWithOther(path)
		}
	}
	split.Arrow.PopoverMenuButton(func(m *ui.Menu) {
		for _, opener := range openers.Items {
			opener := opener
			item := m.Item(opener.Name).ID(opener.Path)
			if img := a.RailOpenerIcon(opener.Path, opener.Icon); img.Menu != nil {
				item.Icon(img.Menu)
			}
			if item.Chosen() {
				a.OpenRailFileWith(path, opener.Path)
			}
		}
		if len(openers.Items) > 0 {
			m.Separator()
		}
		if m.Item("其他方式打开").Chosen() {
			a.OpenRailFileWithOther(path)
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
}

// railDefaultOpener 返回清单里的默认应用；清单还没到时是 nil。
func railDefaultOpener(openers *app.RailOpeners) *app.RailOpener {
	for i := range openers.Items {
		if openers.Items[i].Default {
			return &openers.Items[i]
		}
	}
	return nil
}

// railOpenerIcon 画一个应用图标：拿到位图就画，没拿到画一个与图标同尺寸的
// 淡色方块占位，免得按钮宽度在图标到达时跳动。
func railOpenerIcon(a *app.App, c *ui.Context, opener *app.RailOpener, size float32) {
	t := c.Theme()
	if opener == nil {
		kit.AppIcon(c, kit.IconFile, size, t.TextMuted, false)
		return
	}
	src := a.RailOpenerIcon(opener.Path, opener.Icon).Picture
	if src == nil {
		ui.Box(c).Size(size, size).Radius(3 /* TODO(kit): 无 3 档，待 kit 定档后再换 */).Background(t.TextMuted.Alpha(0.18))
		return
	}
	ui.Image(c, src).Size(size, size).Fit(ui.Contain)
}

// railOpenerLabel 是左段的可访问名：查到默认应用时是它的名字，还在查或
// 没有清单时是「打开…」/「打开」。
func railOpenerLabel(def *app.RailOpener, openers *app.RailOpeners) string {
	if def != nil {
		return def.Name
	}
	if openers.Loading {
		return "打开…"
	}
	return "打开"
}

// railOpenerTooltip 说明点左段会发生什么：有默认应用就说用哪个程序打开，
// 没有时说明会弹系统的选择框。
func railOpenerTooltip(def *app.RailOpener, openers *app.RailOpeners) string {
	switch {
	case openers.Loading:
		return "正在查找能打开这个文件的应用"
	case def != nil:
		return "用 " + def.Name + " 打开"
	}
	return "用其他方式打开"
}

// railTabIcon 返回标签种类对应的图标。
func railTabIcon(kind int) kit.Icon {
	switch kind {
	case app.RailTabFiles:
		return kit.IconFolder
	case app.RailTabTerminal:
		return kit.IconTerminal
	case app.RailTabSubagent:
		return kit.IconSparkles
	default:
		return kit.IconFile
	}
}
