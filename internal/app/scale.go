package app

import (
	"math"
	"strconv"

	"jagent/internal/logx"

	"github.com/egoist/mygo"
)

// 界面缩放与窗口尺寸：应用按「内容 DIP」设计（WindowWidth × WindowHeight），
// 缩放 z 只改变内容 DIP 到窗口 DIP 的兑换率，布局数值一律不变。
//
// 缩放走 ui.Context.SetZoom：视图按 1/z 布局、按 z 倍绘制，c.Size() 返回的仍
// 是内容 DIP，文字与图标按屏幕分辨率 × z 重绘所以依然锐利。因此这里算出的
// z 不需要、也不允许在布局里再乘一次——那会变成第二层倍率，读数与渲染脱节。
const (
	// MinUIScale 与 MaxUIScale 是界面缩放的区间。下限 1 保证不会把界面缩到
	// 比 1080P 基准还小（字读不动）；向上留到 2.5，只为容纳 4K@100% 这类
	// 逻辑宽度比基准宽一倍以上的屏。
	MinUIScale float32 = 1
	MaxUIScale float32 = 2.5

	// windowWorkMargin 是窗口在启动与改缩放时给屏幕边距留的余量，让窗口不
	// 贴着菜单栏与 Dock 打开。
	windowWorkMargin = 80
)

// designReferenceWidth 是设计尺寸对应的屏幕宽度：1360×780 这套尺寸是在 1080P
// （1920 逻辑宽）上定的，它同时是自动缩放的基准点。
const designReferenceWidth float32 = 1920

// uiScaleSnap 是自动推导结果的取整步长。比例算出的 1.333 这类值取到 1.35，
// 界面观感不变，日志与设置里读起来是整洁的档位。
const uiScaleSnap float32 = 0.05

// clampUIScale 把任意缩放夹进 [MinUIScale, MaxUIScale]；零值与非法值按自动
// 的默认档 1 处理。
func clampUIScale(z float32) float32 {
	if math.IsNaN(float64(z)) || z <= 0 {
		return MinUIScale
	}
	return min(max(z, MinUIScale), MaxUIScale)
}

// DeriveUIScale 按屏幕工作区的逻辑宽度推导缩放：以 1080P 为基准等比放大，让
// 同一块按钮在不同分辨率的屏上占据同样的物理尺寸。
//
// 之所以只看逻辑宽度：它已经含了系统缩放（Windows 上 1080P@150% 报 1280 逻辑
// 宽），所以系统已经放大过的屏不会被这里再放大一次——逻辑宽 1920 无论来自
// 1080P@100%、2K@150% 还是 4K@200%，界面物理大小都该一致，取的都是 1。
//
// workWidth ≤ 0（取不到显示器）时按 1 处理，界面回到设计尺寸。
func DeriveUIScale(workWidth float32) float32 {
	if workWidth <= 0 {
		return 1
	}
	z := workWidth / designReferenceWidth
	// 取到步长网格再夹一次：1.333 → 1.35，5K 的 2.667 也会被 MaxUIScale 截住。
	z = float32(math.Round(float64(z/uiScaleSnap))) * uiScaleSnap
	return clampUIScale(z)
}

// ResolveUIScale 定出本次运行的缩放：choice 大于 0 表示用户显式选过档位，
// 用他的值；为 0 表示自动，按工作区宽度推导。
func ResolveUIScale(choice, workWidth float32) float32 {
	if choice > 0 {
		return clampUIScale(choice)
	}
	return DeriveUIScale(workWidth)
}

// PrimaryWorkArea 返回主显示器的工作区（DIP，已扣掉菜单栏、Dock 与任务栏）。
//
// 只能在应用就绪后、主线程上调用：mygo.Screen 要经主循环取后端，在没有窗口
// 与主循环的测试进程里会一直等下去。因此它只由 root.Run 在 WhenReady 里调
// 一次，结果存进 App.ScreenWork，之后各处读那个字段。
func PrimaryWorkArea() mygo.Rectangle {
	return mygo.Screen.PrimaryDisplay().WorkArea
}

// minWindowSize 是缩放 z 下的最小窗口尺寸（窗口 DIP）。缩放不改变窗口自身
// 尺寸的单位，所以下限必须跟着 z 走：不乘 z 的话，放大之后窗口能缩到内容区
// 只剩 1/z，侧栏与输入卡会互相挤掉。
//
// 屏幕本身放不下这个下限时以屏幕为准：让系统把窗口拉出屏幕再裁掉更糟。
func minWindowSize(z float32, work mygo.Rectangle) (minW, minH int) {
	minW = int(math.Round(float64(MinWindowWidth * z)))
	minH = int(math.Round(float64(MinWindowHeight * z)))
	if work.Width > 0 {
		if room := work.Width - windowWorkMargin; room > 0 && room < minW {
			minW = room
		}
	}
	if work.Height > 0 {
		if room := work.Height - windowWorkMargin; room > 0 && room < minH {
			minH = room
		}
	}
	return minW, minH
}

// WindowSize 按缩放 z 把设计基准的内容尺寸换算成窗口尺寸，连同最小尺寸一起
// 返回，单位都是窗口 DIP。宽高按工作区夹取：内容尺寸放大后可能超出屏幕，
// 那时让内容列自己收窄，而不是把窗口一部分放到屏幕外。
func WindowSize(z float32, work mygo.Rectangle) (w, h, minW, minH int) {
	z = clampUIScale(z)
	minW, minH = minWindowSize(z, work)
	w = int(math.Round(float64(WindowWidth * z)))
	h = int(math.Round(float64(WindowHeight * z)))
	if work.Width > 0 {
		w = min(w, work.Width-windowWorkMargin)
	}
	if work.Height > 0 {
		h = min(h, work.Height-windowWorkMargin)
	}
	return max(w, minW), max(h, minH), minW, minH
}

// UIScaleOptions 是设置页「界面缩放」的档位文案，第一项是自动。设置页的步进
// 滑杆按下标吃它，0 为自动、1..len 为各手动档位。
func UIScaleOptions() []string {
	out := make([]string, len(uiScaleChoices)+1)
	out[0] = UIScaleAutoLabel
	for i, z := range uiScaleChoices {
		out[i+1] = UIScaleLabel(z)
	}
	return out
}

// UIScaleAutoLabel 是自动档在设置页里的文案。
const UIScaleAutoLabel = "自动（跟随屏幕）"

// uiScaleChoices 是设置页步进滑杆的手动档位：100% 到 150%，每 10% 一档，最后
// 一档补到 150%。它只是用户手动能选的区间，不是缩放的上限——自动推导仍按屏幕
// 走到 200%（4K）与 250%（5K 封顶），见 DeriveUIScale。
var uiScaleChoices = []float32{1, 1.1, 1.2, 1.3, 1.5}

// snapUIScaleChoice 把任意档位吸到最近的手动档位上。0 与非法值（NaN）表示
// 自动，一律返回 0。等距时取较大的档（`<=`）：1.25 这种正中值往上取 130%，
// 界面偏大更好读。
//
// 旧版本存过的档位（例如 135%）不在新列表里，吸到最近的 130%：设置页的步进
// 滑杆只有这几格，留着列表外的值会让滑杆与状态行对不上实际缩放。
func snapUIScaleChoice(choice float32) float32 {
	if math.IsNaN(float64(choice)) || choice <= 0 {
		return 0
	}
	best := uiScaleChoices[0]
	for _, z := range uiScaleChoices {
		if math.Abs(float64(z-choice)) <= math.Abs(float64(best-choice)) {
			best = z
		}
	}
	return best
}

// UIScaleLabel 把一个缩放写成百分比文案，供下拉框与状态行共用。
func UIScaleLabel(z float32) string {
	return strconv.Itoa(int(math.Round(float64(z*100)))) + "%"
}

// UIScaleOfIndex 把设置页滑杆的下标还原成档位：0 是自动，1..len 对应各手动
// 档位；越界按自动处理，避免升级后停在不存在的档位上。
func UIScaleOfIndex(index int) float32 {
	if index <= 0 || index > len(uiScaleChoices) {
		return 0
	}
	return uiScaleChoices[index-1]
}

// UIScaleIndexOf 把档位还原成步进滑杆下标，作为 UIScaleOfIndex 的反函数。
// 自动与列表外的档位都吸到最近的一格；0 表示自动。
func UIScaleIndexOf(choice float32) int {
	if choice <= 0 {
		return 0
	}
	choice = snapUIScaleChoice(choice)
	for i, z := range uiScaleChoices {
		if z == choice {
			return i + 1
		}
	}
	return 0
}

// SyncUIScalePick 让设置页步进滑杆停在当前档位上。选择之后 SetUIScale 会改写
// UIScaleChoice，这里只在两处不一致时写入，避免每帧都动控件绑定的值。
func (a *App) SyncUIScalePick() {
	if want := UIScaleIndexOf(a.UIScaleChoice); a.UIScalePick != want {
		a.UIScalePick = want
	}
}

// SetUIScale 应用用户选的界面缩放档位，0 表示回到自动。手动档先吸到步进滑杆
// 的格子上，保证设置页的位置与状态行对得上。
//
// 它保持窗口里已经排好的内容尺寸不变地换算窗口尺寸：在 1360 内容宽下把档位
// 从 100% 提到 110%，若不换算，内容 DIP 会掉到 1236，侧栏与输入卡会互相挤掉。
//
// 屏幕工作区取启动时缓存的 a.ScreenWork，不在选择时再问系统：mygo.Screen 要
// 主循环才答得上，而这条路径在测试里也会走到。
func (a *App) SetUIScale(choice float32) {
	choice = snapUIScaleChoice(choice)
	a.UIScaleChoice = min(choice, MaxUIScale)
	z := ResolveUIScale(a.UIScaleChoice, float32(a.ScreenWork.Width))
	old := a.UIScale
	a.UIScale = z
	logx.Infof("app", "ui scale=%s choice=%s", UIScaleLabel(z), UIScaleChoiceLabel(a.UIScaleChoice))

	if a.Win == nil || z == old || old <= 0 {
		a.savePreferences()
		return
	}
	// 缩放只改内容 DIP 与窗口 DIP 的兑换率：把当前内容尺寸按新缩放换算成窗口
	// 尺寸，界面元素的实际大小变了，但布局比例不变。
	cw, ch := a.Win.ContentSize()
	nw := int(math.Round(float64(cw) / float64(old) * float64(z)))
	nh := int(math.Round(float64(ch) / float64(old) * float64(z)))
	_, _, minW, minH := WindowSize(z, a.ScreenWork)
	a.Win.SetMinimumSize(minW, minH)
	a.Win.SetContentSize(max(nw, minW), max(nh, minH))
	a.savePreferences()
	a.Win.Update(func() {})
}

// UIScaleChoiceLabel 把用户的档位写成文案，0 表示自动。
func UIScaleChoiceLabel(choice float32) string {
	if choice <= 0 {
		return "auto"
	}
	return UIScaleLabel(choice)
}
