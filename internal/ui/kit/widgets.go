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
func IconButton(c *ui.Context, icon Icon, size, radius float32, label string) ui.Element {
	return IconButtonKeyed(c, "", icon, size, radius, label)
}

// IconButtonKeyed 是带稳定键的 IconButton，供列表里并排出现的同类按钮使用：
// 同一帧内多个按钮共用一个空键会让它们抢同一段动效状态。key 为空时不设键。
func IconButtonKeyed(c *ui.Context, key string, icon Icon, size, radius float32, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c)
	if key != "" {
		b = b.Key(key)
	}
	b = b.Size(size, size).Radius(radius).Center().
		Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	b.Background(HoverWash(b, t, HoverWashControl))
	b.Children(func() {
		AppIcon(c, icon, size*0.5, t.TextMuted, b.Hovered())
	})
	return PressFeedback(b)
}

// NavRow 是带图标的导航行：选中时铺一层强调色染过的磨砂，未选中悬停铺一层
// 薄底。侧栏的对话、项目、技能、设置入口与设置左列都是这一种行。
func NavRow(c *ui.Context, icon Icon, label string, selected bool) ui.Element {
	return NavRowHover(c, icon, label, selected, 0.38)
}

// NavRowHover 是 NavRow 的可调版本：hover 是未选中时悬停薄层的不透明度，
// 侧栏用淡一些的 0.38，设置左列这类面板内部用 0.6。新代码可以直接传
// HoverWashSubtle / HoverWashControl。
//
// 行高 34、圆角 RadiusControl，所以它是圆角矩形行而不是胶囊：选中态用
// SelectedCapsule 在这块圆角矩形上画出与侧栏胶囊同一套质感（投影、光泽、
// 内外亮边），只是形状跟着行高走，不做全圆。
func NavRowHover(c *ui.Context, icon Icon, label string, selected bool, hover float32) ui.Element {
	t := c.Theme()
	row := ui.ButtonBase(c).FillWidth().Height(34).
		Padding(0, 10).Gap(10).Radius(RadiusControl).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Cursor(ui.CursorPointer)
	if selected {
		SelectedCapsule(row, t)
	} else {
		row.Background(HoverWash(row, t, hover))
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
//
// 它是 MenuRowStyled 的简写形态，只覆盖「图标 + 标题 + 可选说明」。需要
// 选中态、禁用态、右侧勾选或快捷键提示、危险色时用 MenuRowStyled。
//
// 它的悬停底保留迁移前的密度（HoverWashMenu），因为项目下拉已经用它渲染；
// MenuRowStyled 的默认悬停是更淡的中性灰薄膜。两者并存到调用点全部换成
// MenuRowStyled 为止。
func MenuRow(c *ui.Context, icon Icon, title, detail string, tint ui.Color) ui.Element {
	t := c.Theme()
	return MenuRowStyled(c, MenuRowStyle{
		Icon:   icon,
		Title:  title,
		Detail: detail,
		Tint:   tint,
		Hover:  t.SurfaceHover.Alpha(HoverWashMenu),
	})
}

// MenuRowStyle 是弹出菜单一行的完整形态。除 Icon 外都可留零值：
//
//   - Detail 非空时行高 50、说明占第二行；为空时行高 32。
//   - Height/Radius 为零时取上述默认行高与 RadiusRow。
//   - Selected 用 SelectedCapsule（磨砂胶囊），与侧栏当前项同一质感。
//   - Danger 让标题与说明转警告色，用于删除这类不可逆操作。
//   - Disabled 让整行降到次要色并停掉悬停反馈。
//   - Trailing 在右端画一颗图标（通常是 IconCheck），TrailingText 在右端写
//     一段次要文字，用于快捷键提示（如 "⌘K"）；两者可同时给。
//   - Tint 只染图标；TitleTint/DetailTint 可单独覆盖文字色（完全访问这类
//     整行同色的场合）。
//   - Hover 为零时走 HoverFilmTint 的中性灰薄膜；非零时悬停染这个颜色
//     （完全访问的琥珀底）。
//   - AlignTop 把图标与文字顶部对齐，用于两行说明的行。
//   - Key 给行一个稳定键，列表里同类行并排时必须给，否则它们争同一段悬停
//     补间状态。
type MenuRowStyle struct {
	Key          string
	Icon         Icon
	Title        string
	Detail       string
	Tint         ui.Color
	TitleTint    ui.Color
	DetailTint   ui.Color
	Trailing     Icon
	TrailingText string
	Danger       bool
	Disabled     bool
	Selected     bool
	AlignTop     bool
	Height       float32
	Radius       float32
	Hover        ui.Color
}

// MenuRowStyled 按 s 画一行菜单项，返回的元素由调用方读 Clicked。
func MenuRowStyled(c *ui.Context, s MenuRowStyle) ui.Element {
	t := c.Theme()
	iconTint := s.Tint
	if iconTint.A == 0 {
		iconTint = t.TextMuted
	}
	titleColor := s.TitleTint
	if titleColor.A == 0 {
		titleColor = t.Text
	}
	detailColor := s.DetailTint
	if detailColor.A == 0 {
		detailColor = t.TextMuted
	}
	switch {
	case s.Disabled:
		iconTint = iconTint.Alpha(0.45)
		titleColor = titleColor.Alpha(0.45)
		detailColor = detailColor.Alpha(0.45)
	case s.Danger:
		iconTint = t.Danger
		titleColor = t.Danger
		detailColor = t.Danger.Alpha(0.8)
	}
	height := s.Height
	if height == 0 {
		height = 32
		if s.Detail != "" {
			height = 50
		}
	}
	radius := s.Radius
	if radius == 0 {
		radius = RadiusRow
	}
	align := ui.Center
	if s.AlignTop {
		align = ui.Start
	}
	row := ui.Row(c)
	if s.Key != "" {
		row = row.Key(s.Key)
	}
	row = row.FillWidth().MinHeight(height).Padding(8, 10).Gap(8).
		Radius(radius).AlignItems(align).Cursor(ui.CursorPointer).Disabled(s.Disabled)
	switch {
	case s.Selected:
		SelectedCapsule(row, t)
	case s.Hover.A > 0 && !s.Disabled:
		row.Background(HoverTint(row, ui.Color{}, s.Hover))
	case !s.Disabled:
		row.Background(HoverFilmTint(row, t, ui.Color{}))
	}
	hovered := row.Hovered() && !s.Disabled
	row.Children(func() {
		icon := AppIcon(c, s.Icon, 15, iconTint, hovered)
		if s.AlignTop {
			icon.MarginTop(2)
		}
		if s.Detail == "" {
			ui.Text(c, s.Title).FontSize(TextSmall).FontWeight(500).
				TextColor(titleColor).Grow(1).SingleLine()
		} else {
			ui.Column(c).Grow(1).Gap(2).Clip().Children(func() {
				ui.Text(c, s.Title).FontSize(TextSmall).FontWeight(500).
					TextColor(titleColor).SingleLine().Ellipsis("…")
				ui.Text(c, s.Detail).FontSize(TextMeta).
					TextColor(detailColor).SingleLine().Ellipsis("…")
			})
		}
		if s.Trailing != nil {
			mark := AppIcon(c, s.Trailing, 11, iconTint, hovered).Shrink(0)
			if s.AlignTop {
				mark.MarginTop(2)
			}
		}
		if s.TrailingText != "" {
			ui.Text(c, s.TrailingText).FontSize(TextMeta).
				TextColor(detailColor).Shrink(0).SingleLine()
		}
	})
	return row
}

// Callout 是带色调底色的提示卡：图标加一段正文，用于空状态、错误说明与
// 连接失败等需要整块读的地方。底色是语义色的一成，细边半透明；调用方可以
// 再挂 Padding 或 Background 覆盖成更宽或更窄的形态。
func Callout(c *ui.Context, tone Tone, icon Icon, text string) ui.Element {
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

// PopoverStyle 是弹出层外壳共用的外观。除这些之外，面板的宽度、内边距与
// 锚定位置仍由调用方在调用前设好——它们随内容差异太大，收进结构体反而要
// 每个调用点填一堆零值。
//
// 全仓有六种弹出层（项目菜单、补全面板、上下文卡片、活动面板、加号/权限/
// 模型菜单、指针提示），原先各自手拼外壳，圆角写 24/20/18/16/14 五种。
// 它们归两级，不是一刀切：
//
//   - 一级浮层（输入卡各菜单、补全面板）：RadiusOverlay(24)。它们贴着输入
//     卡弹出，是同一个视觉族里最大的容器，圆角小了会跟输入卡脱节。
//   - 二级浮层（上下文卡片、活动面板，以及指针悬停的提示卡）：RadiusCard
//     (16) 或 RadiusBubble(14)。它们从属于某个小控件，比一级浮层小一圈，
//     圆角随之收小，视觉上才读成「从那个按钮上长出来的」。
//
// 所以 Radius 不给默认值：分级由调用方按上面的规则显式指定，避免所有浮层
// 被默认值抹平成同一档。
type PopoverStyle struct {
	Blur       float32 // 磨砂半径
	EdgeMargin float32 // 与窗口边缘保持的距离
	Radius     float32 // 面板圆角，按上面的一级/二级分级取 RadiusOverlay 或 RadiusCard/RadiusBubble
	Width      float32 // 定宽；零值时保持调用方已设的宽度
	MaxHeight  float32 // 最大高度；零值不限制
	Key        string  // 面板的稳定键；空值用调用方已设的键
	// Animate 打开入场动画：MotionEnter 淡入并轻微缩放。关闭时不动画，
	// 与迁移前的手拼外壳一致。
	Animate bool
	// EnterFrom 是入场位移的方向，只在 Animate 为真时生效：从锚点下方弹出
	// 填 -4，上方弹出填 4。零值表示只淡入不位移。
	EnterFrom float32
}

// PopoverPanel 给弹出层面板套上投影、磨砂、圆角与贴边边距，并在下方留出与
// 锚点的间隙。它只负责外壳，锚定位置由调用方在这一步之前设好。
//
// 入场动画按 Animate 开关：打开时与全仓其它浮层同一套（MotionEnter），
// 关时保持迁移前的静态出现。MotionEnter 交给 MyGo 的 Transition，桌面要求
// 减少动态时框架自己折成瞬时。
func PopoverPanel(p ui.Element, t *ui.Theme, s PopoverStyle) ui.Element {
	p = p.AttachEdgeMargin(s.EdgeMargin).MarginBottom(8)
	if s.Key != "" {
		p = p.Key(s.Key)
	}
	if s.Width > 0 {
		p = p.Width(s.Width)
	}
	if s.MaxHeight > 0 {
		p = p.MaxHeight(s.MaxHeight)
	}
	if s.Radius > 0 {
		p = p.Radius(s.Radius)
	}
	if s.Animate {
		enter := ui.Motion{Opacity: 0, Scale: 0.96, Y: s.EnterFrom}
		p = p.Transition(ui.ElementTransition{
			Duration: MotionEnter,
			Enter:    &enter,
		})
	}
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
	if last != text && MotionOn() {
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
