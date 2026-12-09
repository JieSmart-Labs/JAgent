package composer

import (
	"fmt"
	"strings"

	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// activityPanelItemLimit 是面板一次渲染的条目上限。会话级汇总可能积累很多
// 命令，面板只展示最近的一批，其余在尾部计数。
const activityPanelItemLimit = 100

// ActivityPill 构建输入卡上方紧贴的状态胶囊：本会话用过的命令、子代理与
// 改动文件，以图标加数字展示，出现后不再隐藏。pill 同时是弹出面板的锚点。
func ActivityPill(a *app.App, c *ui.Context) (ui.Element, bool) {
	act := a.CurrentActivity()
	if act.Empty() {
		a.ActivityOpen = false
		return ui.Element{}, false
	}
	t := c.Theme()
	pill := ui.Row(c).Key("activity-pill").Height(26).Padding(0, 10).Gap(8).
		Radius(13).AlignItems(ui.Center).Cursor(ui.CursorPointer).
		Label("当前活动").Tooltip(activitySummary(act))
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(0.5)
	if a.ActivityOpen {
		base = t.Accent.Alpha(0.10)
	}
	// 胶囊浮在对话洞上，磨砂自带常态与悬停染色：Material 之后 Background 不生效。
	pill = kit.FrostInteractive(pill, t, 20, base, hover, t.SurfaceHover)
	pill.Children(func() {
		// segment 是一段图标加数字：仍在跑的项把图标换成转圈；标签给读屏，
		// 面板里才有逐句说明。
		segment := func(icon *ui.SVG, label string, count int, live bool) {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				if live {
					ui.Spinner(c).Size(11, 11).Label(label)
				} else {
					kit.AppIcon(c, icon, 12, t.TextMuted, pill.Hovered()).Label(label)
				}
				ui.Text(c, fmt.Sprintf("%d", count)).FontSize(kit.TextSmall).
					FontWeight(500).TextColor(t.Text).SingleLine()
			})
		}
		if act.Commands > 0 {
			segment(kit.IconTerminal, "命令", act.Commands, act.RunningCommands > 0)
		}
		if act.Running+act.Done > 0 {
			segment(kit.IconSparkles, "子代理", act.Running+act.Done, act.Running > 0)
		}
		if act.Files > 0 {
			segment(kit.IconFileLines, "文件改动", act.Files, false)
		}
	})
	if pill.Clicked() {
		a.ActivityOpen = !a.ActivityOpen
	}
	return pill, true
}

// activitySummary 生成胶囊的悬停说明，把图标下的数字读成一句话。
func activitySummary(act app.Activity) string {
	var parts []string
	if act.Commands > 0 {
		text := fmt.Sprintf("%d 个命令", act.Commands)
		if act.RunningCommands > 0 {
			text += fmt.Sprintf("（%d 个运行中）", act.RunningCommands)
		}
		parts = append(parts, text)
	}
	if act.Running+act.Done > 0 {
		text := fmt.Sprintf("%d 个子代理", act.Running+act.Done)
		if act.Running > 0 {
			text += fmt.Sprintf("（%d 个运行中）", act.Running)
		}
		parts = append(parts, text)
	}
	if act.Files > 0 {
		parts = append(parts, fmt.Sprintf("%d 个文件改动", act.Files))
	}
	return "本会话：" + strings.Join(parts, " · ")
}

// ActivityPanel 在胶囊上方弹出逐项列表：命令、子代理与文件各占一行，正在
// 运行的项行尾给出停止；子代理行点击进入它的只读过程，文件行点击在右栏
// 打开对应 diff。面板按最近优先截断，避免超长会话一次构建成百上千行。
func ActivityPanel(a *app.App, c *ui.Context, pill ui.Element) {
	if !a.ActivityOpen {
		return
	}
	t := c.Theme()
	width := pill.Bounds().W
	if width < 320 {
		width = 320
	}
	wasOpen := a.ActivityOpen
	panel := ui.PopoverBase(c, pill, &a.ActivityOpen, func(p ui.Element) {
		p = p.Width(width).MaxWidth(460).MaxHeight(320).Padding(6).Radius(16).
			Shadow(0, 16, 40, 0, ui.RGBA(0, 0, 0, 0.4)).
			AttachTo(pill, ui.AnchorTopStart, ui.AnchorBottomStart).
			AttachEdgeMargin(12).
			MarginBottom(8)
		kit.FrostPanel(p, t, 24)
		p.Children(func() {
			act := a.CurrentActivity()
			if act.Empty() {
				ui.Text(c, "本会话还没有活动记录").FontSize(kit.TextSmall).
					TextColor(t.TextMuted).Padding(10, 8)
				return
			}
			items := act.Items
			if len(items) > activityPanelItemLimit {
				items = items[:activityPanelItemLimit]
			}
			ui.Scroll(c).Shrink(1).Children(func() {
				for i := range items {
					activityRow(a, c, i, items[i])
				}
			})
			if rest := len(act.Items) - len(items); rest > 0 {
				ui.Text(c, fmt.Sprintf("还有 %d 项未显示", rest)).FontSize(kit.TextMeta).
					TextColor(t.TextMuted).Padding(10, 8)
			}
		})
	})
	if wasOpen && panel.Dismissed() {
		a.ActivityOpen = false
	}
}

// activityRow 是面板里的一行：图标、标题与说明，运行中的行尾是停止钮。
func activityRow(a *app.App, c *ui.Context, i int, item app.ActivityItem) {
	t := c.Theme()
	row := ui.Row(c).Height(34).Padding(0, 8).Gap(9).Radius(9).AlignItems(ui.Center)
	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover))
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
			stop := ui.ButtonBase(c).Size(22, 22).Radius(6).Center().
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
	if row.Clicked() && item.StopKey == "" {
		switch item.Kind {
		case app.ActivitySubagent:
			if item.OpenID != "" {
				a.OpenSubagent(item.OpenID)
				a.ActivityOpen = false
			}
		case app.ActivityFile:
			if item.Path != "" {
				a.OpenRailFileAt(item.Path, item.DiffOld, item.DiffNew)
				a.ActivityOpen = false
			}
		}
	}
}

// activityIcon 返回一项的图标与颜色。
func activityIcon(item app.ActivityItem, t *ui.Theme) (*ui.SVG, ui.Color) {
	switch item.Kind {
	case app.ActivityCommand:
		return kit.IconTerminal, t.TextMuted
	case app.ActivitySubagent:
		if item.Live {
			return kit.IconSparkles, t.Accent
		}
		return kit.IconSparkles, t.TextMuted
	default:
		return kit.IconFileLines, t.TextMuted
	}
}
