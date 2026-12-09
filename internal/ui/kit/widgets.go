package kit

import (
	"github.com/egoist/mygo/ui"
)

// 通用控件：视图各包反复拼装的按钮、行、提示条与弹层外壳集中在这里，
// 让尺寸、圆角与悬停动效只有一套。每个函数返回元素，点击与否由调用方
// 读取 Clicked，与原地的内联写法一致。

// Tone 是提示类元素使用的语义色档位，取主题里的同名颜色，避免各处
// 硬编码同一个十六进制值。
type Tone int

const (
	ToneNeutral Tone = iota
	ToneDanger
	ToneWarning
	ToneSuccess
)

// ToneColor 返回档位对应的主题颜色：中性取次要文字色，其余取语义色。
func ToneColor(t *ui.Theme, tone Tone) ui.Color {
	switch tone {
	case ToneDanger:
		return t.Danger
	case ToneWarning:
		return t.Warning
	case ToneSuccess:
		return t.Success
	}
	return t.TextMuted
}

// IconButton 是只有图标的小方钮：悬停铺一层薄底、按下回缩，图标播放自己
// 的悬停动效。label 同时作为提示与无障碍名称；size 是按钮边长，radius 是
// 圆角，图标取边长的一半。方形与圆形按钮都靠这两个数决定。
func IconButton(c *ui.Context, icon *ui.SVG, size, radius float32, label string) ui.Element {
	return IconButtonKeyed(c, "", icon, size, radius, label)
}

// IconButtonKeyed 是带稳定键的 IconButton，供列表里并排出现的同类按钮使用：
// 同一帧内多个按钮共用一个空键会让它们抢同一段动效状态。key 为空时不设键。
func IconButtonKeyed(c *ui.Context, key string, icon *ui.SVG, size, radius float32, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c)
	if key != "" {
		b = b.Key(key)
	}
	b = b.Size(size, size).Radius(radius).Center().
		Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	b.Background(HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
	b.Children(func() {
		AppIcon(c, icon, size*0.5, t.TextMuted, b.Hovered())
	})
	return PressFeedback(b)
}

// NavRow 是带图标的导航行：选中时铺一层强调色染过的磨砂，未选中悬停铺一层
// 薄底。侧栏的对话、项目、技能、设置入口与设置左列都是这一种行。
func NavRow(c *ui.Context, icon *ui.SVG, label string, selected bool) ui.Element {
	return NavRowHover(c, icon, label, selected, 0.38)
}

// NavRowHover 是 NavRow 的可调版本：hover 是未选中时悬停薄层的不透明度，
// 侧栏用淡一些的 0.38，设置左列这类面板内部用 0.6。
func NavRowHover(c *ui.Context, icon *ui.SVG, label string, selected bool, hover float32) ui.Element {
	t := c.Theme()
	row := ui.ButtonBase(c).FillWidth().Height(34).
		Padding(0, 10).Gap(10).Radius(RadiusControl).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Cursor(ui.CursorPointer)
	if selected {
		SelectedPane(row, t)
	} else {
		row.Background(HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(hover)))
	}
	row.Children(func() {
		color, weight := t.TextMuted, 400
		if selected {
			color, weight = t.Text, 500
		}
		AppIcon(c, icon, 16, color, row.Hovered())
		ui.Text(c, label).FontSize(TextBody).FontWeight(weight).TextColor(color).SingleLine()
	})
	return PressFeedback(row)
}

// MenuRow 是弹出菜单里的一行：图标、标题与可选说明，悬停提亮。tint 给图标
// 上色，用于需要突出的一组（例如完全访问权限的琥珀色）；传零值时用次要
// 文字色。detail 为空时只排一行，行高随之变矮。
func MenuRow(c *ui.Context, icon *ui.SVG, title, detail string, tint ui.Color) ui.Element {
	t := c.Theme()
	if tint.A == 0 {
		tint = t.TextMuted
	}
	height := float32(32)
	if detail != "" {
		height = 50
	}
	row := ui.Row(c).FillWidth().MinHeight(height).Padding(8, 10).Gap(8).
		Radius(RadiusControl + 2).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	row.Background(HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.7)))
	row.Children(func() {
		AppIcon(c, icon, 15, tint, row.Hovered())
		if detail == "" {
			ui.Text(c, title).FontSize(TextSmall).FontWeight(500).
				TextColor(t.Text).Grow(1).SingleLine()
			return
		}
		ui.Column(c).Grow(1).Gap(2).Clip().Children(func() {
			ui.Text(c, title).FontSize(TextSmall).FontWeight(500).
				TextColor(t.Text).SingleLine().Ellipsis("…")
			ui.Text(c, detail).FontSize(TextMeta).
				TextColor(t.TextMuted).SingleLine().Ellipsis("…")
		})
	})
	return row
}

// Callout 是带色调底色的提示卡：图标加一段正文，用于空状态、错误说明与
// 连接失败等需要整块读的地方。底色是语义色的一成，细边半透明；调用方可以
// 再挂 Padding 或 Background 覆盖成更宽或更窄的形态。
func Callout(c *ui.Context, tone Tone, icon *ui.SVG, text string) ui.Element {
	t := c.Theme()
	color := ToneColor(t, tone)
	box := ui.Row(c).FillWidth().Padding(10, 12).Gap(8).
		Radius(RadiusCard).AlignItems(ui.Start).
		Border(1, t.Border.Alpha(0.5)).
		Background(color.Alpha(0.10))
	box.Children(func() {
		AppIcon(c, icon, 14, color, false)
		ui.Text(c, text).FontSize(TextSmall).TextColor(color).Grow(1).LineHeight(1.45)
	})
	return box
}

// PopoverStyle 是弹出层外壳共用的外观：投影、磨砂半径与离窗口边缘的间距。
// 面板的宽度、内边距、圆角与锚定位置随内容不同，仍由调用方自己设置。
type PopoverStyle struct {
	Blur       float32 // 磨砂半径
	ShadowY    float32 // 投影的纵向偏移
	ShadowBlur float32 // 投影的模糊半径
	EdgeMargin float32 // 与窗口边缘保持的距离
}

// PopoverPanel 给弹出层面板套上投影、磨砂与贴边边距，并在下方留出与锚点
// 的间隙。它只负责外壳，位置与尺寸由调用方在这一步之前设好。
func PopoverPanel(p ui.Element, t *ui.Theme, s PopoverStyle) ui.Element {
	p.Shadow(0, s.ShadowY, s.ShadowBlur, 0, ui.RGBA(0, 0, 0, 0.4)).
		AttachEdgeMargin(s.EdgeMargin).MarginBottom(8)
	FrostPanel(p, t, s.Blur)
	return p
}

// RollingText 在单行视口里展示一段文字，内容换新时旧行向上移出、新行从
// 下方移入。上一帧的文案存在元素自己的状态里，所以同一位置换文案才播放
// 动画；没有真实窗口或要求减少动态时直接显示终态。
func RollingText(c *ui.Context, key, text string, size float32, color ui.Color) ui.Element {
	box := ui.Box(c.Key(key)).Height(size + 3).Grow(1).Clip()
	prev := ui.Local(box, "rolling-text", func() string { return text })
	last := *prev
	*prev = text
	swap := float32(1)
	if last != text && MotionEnabled {
		swap = box.Keyframes(text, []ui.Keyframe{
			{Value: 0},
			{At: MotionHover * 2, Value: 1, Ease: ui.EaseOut},
		})
	}
	box.Children(func() {
		ui.Text(c, last).FontSize(size).TextColor(color).SingleLine().
			Absolute().Left(0).Top(0).Translate(0, -(size+1)*swap).Opacity(1 - swap)
		ui.Text(c, text).FontSize(size).TextColor(color).SingleLine().
			Absolute().Left(0).Top(0).Translate(0, (size+1)*(1-swap)).Opacity(swap)
	})
	return box
}
