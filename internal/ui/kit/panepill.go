package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// 当前项胶囊：侧栏选项卡与会话列表都用同一块浮动的磨砂胶囊表示「当前项」。
// 切换时胶囊滑向新位置，朝移动方向的前沿用短弹簧先到、后沿用长弹簧跟上，两
// 条边拉开的距离就是途中被拉长的长度；另一维按拉长量收窄，停稳后一起弹性
// 归位。

// PaneAxis 是胶囊滑动的主轴，决定拉长与收窄各作用在哪一维上。
type PaneAxis int

const (
	// PaneHorizontal 是左右滑动：拉长作用在宽度上，收窄作用在高度上。
	PaneHorizontal PaneAxis = iota
	// PaneVertical 是上下滑动：拉长作用在高度上，收窄作用在宽度上。
	PaneVertical
)

// 形变参数：前沿短而弹、后沿长而缓，两者的速度差就是拉长的来源。
var (
	paneLeadSpring  = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0.22}}
	paneTrailSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 480 * time.Millisecond, Bounce: 0.14}}
)

const (
	paneSqueezeRatio = 0.5  // 收窄量占拉长量的比例
	paneMinShortSide = 0.55 // 收窄后短边至少保留的比例
	paneMinLength    = 2    // 目标外框退化时长度至少留两像素
	paneBlur         = 10   // 磨砂半径
)

// PaneRect 是胶囊的目标外框，坐标相对它所在的那个元素。
type PaneRect struct {
	X, Y, W, H float32
}

// paneMove 是胶囊滑动的上一帧状态：上一次的目标中心与移动方向。方向在目标
// 不变的那几帧里必须保持，否则两条边会互换弹簧，胶囊中途抖一下。
type paneMove struct {
	target float32
	dir    float32
}

// SlidingPane 在 host 的绘制回调里画一块当前项胶囊：先于 host 的子元素画出，
// 所以胶囊在外框之下、文字之上。target 是胶囊在 host 本地坐标里的外框，零
// 值时不画。host 必须已经设好 Key，滑动状态都记在它自己的状态里。
func SlidingPane(c *ui.Context, host ui.Element, key string, axis PaneAxis, target PaneRect) ui.Element {
	if target.W <= 0 || target.H <= 0 {
		return host
	}
	t := c.Theme()
	loTarget, hiTarget := paneEdges(axis, target)
	loTarget = min(loTarget, hiTarget-paneMinLength)
	mid := (loTarget + hiTarget) / 2

	move := ui.Local(host, key+"/move", func() paneMove {
		return paneMove{target: mid}
	})
	prev := *move
	lo, hi, dir := loTarget, hiTarget, prev.dir
	if MotionEnabled {
		// 目标换了才重定方向；目标不变时沿用上一次的方向，两条边才不会在
		// 途中互换弹簧、把胶囊抖一下。
		if mid != prev.target {
			switch {
			case mid > prev.target:
				dir = 1
			case mid < prev.target:
				dir = -1
			}
		}
		loSpring, hiSpring := paneTrailSpring, paneLeadSpring
		if dir < 0 {
			// 往负方向走时反过来：lo 在前用短弹簧，hi 在后面跟。
			loSpring, hiSpring = paneLeadSpring, paneTrailSpring
		}
		lo = host.AnimateTo(key+"/lo", loTarget, loSpring)
		hi = host.AnimateTo(key+"/hi", hiTarget, hiSpring)
	}
	*move = paneMove{target: mid, dir: dir}

	shape := paneShape(axis, target, lo, hi)
	host.Draw(func(p *ui.Painter, r ui.Rect) {
		paintPane(p, ui.Rect{X: r.X + shape.X, Y: r.Y + shape.Y, W: shape.W, H: shape.H}, t)
	})
	return host
}

// PaneUnder 是 SlidingPane 的竖向用法：把选中行的外框换算到 host 的本地坐标
// 再画胶囊。row 为零值表示没有选中项（当前会话不在可见的分组里），直接返回
// host。
//
// 行外框取自上一帧布局，所以列表刚出现的那一帧拿不到：host 自己也没布局过
// 时先请求下一帧。host 已布局、行却没有外框，说明确实没有要贴的行，不再补
// 帧，免得列表换内容时把补帧变成常驻重绘。
func PaneUnder(c *ui.Context, host ui.Element, key string, row ui.Element) ui.Element {
	r := row.LayoutBounds()
	h := host.LayoutBounds()
	if h.W <= 0 || h.H <= 0 {
		c.Invalidate()
		return host
	}
	if r.W <= 0 || r.H <= 0 {
		return host
	}
	// 胶囊与目标行同框：内缩会让它的圆角半径与悬停薄膜差半个像素，同一行
	// 上出现两种轮廓。
	return SlidingPane(c, host, key, PaneVertical, PaneRect{
		X: r.X - h.X,
		Y: r.Y - h.Y,
		W: r.W,
		H: r.H,
	})
}

// paneEdges 返回目标外框沿主轴的两个边位置。
func paneEdges(axis PaneAxis, target PaneRect) (lo, hi float32) {
	if axis == PaneHorizontal {
		return target.X, target.X + target.W
	}
	return target.Y, target.Y + target.H
}

// paneShape 按动画中的前后沿算出这一帧的胶囊外框：长度就是两条边之差，比目
// 标长出来的那部分同时作用在另一维上做收窄，读起来才像被拉长的水滴而不是整
// 块放大。圆角按短边取全圆，与未选中行的悬停薄膜同一形状。
func paneShape(axis PaneAxis, target PaneRect, lo, hi float32) PaneRect {
	length := max(hi-lo, 0)
	var longer float32
	if axis == PaneHorizontal {
		longer = max(length-target.W, 0)
	} else {
		longer = max(length-target.H, 0)
	}
	squeeze := longer * paneSqueezeRatio
	if axis == PaneHorizontal {
		h := max(target.H-squeeze, target.H*paneMinShortSide)
		return PaneRect{X: lo, Y: target.Y + (target.H-h)/2, W: length, H: h}
	}
	w := max(target.W-squeeze, target.W*paneMinShortSide)
	return PaneRect{X: target.X + (target.W-w)/2, Y: lo, W: w, H: length}
}

// paintPane 画胶囊：柔和投影、磨砂底、乳白薄膜与一层品牌色淡染，顶部一道
// 向下淡出的光泽，外圈亮白细边，内侧再收一圈更淡的高光。
func paintPane(p *ui.Painter, rect ui.Rect, t *ui.Theme) {
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	rad := min(rect.W, rect.H) / 2
	radii := [4]float32{rad, rad, rad, rad}
	p.Shadow(rect, rad, 0, 2, 9, 0, ui.RGBA(0, 0, 0, paneShadowAlpha(t)))
	FrostMaterial{blur: paneBlur, films: []ui.Color{
		paneFilm(t),
		t.Accent.Alpha(paneTint(t)),
	}}.PaintMaterial(p, rect, radii)
	p.Clip(rect, rad, func() {
		p.FillGradient(rect, ui.LinearGradient{
			From:  ui.RGBA(255, 255, 255, paneGlossAlpha(t)),
			To:    ui.RGBA(255, 255, 255, 0.02),
			Angle: 180,
		}, rad)
	})
	p.Stroke(rect, paneEdge(t), rad, 1)
	inner := ui.Rect{X: rect.X + 1, Y: rect.Y + 1, W: rect.W - 2, H: rect.H - 2}
	if inner.W > 4 && inner.H > 4 {
		p.Stroke(inner, paneInnerEdge(t), max(rad-1, 0), 1)
	}
}

// paneFilm 是胶囊自己的乳白膜：比侧栏的薄膜浓一点，才能从同样的磨砂面上
// 浮出来。
func paneFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.11)
	}
	return ui.RGBA(255, 255, 255, 0.34)
}

// paneTint 是胶囊叠的品牌色比例：够看出是当前项，又不至于把磨砂读成色块。
func paneTint(t *ui.Theme) float32 {
	if t.Dark {
		return 0.18
	}
	return 0.10
}

// paneShadowAlpha 是胶囊投影的不透明度：浅色底上要立得住，深色底上反而更
// 淡，否则会被磨砂读成一道黑边。
func paneShadowAlpha(t *ui.Theme) float32 {
	if t.Dark {
		return 0.22
	}
	return 0.10
}

// paneGlossAlpha 是顶部光泽起点的白色不透明度。
func paneGlossAlpha(t *ui.Theme) float32 {
	if t.Dark {
		return 0.10
	}
	return 0.30
}

// paneEdge 是外圈亮边。
func paneEdge(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.28)
	}
	return ui.RGBA(255, 255, 255, 0.78)
}

// paneInnerEdge 是内圈高光，比外圈淡一档。
func paneInnerEdge(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.07)
	}
	return ui.RGBA(255, 255, 255, 0.45)
}
