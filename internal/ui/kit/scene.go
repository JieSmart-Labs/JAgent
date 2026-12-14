package kit

import "github.com/egoist/mygo/ui"

// meshFocus 是弥散底色里的一团焦点：颜色、核心处的不透明度、圆心按窗口
// 宽高的比例位置，以及半径按短边 s 的倍数。半径在到达之前淡出到透明，因此
// 焦点不会留下圆形边界。
type meshFocus struct {
	color  ui.Color
	alpha  float32
	cx, cy float32
	reach  float32
}

// meshFalloff 是三团焦点共用的衰减曲线：at 是半径内的位置，keep 是该处
// 保留的不透明度比例（乘在 meshFocus.alpha 上）。曲线在 1 处归零，焦点
// 因此不会在半径上留下可见的边缘；前段收得慢、后段收得快，混合区才够宽。
var meshFalloff = [...]struct {
	at, keep float32
}{
	{0, 1},
	{0.34, 0.72},
	{0.64, 0.40},
	{0.86, 0.14},
	{1, 0},
}

// SceneColors 描述页面背景：底色、玻璃透出的色域、巨大的失焦圆盘和三个
// 气泡。浅色组是粉色壁纸；深色组是同一场景的夜景，两种外观共用一套构图。
//
// 底色不是两端色标的方向渐变，而是实色铺底再叠三团大半径焦点：三团颜色
// 取自相邻的品牌色系（玫瑰粉 / 冰青 / 淡紫），彼此大面积重叠，页面上任何
// 一点都是几团颜色混合的结果，看不出从哪到哪的轴，也没有色带边界。
type SceneColors struct {
	base ui.Color
	mesh [3]meshFocus
	// fieldGain 是色场光雾的不透明度增益。色场画在弥散底色之上，原值最高
	// 到 1.0，会把三团焦点盖成一块纯色；亮色用它给底色留出对比空间，暗色
	// 取 1 保持夜景原有的层次。
	fieldGain float32

	hot, midPink, violet, paleTopRight ui.Color
	lavender, cyan, cyanEdge, cream    ui.Color
	warmLeft, bottomPale, mist         ui.Color
	bottomWarm                         ui.Color

	discVeil, discRim, haloWarm ui.Color
	veil                        ui.Color

	s1Body, s1Sheen, s1RimLight, s1RimShade ui.Color
	s2Body, s2Warm, s2RimTop, s2RimBottom   ui.Color
	s2RimShade, s2Glow                      ui.Color
	s3Body, s3Rim, s3Sheen, s3Glow          ui.Color
}

// SceneLight 是亮色外观下的场景配色。
var SceneLight = SceneColors{
	// 实色底接近白粉，焦点在它上面全额叠加、不被色场稀释；底色本身不参与
	// 构图，只保证焦点没覆盖到的地方也是同一色系。
	base:      ui.Hex("#fce8f2"),
	fieldGain: 0.45,
	mesh: [3]meshFocus{
		// 色相顺序刻意折返：粉（330°）— 青（205°）— 紫（265°）。青夹在
		// 粉与紫之间，色相的数值不再单调，等色线因此弯曲成三团，读不出
		// 从一端到另一端的轴。
		{color: ui.Hex("#ef2f8f"), alpha: 0.78, cx: 0.20, cy: 0.16, reach: 0.62}, // 玫瑰粉：左上
		{color: ui.Hex("#00a0e4"), alpha: 0.58, cx: 0.56, cy: 0.54, reach: 0.42}, // 冰青：中部
		{color: ui.Hex("#7b3ae8"), alpha: 0.60, cx: 0.78, cy: 0.82, reach: 0.80}, // 淡紫：右下
	},

	hot:          ui.Hex("#f278b8"),
	midPink:      ui.Hex("#f396c5"),
	violet:       ui.Hex("#e4b2e2"),
	paleTopRight: ui.Hex("#e4ddeb"),
	lavender:     ui.Hex("#d8caee"),
	cyan:         ui.Hex("#62dcf8"),
	cyanEdge:     ui.Hex("#8ce1f8"),
	cream:        ui.Hex("#fdeed3"),
	warmLeft:     ui.Hex("#ffe8da"),
	bottomPale:   ui.Hex("#faeaf4"),
	mist:         ui.Hex("#d6d2f2"),
	bottomWarm:   ui.Hex("#ffe0e4"),

	discVeil: ui.Hex("#fff7fc"),
	discRim:  ui.Hex("#fffafd"),
	haloWarm: ui.Hex("#ffefd6"),
	veil:     ui.RGBA(255, 255, 255, 0.09),

	s1Body:     ui.Hex("#f194c2"),
	s1Sheen:    ui.Hex("#ffffff"),
	s1RimLight: ui.Hex("#ffffff"),
	s1RimShade: ui.Hex("#f7c4e0"),

	s2Body:      ui.Hex("#cebcdc"),
	s2Warm:      ui.Hex("#ffe8de"),
	s2RimTop:    ui.Hex("#ffffff"),
	s2RimBottom: ui.Hex("#e0f9fc"),
	s2RimShade:  ui.Hex("#b4bee4"),
	s2Glow:      ui.Hex("#dcf6fa"),

	s3Body:  ui.Hex("#f182c3"),
	s3Rim:   ui.Hex("#ffffff"),
	s3Sheen: ui.Hex("#fdf0fc"),
	s3Glow:  ui.Hex("#ffa0d0"),
}

// SceneDark 是暗色外观下的场景配色。
var SceneDark = SceneColors{
	// 夜色底是偏紫的近黑；三团焦点沿用亮色的位置，取深玫、暗紫与深青，
	// 不透明度比亮色低一档，暗底上仍分得清冷暖，又不会糊成一片。
	base:      ui.Hex("#150b22"),
	fieldGain: 1,
	mesh: [3]meshFocus{
		{color: ui.Hex("#a02a68"), alpha: 0.44, cx: 0.16, cy: 0.00, reach: 1.14}, // 深玫：左上
		{color: ui.Hex("#3f3390"), alpha: 0.40, cx: 0.48, cy: 1.06, reach: 1.02}, // 暗紫：底边中部
		{color: ui.Hex("#17698f"), alpha: 0.40, cx: 1.00, cy: 0.52, reach: 1.06}, // 深青：右侧
	},

	hot:          ui.Hex("#b3226a"),
	midPink:      ui.Hex("#8f2d5a"),
	violet:       ui.Hex("#6e50c8"),
	paleTopRight: ui.Hex("#787eb8"),
	lavender:     ui.Hex("#5a5faf"),
	cyan:         ui.Hex("#22b8d8"),
	cyanEdge:     ui.Hex("#32c8e6"),
	cream:        ui.Hex("#be783c"),
	warmLeft:     ui.Hex("#aa6446"),
	bottomPale:   ui.Hex("#785a96"),
	mist:         ui.Hex("#6458be"),
	bottomWarm:   ui.Hex("#a03c5f"),

	discVeil: ui.Hex("#fff0fa"),
	discRim:  ui.Hex("#fffaff"),
	haloWarm: ui.Hex("#dc966e"),
	veil:     ui.RGBA(255, 255, 255, 0.04),

	s1Body:     ui.Hex("#d25e96"),
	s1Sheen:    ui.Hex("#ffffff"),
	s1RimLight: ui.Hex("#ffffff"),
	s1RimShade: ui.Hex("#e77fb4"),

	s2Body:      ui.Hex("#7c7dbe"),
	s2Warm:      ui.Hex("#e6a578"),
	s2RimTop:    ui.Hex("#ffffff"),
	s2RimBottom: ui.Hex("#5adcf0"),
	s2RimShade:  ui.Hex("#6e74c0"),
	s2Glow:      ui.Hex("#46c8dc"),

	s3Body:  ui.Hex("#d43086"),
	s3Rim:   ui.Hex("#ffffff"),
	s3Sheen: ui.Hex("#fce0f4"),
	s3Glow:  ui.Hex("#dc3c8c"),
}

// ScenePalette 返回窗口外观对应的背景配色。
func ScenePalette(t *ui.Theme) SceneColors {
	if t.Dark {
		return SceneDark
	}
	return SceneLight
}

// ScenePaletteFor 按 appearance 常量返回配色，供切换外观时垫底的旧场景。
func ScenePaletteFor(appearance int) SceneColors {
	if appearance == AppearanceLight {
		return SceneLight
	}
	return SceneDark
}

// PageScene 在父元素上绘制背景：底色、色域、巨大圆盘和三个气泡，全部使用
// 父元素的坐标。应在父元素的子元素中最先调用，并传入父元素将要采用的尺寸。
func PageScene(c *ui.Context, parent ui.Element, w, h float32, p SceneColors) {
	parent.Background(p.base)
	s := min(w, h)
	ref := s / 736

	ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Cache().PassThrough().Children(func() {
		// 弥散底色：三团大半径焦点叠在实色底上。圆心按窗口宽高比例放在三
		// 个角，半径取短边的倍数，彼此大面积重叠；每团都在半径处淡出到
		// 透明，没有圆形边界，也没有从一端到另一端的轴。
		for _, f := range p.mesh {
			field(c, 1, f.cx*w, f.cy*h, f.reach*s, meshFade(f))
		}

		// 色域，按 CSS 稿的叠放顺序绘制。
		field(c, p.fieldGain, w*-0.05, h*0.62, 0.50*s, []ui.GradientStop{
			{Color: p.warmLeft.Alpha(0.56), At: 0},
			{Color: p.warmLeft.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*-0.02, h*1.00, 0.52*s, []ui.GradientStop{
			{Color: p.cream.Alpha(1), At: 0},
			{Color: p.cream.Alpha(0.88), At: 0.30},
			{Color: p.cream.Alpha(0.48), At: 0.62},
			{Color: p.cream.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*0.96, h*0.46, 0.36*s, []ui.GradientStop{
			{Color: p.lavender.Alpha(0.50), At: 0},
			{Color: p.lavender.Alpha(0.28), At: 0.60},
			{Color: p.lavender.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*1.05, h*1.00, 0.72*s, []ui.GradientStop{
			{Color: p.cyan.Alpha(1.0), At: 0},
			{Color: p.cyan.Alpha(0.96), At: 0.14},
			{Color: p.cyan.Alpha(0.85), At: 0.30},
			{Color: p.cyan.Alpha(0.66), At: 0.50},
			{Color: p.cyan.Alpha(0.40), At: 0.68},
			{Color: p.cyan.Alpha(0.18), At: 0.84},
			{Color: p.cyan.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*1.03, h*0.68, 0.26*s, []ui.GradientStop{
			{Color: p.cyanEdge.Alpha(0.55), At: 0},
			{Color: p.cyanEdge.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*-0.02, h*0.06, 0.38*s, []ui.GradientStop{
			{Color: p.violet.Alpha(0.45), At: 0},
			{Color: p.violet.Alpha(0.25), At: 0.55},
			{Color: p.violet.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*0.45, h*0.30, 0.40*s, []ui.GradientStop{
			{Color: p.midPink.Alpha(0.26), At: 0},
			{Color: p.midPink.Alpha(0.20), At: 0.55},
			{Color: p.midPink.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*0.53, h*-0.02, 0.38*s, []ui.GradientStop{
			{Color: p.hot.Alpha(1.0), At: 0},
			{Color: p.hot.Alpha(0.84), At: 0.35},
			{Color: p.hot.Alpha(0.50), At: 0.65},
			{Color: p.hot.Alpha(0.15), At: 0.85},
			{Color: p.hot.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*1.00, h*0.24, 0.30*s, []ui.GradientStop{
			{Color: p.paleTopRight.Alpha(0.35), At: 0},
			{Color: p.paleTopRight.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*0.62, h*0.76, 0.24*s, []ui.GradientStop{
			{Color: p.mist.Alpha(0.40), At: 0},
			{Color: p.mist.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*0.42, h*1.00, 0.30*s, []ui.GradientStop{
			{Color: p.bottomWarm.Alpha(0.35), At: 0},
			{Color: p.bottomWarm.Alpha(0), At: 1},
		})
		field(c, p.fieldGain, w*0.52, h*1.00, 0.38*s, []ui.GradientStop{
			{Color: p.bottomPale.Alpha(0.55), At: 0},
			{Color: p.bottomPale.Alpha(0), At: 1},
		})

		// 左上角的巨大圆盘：柔软的薄雾带一圈受光的边缘。
		discR := 0.55 * s
		discX, discY := -0.143*s, -0.020*s
		ui.Box(c).Absolute().Left(discX-discR).Top(discY-discR).Size(2*discR, 2*discR).
			Radius(discR).PassThrough().
			RadialGradient(ui.RadialGradient{Radius: discR, Stops: []ui.GradientStop{
				{Color: p.discVeil.Alpha(0.04), At: 0},
				{Color: p.discVeil.Alpha(0.05), At: 0.60},
				{Color: p.discVeil.Alpha(0.07), At: 0.84},
				{Color: p.discRim.Alpha(0.12), At: 0.905},
				{Color: p.discVeil.Alpha(0.02), At: 0.94},
				{Color: p.discVeil.Alpha(0), At: 0.965},
				{Color: p.discVeil.Alpha(0), At: 1},
			}}).
			Blur(5 * ref)

		// 小气泡上方和左侧的暖色光晕。
		halo(c, w-0.200*s, 0.183*s, 0.165*s, p.haloWarm.Alpha(0.30), 12*ref)
		halo(c, w-0.170*s, 0.320*s, 0.115*s, p.haloWarm.Alpha(0.22), 14*ref)

		drawBubble(c, bubbleSpec{
			cx: w - 0.158*s, cy: 0.120 * s, r: 0.080 * s,
			bodyCenter: ui.Point{X: 0.58, Y: 0.52},
			body: []ui.GradientStop{
				{Color: p.s1Body.Alpha(0.46), At: 0},
				{Color: p.s1Body.Alpha(0.36), At: 0.50},
				{Color: p.s1Body.Alpha(0.16), At: 0.75},
				{Color: p.s1Body.Alpha(0), At: 1},
			},
			layers: []bubbleLayer{
				{
					center: ui.Point{X: 0.25, Y: 0.17}, radius: 0.70,
					stops: []ui.GradientStop{
						{Color: p.s1Sheen.Alpha(0.50), At: 0},
						{Color: p.s1Sheen.Alpha(0.32), At: 0.40},
						{Color: p.s1Sheen.Alpha(0), At: 1},
					},
				},
				{
					center: ui.Point{X: 0.36, Y: 0.30}, radius: 0.85,
					stops: []ui.GradientStop{
						{Color: p.s1Sheen.Alpha(0.45), At: 0},
						{Color: p.s1Sheen.Alpha(0.22), At: 0.45},
						{Color: p.s1Sheen.Alpha(0), At: 1},
					},
				},
			},
			insets: []bubbleInset{
				{x: 4, y: 5, blur: 6, spread: -3, color: p.s1RimLight.Alpha(0.70)},
				{x: -3, y: 1, blur: 6, spread: -2, color: p.s1RimLight.Alpha(0.42)},
				{x: 0, y: -3, blur: 7, spread: -2, color: p.s1RimShade.Alpha(0.35)},
			},
			blur: 1.2 * ref,
		})

		drawBubble(c, bubbleSpec{
			cx: w - 0.194*s, cy: 0.489 * s, r: 0.152 * s,
			bodyCenter: ui.Point{X: 0.48, Y: 0.44},
			body: []ui.GradientStop{
				{Color: p.s2Body.Alpha(0.28), At: 0},
				{Color: p.s2Body.Alpha(0.24), At: 0.45},
				{Color: p.s2Body.Alpha(0.12), At: 0.75},
				{Color: p.s2Body.Alpha(0), At: 1},
			},
			layers: []bubbleLayer{
				{
					center: ui.Point{X: 0.46, Y: 0.08}, radius: 0.55,
					stops: []ui.GradientStop{
						{Color: p.s2Warm.Alpha(0.25), At: 0},
						{Color: p.s2Warm.Alpha(0.16), At: 0.50},
						{Color: p.s2Warm.Alpha(0), At: 1},
					},
				},
				{
					center: ui.Point{X: 0.50, Y: 0.02}, radius: 0.46,
					stops: []ui.GradientStop{
						{Color: p.s2RimTop.Alpha(0.28), At: 0},
						{Color: p.s2RimTop.Alpha(0.16), At: 0.50},
						{Color: p.s2RimTop.Alpha(0), At: 1},
					},
				},
			},
			insets: []bubbleInset{
				{x: 0, y: 2, blur: 4, spread: -1, color: p.s2RimTop.Alpha(0.32)},
				{x: 0, y: -4, blur: 9, spread: -3, color: p.s2RimBottom.Alpha(0.28)},
				{x: -4, y: -2, blur: 10, spread: -4, color: p.s2RimShade.Alpha(0.18)},
			},
			glow: p.s2Glow.Alpha(0.08), glowY: 8, glowBlur: 30, glowSpread: -8,
			blur: 1.0 * ref,
		})

		drawBubble(c, bubbleSpec{
			cx: 0.189 * s, cy: h + 0.019*s, r: 0.1285 * s,
			bodyCenter: ui.Point{X: 0.50, Y: 0.38},
			body: []ui.GradientStop{
				{Color: p.s3Body.Alpha(0.95), At: 0},
				{Color: p.s3Body.Alpha(0.90), At: 0.55},
				{Color: p.s3Body.Alpha(0.75), At: 0.85},
				{Color: p.s3Body.Alpha(0.45), At: 1},
			},
			layers: []bubbleLayer{
				{
					center: ui.Point{X: 0.50, Y: 0.00}, radius: 0.34,
					stops: []ui.GradientStop{
						{Color: p.s3Rim.Alpha(0.95), At: 0},
						{Color: p.s3Rim.Alpha(0.55), At: 0.40},
						{Color: p.s3Rim.Alpha(0), At: 1},
					},
				},
				{
					center: ui.Point{X: 0.24, Y: 0.34}, radius: 0.62,
					stops: []ui.GradientStop{
						{Color: p.s3Sheen.Alpha(0.70), At: 0},
						{Color: p.s3Sheen.Alpha(0.35), At: 0.50},
						{Color: p.s3Sheen.Alpha(0), At: 1},
					},
				},
			},
			insets: []bubbleInset{
				{x: 0, y: 4, blur: 6, spread: -3, color: p.s3Rim.Alpha(0.95)},
				{x: 0, y: -5, blur: 10, spread: -4, color: p.s3Sheen.Alpha(0.50)},
			},
			glow: p.s3Glow.Alpha(0.26), glowBlur: 34, glowSpread: 2,
			blur: 2.2 * ref,
		})
	})

	// 整个背景上覆一层浅浅的磨砂：壁纸在界面后显得柔和，又不失颜色。
	ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().
		Material(FrostMaterial{blur: 3, films: []ui.Color{p.veil}})
}

// meshFade 把一团焦点的颜色与不透明度铺成径向渐变的色标。
func meshFade(f meshFocus) []ui.GradientStop {
	stops := make([]ui.GradientStop, len(meshFalloff))
	for i, s := range meshFalloff {
		stops[i] = ui.GradientStop{Color: f.color.Alpha(f.alpha * s.keep), At: s.at}
	}
	return stops
}

// field 是一个柔和的色域：圆形光晕在盒子边缘之前淡出，因此盒子边界不会
// 显现。gain 缩放色标的不透明度，用来让画在弥散底色之上的光雾退一档，
// 底下的三团焦点才透得出来；1 表示保持原浓度。
func field(c *ui.Context, gain, cx, cy, r float32, stops []ui.GradientStop) {
	if gain != 1 {
		scaled := make([]ui.GradientStop, len(stops))
		for i, s := range stops {
			scaled[i] = ui.GradientStop{Color: s.Color.Alpha(gain), At: s.At}
		}
		stops = scaled
	}
	ui.Box(c).Absolute().Left(cx-r).Top(cy-r).Size(2*r, 2*r).PassThrough().
		RadialGradient(ui.RadialGradient{Center: ui.Point{X: 0.5, Y: 0.5}, Radius: r, Stops: stops})
}

// halo 是气泡所处的暖光：一圈比它更宽的模糊光晕。
func halo(c *ui.Context, cx, cy, r float32, color ui.Color, blur float32) {
	ui.Box(c).Absolute().Left(cx-r).Top(cy-r).Size(2*r, 2*r).Radius(r).PassThrough().
		RadialGradient(ui.RadialGradient{Radius: r, Stops: []ui.GradientStop{
			{Color: color, At: 0},
			{Color: color.Alpha(0), At: 1},
		}}).
		Blur(blur)
}

// bubbleLayer 是气泡内部的一层高光或边缘光，中心位于盒子的比例位置，
// 半径按气泡半径的倍数计算。
type bubbleLayer struct {
	center ui.Point
	radius float32
	stops  []ui.GradientStop
}

// bubbleInset 是一层内阴影：受光的边缘或背光的边缘。
type bubbleInset struct {
	x, y, blur, spread float32
	color              ui.Color
}

// bubbleSpec 是由主体、内部各层、边缘光和周围光晕组成的玻璃球，整体按
// 失焦气泡的方式模糊。
type bubbleSpec struct {
	cx, cy, r  float32
	bodyCenter ui.Point
	body       []ui.GradientStop
	layers     []bubbleLayer
	insets     []bubbleInset
	glow       ui.Color
	glowY      float32
	glowBlur   float32
	glowSpread float32
	blur       float32
}

// drawBubble 绘制球体：主体位于高光之下，边缘阴影覆在其上，整体按壁纸
// 气泡的方式模糊。
func drawBubble(c *ui.Context, b bubbleSpec) {
	box := ui.Box(c).Absolute().Left(b.cx-b.r).Top(b.cy-b.r).Size(2*b.r, 2*b.r).
		Radius(b.r).PassThrough().
		RadialGradient(ui.RadialGradient{Center: b.bodyCenter, Radius: b.r, Stops: b.body})
	for _, in := range b.insets {
		box.InsetShadow(in.x, in.y, in.blur, in.spread, in.color)
	}
	if b.glow.A > 0 {
		box.Shadow(0, b.glowY, b.glowBlur, b.glowSpread, b.glow)
	}
	box.Blur(b.blur)
	box.Children(func() {
		// 高光被裁剪到球体内，因此边缘处的光晕会沿边缘走，而不会出现在
		// 盒子的角落。
		inside := ui.Box(c).Absolute().Left(0).Top(0).Size(2*b.r, 2*b.r).PassThrough().
			ClipInset(0, 0, 0, 0, b.r)
		inside.Children(func() {
			for _, l := range b.layers {
				ui.Box(c).Absolute().Left(0).Top(0).Size(2*b.r, 2*b.r).PassThrough().
					RadialGradient(ui.RadialGradient{
						Center: l.center,
						Radius: l.radius * b.r,
						Stops:  l.stops,
					})
			}
		})
	})
}
