package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// effortHue 返回参考设计滑杆经过的色相：低端 210，顶端 273，由比例的平方
// 驱动。
func effortHue(ratio float64) float64 {
	return 210 + ratio*ratio*63
}

// effortRatio 把滑杆的视觉档位值映射到 0..1。
func (a *app) effortRatio() float64 {
	n := a.levelCount()
	if n <= 1 {
		return 0
	}
	r := a.effortValue / float64(n-1)
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return r
}

// effortTone 把 HSL 转换为颜色，与参考设计的 hsla() 颜色一致。
func effortTone(h, s, l float64) ui.Color {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	s /= 100
	l /= 100
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	toByte := func(v float64) uint8 {
		v = (v + m) * 255
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v + 0.5)
	}
	return ui.RGBA(toByte(r), toByte(g), toByte(b), 1)
}

// effortTextColor 返回第 i 个档位的标签颜色：与填充在该档位的色相相同，
// 浅色主题下更深，深色主题下更浅。
func effortTextColor(i, count int, t *ui.Theme) ui.Color {
	ratio := 0.0
	if count > 1 {
		ratio = float64(i) / float64(count-1)
	}
	lightness := 43.0
	if t.Dark {
		lightness = 70
	}
	return effortTone(effortHue(ratio), 75, lightness)
}

// cloudSpeed 返回每秒的相位速率：低端慢、顶端快，拇指被甩动时短暂加速。
func (a *app) cloudSpeed() float64 {
	return (0.16 + a.effortRatio()*0.85) * float64(a.effortBoost)
}

// advanceClouds 在模型菜单显示滑杆期间推进星云相位。菜单关闭时把动画状态
// 全部复位。
func (a *app) advanceClouds(now time.Time) {
	if !a.modelOpen {
		a.effortPress, a.effortBody, a.effortLean, a.effortBoost = 1, 0, 0, 1
		a.effortValue = float64(a.level)
		a.effortFrom, a.effortTarget = a.effortValue, a.effortValue
		a.effortTweening = false
		a.effortPressed, a.effortDragged = false, false
		a.lastJellyAt = time.Time{}
		a.lastFrame = now
		return
	}
	if a.lastFrame.IsZero() {
		a.lastFrame = now
		return
	}
	dt := now.Sub(a.lastFrame).Seconds()
	a.lastFrame = now
	if dt <= 0 {
		return
	}
	if dt > 0.1 {
		dt = 0.1
	}
	a.cloudPhase += a.cloudSpeed() * dt
}

// effortTweenDuration 是一次档位间移动的时长，与参考设计的 moveTo 一致。
const effortTweenDuration = 500 * time.Millisecond

// effortEaseCurve 是参考设计的弹簧式缓动曲线，采样点为 0 到 1。
var effortEaseCurve = [...][2]float64{
	{0, 0}, {.02, .015}, {.04, .0532}, {.06, .1065}, {.08, .1686},
	{.1, .2351}, {.13, .3363}, {.16, .4332}, {.2, .5495}, {.24, .648},
	{.28, .7287}, {.33, .807}, {.38, .8646}, {.44, .9128}, {.5, .9447},
	{.57, .968}, {.65, .9834}, {.74, .9924}, {.85, .9975}, {1, 1},
}

func effortEase(t float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	for i := 1; i < len(effortEaseCurve); i++ {
		if t <= effortEaseCurve[i][0] {
			x0, y0 := effortEaseCurve[i-1][0], effortEaseCurve[i-1][1]
			x1, y1 := effortEaseCurve[i][0], effortEaseCurve[i][1]
			if x1 == x0 {
				return y1
			}
			return y0 + (y1-y0)*(t-x0)/(x1-x0)
		}
	}
	return 1
}

// startEffortTween 从当前值出发，按参考设计的缓动把视觉值移向 target。
func (a *app) startEffortTween(target float64, now time.Time) {
	if math.Abs(target-a.effortValue) < 0.0005 {
		a.effortValue = target
		a.effortTarget = target
		a.effortTweening = false
		return
	}
	a.effortFrom = a.effortValue
	a.effortTarget = target
	a.effortTweenAt = now
	a.effortTweening = true
}

func (a *app) advanceEffortTween(now time.Time) {
	if !a.effortTweening {
		return
	}
	p := now.Sub(a.effortTweenAt).Seconds() / effortTweenDuration.Seconds()
	if p >= 1 {
		a.effortValue = a.effortTarget
		a.effortTweening = false
		return
	}
	if p < 0 {
		p = 0
	}
	a.effortValue = a.effortFrom + (a.effortTarget-a.effortFrom)*effortEase(p)
}

// updateEffort 在档位之间移动视觉值，并缓动果冻的拉伸和甩动加速。按下后
// 不移动算作点击，会滑向目标；一旦指针移动就变成拖动，直接跟随。
func (a *app) updateEffort(pressed bool, now time.Time) {
	if a.lastJellyAt.IsZero() {
		a.lastJellyAt = now
		a.lastLevelValue = a.levelValue
		return
	}
	dt := now.Sub(a.lastJellyAt).Seconds()
	a.lastJellyAt = now
	if dt <= 0 {
		return
	}
	if dt > 0.05 {
		dt = 0.05
	}
	approach := func(cur *float32, target float64, rate float64) {
		*cur += (float32(target) - *cur) * float32(1-math.Exp(-dt*rate))
	}
	if pressed {
		if !a.effortPressed {
			// 点击落在滑轨上：滑过去而不是跳过去。
			a.effortPressed = true
			a.effortDragged = false
			a.effortPressFrom = a.levelValue
			a.startEffortTween(a.levelValue, now)
		} else if !a.effortDragged && math.Abs(a.levelValue-a.effortPressFrom) > 0.0005 {
			// 指针持续移动：这是拖动，开始跟随。
			a.effortDragged = true
			a.effortTweening = false
		}
		if a.effortDragged {
			a.effortValue = a.levelValue
		} else {
			a.advanceEffortTween(now)
		}
		velocity := 0.0
		if a.effortDragged {
			velocity = (a.levelValue - a.lastLevelValue) / dt
		}
		a.lastLevelValue = a.levelValue
		speed := math.Min(3.5, math.Abs(velocity))
		body := math.Min(.46, .045+speed*.17)
		lean := math.Copysign(body, velocity)
		approach(&a.effortBody, body, 30)
		approach(&a.effortLean, lean, 30)
		approach(&a.effortPress, .96, 40)
		approach(&a.effortBoost, 1+math.Min(2.2, .55+speed*.6), 20)
	} else {
		if a.effortPressed {
			a.effortPressed = false
			a.effortDragged = false
			a.startEffortTween(a.levelValue, now)
		} else if math.Abs(a.levelValue-a.effortTarget) > 0.0005 {
			a.startEffortTween(a.levelValue, now)
		}
		a.advanceEffortTween(now)
		a.lastLevelValue = a.levelValue
		approach(&a.effortPress, 1, 12)
		approach(&a.effortBody, 0, 5)
		approach(&a.effortLean, 0, 5)
		approach(&a.effortBoost, 1, 3)
	}
	if n := a.levelCount(); n > 1 {
		if a.effortValue < 0 {
			a.effortValue = 0
		}
		if hi := float64(n - 1); a.effortValue > hi {
			a.effortValue = hi
		}
	}
}

// levelSlider 是强度控件：参考设计的胶囊滑轨、裁剪到已填充一侧的渐变画布、
// 档位圆点，以及白色的果冻拇指。
func (a *app) levelSlider(c *ui.Context, levels []string) ui.Element {
	t := c.Theme()
	hi := float64(0)
	if len(levels) > 1 {
		hi = float64(len(levels) - 1)
	}
	s := ui.SliderBase(c.Key("level-slider"), &a.levelValue, 0, hi).
		Height(30).FillWidth().
		Label("推理强度滑块").Cursor(ui.CursorPointer)
	pressed := s.Pressed()
	if pressed {
		s.Cursor(ui.CursorGrabbing)
	}
	if !pressed {
		a.syncLevel()
		a.levelValue = float64(a.level)
	}
	a.updateEffort(pressed, a.now)
	ratio := float32(a.effortRatio())
	s.Draw(func(p *ui.Painter, r ui.Rect) {
		drawLevelSlider(p, r, ratio, a.cloudPhase, a.effortPress, a.effortBody, a.effortLean, len(levels), t)
	})
	return s
}

// drawLevelSlider 在元素的盒子里绘制参考设计的滑杆。
func drawLevelSlider(p *ui.Painter, r ui.Rect, ratio float32, phase float64, press, body, lean float32, count int, t *ui.Theme) {
	if count <= 0 {
		return
	}
	const (
		trackH = float32(30)
		inset  = float32(16)
		size   = float32(26)
	)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	track := ui.Rect{X: r.X, Y: r.Y + (r.H-trackH)/2, W: r.W, H: trackH}
	if track.W <= 0 {
		return
	}
	radius := trackH / 2
	cy := track.Y + track.H/2

	// 未填充的滑轨：主题背景向文字色混合 10%。
	p.Fill(track, t.Background.Mix(t.Text, 0.10), radius)

	hue := effortHue(float64(ratio))
	fillW := 2*inset + (track.W-2*inset)*ratio
	fill := ui.Rect{X: track.X, Y: track.Y, W: fillW, H: track.H}
	p.Clip(fill, radius, func() {
		// 参考画布：从近黑渐变到当前档位的色相。
		p.FillGradient(fill, ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{
				{Color: ui.Hex("#30343a"), At: 0},
				{Color: effortTone(hue-12, 38, 47), At: 0.28},
				{Color: effortTone(hue, 79, 70), At: 0.65},
				{Color: effortTone(hue+5, 88, 70), At: 1},
			},
		}, radius)

		// 七条漂移的波纹线，填充越宽越亮。
		for layer := 0; layer < 7; layer++ {
			path := &ui.Path{}
			first := true
			for x := float32(0); x <= track.W+4; x += 4 {
				y := float64(track.H)*(0.12+float64(layer)*0.15) +
					math.Sin(float64(x)*0.034+phase+float64(layer)*1.8)*5 +
					math.Sin(float64(x)*0.079-phase*0.6+float64(layer))*2 -
					float64(x)*0.035
				if first {
					path.MoveTo(track.X+x, track.Y+float32(y))
					first = false
				} else {
					path.LineTo(track.X+x, track.Y+float32(y))
				}
			}
			alpha := float32(0.06 + float64(ratio)*0.025)
			p.StrokePath(path, 2+float32(layer%3)*2, effortTone(hue+float64(layer)*2, 90, 87).Alpha(alpha))
		}

		// 填充与拇指相接处的一团柔光。
		gx := track.X + fillW*(0.6+float32(math.Sin(phase*0.7))*0.12)
		gy := track.Y + track.H*0.7
		glow := ui.Rect{X: gx - 46, Y: gy - 46, W: 92, H: 92}
		p.FillRadialGradient(glow, ui.RadialGradient{
			Radius: 46,
			Stops: []ui.GradientStop{
				{Color: effortTone(hue-12, 100, 88).Alpha(0.35), At: 0},
				{Color: effortTone(hue, 100, 80).Alpha(0), At: 1},
			},
		}, 0)

		// 漂移的微粒，越靠近填充前沿越密。
		for i, q := range effortParticles {
			x := track.X + float32(math.Mod(float64(q.x)+phase*float64(q.speed)*0.08, 1))*track.W
			y := track.Y + float32(math.Mod(float64(q.y)-phase*float64(q.speed)*0.04+1, 1))*track.H
			fade := float32(math.Min(1, float64(x-track.X)/55))
			twinkle := 0.45 + 0.25*math.Sin(phase*2+float64(i)*1.9)
			alpha := fade * float32(twinkle) * (0.4 + ratio*0.6)
			if alpha <= 0 {
				continue
			}
			if alpha > 1 {
				alpha = 1
			}
			rad := q.size * (0.65 + ratio*0.35)
			p.Fill(circleRect(x, y, rad), ui.RGBA(255, 255, 255, 1).Alpha(alpha), rad)
		}

		// 渐变的宽大区域上覆一层暗色。
		p.FillGradient(fill, ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{
				{Color: ui.RGBA(36, 39, 44, 0.8), At: 0},
				{Color: ui.RGBA(36, 39, 44, 0), At: 0.45},
			},
		}, radius)
	})

	// 档位处的圆点，填充到达末端后消失。
	if ratio < 0.999 {
		for i := 0; i < count; i++ {
			x := track.X + inset
			if count > 1 {
				x += (track.W - 2*inset) * float32(i) / float32(count-1)
			}
			p.Fill(circleRect(x, cy, 2), t.Text.Alpha(0.3), 2)
		}
	}

	// 白色拇指：按下时压扁，朝拖动方向拉伸。
	sx := (1 + body) * press
	sy := (1 - body*0.3) * press
	w, h := size*sx, size*sy
	cx := track.X + inset + (track.W-2*inset)*ratio - lean*9
	left := (0.5 + lean*0.32) * w
	right := (0.5 - lean*0.24) * w
	radii := [4]float32{left, right, right, left}
	thumb := ui.Rect{X: cx - w/2, Y: cy - h/2, W: w, H: h}
	p.FillRadii(ui.Rect{X: thumb.X, Y: thumb.Y + 1.5, W: w + 2, H: h + 2}, radii, ui.RGBA(0, 0, 0, 0.16))
	p.FillRadii(ui.Rect{X: thumb.X - 1, Y: thumb.Y - 1, W: w + 2, H: h + 2}, radii, t.Text.Alpha(0.10))
	p.FillRadii(thumb, radii, ui.Hex("#fafafa"))
}

// effortParticle 是滑杆漂移尘埃中的一颗微粒。
type effortParticle struct {
	x, y, size, speed float32
}

// effortParticles 是参考设计固定的 64 颗微粒散布。
var effortParticles = makeEffortParticles()

func makeEffortParticles() []effortParticle {
	particles := make([]effortParticle, 64)
	for i := range particles {
		particles[i] = effortParticle{
			x:     float32(math.Mod(float64(i)*0.61803398875, 1)),
			y:     float32(math.Mod(float64(i)*0.754877666, 1)),
			size:  float32(0.35 + float64(i%5)*0.13),
			speed: float32(0.3 + float64(i%7)*0.1),
		}
	}
	return particles
}

func circleRect(x, y, r float32) ui.Rect {
	return ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}
}
