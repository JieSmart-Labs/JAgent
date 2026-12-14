package composer

import (
	"fmt"

	"jagent/internal/app"
	"jagent/internal/tools"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// activityPanelItemLimit 是面板一次渲染的条目上限。会话级汇总可能积累很多
// 命令，面板只展示最近的一批，其余在尾部计数。
const activityPanelItemLimit = 100

// activityPillBase 是三颗胶囊共用的外壳：26 高、圆角 13 的毛玻璃，打开着
// 面板的那一颗铺一层强调色。hovered 供图标播悬停动效。
func activityPillBase(a *app.App, c *ui.Context, key, label, tip string, pane app.ActivityPane) (ui.Element, bool) {
	t := c.Theme()
	pill := ui.Row(c).Key(key).Height(26).Padding(0, 10).Gap(6).
		Radius(kit.RadiusPill(26)).AlignItems(ui.Center).Cursor(ui.CursorPointer).
		Label(label).Tooltip(tip)
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(hoverControl)
	if a.ActivityOpen == pane {
		base = t.Accent.Alpha(0.10)
	}
	// 胶囊浮在对话洞上，磨砂自带常态与悬停染色：Material 之后 Background 不生效。
	pill = kit.FrostInteractive(pill, t, 20, base, hover, t.SurfaceHover)
	return pill, pill.Hovered()
}

// togglePane 让点击在「打开这一颗」与「什么都不开」之间切换。三颗共用一个
// 字段，所以点开一颗天然关掉另一颗。
func togglePane(a *app.App, pane app.ActivityPane, clicked bool) {
	if !clicked {
		return
	}
	if a.ActivityOpen == pane {
		a.ActivityOpen = app.ActivityPaneNone
		return
	}
	a.ActivityOpen = pane
}

// TodoPill 是待办进度：清单里已完成项与总项，全部完成时转成完成态。
// 模型没有提交清单时整颗不出现。
func TodoPill(a *app.App, c *ui.Context) (ui.Element, bool) {
	act := a.CurrentActivity()
	if !act.HasTodo() {
		return ui.Element{}, false
	}
	t := c.Theme()
	todo := act.Todo
	title := "处理中"
	color := t.TextMuted
	if act.AllDone() {
		title = "已完成"
		color = t.Success
	}
	tip := fmt.Sprintf("待办 %d/%d 完成", todo.Done, todo.Total)
	pill, hovered := activityPillBase(a, c, "todo-pill", "待办进度", tip, app.ActivityPaneTodo)
	pill.Children(func() {
		kit.AppIcon(c, kit.IconListCheck, 12, color, hovered).Label("待办")
		ui.Text(c, title).FontSize(kit.TextSmall).TextColor(t.Text).SingleLine()
		ui.Text(c, fmt.Sprintf("%d/%d", todo.Done, todo.Total)).FontSize(kit.TextSmall).
			FontWeight(500).TextColor(t.TextMuted).SingleLine()
	})
	togglePane(a, app.ActivityPaneTodo, pill.Clicked())
	return pill, true
}

// FilesPill 是本会话改动过的文件数，以及全部改动的 +行/−行 合计。
func FilesPill(a *app.App, c *ui.Context) (ui.Element, bool) {
	act := a.CurrentActivity()
	if !act.HasFiles() {
		return ui.Element{}, false
	}
	t := c.Theme()
	tip := fmt.Sprintf("%d 个文件改动，新增 %d 行、删除 %d 行", act.Files, act.FilesAdded, act.FilesRemoved)
	pill, hovered := activityPillBase(a, c, "files-pill", "文件变更", tip, app.ActivityPaneFiles)
	pill.Children(func() {
		kit.AppIcon(c, kit.IconFileText, 12, t.TextMuted, hovered).Label("文件变更")
		ui.Text(c, fmt.Sprintf("%d 个文件变更", act.Files)).FontSize(kit.TextSmall).TextColor(t.Text).SingleLine()
		if act.FilesAdded > 0 || act.FilesRemoved > 0 {
			ui.Text(c, fmt.Sprintf("+%d", act.FilesAdded)).FontSize(kit.TextSmall).
				FontWeight(500).TextColor(t.Success).SingleLine()
			ui.Text(c, fmt.Sprintf("−%d", act.FilesRemoved)).FontSize(kit.TextSmall).
				FontWeight(500).TextColor(t.Danger).SingleLine()
		}
	})
	togglePane(a, app.ActivityPaneFiles, pill.Clicked())
	return pill, true
}

// LivePill 是活跃工作：左侧是在跑的命令与子代理数（子代理画成彩色圆片组），
// 右侧是失败数。全部跑完且没有失败时显示已完成数，保持「出现即常驻」。
func LivePill(a *app.App, c *ui.Context) (ui.Element, bool) {
	act := a.CurrentActivity()
	if !act.HasLive() {
		return ui.Element{}, false
	}
	t := c.Theme()
	live := act.LiveCount()
	failed := act.FailedCount()
	tip := fmt.Sprintf("本会话 %d 个命令、%d 个子代理", act.Commands, act.Running+act.Done)
	if live > 0 {
		tip += fmt.Sprintf("，%d 个正在跑", live)
	}
	if failed > 0 {
		tip += fmt.Sprintf("，%d 个失败", failed)
	}
	pill, hovered := activityPillBase(a, c, "live-pill", "活跃工作", tip, app.ActivityPaneLive)
	pill.Children(func() {
		if agents := a.ActiveSubagents(); len(agents) > 0 {
			agentDots(c, t, agents)
		} else {
			kit.AppIcon(c, kit.IconSparkles, 12, t.TextMuted, hovered).Label("活跃工作")
		}
		if live > 0 {
			ui.Text(c, fmt.Sprintf("活跃中 %d", live)).FontSize(kit.TextSmall).TextColor(t.Text).SingleLine()
		} else {
			ui.Text(c, fmt.Sprintf("已完成 %d", act.Commands+act.Done)).FontSize(kit.TextSmall).
				TextColor(t.Text).SingleLine()
		}
		if failed > 0 {
			ui.Text(c, "·").FontSize(kit.TextSmall).TextColor(t.TextMuted).SingleLine()
			kit.AppIcon(c, kit.IconCircleAlert, 12, t.Danger, false).Label("失败")
			ui.Text(c, fmt.Sprintf("%d", failed)).FontSize(kit.TextSmall).
				FontWeight(500).TextColor(t.Danger).SingleLine()
		}
	})
	togglePane(a, app.ActivityPaneLive, pill.Clicked())
	return pill, true
}

// agentDotColors 是子代理圆片轮换用的场景色：粉、青、薰衣草、奶油，与
// kit.SceneLight 的 hot / cyan / lavender / cream 是同一组色。
//
// kit 的 SceneColors 字段未导出，包外读不到那组色，所以本包复制了一份。
// 要统一只能等 kit 导出取色访问器（如 SceneSwatch 或 SceneColors 的取值
// 方法），在那之前这是已知的第二份十六进制值，不是漏改。
var agentDotColors = []ui.Color{
	ui.Hex("#f278b8"),
	ui.Hex("#62dcf8"),
	ui.Hex("#d8caee"),
	ui.Hex("#fdeed3"),
}

// agentDots 画最多三枚重叠的子代理圆片：颜色按会话标识哈希确定，同一个
// 子代理在每一帧都是同一个颜色；多出的折成 +N。
func agentDots(c *ui.Context, t *ui.Theme, agents []*app.Subagent) {
	const shown = 3
	n := min(len(agents), shown)
	for i := 0; i < n; i++ {
		dot := ui.Box(c).Size(14, 14).Radius(kit.RadiusPill(14))
		dot.Background(agentDotColor(t, agents[i].ConvID))
		// 1px 与卡片同色的细边把相邻圆片切开，读成一叠而不是一团。
		dot.Border(1, t.Background)
		if i > 0 {
			dot.MarginStart(-4)
		}
		dot.Label(agents[i].Name)
	}
	if rest := len(agents) - n; rest > 0 {
		ui.Text(c, fmt.Sprintf("+%d", rest)).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
	}
}

// agentDotColor 按会话标识取一个稳定的颜色。FNV-1a 足够分散，且不依赖
// Map 遍历顺序，同一标识每帧都得到同一个下标。
func agentDotColor(t *ui.Theme, id string) ui.Color {
	var h uint32 = 2166136261
	for i := 0; i < len(id); i++ {
		h ^= uint32(id[i])
		h *= 16777619
	}
	color := agentDotColors[int(h)%len(agentDotColors)]
	if t.Dark {
		// 暗色下场景更亮，圆片跟着提一档，否则压在夜色圆片上看不出色。
		return color.Mix(ui.RGBA(255, 255, 255, 1), 0.18)
	}
	return color
}

// ActivityPanels 按当前打开的胶囊画出对应面板。三颗共用一个状态，因此
// 同时只会有一块；锚点为对应的那一颗胶囊。
func ActivityPanels(a *app.App, c *ui.Context, todo, files, live ui.Element) {
	switch a.ActivityOpen {
	case app.ActivityPaneTodo:
		activityPanel(a, c, todo, todoPanel)
	case app.ActivityPaneFiles:
		activityPanel(a, c, files, filesPanel)
	case app.ActivityPaneLive:
		activityPanel(a, c, live, livePanel)
	}
}

// activityPanel 是三块面板共用外壳：以锚点胶囊的位置弹出，尺寸、圆角、磨砂
// 与关闭判定都在这里，内容交给 body。
func activityPanel(a *app.App, c *ui.Context, anchor ui.Element, body func(a *app.App, c *ui.Context)) {
	if anchor == (ui.Element{}) {
		a.ActivityOpen = app.ActivityPaneNone
		return
	}
	t := c.Theme()
	width := anchor.Bounds().W
	if width < 320 {
		width = 320
	}
	pane := a.ActivityOpen
	open := true
	ui.PopoverBase(c, anchor, &open, func(p ui.Element) {
		// 投影由 FrostPanel 统一挂上（全局单档轻投影），这里不再手写第二层，
		// 否则两层阴影叠成重影，磨砂边缘还会被读成深色描边。
		p = p.Width(width).MaxWidth(460).MaxHeight(320).Padding(6).Radius(kit.RadiusCard).
			AttachTo(anchor, ui.AnchorTopStart, ui.AnchorBottomStart).
			AttachEdgeMargin(12).
			MarginBottom(8)
		kit.FrostPanel(p, t, 24)
		p.Children(func() { body(a, c) })
	})
	// PopoverBase 只认 *bool：它把「点外面或按 Escape」写回 false。这里换回
	// 枚举，且只在自己仍是打开的那一颗时才关，避免关掉别人刚打开的面板。
	if !open && a.ActivityOpen == pane {
		a.ActivityOpen = app.ActivityPaneNone
	}
}

// todoPanel 列出待办清单：每行是状态图标加文本，完成项降色。
func todoPanel(a *app.App, c *ui.Context) {
	t := c.Theme()
	act := a.CurrentActivity()
	if !act.HasTodo() {
		ui.Text(c, "本会话还没有待办清单").FontSize(kit.TextSmall).
			TextColor(t.TextMuted).Padding(10, 8)
		return
	}
	ui.Scroll(c).Shrink(1).Children(func() {
		for i := range act.Todo.Items {
			item := act.Todo.Items[i]
			row := ui.Row(c).FillWidth().Height(32).Padding(0, 8).Gap(9).
				Radius(kit.RadiusControl).AlignItems(ui.Center)
			row.Children(func() {
				icon, tint := todoIcon(item.Status, t)
				kit.AppIcon(c, icon, 13, tint, false)
				color := t.Text
				if item.Status == tools.TodoDone {
					color = t.TextMuted
				}
				ui.Text(c, item.Content).FontSize(kit.TextSmall).TextColor(color).
					SingleLine().Ellipsis("…")
			})
		}
	})
}

// todoIcon 返回一条待办的图标与颜色：完成是绿圆勾，进行中是强调色虚线圈，
// 待办是灰钟。
func todoIcon(status string, t *ui.Theme) (kit.Icon, ui.Color) {
	switch status {
	case tools.TodoDone:
		return kit.IconCircleCheck, t.Success
	case tools.TodoActive:
		return kit.IconCircleDotDashed, t.Accent
	}
	return kit.IconClockFading, t.TextMuted
}

// filesPanel 列出改动的文件，点一行在右栏打开它这次的差异。
func filesPanel(a *app.App, c *ui.Context) {
	t := c.Theme()
	items := a.CurrentActivity().Items
	files := make([]app.ActivityItem, 0, len(items))
	for _, item := range items {
		if item.Kind == app.ActivityFile {
			files = append(files, item)
		}
	}
	if len(files) == 0 {
		ui.Text(c, "本会话还没有改动文件").FontSize(kit.TextSmall).
			TextColor(t.TextMuted).Padding(10, 8)
		return
	}
	if len(files) > activityPanelItemLimit {
		files = files[:activityPanelItemLimit]
	}
	ui.Scroll(c).Shrink(1).Children(func() {
		for i := range files {
			activityRow(a, c, i, files[i])
		}
	})
}

// livePanel 列出命令与子代理：在跑的排最前，行尾给停止钮；子代理行进只读
// 过程页。
func livePanel(a *app.App, c *ui.Context) {
	t := c.Theme()
	items := a.CurrentActivity().Items
	liveItems := make([]app.ActivityItem, 0, len(items))
	for _, item := range items {
		if item.Kind == app.ActivityCommand || item.Kind == app.ActivitySubagent {
			liveItems = append(liveItems, item)
		}
	}
	if len(liveItems) == 0 {
		ui.Text(c, "本会话还没有命令或子代理").FontSize(kit.TextSmall).
			TextColor(t.TextMuted).Padding(10, 8)
		return
	}
	if len(liveItems) > activityPanelItemLimit {
		liveItems = liveItems[:activityPanelItemLimit]
	}
	ui.Scroll(c).Shrink(1).Children(func() {
		for i := range liveItems {
			activityRow(a, c, i, liveItems[i])
		}
	})
}

// activityRow 是面板里的一行：图标、标题与说明，运行中的行尾是停止钮。
// 只有子代理与文件行点得开，它们才给手形光标；命令行点了不做事，光标保持
// 默认，免得把一行读成可点。
func activityRow(a *app.App, c *ui.Context, i int, item app.ActivityItem) {
	t := c.Theme()
	openable := item.StopKey == "" &&
		(item.Kind == app.ActivitySubagent && item.OpenID != "" ||
			item.Kind == app.ActivityFile && item.Path != "")
	row := ui.Row(c).Height(34).Padding(0, 8).Gap(9).Radius(kit.RadiusControl).
		AlignItems(ui.Center)
	if openable {
		row.Cursor(ui.CursorPointer)
	}
	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(hoverRow)))
	row.Children(func() {
		icon, tint := activityIcon(item, t)
		kit.AppIcon(c, icon, 13, tint, row.Hovered())
		ui.Column(c).Grow(1).Gap(1).Clip().Children(func() {
			ui.Text(c, item.Title).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).
				SingleLine().Ellipsis("…")
			ui.Text(c, item.Detail).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…")
		})
		if item.Live && item.StopKey != "" {
			stop := ui.ButtonBase(c).Size(22, 22).Radius(kit.RadiusChip).Center().
				Label("停止").Tooltip("停止").Cursor(ui.CursorPointer)
			stop.Background(kit.HoverTint(stop, ui.Color{}, t.Danger.Alpha(0.14)))
			stop.Children(func() {
				kit.AppIcon(c, kit.IconStop, 11, t.Danger, stop.Hovered())
			})
			stop = kit.PressFeedback(stop)
			if stop.Clicked() {
				if item.Kind == app.ActivitySubagent {
					a.StopSubagent(item.StopKey)
				} else {
					a.StopToolCall(item.StopKey)
				}
			}
		}
	})
	if row.Clicked() && openable {
		switch item.Kind {
		case app.ActivitySubagent:
			a.OpenSubagent(item.OpenID)
			a.ActivityOpen = app.ActivityPaneNone
		case app.ActivityFile:
			a.OpenRailFileAt(item.Path, item.DiffOld, item.DiffNew)
			a.ActivityOpen = app.ActivityPaneNone
		}
	}
}

// activityIcon 返回一项的图标与颜色。
func activityIcon(item app.ActivityItem, t *ui.Theme) (kit.Icon, ui.Color) {
	switch item.Kind {
	case app.ActivityCommand:
		if item.Detail == "失败" {
			return kit.IconTerminal, t.Danger
		}
		return kit.IconTerminal, t.TextMuted
	case app.ActivitySubagent:
		if item.Live {
			return kit.IconSparkles, t.Accent
		}
		return kit.IconSparkles, t.TextMuted
	default:
		return kit.IconFileText, t.TextMuted
	}
}
