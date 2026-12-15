package settings

import (
	"strconv"

	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// voiceCallSettings 是语音通话的分区：引擎模式、本地语音包、音色、判停灵敏度、
// 后台朗读开关与闲聊模型。
func voiceCallSettings(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "通话").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "本地离线全双工对话，边聊边委派后台工作并实时听取进展。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2)

	ui.Box(c).FillWidth().MarginTop(16).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.20)).
		Children(func() {
			settingsRow(a, c, "通话引擎", "自动优先使用本地离线全双工（带回声消除）；未装语音包时回退系统识别。", func() {
				a.SyncVoiceCallBackendPick()
				if ui.Select(c, &a.VoiceCallBackendPick, a.VoiceCallBackendOptions()).
					Width(198).Height(32).Label("通话引擎").Changed() {
					a.SetVoiceCallBackendPick(a.VoiceCallBackendPick)
				}
			})
			settingsDivider(c, 0.4)
			callBundleRow(a, c)
			settingsDivider(c, 0.4)
			if a.VoiceCallUsesLocalVoice() {
				settingsRow(a, c, "本地音色", "Kokoro 本地离线多语合成嗓音，支持中英混排。", func() {
					a.SyncVoiceCallLocalVoicePick()
					if ui.Select(c, &a.VoiceCallLocalVoicePick, a.VoiceCallLocalVoiceOptions()).
						Width(198).Height(32).Label("本地音色").Changed() {
						a.SetVoiceCallLocalVoicePick(a.VoiceCallLocalVoicePick)
					}
				})
			} else {
				settingsRow(a, c, "系统音色", "系统语音合成的嗓音。留空用系统默认。", func() {
					if ui.Select(c, &a.VoiceCallVoicePick, a.VoiceCallVoiceOptions()).
						Width(198).Height(32).Label("系统音色").Changed() {
						a.SetVoiceCallVoice(a.VoiceCallVoiceOfLabel(a.VoiceCallVoicePick))
					}
				})
			}
			settingsDivider(c, 0.4)
			settingsRow(a, c, "判停灵敏度", "越大等得越久。调小更快回应，但说话中途的换气可能被当成说完。", func() {
				ui.Column(c).Width(178).Gap(4).Children(func() {
					if ui.Slider(c, &a.VoiceCallGapValue, app.CallGapMin, app.CallGapMax).
						Label("判停灵敏度").Changed() {
						a.SetVoiceCallGap(int(a.VoiceCallGapValue + 0.5))
					}
					ui.Text(c, gapLabel(int(a.VoiceCallGapValue))).
						FontSize(kit.TextMeta).TextColor(t.TextMuted)
				})
			})
			settingsDivider(c, 0.4)
			settingsRow(a, c, "朗读后台任务", "后台工作子代理的结论与审批提醒也念出来；关掉只念对话回答。", func() {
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
			settingsRow(a, c, "模型", "后台工作子代理仍用主模型，不受这里影响。", func() {
				a.SyncVoiceCallModelPick()
				if ui.Select(c, &a.VoiceCallModelPick, a.VoiceCallModelOptions()).
					Width(210).Height(32).Label("通话模型").Changed() {
					a.SetVoiceCallModelPick(a.VoiceCallModelPick)
				}
			})
		})
}

func callBundleRow(a *app.App, c *ui.Context) {
	t := c.Theme()
	desc := a.CallBundleStatusLine()
	if a.CallBundleNote != "" {
		desc = a.CallBundleNote
	}
	if a.CallBundleInstalling {
		p := a.CallBundleProgress
		if p.Total > 0 {
			pct := int(p.Done * 100 / p.Total)
			desc = "正在下载" + p.Label + "… " + strconv.Itoa(pct) + "% (" + app.FormatMB(p.Done) + " / " + app.FormatMB(p.Total) + ")"
		} else if p.Label != "" {
			desc = "正在下载" + p.Label + "…"
		} else {
			desc = "正在准备下载…"
		}
	}
	settingsRow(a, c, "本地全双工语音包", desc, func() {
		if !a.SherpaAvailable() {
			ui.Text(c, "不可用").FontSize(kit.TextSmall).TextColor(t.TextMuted)
			return
		}
		if a.CallBundleInstalling {
			if ui.Button(c, "取消").Height(28).Label("取消下载本地通话语音包").Clicked() {
				a.CancelCallBundleInstall()
			}
			return
		}
		if a.SherpaStatus.CallBundleReady() {
			ui.Text(c, "已就绪").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Accent)
			return
		}
		if ui.Button(c, "下载语音包").Height(28).Label("下载本地通话语音包").Clicked() {
			a.InstallCallBundle()
		}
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
