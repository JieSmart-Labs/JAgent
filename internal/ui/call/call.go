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

// hoverAction 是底部胶囊按钮的悬停薄膜：胶囊浮在磨砂卡上，比安静的小按钮
// 看得清一点，与 chat 包审批按钮同一档。
const hoverAction float32 = 0.6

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
		taskList(a, c)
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
	case app.CallStarting, app.CallThinking:
		color = t.TextMuted
	case app.CallSpeaking:
		color = t.Accent
	}
	box := ui.Box(c).Width(ringSize).Height(ringSize).Radius(ringSize/2).
		Center().Border(2, color.Alpha(0.55)).Background(color.Alpha(0.10))
	box.Children(func() {
		icon := kit.IconMic
		switch a.CallPhase {
		case app.CallStarting, app.CallThinking:
			icon = kit.IconLoader
		case app.CallSpeaking:
			icon = kit.IconAudioWave
		}
		kit.AppIcon(c, icon, 26, color, a.CallPhase == app.CallSpeaking || a.CallPhase == app.CallStarting)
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
			tone := kit.ToneDanger
			if !a.CallAECActive && a.CallPhase != app.CallIdle {
				tone = kit.ToneWarning
			}
			kit.Callout(c, tone, kit.IconCircleAlert, a.CallNote)
		}
	})
}

// phaseLabel 把相位写成一句给人看的状态。说话时带上进度，用户知道模型还有
// 多少没说完。
func phaseLabel(a *app.App) string {
	switch a.CallPhase {
	case app.CallStarting:
		return "正在启动…"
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
// 更紧凑的说法，不另做一份计数。命令与子代理在 live 里，待办单独放在 todo：
// 待办是进度而不是「正在跑的工作」，不该占掉三条任务里的一条。
func backgroundTasks(a *app.App) (live []task, todo *task) {
	act := a.CurrentActivity()
	for _, item := range act.Items {
		if !item.Live {
			continue
		}
		live = append(live, task{title: item.Title, detail: item.Detail, live: true})
	}
	if t := act.Todo; t != nil && t.Total > 0 && t.Done < t.Total {
		todo = &task{title: "待办 " + itoa(t.Done) + "/" + itoa(t.Total), live: true}
	}
	return live, todo
}

// taskRow 画一条后台工作：状态图标、标题与可选详情。
func taskRow(c *ui.Context, t *ui.Theme, item task) {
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

// taskList 画后台任务：命令与子代理每行一句标题与状态，最多三条，多出来的
// 折成一句「另有 N 项」；待办进度另占最后一行，不参与三条的计数。浮层只给
// 一眼可读的摘要，不在这里翻全量清单。
func taskList(a *app.App, c *ui.Context) {
	t := c.Theme()
	live, todo := backgroundTasks(a)
	if len(live) == 0 && todo == nil {
		return
	}
	const shown = 3
	visible := live
	if len(visible) > shown {
		visible = visible[:shown]
	}
	ui.Column(c).FillWidth().Gap(2).Radius(kit.RadiusControl).
		Padding(8, 10).Background(t.Surface.Alpha(0.30)).Children(func() {
		for _, item := range visible {
			taskRow(c, t, item)
		}
		if rest := len(live) - len(visible); rest > 0 {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(2, 0).Children(func() {
				kit.AppIcon(c, kit.IconCircleDotDashed, 12, t.TextMuted, false)
				ui.Text(c, "另有 "+itoa(rest)+" 项").FontSize(kit.TextMeta).
					TextColor(t.TextMuted).SingleLine()
			})
		}
		if todo != nil {
			taskRow(c, t, *todo)
		}
	})
}

// buttons 是底部的「挂断」与「停止工作」。
func buttons(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(8).Justify(ui.Center).Children(func() {
		// 停止工作只在真的有后台任务时出现：没有可停的东西时按钮是噪音。
		if live, todo := backgroundTasks(a); len(live) > 0 || todo != nil {
			stop := pill(c, "停止工作", nil, t.Text, t.TextMuted, t.SurfaceHover.Alpha(hoverAction))
			if stop.Clicked() {
				a.StopAllWork()
			}
		}
		hang := pill(c, "挂断", kit.IconPhoneHangUp, t.Danger, t.Danger, t.Danger.Alpha(0.14))
		if hang.Clicked() {
			a.StopVoiceCall()
		}
	})
}

// pill 画一颗底部胶囊按钮：可选的图标、文字与底色由调用方给，悬停时底色向
// 文字色加深一档，按下回缩。底色走 HoverTint 而不是 Background，指针进出才
// 是补间而不是硬切。按钮的 key 取动作名，同一帧里两个按钮不会争一段动效。
func pill(c *ui.Context, label string, icon kit.Icon, color, iconTint, background ui.Color) ui.Element {
	b := ui.ButtonBase(c).Key("call-"+label).Height(30).Padding(0, 16).
		Radius(kit.RadiusPill(30)).Gap(6).AlignItems(ui.Center).
		Label(label).Cursor(ui.CursorPointer)
	b.Background(kit.HoverTint(b, background, background.Mix(color, 0.16)))
	b.Children(func() {
		if icon != nil {
			kit.AppIcon(c, icon, 14, iconTint, b.Hovered())
		}
		ui.Text(c, label).FontSize(kit.TextSmall).FontWeight(500).TextColor(color)
	})
	return kit.PressFeedback(b)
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
