package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// This file ports the hover motion of the Kubai Icons line set: every icon
// names its parts and the effects that move them, and each frame rebuilds the
// SVG with the pose of those parts. The data lives in icons_motion_gen.go,
// generated from upstream's styles/line (MIT; see licenses/kubai-icons.txt).

// iconLayer is one named part of an icon: the path markup it draws, and the
// path data again so a gx/gy bend can reshape it.
type iconLayer struct {
	key    string
	d      string
	inner  string
	length float64
}

// iconFx is one hover effect, written as upstream's fx entries are.
type iconFx struct {
	kind   string
	on     []string
	hasO   bool
	ox, oy float64

	amp, deg, hz, z, ms, step, stagger, delay, dip float64
	xs, ys, rs, ss, sxs, sys, gxs, gys, as         []float64
	mode                                           string
	by, ghost                                      bool
}

// iconMotionDef is one icon's rest parts and hover effects.
type iconMotionDef struct {
	layers []iconLayer
	fxs    []iconFx
	span   float64
	loops  bool
	cache  map[int]*ui.SVG
}

func newIconMotionDef(layers []iconLayer, fxs []iconFx) *iconMotionDef {
	for i := range layers {
		layers[i].length = pathLength(layers[i].d)
	}
	d := &iconMotionDef{layers: layers, fxs: fxs}
	for _, fx := range fxs {
		n := len(fxGroups(fx))
		if l := fxLen(fx, n); l > d.span {
			d.span = l
		}
		if fx.kind == "variable" {
			d.loops = true
		}
	}
	return d
}

// iconPose is where the parts of an icon are at one moment. A pose starts at
// rest (s, sx, sy, gx, gy = 1) and effects add to it.
type iconPose struct {
	x, y, r   float64
	s, sx, sy float64
	gx, gy    float64
	hasA      bool
	a         float64
	hasW      bool
	w         float64
	hasO      bool
	ox, oy    float64
}

func restPose() iconPose { return iconPose{s: 1, sx: 1, sy: 1, gx: 1, gy: 1} }

func (p iconPose) identity() bool {
	return p.x == 0 && p.y == 0 && p.r == 0 && p.s == 1 && p.sx == 1 && p.sy == 1
}

func mergePose(a, b iconPose) iconPose {
	out := iconPose{
		x: a.x + b.x, y: a.y + b.y, r: a.r + b.r,
		s: a.s * b.s, sx: a.sx * b.sx, sy: a.sy * b.sy,
		gx: a.gx * b.gx, gy: a.gy * b.gy,
		hasA: a.hasA || b.hasA, hasW: a.hasW || b.hasW,
	}
	switch {
	case a.hasA && b.hasA:
		out.a = a.a * b.a
	case a.hasA:
		out.a = a.a
	default:
		out.a = b.a
	}
	switch {
	case a.hasW && b.hasW:
		out.w = math.Min(a.w, b.w)
	case a.hasW:
		out.w = a.w
	default:
		out.w = b.w
	}
	if b.hasO {
		out.hasO, out.ox, out.oy = true, b.ox, b.oy
	} else if a.hasO {
		out.hasO, out.ox, out.oy = true, a.ox, a.oy
	}
	return out
}

const (
	keysSegmentMS = 150.0
	keysHomeMS    = 420.0
)

// fxGroups lists the groups an effect moves. draw and variable move each
// named part on its own; every other effect moves its parts together.
func fxGroups(fx iconFx) [][]string {
	if len(fx.on) == 0 || (len(fx.on) == 1 && fx.on[0] == "all") {
		return [][]string{{"all"}}
	}
	if fx.kind == "draw" || fx.kind == "variable" || fx.by {
		groups := make([][]string, len(fx.on))
		for i, name := range fx.on {
			groups[i] = []string{name}
		}
		return groups
	}
	return [][]string{fx.on}
}

func fxLen(fx iconFx, n int) float64 {
	switch fx.kind {
	case "rotate":
		if math.Abs(or(fx.deg, 360)) >= 180 {
			return 1050
		}
		return 820
	case "wiggle":
		return 1000 + fx.delay
	case "shake":
		return or(fx.ms, 520)
	case "beat":
		return 760
	case "bounce":
		return 720
	case "draw":
		return 380 + float64(n-1)*or(fx.stagger, 150) + 40
	case "from":
		length := 760 + fx.delay
		if fx.by {
			length += float64(n-1) * or(fx.stagger, 80)
		}
		return length
	case "variable":
		return 120 + float64(n)*or(fx.step, 160) + 460
	case "keys":
		if fx.ms > 0 {
			return fx.ms + keysHomeMS
		}
		k := 1
		for _, arr := range [][]float64{fx.xs, fx.ys, fx.rs, fx.ss, fx.sxs, fx.sys, fx.gxs, fx.gys, fx.as} {
			if len(arr) > k {
				k = len(arr)
			}
		}
		length := 190 + float64(k-1)*keysSegmentMS + keysHomeMS
		if fx.by {
			length += 70
		}
		return length
	}
	return 0
}

func or(v, fallback float64) float64 {
	if v == 0 {
		return fallback
	}
	return v
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func easeOut(u float64) float64 {
	u = clamp01(u)
	return 1 - math.Pow(1-u, 3)
}

func inOut(u float64) float64 {
	u = clamp01(u)
	if u < 0.5 {
		return 4 * u * u * u
	}
	return 1 - math.Pow(-2*u+2, 3)/2
}

func settle(t, hz, z float64) float64 {
	if t <= 0 {
		return 1
	}
	w := 2 * math.Pi * hz
	wd := w * math.Sqrt(1-z*z)
	return math.Exp(-z*w*t) * (math.Cos(wd*t) + z*w/wd*math.Sin(wd*t))
}

func impulse(t, hz, z float64) float64 {
	if t <= 0 {
		return 0
	}
	w := 2 * math.Pi * hz
	wd := w * math.Sqrt(1-z*z)
	peak := math.Exp(-z*w*(math.Atan(wd/(z*w))/wd)) * math.Sin(wd*(math.Atan(wd/(z*w))/wd))
	return math.Exp(-z*w*t) * math.Sin(wd*t) / peak
}

func sign(v float64) float64 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	default:
		return 0
	}
}

// fxPose is the pose effect fx gives group i of n at t milliseconds.
func fxPose(fx iconFx, t float64, i, n int) iconPose {
	p := restPose()
	if fx.hasO {
		p.hasO, p.ox, p.oy = true, fx.ox, fx.oy
	}
	switch fx.kind {
	case "bounce":
		u := t / 1000
		amp := or(fx.amp, 1.6)
		lift := impulse(u-0.07, 1.9, 0.45)
		pre := 0.0
		if u > 0 && u < 0.07 {
			pre = math.Sin(math.Pi * u / 0.07)
		}
		land := impulse(u-0.07, 3.8, 0.5)
		p.y = -amp * math.Max(lift, -0.35)
		p.sy = 1 - 0.07*pre + 0.03*math.Max(land, -0.6)
		p.sx = 1 + 0.04*pre
	case "beat":
		amp := or(fx.amp, 0.12)
		beat := func(c float64) float64 {
			u := (t - c) / 200
			if u > 0 && u < 1 {
				return math.Pow(math.Sin(math.Pi*u), 2)
			}
			return 0
		}
		tail := impulse((t-420)/1000, 3, 0.5)
		p.s = 1 + amp*beat(0) + amp*0.7*beat(240) + 0.015*math.Max(0, tail)
	case "wiggle":
		u := (t - fx.delay) / 1000
		if u <= 0 {
			return p
		}
		hz := or(fx.hz, 3)
		env := math.Exp(-u*3.6) * clamp01(u/0.05)
		p.r = fx.deg * env * math.Sin(2*math.Pi*hz*u)
	case "shake":
		L := or(fx.ms, 520)
		u := t / L
		amp := 0.7
		if len(fx.xs) > 0 {
			amp = fx.xs[0]
		}
		p.x = amp * math.Sin(2*math.Pi*7*u) * math.Sin(math.Pi*clamp01(u))
	case "rotate":
		deg := or(fx.deg, 360)
		big := math.Abs(deg) >= 180
		hz, z := 1.9, 0.5
		if big {
			hz, z = 1.25, 0.62
		}
		p.r = deg * (1 - settle(t/1000, hz, z))
		if fx.dip != 0 {
			L := 820.0
			if big {
				L = 1050
			}
			p.s = 1 - fx.dip*clamp01(t/50)*clamp01((L-t)/260)
		}
	case "draw":
		st := or(fx.stagger, 150)
		p.hasW, p.w = true, easeOut((t-float64(i)*st)/380)
	case "from":
		u := t - fx.delay
		if fx.by {
			u -= float64(i) * or(fx.stagger, 80)
		}
		k := settle(math.Max(u/1000, 0), or(fx.hz, 2.2), or(fx.z, 0.55))
		set := func(dst *float64, arr []float64, rest float64) {
			if len(arr) > 0 {
				*dst = rest + (arr[0]-rest)*k
			}
		}
		set(&p.x, fx.xs, 0)
		set(&p.y, fx.ys, 0)
		set(&p.r, fx.rs, 0)
		set(&p.s, fx.ss, 1)
		set(&p.sx, fx.sxs, 1)
		set(&p.sy, fx.sys, 1)
		set(&p.gx, fx.gxs, 1)
		set(&p.gy, fx.gys, 1)
		if len(fx.as) > 0 {
			p.hasA, p.a = true, fx.as[0]+(1-fx.as[0])*easeOut(u/1000/0.18)
		}
	case "variable":
		st := or(fx.step, 160)
		period := 120 + float64(n)*st + 460
		q := math.Mod(t, period)
		const dim = 0.25
		fade := func(v float64) float64 { return clamp01(v / 120) }
		var a float64
		if q < 120 {
			a = 1 - (1-dim)*fade(q)
		} else {
			on := q - 120 - float64(i)*st
			if fx.mode != "iterative" {
				if on < 0 {
					a = dim
				} else {
					a = dim + (1-dim)*fade(on)
				}
			} else {
				lit := 0.0
				if on >= 0 {
					if on < st*1.5 {
						lit = fade(on)
					} else {
						lit = 1 - fade(on-st*1.5)
					}
				}
				if end := period - 140; q > end && fade(q-end) > lit {
					lit = fade(q - end)
				}
				a = dim + (1-dim)*lit
			}
		}
		p.hasA, p.a = true, a
	case "keys":
		keysPose(fx, t, i, &p)
	}
	return p
}

// keysPose moves a part through upstream's keyframe track: out to the first
// key, through the rests between keys, then back home on a spring.
func keysPose(fx iconFx, t float64, i int, p *iconPose) {
	if fx.by {
		t -= float64(i) * fx.stagger
	}
	type track struct {
		name string
		vals []float64
		rest float64
	}
	tracks := []track{
		{"x", fx.xs, 0}, {"y", fx.ys, 0}, {"r", fx.rs, 0},
		{"s", fx.ss, 1}, {"sx", fx.sxs, 1}, {"sy", fx.sys, 1},
		{"gx", fx.gxs, 1}, {"gy", fx.gys, 1}, {"a", fx.as, 1},
	}
	k := 1
	for _, tr := range tracks {
		if len(tr.vals) > k {
			k = len(tr.vals)
		}
	}
	goMS := fx.ms
	if goMS == 0 {
		goMS = 190 + float64(k-1)*keysSegmentMS
	}
	for _, tr := range tracks {
		if len(tr.vals) == 0 {
			continue
		}
		home := tr.rest
		if tr.name == "a" && fx.ghost {
			home = 0
		}
		pts := append([]float64{home}, tr.vals...)
		last := tr.vals[len(tr.vals)-1]
		var v float64
		switch {
		case t <= 0:
			v = home
		case t < goMS:
			seg := goMS / float64(len(tr.vals))
			a := int(math.Min(float64(len(tr.vals)-1), math.Floor(t/seg)))
			b := a + 1
			way := func(q int) float64 { return sign(pts[q+1] - pts[q]) }
			if d := way(a); d != 0 {
				for a > 0 && way(a-1) == d {
					a--
				}
				for b < len(tr.vals) && way(b) == d {
					b++
				}
			}
			u := (t - float64(a)*seg) / (float64(b-a) * seg)
			if a == 0 {
				v = pts[a] + (pts[b]-pts[a])*easeOut(u)
			} else {
				v = pts[a] + (pts[b]-pts[a])*inOut(u)
			}
		default:
			if tr.name == "a" {
				v = last + (home-last)*easeOut((t-goMS)/(keysHomeMS*0.6))
			} else {
				v = tr.rest + (last-tr.rest)*settle((t-goMS)/1000, 2.2, 0.55)
			}
		}
		switch tr.name {
		case "x":
			p.x = v
		case "y":
			p.y = v
		case "r":
			p.r = v
		case "s":
			p.s = v
		case "sx":
			p.sx = v
		case "sy":
			p.sy = v
		case "gx":
			p.gx = v
		case "gy":
			p.gy = v
		case "a":
			p.hasA, p.a = true, v
		}
	}
}

// svgAt rebuilds the icon at t milliseconds with every part's pose applied,
// keeping the frames it has drawn.
func (d *iconMotionDef) svgAt(t float64) *ui.SVG {
	step := int(math.Round(t / 16))
	if d.cache == nil {
		d.cache = make(map[int]*ui.SVG)
	}
	if svg := d.cache[step]; svg != nil {
		return svg
	}
	svg := ui.MustParseSVG([]byte(d.svgMarkup(t)))
	if len(d.cache) > 512 {
		d.cache = make(map[int]*ui.SVG)
	}
	d.cache[step] = svg
	return svg
}

// svgMarkup builds the icon's SVG at t milliseconds, as upstream's runtime
// sets transforms, opacity and dasharray on the named parts.
func (d *iconMotionDef) svgMarkup(t float64) string {
	poses := make(map[string]iconPose, len(d.layers)+1)
	poses["all"] = restPose()
	for _, layer := range d.layers {
		poses[layer.key] = restPose()
	}
	for _, fx := range d.fxs {
		groups := fxGroups(fx)
		for i, group := range groups {
			pose := fxPose(fx, t, i, len(groups))
			for _, name := range group {
				if cur, ok := poses[name]; ok {
					poses[name] = mergePose(cur, pose)
				}
			}
		}
	}

	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round">`)
	writeGroup(&b, "all", poses["all"], "", 0)
	for _, layer := range d.layers {
		inner := layer.inner
		pose := poses[layer.key]
		if pose.gx != 1 || pose.gy != 1 {
			ox, oy := 12.0, 12.0
			if pose.hasO {
				ox, oy = pose.ox, pose.oy
			}
			bent := scalePath(layer.d, pose.gx, pose.gy, ox, oy)
			inner = strings.Replace(inner, `d="`+layer.d+`"`, `d="`+bent+`"`, 1)
		}
		writeGroup(&b, layer.key, pose, inner, layer.length)
	}
	b.WriteString(`</g></svg>`)
	return b.String()
}

func writeGroup(b *strings.Builder, key string, p iconPose, inner string, length float64) {
	fmt.Fprintf(b, `<g data-l="%s"`, key)
	if !p.identity() {
		ox, oy := 12.0, 12.0
		if p.hasO {
			ox, oy = p.ox, p.oy
		}
		fmt.Fprintf(b, ` transform="translate(%s %s) rotate(%s) scale(%s %s) translate(%s %s)"`,
			f3(p.x+ox), f3(p.y+oy), f3(p.r), f3(p.s*p.sx), f3(p.s*p.sy), f3(-ox), f3(-oy))
	}
	if p.hasA {
		fmt.Fprintf(b, ` opacity="%s"`, f3(clamp01(p.a)))
	}
	if p.hasW {
		opacity := "1"
		if p.w < 0.01 {
			opacity = "0"
		}
		fmt.Fprintf(b, ` stroke-dasharray="%s %s" stroke-opacity="%s"`, f3(clamp01(p.w)*length), f3(length*2), opacity)
	}
	b.WriteString(">")
	b.WriteString(inner)
	b.WriteString("</g>")
}

func f3(v float64) string {
	return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
}

var pathToken = regexp.MustCompile(`[a-zA-Z]|-?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?`)

// scalePath scales a path's coordinates by kx, ky about (ox, oy), leaving
// stroke widths alone as upstream does for a part that bends in depth.
func scalePath(d string, kx, ky, ox, oy float64) string {
	args := map[string]int{"m": 2, "l": 2, "h": 1, "v": 1, "c": 6, "s": 4, "q": 4, "t": 2, "a": 7, "z": 0}
	tokens := pathToken.FindAllString(d, -1)
	X := func(v float64, rel bool) float64 {
		if rel {
			return v * kx
		}
		return ox + (v-ox)*kx
	}
	Y := func(v float64, rel bool) float64 {
		if rel {
			return v * ky
		}
		return oy + (v-oy)*ky
	}
	var b strings.Builder
	cmd := ""
	for i := 0; i < len(tokens); {
		if len(tokens[i]) == 1 && (tokens[i][0] >= 'a' && tokens[i][0] <= 'z' || tokens[i][0] >= 'A' && tokens[i][0] <= 'Z') {
			cmd = tokens[i]
			i++
			b.WriteString(cmd)
			if args[strings.ToLower(cmd)] == 0 {
				continue
			}
		}
		c := strings.ToLower(cmd)
		n := args[c]
		if i+n > len(tokens) {
			break
		}
		vals := make([]float64, n)
		for j := 0; j < n; j++ {
			vals[j], _ = strconv.ParseFloat(tokens[i+j], 64)
		}
		i += n
		rel := cmd != strings.ToUpper(cmd)
		out := make([]float64, 0, n)
		switch c {
		case "h":
			out = append(out, X(vals[0], rel))
		case "v":
			out = append(out, Y(vals[0], rel))
		case "a":
			flip := 0.0
			if kx*ky < 0 {
				flip = 1 - vals[4]
			} else {
				flip = vals[4]
			}
			out = append(out, math.Abs(vals[0]*kx), math.Abs(vals[1]*ky), vals[2], vals[3], flip, X(vals[5], rel), Y(vals[6], rel))
		default:
			for j := 0; j < n; j += 2 {
				out = append(out, X(vals[j], rel), Y(vals[j+1], rel))
			}
		}
		if !strings.HasSuffix(b.String(), cmd) {
			b.WriteString(" ")
		}
		parts := make([]string, len(out))
		for j, v := range out {
			parts[j] = f3(v)
		}
		b.WriteString(strings.Join(parts, " "))
	}
	return b.String()
}

// iconAnimState is one icon's hover run: when it entered and whether its
// motion is playing.
type iconAnimState struct {
	icon    *ui.SVG
	over    bool
	playing bool
	start   time.Time
}

// appIcon draws a line icon and plays the Kubai hover motion its parts
// declare. hovered lets a surrounding row or button drive it; hovering the
// icon alone also counts. Non-loop effects play once on enter; variable
// effects loop while hovered and finish their cycle when the pointer leaves.
func appIcon(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, hovered bool) ui.Element {
	box := ui.Box(c).Size(size, size).Center()
	def := iconMotionDefs[icon]
	if def == nil || c.Preferences().ReduceMotion {
		return box.Children(func() {
			ui.Icon(c, icon).FontSize(size).TextColor(color)
		})
	}

	now := c.Now()
	st := ui.Local(box, "icon-motion", func() iconAnimState { return iconAnimState{} })
	over := hovered || box.Hovered()
	switch {
	case st.icon != icon:
		st.icon = icon
		st.over = over
		st.playing = over
		st.start = now
	case over != st.over:
		st.over = over
		if over {
			st.playing = true
			st.start = now
		}
	}

	frame := icon
	if st.playing {
		t := float64(now.Sub(st.start)) / float64(time.Millisecond)
		if def.loops {
			if !st.over {
				period := def.span
				end := math.Ceil(math.Max(t, 1)/period)*period - 16
				if t >= end {
					st.playing = false
				}
			}
			if st.playing {
				c.After(16 * time.Millisecond)
			}
		} else if t >= def.span {
			st.playing = false
		} else {
			c.After(16 * time.Millisecond)
		}
		if st.playing {
			frame = def.svgAt(t)
		}
	}
	return box.Children(func() {
		ui.Icon(c, frame).FontSize(size).TextColor(color)
	})
}

// pathLength measures a path for the draw effect, whose dasharray is in the
// icon's own units. The line set's drawn-on parts are straight segments, so
// curves (unused by them) only need their end point.
func pathLength(d string) float64 {
	tokens := pathToken.FindAllString(d, -1)
	args := map[string]int{"m": 2, "l": 2, "h": 1, "v": 1, "c": 6, "s": 4, "q": 4, "t": 2, "a": 7, "z": 0}
	var x, y, sx, sy, total float64
	cmd := ""
	for i := 0; i < len(tokens); {
		if len(tokens[i]) == 1 && (tokens[i][0] >= 'a' && tokens[i][0] <= 'z' || tokens[i][0] >= 'A' && tokens[i][0] <= 'Z') {
			cmd = tokens[i]
			i++
			if args[strings.ToLower(cmd)] == 0 {
				if strings.EqualFold(cmd, "z") {
					total += math.Hypot(sx-x, sy-y)
					x, y = sx, sy
				}
				continue
			}
		}
		c := strings.ToLower(cmd)
		n := args[c]
		if i+n > len(tokens) {
			break
		}
		vals := make([]float64, n)
		for j := 0; j < n; j++ {
			vals[j], _ = strconv.ParseFloat(tokens[i+j], 64)
		}
		i += n
		rel := cmd != strings.ToUpper(cmd)
		px, py := x, y
		switch c {
		case "h":
			if rel {
				x += vals[0]
			} else {
				x = vals[0]
			}
		case "v":
			if rel {
				y += vals[0]
			} else {
				y = vals[0]
			}
		case "a":
			if rel {
				x, y = x+vals[5], y+vals[6]
			} else {
				x, y = vals[5], vals[6]
			}
			total += math.Hypot(x-px, y-py)
		default:
			ex, ey := vals[n-2], vals[n-1]
			if rel {
				ex, ey = x+ex, y+ey
			}
			if !(c == "m" && px == x && py == y) {
				total += math.Hypot(ex-px, ey-py)
			}
			x, y = ex, ey
			if c == "m" {
				sx, sy = x, y
			}
		}
	}
	return total
}
