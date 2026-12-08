package main

import "github.com/egoist/mygo/ui"

// sceneColors is the page backdrop: the base wash, the color fields the
// glass shows through, the giant out-of-focus disc and the three bubbles.
// The light set is the pink wallpaper; the dark set is the same scene at
// night, so both appearances share one composition.
type sceneColors struct {
	top, bottom, wordmark ui.Color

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

var sceneLight = sceneColors{
	top:      ui.Hex("#f6c2da"),
	bottom:   ui.Hex("#f9dae4"),
	wordmark: ui.Hex("#7d2f50"),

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

var sceneDark = sceneColors{
	top:      ui.Hex("#2b1036"),
	bottom:   ui.Hex("#0b0c1a"),
	wordmark: ui.Hex("#f4e7f2"),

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

// scenePalette picks the backdrop the window's appearance shows.
func scenePalette(t *ui.Theme) sceneColors {
	if t.Dark {
		return sceneDark
	}
	return sceneLight
}

// pageScene paints the backdrop on the parent: the base wash, the color
// fields, the giant disc and the three bubbles, all in the parent's
// coordinates. Call it first among the parent's children, with the size
// the parent will take.
func pageScene(c *ui.Context, parent ui.Element, w, h float32, p sceneColors) {
	parent.Gradient(p.top, p.bottom, 170)
	s := min(w, h)
	ref := s / 736

	ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Cache().PassThrough().Children(func() {
		// The color fields, painted as the CSS study stacks them.
		field(c, w*-0.05, h*0.62, 0.50*s, []ui.GradientStop{
			{Color: p.warmLeft.Alpha(0.56), At: 0},
			{Color: p.warmLeft.Alpha(0), At: 1},
		})
		field(c, w*-0.02, h*1.00, 0.52*s, []ui.GradientStop{
			{Color: p.cream.Alpha(1), At: 0},
			{Color: p.cream.Alpha(0.88), At: 0.30},
			{Color: p.cream.Alpha(0.48), At: 0.62},
			{Color: p.cream.Alpha(0), At: 1},
		})
		field(c, w*0.96, h*0.46, 0.36*s, []ui.GradientStop{
			{Color: p.lavender.Alpha(0.50), At: 0},
			{Color: p.lavender.Alpha(0.28), At: 0.60},
			{Color: p.lavender.Alpha(0), At: 1},
		})
		field(c, w*1.05, h*1.00, 0.72*s, []ui.GradientStop{
			{Color: p.cyan.Alpha(1.0), At: 0},
			{Color: p.cyan.Alpha(0.96), At: 0.14},
			{Color: p.cyan.Alpha(0.85), At: 0.30},
			{Color: p.cyan.Alpha(0.66), At: 0.50},
			{Color: p.cyan.Alpha(0.40), At: 0.68},
			{Color: p.cyan.Alpha(0.18), At: 0.84},
			{Color: p.cyan.Alpha(0), At: 1},
		})
		field(c, w*1.03, h*0.68, 0.26*s, []ui.GradientStop{
			{Color: p.cyanEdge.Alpha(0.55), At: 0},
			{Color: p.cyanEdge.Alpha(0), At: 1},
		})
		field(c, w*-0.02, h*0.06, 0.38*s, []ui.GradientStop{
			{Color: p.violet.Alpha(0.45), At: 0},
			{Color: p.violet.Alpha(0.25), At: 0.55},
			{Color: p.violet.Alpha(0), At: 1},
		})
		field(c, w*0.45, h*0.30, 0.40*s, []ui.GradientStop{
			{Color: p.midPink.Alpha(0.26), At: 0},
			{Color: p.midPink.Alpha(0.20), At: 0.55},
			{Color: p.midPink.Alpha(0), At: 1},
		})
		field(c, w*0.53, h*-0.02, 0.38*s, []ui.GradientStop{
			{Color: p.hot.Alpha(1.0), At: 0},
			{Color: p.hot.Alpha(0.84), At: 0.35},
			{Color: p.hot.Alpha(0.50), At: 0.65},
			{Color: p.hot.Alpha(0.15), At: 0.85},
			{Color: p.hot.Alpha(0), At: 1},
		})
		field(c, w*1.00, h*0.24, 0.30*s, []ui.GradientStop{
			{Color: p.paleTopRight.Alpha(0.35), At: 0},
			{Color: p.paleTopRight.Alpha(0), At: 1},
		})
		field(c, w*0.62, h*0.76, 0.24*s, []ui.GradientStop{
			{Color: p.mist.Alpha(0.40), At: 0},
			{Color: p.mist.Alpha(0), At: 1},
		})
		field(c, w*0.42, h*1.00, 0.30*s, []ui.GradientStop{
			{Color: p.bottomWarm.Alpha(0.35), At: 0},
			{Color: p.bottomWarm.Alpha(0), At: 1},
		})
		field(c, w*0.52, h*1.00, 0.38*s, []ui.GradientStop{
			{Color: p.bottomPale.Alpha(0.55), At: 0},
			{Color: p.bottomPale.Alpha(0), At: 1},
		})

		// The giant disc in the top left: a soft veil with a lit rim.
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

		// The warm halos over and left of the small bubble.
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

	// A shallow frost over the whole backdrop: the wallpaper reads soft
	// behind the interface, without hiding its color.
	ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().
		Material(frostMaterial{blur: 3, films: []ui.Color{p.veil}})
}

// field is one soft color field: a circular glow that fades to nothing
// before the box's edge, so its box never shows.
func field(c *ui.Context, cx, cy, r float32, stops []ui.GradientStop) {
	ui.Box(c).Absolute().Left(cx-r).Top(cy-r).Size(2*r, 2*r).PassThrough().
		RadialGradient(ui.RadialGradient{Center: ui.Point{X: 0.5, Y: 0.5}, Radius: r, Stops: stops})
}

// halo is the warm light a bubble sits in: a blurred glow wider than it.
func halo(c *ui.Context, cx, cy, r float32, color ui.Color, blur float32) {
	ui.Box(c).Absolute().Left(cx-r).Top(cy-r).Size(2*r, 2*r).Radius(r).PassThrough().
		RadialGradient(ui.RadialGradient{Radius: r, Stops: []ui.GradientStop{
			{Color: color, At: 0},
			{Color: color.Alpha(0), At: 1},
		}}).
		Blur(blur)
}

// bubbleLayer is one highlight or rim painted inside a bubble, centered at
// a fraction of its box and reaching radius times the bubble's radius.
type bubbleLayer struct {
	center ui.Point
	radius float32
	stops  []ui.GradientStop
}

// bubbleInset is one inner shadow: the lit rim or the shaded edge.
type bubbleInset struct {
	x, y, blur, spread float32
	color              ui.Color
}

// bubbleSpec is a glass sphere drawn from a body, its inner layers, its
// rims and the glow around it, all blurred together as an out-of-focus
// bubble.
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

// drawBubble paints the sphere: the body under its highlights, the rim
// shadows over them, and the whole thing blurred as the wallpaper's
// bubbles are.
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
		// The highlights are clipped to the sphere, so a glow at its edge
		// follows the rim instead of showing in the box's corners.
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
