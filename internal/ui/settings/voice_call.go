package settings

import (
	"strconv"

	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// voiceCallSettings 是语音通话的分区：音色、判停灵敏度、闲聊模型与后台
// 朗读开关。
//
// 这一页只说「怎么说话」与「谁在回答」，不解释通话原理：听/判/说的
// 分工见 internal/app 的通话循环与 internal/voice 的两个子包，界面上
// 不堆说明文字。
func voiceCallSettings(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "通话").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "用开口与停顿代替按键，后台任务的进度也会念出来。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2)

	ui.Box(c).FillWidth().MarginTop(16).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.20)).
		Children(func() {
			settingsRow(a, c, "音色", "系统语音合成的嗓音。留空用系统默认。", func() {
				if ui.Select(c, &a.VoiceCallVoicePick, a.VoiceCallVoiceOptions()).
					Width(178).Height(32).Label("音色").Changed() {
					a.SetVoiceCallVoice(a.VoiceCallVoiceOfLabel(a.VoiceCallVoicePick))
				}
			})
			settingsDivider(c, 0.4)
			settingsRow(a, c, "判停灵敏度", "越大等得越久。调小更快回应，但说话中途的换气可能被当成说完。", func() {
				ui.Column(c).Width(178).Gap(4).Children(func() {
					// 用自带外观的滑杆：只有值变了才落盘，拖动过程中不写文件。
					if ui.Slider(c, &a.VoiceCallGapValue, app.CallGapMin, app.CallGapMax).
						Label("判停灵敏度").Changed() {
						a.SetVoiceCallGap(int(a.VoiceCallGapValue + 0.5))
					}
					ui.Text(c, gapLabel(int(a.VoiceCallGapValue))).
						FontSize(kit.TextMeta).TextColor(t.TextMuted)
				})
			})
			settingsDivider(c, 0.4)
			settingsRow(a, c, "朗读后台任务", "工作通道的进度与结论也念出来；关掉只念对话回答。", func() {
				// 开关绑定的是字段本身，Changed 为真时字段已是新值，所以这里
				// 传进去的确实是刚翻过来的那一侧。落盘依赖 setter 不做「值与
				// 现状相同就返回」的前置判断：那种判断在这一处恒真，会把
				// 保存整个吞掉。
				if ui.Switch(c.Key("call-speak-work"), &a.VoiceCallSpeakWork).
					Label("朗读后台任务").Changed() {
					a.SetVoiceCallSpeakWork(a.VoiceCallSpeakWork)
				}
			})
		})

	ui.Text(c, "通话用的模型").
		FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).MarginTop(18)
	ui.Text(c, "闲聊通道要的是快，建议用小模型；留空跟随当前模型。").
		FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(2)
	ui.Box(c).FillWidth().MarginTop(8).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.20)).
		Children(func() {
			settingsRow(a, c, "模型", "工作通道仍用当前模型，不受这里影响。", func() {
				a.SyncVoiceCallModelPick()
				if ui.Select(c, &a.VoiceCallModelPick, a.VoiceCallModelOptions()).
					Width(210).Height(32).Label("通话模型").Changed() {
					a.SetVoiceCallModelPick(a.VoiceCallModelPick)
				}
			})
		})
}

// gapLabel 把判停阈值写成一句给人看的话。
func gapLabel(ms int) string {
	switch {
	case ms <= 500:
		return "灵敏 · 约 " + strconv.Itoa(ms) + " 毫秒"
	case ms <= 900:
		return "适中 · 约 " + strconv.Itoa(ms) + " 毫秒"
	default:
		return "从容 · 约 " + strconv.Itoa(ms) + " 毫秒"
	}
}
