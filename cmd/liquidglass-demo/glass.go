package main

import (
	"time"

	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// 本文件封装演示用的液态玻璃材质与动效，集中处理「Apple Liquid Glass」与
// 「JAgent 当前磨砂」两套体系之间的切换。

// glassSpec 按当前通透度档位构造 glass.Glass 材质。
func (s *demoState) glassSpec(tint ui.Color, interactive bool) glass.Glass {
	g := glass.Glass{
		Tint:        tint,
		Interactive: interactive,
	}
	switch s.clarity {
	case clarityRegular:
		g.Style = glass.Regular
		g.Clarity = 0
	case clarityBalanced:
		g.Style = glass.Regular
		g.Clarity = 0.55
	case clarityClear:
		g.Style = glass.Clear
		g.Clarity = 0.85
	}
	return g
}

// applySurface 给大型浮岛面板（侧栏、右侧栏、输入卡、终端）套用材质：
// Liquid Glass 模式使用纯透镜折射与方向性高光刃边（不叠加阴影与白描边）；
// Frost 模式还原 JAgent 当前的磨砂薄膜、1px 亮边与浮层投影。
func applySurface(el ui.Element, s *demoState, t *ui.Theme, blur float32, tint ui.Color) ui.Element {
	if s.mode == modeLiquid {
		return el.Material(s.glassSpec(tint, false))
	}
	el = kit.FloatShadow(el, t)
	if tint.A > 0 {
		return el.Material(kit.FrostTinted(t, blur, tint)).Border(1, kit.FrostEdge(t))
	}
	return kit.FrostSurface(el, t, blur)
}

// applyDialog 给弹层和设置框套用材质。Liquid Glass 下保持较高可读性的 Regular
// 材质；Frost 下复用 kit.FrostDialog。
func applyDialog(el ui.Element, s *demoState, t *ui.Theme) ui.Element {
	if s.mode == modeLiquid {
		g := glass.Glass{Style: glass.Regular, Clarity: 0.25}
		if s.clarity == clarityClear {
			g.Clarity = 0.5
		}
		return el.Material(g)
	}
	return kit.FrostDialog(el, t, 30)
}

// applyPillButton 给独立可点胶囊按钮套用材质。Liquid Glass 下启用 Interactive，
// 按下时像 AppKit 液态玻璃控件一样轻微向外膨大。
func applyPillButton(el ui.Element, s *demoState, t *ui.Theme, tint ui.Color) ui.Element {
	if s.mode == modeLiquid {
		return el.Material(s.glassSpec(tint, true))
	}
	if tint.A > 0 {
		return el.Material(kit.FrostTinted(t, 20, tint)).Border(1, kit.FrostEdge(t))
	}
	return kit.FrostSurface(el, t, 20)
}

// liquidLensMove 记录滑动透镜上一帧的位置与方向，避免中途互换弹簧导致抖动。
type liquidLensMove struct {
	target float32
	dir    float32
}

var (
	lensLeadSpring  = ui.Animation{Spring: ui.SpringOptions{Duration: 290 * time.Millisecond, Bounce: 0.24}}
	lensTrailSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 460 * time.Millisecond, Bounce: 0.14}}
)

// paintSlidingLens 在 host 的背景绘制回调中画一块会随选中项弹性滑行的胶囊。
// Liquid Glass 模式下用 glass.Paint 画出带曲率折射的水滴透镜；Frost 模式下
// 回退到 kit.SlidingPane。
func paintSlidingLens(c *ui.Context, host ui.Element, key string, axis kit.PaneAxis, target kit.PaneRect, s *demoState) ui.Element {
	if s.mode == modeFrost {
		return kit.SlidingPane(c, host, key, axis, target)
	}
	if target.W <= 0 || target.H <= 0 {
		return host
	}
	t := c.Theme()
	var loTarget, hiTarget float32
	if axis == kit.PaneHorizontal {
		loTarget, hiTarget = target.X, target.X+target.W
	} else {
		loTarget, hiTarget = target.Y, target.Y+target.H
	}
	loTarget = min(loTarget, hiTarget-2)
	mid := (loTarget + hiTarget) / 2

	move := ui.Local(host, key+"/move", func() liquidLensMove {
		return liquidLensMove{target: mid}
	})
	prev := *move
	lo, hi, dir := loTarget, hiTarget, prev.dir
	if kit.MotionEnabled {
		if mid != prev.target {
			if mid > prev.target {
				dir = 1
			} else {
				dir = -1
			}
		}
		loSpring, hiSpring := lensTrailSpring, lensLeadSpring
		if dir < 0 {
			loSpring, hiSpring = lensLeadSpring, lensTrailSpring
		}
		lo = host.AnimateTo(key+"/lo", loTarget, loSpring)
		hi = host.AnimateTo(key+"/hi", hiTarget, hiSpring)
	}
	*move = liquidLensMove{target: mid, dir: dir}

	length := max(hi-lo, 0)
	var longer float32
	if axis == kit.PaneHorizontal {
		longer = max(length-target.W, 0)
	} else {
		longer = max(length-target.H, 0)
	}
	squeeze := longer * 0.48
	var shape kit.PaneRect
	if axis == kit.PaneHorizontal {
		h := max(target.H-squeeze, target.H*0.58)
		shape = kit.PaneRect{X: lo, Y: target.Y + (target.H-h)/2, W: length, H: h}
	} else {
		w := max(target.W-squeeze, target.W*0.58)
		shape = kit.PaneRect{X: target.X + (target.W-w)/2, Y: lo, W: w, H: length}
	}

	tint := t.Accent.Alpha(0.16)
	if t.Dark {
		tint = t.Accent.Alpha(0.24)
	}
	g := glass.Glass{
		Style:   glass.Clear,
		Tint:    tint,
		Clarity: 0.75,
	}
	host.Draw(func(p *ui.Painter, r ui.Rect) {
		rect := ui.Rect{X: r.X + shape.X, Y: r.Y + shape.Y, W: shape.W, H: shape.H}
		if rect.W <= 0 || rect.H <= 0 {
			return
		}
		rad := min(rect.W, rect.H) / 2
		glass.Paint(p, rect, rad, g)
	})
	return host
}

// paintSlidingLensUnder 是竖向会话列表的辅助函数，把选中行的位置映射到 host 本地坐标。
func paintSlidingLensUnder(c *ui.Context, host ui.Element, key string, row ui.Element, s *demoState) ui.Element {
	if s.mode == modeFrost {
		return kit.PaneUnder(c, host, key, row)
	}
	r := row.LayoutBounds()
	h := host.LayoutBounds()
	if h.W <= 0 || h.H <= 0 {
		c.Invalidate()
		return host
	}
	if r.W <= 0 || r.H <= 0 {
		return host
	}
	return paintSlidingLens(c, host, key, kit.PaneVertical, kit.PaneRect{
		X: r.X - h.X,
		Y: r.Y - h.Y,
		W: r.W,
		H: r.H,
	}, s)
}

// demoSegmented 画出胶囊分段控件（如「聊天 / 项目」）：轨道在液态玻璃里是一条极淡凹槽，
// 选中项由带折射的水滴透镜承载。
func demoSegmented(c *ui.Context, key string, selected *int, s *demoState, labels ...string) ui.Element {
	t := c.Theme()
	parts := ui.SegmentedBase(c.Key(key), selected, len(labels))
	track := parts.Track
	if len(labels) == 0 {
		return track
	}
	const h = float32(30)
	const pad = float32(2)
	const gap = float32(2)
	track.Height(h).Padding(pad).Gap(gap).Radius(h / 2).AlignItems(ui.Stretch)
	if t.Dark {
		track.Background(ui.RGBA(255, 255, 255, 0.06))
	} else {
		track.Background(ui.RGBA(0, 0, 0, 0.05))
	}
	if box := track.LayoutBounds(); box.W > 0 && box.H > 0 {
		n := float32(len(labels))
		w := (box.W - 2*pad - gap*(n-1)) / n
		track = paintSlidingLens(c, track, key+"/lens", kit.PaneHorizontal, kit.PaneRect{
			X: pad + float32(*selected)*(w+gap),
			Y: pad,
			W: w,
			H: box.H - 2*pad,
		}, s)
	} else {
		c.Invalidate()
	}
	track.Children(func() {
		segH := h - 2*pad
		for i, label := range labels {
			seg := parts.Segment(i)
			seg.Grow(1).Height(segH).Padding(0, 8).Radius(segH / 2).Center().Cursor(ui.CursorPointer)
			if i != *selected {
				seg.Background(kit.HoverFilmTint(seg, t, ui.Color{}))
			}
			color := t.TextMuted
			if i == *selected || seg.Hovered() {
				color = t.Text
			}
			label := label
			seg.Children(func() {
				ui.Text(c, label).FontSize(kit.TextSmall).FontWeight(500).TextColor(color).SingleLine()
			})
		}
	})
	return track
}

// glassCapsuleContainer 把一组紧密相关的控件放进同一颗完整的液态玻璃长胶囊里
// （直边胶囊容器，不产生静态水滴粘连），还原 macOS 26 工具栏分组胶囊的质感。
func glassCapsuleContainer(c *ui.Context, s *demoState, h float32, build func()) {
	t := c.Theme()
	row := ui.Row(c).Height(h).Padding(3).Gap(2).Radius(h / 2).AlignItems(ui.Center)
	if s.mode == modeLiquid {
		row.Material(s.glassSpec(ui.Color{}, false))
	} else {
		kit.FrostSurface(row, t, 20)
	}
	row.Children(build)
}

// independentGlassRow 横向排列多颗彼此独立的液态玻璃胶囊（干净留白，不粘连）。
func independentGlassRow(c *ui.Context, s *demoState, gap float32, build func(pill func(ui.Element, float32, ui.Color) ui.Element)) {
	t := c.Theme()
	ui.Row(c).Gap(gap).AlignItems(ui.Center).Children(func() {
		build(func(e ui.Element, radius float32, tint ui.Color) ui.Element {
			e.Radius(radius)
			return applyPillButton(e, s, t, tint)
		})
	})
}
