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
// 构建，以及桌面要求减少动态时，直接取终态。它只在 UI 线程写入。
var MotionEnabled = true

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

// HoverTintKey 是 HoverTint 的可命名版本。同一个元素需要给多个部件分别
// 做悬停补间时，用不同的 key 避免它们争抢同一段动画状态。
func HoverTintKey(el ui.Element, key string, base, hover ui.Color) ui.Color {
	target := base
	if el.Hovered() {
		target = hover
	}
	if !MotionEnabled {
		return target
	}
	return el.AnimateColor(key, target, ui.Animation{
		Duration:  MotionHover,
		NonMotion: true,
	})
}

// PressFeedback 让按钮按下时缩到 0.96；禁用状态不缩放。
func PressFeedback(el ui.Element) ui.Element {
	if el.IsDisabled() || !MotionEnabled {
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
	if MotionEnabled {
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

// FrostSegmented 是落在磨砂面上的滑动分段控件：分段、指示块与键盘语义都
// 与 SlidingSegmented 一致，轨道换成毛玻璃——侧栏本身是磨砂面，纯色轨道在
// 上面会读成一块贴上去的灰片，套同一层材质才连成一体。
func FrostSegmented(c *ui.Context, key string, selected *int, labels ...string) ui.Element {
	t := c.Theme()
	parts := ui.SegmentedBase(c.Key(key), selected, len(labels))
	track := parts.Track
	if len(labels) == 0 {
		return track
	}
	track.Height(28).Padding(2).Gap(2).Radius(RadiusControl).AlignItems(ui.Stretch)
	FrostSurface(track, t, 20)
	n := float32(len(labels))
	pos := float32(*selected)
	if MotionEnabled {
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
			if i == *selected || seg.Hovered() {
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
