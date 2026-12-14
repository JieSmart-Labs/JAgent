package kit

import "github.com/egoist/mygo/ui"

// 选中与悬停的材质入口。全应用只有两种状态底：指针掠过的「中性灰薄膜」与
// 当前项的「磨砂胶囊」。两者同形（形状都由调用方的 Radius 决定），区别只在
// 质感：薄膜没有高光与描边，胶囊有投影、顶部光泽与内外两圈亮边。守住这条
// 边界，同一行上就不会出现两颗玻璃。
//
// 目标 API 是两个函数：悬停用 HoverFilmTint（见 motion.go），选中用
// SelectedCapsule。HoverWash 档位只服务旧调用点的机械替换，新代码不要用。

// SelectionFilm 是选中行覆在模糊背景上的乳白薄膜。
func SelectionFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(40, 44, 66, 0.45)
	}
	return ui.RGBA(255, 255, 255, 0.30)
}

// SelectionTint 返回选中行叠加强调色的比例。
func SelectionTint(t *ui.Theme) float32 {
	if t.Dark {
		return 0.22
	}
	return 0.20
}

// SelectedPane 把选中行做成磨砂效果：背景在乳白薄膜下模糊，薄膜再染上强调
// 色。
//
// Deprecated: 用 SelectedCapsule。它只铺磨砂与染色，没有投影、顶部光泽与
// 内外亮边，与侧栏那颗会滑动的当前项胶囊（SlidingPane）不是同一种质感；
// 同一界面上混用会读成两种选中态。SelectedCapsule 是同一颗胶囊的静态版，
// 供菜单行、设置左列这类不需要滑动动画的场合使用。
func SelectedPane(el ui.Element, t *ui.Theme) {
	el.Material(FrostMaterial{blur: 16, films: []ui.Color{
		SelectionFilm(t),
		t.Accent.Alpha(SelectionTint(t)),
	}})
}

// SelectedCapsule 把 el 做成一颗静态的当前项胶囊：磨砂底、乳白薄膜与品牌色
// 淡染、柔和投影、顶部向下淡出的光泽、外圈亮边与内侧更淡的一圈高光。
//
// 它与 SlidingPane 画的是同一颗胶囊（同族，共用 paneFilm/paneTint/
// paneEdge 那组配色），区别只在没有滑动形变：SlidingPane 要上一帧的目标外框
// 来插值，用于侧栏列表这种位置会变的场合；SelectedCapsule 直接把当前元素画
// 成胶囊，用于菜单项、设置左列这类位置固定、或每次重建都换一批元素的场合。
//
// 形状取调用方已经设好的 Radius：行式元素先 Radius(RadiusPill(行高)) 得到
// 全圆胶囊，菜单项先 Radius(RadiusRow) 得到圆角矩形。圆角超过短边一半时按
// 短边一半截断。
func SelectedCapsule(el ui.Element, t *ui.Theme) {
	el.Material(capsuleMaterial{t: t})
}

// capsuleMaterial 是 SelectedCapsule 挂上的材质：一次绘制完成整颗胶囊。
type capsuleMaterial struct {
	t *ui.Theme
}

// PaintMaterial 按元素自身的圆角绘制胶囊。它读 Material 收到的 radii，因此
// 同一份材质在胶囊行与圆角菜单行上都成立。
func (m capsuleMaterial) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	paintCapsule(p, box, radii, m.t)
}

// paintCapsule 画一颗静态胶囊，绘制顺序与 paintPane 相同：投影、磨砂、薄膜、
// 光泽、外圈亮边、内圈高光。
func paintCapsule(p *ui.Painter, rect ui.Rect, radii [4]float32, t *ui.Theme) {
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	radii = clampRadii(rect, radii)
	rad := radii[0]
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

// clampRadii 把四个圆角截到短边一半以内：超过一半的圆角在渲染上与全圆等价，
// 但插值与描边的数值会溢出，先截断再画。
func clampRadii(r ui.Rect, radii [4]float32) [4]float32 {
	limit := min(r.W, r.H) / 2
	for i, v := range radii {
		radii[i] = max(0, min(v, limit))
	}
	return radii
}

// 悬停薄层的不透明度档位。旧代码写成 t.SurfaceHover.Alpha(0.28…0.9) 共十余
// 种数值，按「这块底有多大、要压多深」归成四档。分档依据是元素面积与它所在
// 的表面，不是数值本身相邻。
const (
	// HoverWashSubtle 是最淡的一档，给整块大面积的悬停底：44–60 高的设置
	// 整行、列表里占满宽度的整行选项。面积越大同样的浓度看起来越重，所以
	// 压到 0.35。它吸收旧值 0.28、0.30、0.35。
	HoverWashSubtle float32 = 0.35

	// HoverWashRow 是标准行与中等按钮的一档：22–36 高的文字按钮、菜单外围
	// 行、设置里的小按钮。它吸收旧值 0.40、0.42、0.45。
	HoverWashRow float32 = 0.45

	// HoverWashControl 是小图标钮与落在磨砂面上的胶囊：18–28 像素的方钮、
	// 右栏标签、需要从磨砂里浮出来的控件。磨砂吃掉一部分对比，所以比标准
	// 行再深一点。它吸收旧值 0.50、0.55、0.60。
	HoverWashControl float32 = 0.60

	// HoverWashMenu 是弹出菜单里的一行：菜单整体是磨砂面板，行又比普通行
	// 矮，压深一档才看得出指针在哪。它吸收旧值 0.70、0.80。新代码直接用
	// HoverFilmTint，这一档只为旧调用点保留。
	HoverWashMenu float32 = 0.70
)

// 按下态不进档位：它直接铺不透明的 SurfaceHover（旧代码里的 Alpha(0.9) 与
// 裸 SurfaceHover），按下是瞬时状态，颜色不必与悬停连续。
// 静态底色（非悬停）也不进档位，各自保留原来的数值。

// HoverWash 返回元素悬停时的 SurfaceHover 底色：base 透明，悬停过渡到
// SurfaceHover 的 level 浓度，指针离开再淡出。level 取上面四档之一。
//
// 它是给旧调用点做机械替换用的：把
//
//	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.45)))
//
// 换成
//
//	row.Background(kit.HoverWash(row, t, kit.HoverWashRow))
//
// 新代码优先用 HoverFilmTint：那层中性灰薄膜与选中胶囊同族，不掺主题的
// SurfaceHover 色相，在粉玻璃底上读数更稳。
func HoverWash(el ui.Element, t *ui.Theme, level float32) ui.Color {
	return HoverTint(el, ui.Color{}, t.SurfaceHover.Alpha(level))
}

// HoverWashPair 返回元素在 from 与 to 两档之间补间的颜色，用于常态已有一层
// 底色、悬停再加深的控件（右栏标签胶囊、菜单里的「打开」按钮）。key 让它与
// 同元素上的其它补间分开。
func HoverWashPair(el ui.Element, key string, t *ui.Theme, from, to float32) ui.Color {
	return HoverTintKey(el, key, t.SurfaceHover.Alpha(from), t.SurfaceHover.Alpha(to))
}
