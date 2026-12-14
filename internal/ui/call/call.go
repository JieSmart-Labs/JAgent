// Package call 画语音通话的浮层：一张居中偏下的毛玻璃卡，从上到下是说话
// 环、状态行、后台任务列表与两颗底部按钮。
//
// 它只读 App 的通话状态与活动汇总，不改任何东西——挂断与停止工作都调 App
// 的导出方法。浮层排在对话列之后、弹层之前，所以悬在消息之上但不挡设置
// 这类真正的模态。
package call

import (
	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// 浮层尺寸。宽 420 够放下两行状态与三条任务，再宽就会盖住消息两侧的留白；
// 内边距上下不对称是因为底部按钮不需要和顶部标题一样的呼吸。
const (
	panelWidth  = 420
	panelPadTop = 22
	panelPadX   = 22
	ringSize    = 64
)

// View 画通话浮层。通话没开时什么也不画。
func View(a *app.App, c *ui.Context) {
	if !a.CallActive() {
		return
	}
	t := c.Theme()
	w, h := c.Size()
	x := (w - panelWidth) / 2
	// 垂直位置偏下：它要靠近输入卡，又不能盖住消息的最后几行。
	y := h*0.5 + 40

	panel := ui.Column(c).Absolute().Left(x).Top(y).Width(panelWidth).
		Padding(panelPadTop, panelPadX, 16, panelPadX).Gap(14).AlignItems(ui.Center)
	kit.FrostDialog(panel, t, 30)
	panel.Radius(kit.RadiusDialog)
	panel.Children(func() {
		ring(a, c)
		statusBlock(a, c)
		if tasks, ok := backgroundTasks(a); ok {
			taskList(a, c, tasks)
		}
		buttons(a, c)
	})
}

// ring 是说话环：一圈随相位变化的圆，里面是麦克风、波形或转圈。
//
// 它不做音量可视化：识别器只给文本，不给能量。环的颜色与脉动表达的是
// 阶段（在听 / 思考 / 说话），这比一条假的音量条诚实。
func ring(a *app.App, c *ui.Context) {
	t := c.Theme()
	color := t.Accent
	switch a.CallPhase {
	case app.CallThinking:
		color = t.TextMuted
	case app.CallSpeaking:
		color = t.Accent
	}
	box := ui.Box(c).Width(ringSize).Height(ringSize).Radius(ringSize/2).
		Center().Border(2, color.Alpha(0.55)).Background(color.Alpha(0.10))
	box.Children(func() {
		icon := kit.IconMic
		switch a.CallPhase {
		case app.CallThinking:
			icon = kit.IconLoader
		case app.CallSpeaking:
			icon = kit.IconAudioWave
		}
		kit.AppIcon(c, icon, 26, color, a.CallPhase == app.CallSpeaking)
	})
}

// statusBlock 是环下面那几行字：一句状态，加上正在识别的内容。
func statusBlock(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, phaseLabel(a)).FontSize(kit.TextBody).FontWeight(600).
			TextColor(t.Text).SingleLine()
		if line := a.CallPartial; line != "" && a.CallPhase == app.CallListening {
			ui.Text(c, line).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…").MaxWidth(panelWidth - 2*panelPadX)
		}
		if a.CallNote != "" {
			kit.Callout(c, kit.ToneDanger, kit.IconCircleAlert, a.CallNote)
		}
	})
}

// phaseLabel 把相位写成一句给人看的状态。说话时带上进度，用户知道模型还有
// 多少没说完。
func phaseLabel(a *app.App) string {
	switch a.CallPhase {
	case app.CallListening:
		return "在听"
	case app.CallThinking:
		return "在想"
	case app.CallSpeaking:
		if a.Call == nil {
			return "在说"
		}
		spoken, total := a.Call.Speech()
		if total > 0 && spoken < total {
			return "在说 " + itoa(spoken) + "/" + itoa(total)
		}
		return "在说"
	default:
		return "通话中"
	}
}

// task 是浮层里的一条后台工作。
type task struct {
	title  string
	detail string
	live   bool
}

// backgroundTasks 从会话的活动汇总里取正在跑的命令与子代理，以及待办进度。
//
// 它读的是 CurrentActivity()，与输入卡上方的三颗胶囊同源：浮层只是换一个
// 更紧凑的说法，不另做一份计数。
func backgroundTasks(a *app.App) ([]task, bool) {
	act := a.CurrentActivity()
	var list []task
	for _, item := range act.Items {
		if !item.Live {
			continue
		}
		list = append(list, task{title: item.Title, detail: item.Detail, live: true})
		if len(list) >= 3 {
			break
		}
	}
	if t := act.Todo; t != nil && t.Total > 0 && t.Done < t.Total {
		list = append(list, task{
			title:  "待办 " + itoa(t.Done) + "/" + itoa(t.Total),
			detail: "",
			live:   true,
		})
	}
	return list, len(list) > 0
}

// taskList 画后台任务：每行一句标题与状态，最多三条，多出来的折成一句
// 「另有 N 项」。
func taskList(a *app.App, c *ui.Context, tasks []task) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(2).Radius(kit.RadiusControl).
		Padding(8, 10).Background(t.Surface.Alpha(0.30)).Children(func() {
		for _, item := range tasks {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(2, 0).Children(func() {
				color := t.Accent
				if !item.live {
					color = t.TextMuted
				}
				kit.AppIcon(c, kit.IconCircleDotDashed, 12, color, false)
				ui.Text(c, item.title).FontSize(kit.TextMeta).TextColor(t.Text).
					Grow(1).SingleLine().Ellipsis("…")
				if item.detail != "" {
					ui.Text(c, item.detail).FontSize(kit.TextMeta).
						TextColor(t.TextMuted).SingleLine().Ellipsis("…")
				}
			})
		}
	})
}

// buttons 是底部的「挂断」与「停止工作」。
func buttons(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(8).Justify(ui.Center).Children(func() {
		// 停止工作只在真的有后台任务时出现：没有可停的东西时按钮是噪音。
		if _, ok := backgroundTasks(a); ok {
			stop := pill(c, "停止工作", t.Text, t.SurfaceHover.Alpha(0.5))
			if stop.Clicked() {
				a.StopAllWork()
			}
		}
		hang := pill(c, "挂断", t.Danger, t.Danger.Alpha(0.14))
		if hang.Clicked() {
			a.StopVoiceCall()
		}
	})
}

// pill 画一颗底部胶囊按钮。
func pill(c *ui.Context, label string, color ui.Color, background ui.Color) ui.Element {
	b := ui.ButtonBase(c).Key("call-"+label).Height(30).Padding(0, 16).
		Radius(kit.RadiusPill(30)).AlignItems(ui.Center).
		Label(label).Cursor(ui.CursorPointer).Background(background)
	b.Children(func() {
		ui.Text(c, label).FontSize(kit.TextSmall).FontWeight(500).TextColor(color)
	})
	return b
}

// itoa 是小整数的十进制写法，避免为两处数字引入 strconv 的调用噪音。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
