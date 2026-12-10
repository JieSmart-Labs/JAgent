package app

import (
	"math"
	"time"
)

// EffortRatio 把滑杆的视觉档位值映射到 0..1。
func (a *App) EffortRatio() float64 {
	n := a.levelCount()
	if n <= 1 {
		return 0
	}
	r := a.EffortValue / float64(n-1)
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return r
}

// cloudSpeed 返回每秒的相位速率：低端慢、顶端快，拇指被甩动时短暂加速。
func (a *App) CloudSpeed() float64 {
	return (0.16 + a.EffortRatio()*0.85) * float64(a.EffortBoost)
}

// advanceClouds 在模型菜单显示滑杆期间推进星云相位。菜单关闭时把动画状态
// 全部复位。
func (a *App) AdvanceClouds(now time.Time) {
	if !a.ModelOpen {
		a.EffortPress, a.EffortBody, a.EffortLean, a.EffortBoost = 1, 0, 0, 1
		a.EffortValue = float64(a.Level)
		a.EffortFrom, a.EffortTarget = a.EffortValue, a.EffortValue
		a.EffortTweening = false
		a.EffortPressed, a.EffortDragged = false, false
		a.LastJellyAt = time.Time{}
		a.LastFrame = now
		return
	}
	if a.LastFrame.IsZero() {
		a.LastFrame = now
		return
	}
	dt := now.Sub(a.LastFrame).Seconds()
	a.LastFrame = now
	if dt <= 0 {
		return
	}
	if dt > 0.1 {
		dt = 0.1
	}
	a.CloudPhase += a.CloudSpeed() * dt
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

// startEffortTween 从当前值出发，按参考设计的缓动把视觉值移向 target。
func (a *App) startEffortTween(target float64, now time.Time) {
	if math.Abs(target-a.EffortValue) < 0.0005 {
		a.EffortValue = target
		a.EffortTarget = target
		a.EffortTweening = false
		return
	}
	a.EffortFrom = a.EffortValue
	a.EffortTarget = target
	a.EffortTweenAt = now
	a.EffortTweening = true
}

func (a *App) advanceEffortTween(now time.Time) {
	if !a.EffortTweening {
		return
	}
	p := now.Sub(a.EffortTweenAt).Seconds() / effortTweenDuration.Seconds()
	if p >= 1 {
		a.EffortValue = a.EffortTarget
		a.EffortTweening = false
		return
	}
	if p < 0 {
		p = 0
	}
	a.EffortValue = a.EffortFrom + (a.EffortTarget-a.EffortFrom)*EffortEase(p)
}

// UpdateEffort 在档位之间移动视觉值，并缓动果冻的拉伸和甩动加速。按下后
// 不移动算作点击，会滑向目标；一旦指针移动就变成拖动，直接跟随。
func (a *App) UpdateEffort(pressed bool, now time.Time) {
	if a.LastJellyAt.IsZero() {
		a.LastJellyAt = now
		a.LastLevelValue = a.LevelValue
		return
	}
	dt := now.Sub(a.LastJellyAt).Seconds()
	a.LastJellyAt = now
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
		if !a.EffortPressed {
			// 点击落在滑轨上：滑过去而不是跳过去。
			a.EffortPressed = true
			a.EffortDragged = false
			a.EffortPressFrom = a.LevelValue
			a.startEffortTween(a.LevelValue, now)
		} else if !a.EffortDragged && math.Abs(a.LevelValue-a.EffortPressFrom) > 0.0005 {
			// 指针持续移动：这是拖动，开始跟随。
			a.EffortDragged = true
			a.EffortTweening = false
		}
		if a.EffortDragged {
			a.EffortValue = a.LevelValue
		} else {
			a.advanceEffortTween(now)
		}
		velocity := 0.0
		if a.EffortDragged {
			velocity = (a.LevelValue - a.LastLevelValue) / dt
		}
		a.LastLevelValue = a.LevelValue
		speed := math.Min(3.5, math.Abs(velocity))
		body := math.Min(.46, .045+speed*.17)
		lean := math.Copysign(body, velocity)
		approach(&a.EffortBody, body, 30)
		approach(&a.EffortLean, lean, 30)
		approach(&a.EffortPress, .96, 40)
		approach(&a.EffortBoost, 1+math.Min(2.2, .55+speed*.6), 20)
	} else {
		if a.EffortPressed {
			a.EffortPressed = false
			a.EffortDragged = false
			a.startEffortTween(a.LevelValue, now)
		} else if math.Abs(a.LevelValue-a.EffortTarget) > 0.0005 {
			a.startEffortTween(a.LevelValue, now)
		}
		a.advanceEffortTween(now)
		a.LastLevelValue = a.LevelValue
		approach(&a.EffortPress, 1, 12)
		approach(&a.EffortBody, 0, 5)
		approach(&a.EffortLean, 0, 5)
		approach(&a.EffortBoost, 1, 3)
	}
	if n := a.levelCount(); n > 1 {
		if a.EffortValue < 0 {
			a.EffortValue = 0
		}
		if hi := float64(n - 1); a.EffortValue > hi {
			a.EffortValue = hi
		}
	}
}

// EffortParticles 是参考设计固定的 64 颗微粒散布。
var EffortParticles = MakeEffortParticles()

// EffortEase 把滑杆进度映射为强度档位的缓动曲线。
func EffortEase(t float64) float64 {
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

// MakeEffortParticles 生成强度滑杆的粒子初始状态。
func MakeEffortParticles() []effortParticle {
	particles := make([]effortParticle, 64)
	for i := range particles {
		particles[i] = effortParticle{
			X:     float32(math.Mod(float64(i)*0.61803398875, 1)),
			Y:     float32(math.Mod(float64(i)*0.754877666, 1)),
			Size:  float32(0.35 + float64(i%5)*0.13),
			Speed: float32(0.3 + float64(i%7)*0.1),
		}
	}
	return particles
}

// effortParticle 是滑杆漂移尘埃中的一颗微粒。
type effortParticle struct {
	X, Y, Size, Speed float32
}
