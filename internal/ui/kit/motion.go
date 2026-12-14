package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// 全应用共用的动效参数：数值来自设计稿，悬停用颜色过渡，按压缩到 0.96，
// 面板进出短而轻。所有数值都交给 MyGo 的 Animate/AnimateColor，桌面要求
// 减少动态时会自动降级。
const (
	MotionHover = 140 * time.Millisecond
	MotionPress = 150 * time.Millisecond
	MotionEnter = 220 * time.Millisecond
	MotionExit  = 140 * time.Millisecond
	MotionTab   = 200 * time.Millisecond
	MotionThumb = 220 * time.Millisecond
	MotionTheme = 260 * time.Millisecond
)

// MotionEnabled 是当前帧是否给自定义动效放行：没有真实窗口的测试与截图
// 构建，以及桌面要求减少动态时，直接取终态。
//
// 它是进程级的可写变量，全仓只有一个写入点：root.View 每帧开头按
// 「有窗口且未要求减少动态」赋值。所有读取都发生在同一帧的视图构建里，也在
// UI 线程上，因此读写之间没有并发。测试不得写它——并行测试会互相看到对方的
// 值；需要测终态时用 ui.TesterOptions{Preferences: ui.Preferences{
// ReduceMotion: true}}，让框架自己走无动效分支。
//
// 直接读它不如读 MotionOn：那个函数是将来把后备存储换成 atomic 的唯一改动
// 点（见它的注释）。
var MotionEnabled = true

// MotionOn 报告当前帧是否放行动效。kit 内部一律走它，不直接读 MotionEnabled：
// 这样后备存储从普通 bool 换成 atomic.Bool 时，只改这一个函数与
// SetMotionOn，其余调用点不动。
func MotionOn() bool {
	return MotionEnabled
}

// SetMotionOn 设置当前帧是否放行动效，语义与直接给 MotionEnabled 赋值相同。
//
// 它存在的目的是替代外部直接赋值：root.View 现在写的是
// kit.MotionEnabled = ...，改成 kit.SetMotionOn(...) 之后，后备存储就能在
// 不动任何调用点的前提下换成 atomic.Bool（并发写安全）。在那一步之前，它
// 与直接赋值完全等价，仍然只在 UI 线程调用。
func SetMotionOn(on bool) {
	MotionEnabled = on
}

// MotionDuration 在没有真实窗口（测试、截图构建）时返回负值，让
// Transition 直接显示终态，测试与截图不必等待动画。hasWindow 由窗口层
// 传入，kit 不持有应用状态。
func MotionDuration(hasWindow bool, d time.Duration) time.Duration {
	if !hasWindow {
		return -1
	}
	return d
}

// HoverTint 返回元素在基础色与悬停色之间平滑过渡后的颜色。base 可以是
// 透明；同一个元素每次用同一个 key，颜色会在状态切换时补间而不是跳变。
func HoverTint(el ui.Element, base, hover ui.Color) ui.Color {
	return HoverTintKey(el, "hover-tint", base, hover)
}

// HoverFilm 是磨砂面上的悬停底色：一层半透明的中性浅灰，只在指针掠过的行
// 上压出一点灰度。它刻意不带描边与高光——介质的轮廓与光泽属于当前项那颗胶
// 囊，悬停只是「这里有反应」，两者叠在一起会读成两颗玻璃。
//
// 用中性灰而不是白：粉玻璃底上提白只会更亮，分不出层次；压一点灰才看得出
// 是一块独立的底。
func HoverFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.07)
	}
	return ui.RGBA(120, 116, 126, 0.10)
}

// HoverFilmTint 是 HoverFilm 的补间版本：base 可以是透明，悬停时过渡到这层
// 薄膜，指针离开再淡出。
func HoverFilmTint(el ui.Element, t *ui.Theme, base ui.Color) ui.Color {
	return HoverTint(el, base, HoverFilm(t))
}

// HoverTintKey 是 HoverTint 的可命名版本。同一个元素需要给多个部件分别
// 做悬停补间时，用不同的 key 避免它们争抢同一段动画状态。
func HoverTintKey(el ui.Element, key string, base, hover ui.Color) ui.Color {
	target := base
	if el.Hovered() {
		target = hover
	}
	if !MotionOn() {
		return target
	}
	return el.AnimateColor(key, target, ui.Animation{
		Duration:  MotionHover,
		NonMotion: true,
	})
}

// PressFeedback 让按钮按下时缩到 0.96；禁用状态不缩放。
func PressFeedback(el ui.Element) ui.Element {
	if el.IsDisabled() || !MotionOn() {
		return el
	}
	target := float32(1)
	if el.Pressed() {
		target = 0.96
	}
	scale := el.Animate("press-scale", target, MotionPress)
	if scale < 0.999 {
		el.Scale(scale, scale)
	}
	return el
}

// SlidingSegmented 是带滑动指示块的分段控件：选中项写到 *selected，
// Changed 报告换了一项。指示块用 Animate 在分段之间滑动，分段本身使用
// SegmentedBase 的键盘与读屏语义。
func SlidingSegmented(c *ui.Context, key string, selected *int, labels ...string) ui.Element {
	t := c.Theme()
	parts := ui.SegmentedBase(c.Key(key), selected, len(labels))
	track := parts.Track
	if len(labels) == 0 {
		return track
	}
	track.Height(28).Padding(2).Gap(2).Radius(RadiusControl).AlignItems(ui.Stretch).
		Background(t.Surface.Alpha(0.35)).Border(1, t.Border.Alpha(0.7))
	n := float32(len(labels))
	pos := float32(*selected)
	if MotionOn() {
		pos = track.Animate("seg-thumb", pos, MotionThumb)
	}
	track.Draw(func(p *ui.Painter, r ui.Rect) {
		const gap = float32(2)
		w := (r.W - 4 - gap*(n-1)) / n
		x := r.X + 2 + pos*(w+gap)
		p.Fill(ui.Rect{X: x, Y: r.Y + 2, W: w, H: r.H - 4}, t.SurfacePressed, RadiusChip+1)
	})
	// 分段必须在 track 的构建上下文里创建，才会成为它的子元素。
	track.Children(func() {
		for i, label := range labels {
			seg := parts.Segment(i)
			seg.Grow(1).Height(24).Radius(RadiusChip + 1).Center().Cursor(ui.CursorPointer)
			color := t.TextMuted
			if i == *selected {
				color = t.Text
			} else if seg.Hovered() {
				color = t.Text
			}
			label := label
			seg.Children(func() {
				ui.Text(c, label).FontSize(TextSmall).FontWeight(500).
					TextColor(color).SingleLine()
			})
		}
	})
	return track
}

// EaseOutCubic 是主题场景交叉淡化使用的缓动，与 MyGo 的 EaseOut 一致。
func EaseOutCubic(t float32) float32 {
	u := 1 - t
	return 1 - u*u*u
}
