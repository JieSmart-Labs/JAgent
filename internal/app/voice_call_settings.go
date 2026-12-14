package app

import (
	"os/exec"
	"runtime"
	"strings"
	"sync"

	"jagent/internal/logx"
)

// voiceListOnce 与 voiceList 缓存系统音色表：设置页每帧都会重组下拉项，
// 每次都起一次 say 子进程太重。
var (
	voiceListOnce sync.Once
	voiceList     []sayVoice
)

// VoiceCallVoiceOptions 返回可选的播报音色下拉项，第一项是「系统默认」。
//
// 音色来自系统的 say -v '?'（macOS），只列出中文与英文，按系统给出的顺序。
// 取不到时只留「系统默认」，让用户至少能改回默认而不是看到一个空下拉。
func (a *App) VoiceCallVoiceOptions() []string {
	labels := []string{voiceCallDefaultLabel}
	for _, v := range sayVoices() {
		labels = append(labels, v.label)
	}
	return labels
}

// voiceCallDefaultLabel 是「系统默认音色」在下拉里显示的文字。
const voiceCallDefaultLabel = "系统默认"

// VoiceCallVoiceOfLabel 把下拉文字还原成音色名；「系统默认」返回空串。
func (a *App) VoiceCallVoiceOfLabel(label string) string {
	if label == voiceCallDefaultLabel {
		return ""
	}
	for _, v := range sayVoices() {
		if v.label == label {
			return v.name
		}
	}
	return ""
}

// SetVoiceCallVoice 选择播报音色并落盘。空串表示系统默认。
func (a *App) SetVoiceCallVoice(name string) {
	name = strings.TrimSpace(name)
	if a.VoiceCallVoice == name {
		return
	}
	a.VoiceCallVoice = name
	logx.Noticef("voice", "call voice=%q", name)
	a.SaveSettings()
}

// SyncVoiceCallVoicePick 让下拉框显示当前音色。
func (a *App) SyncVoiceCallVoicePick() {
	a.VoiceCallVoicePick = voiceCallDefaultLabel
	for _, v := range sayVoices() {
		if v.name == a.VoiceCallVoice {
			a.VoiceCallVoicePick = v.label
			break
		}
	}
}

// SetVoiceCallGap 设置判停阈值（毫秒），夹进可选区间后落盘。
func (a *App) SetVoiceCallGap(ms int) {
	ms = clampCallGap(ms)
	if a.VoiceCallGap == ms {
		return
	}
	a.VoiceCallGap = ms
	logx.Noticef("voice", "call gap=%dms", ms)
	a.SaveSettings()
}

// SetVoiceCallSpeakWork 打开或关闭后台任务的朗读并落盘。
func (a *App) SetVoiceCallSpeakWork(on bool) {
	if a.VoiceCallSpeakWork == on {
		return
	}
	a.VoiceCallSpeakWork = on
	logx.Noticef("voice", "call speak work=%v", on)
	a.SaveSettings()
}

// VoiceCallModelOptions 返回通话模型下拉项，第一项是「跟随当前模型」，
// 后面是本轮可用模型的「提供商 · 模型」。
func (a *App) VoiceCallModelOptions() []string {
	labels := []string{voiceCallFollowLabel}
	for _, p := range a.Providers {
		for _, m := range p.Models {
			labels = append(labels, voiceCallModelLabel(p.Name, m.Name))
		}
	}
	return labels
}

// voiceCallFollowLabel 是「跟随当前模型」在下拉里显示的文字。
const voiceCallFollowLabel = "跟随当前模型"

// voiceCallModelLabel 是模型下拉项的显示文字。
func voiceCallModelLabel(providerName, modelName string) string {
	return providerName + " · " + modelName
}

// SyncVoiceCallModelPick 让下拉框显示当前通话模型。
func (a *App) SyncVoiceCallModelPick() {
	a.VoiceCallModelPick = voiceCallFollowLabel
	if a.VoiceCallProvider == "" || a.VoiceCallModel == "" {
		return
	}
	for _, p := range a.Providers {
		if p.ID != a.VoiceCallProvider {
			continue
		}
		for _, m := range p.Models {
			if m.ID == a.VoiceCallModel {
				a.VoiceCallModelPick = voiceCallModelLabel(p.Name, m.Name)
				return
			}
		}
	}
}

// SetVoiceCallModelPick 按下拉文字选择通话模型；「跟随当前模型」清空两者。
func (a *App) SetVoiceCallModelPick(label string) {
	if label == voiceCallFollowLabel {
		if a.VoiceCallProvider == "" && a.VoiceCallModel == "" {
			return
		}
		a.VoiceCallProvider, a.VoiceCallModel = "", ""
		logx.Noticef("voice", "call model follows current")
		a.SaveSettings()
		return
	}
	for _, p := range a.Providers {
		for _, m := range p.Models {
			if voiceCallModelLabel(p.Name, m.Name) != label {
				continue
			}
			if a.VoiceCallProvider == p.ID && a.VoiceCallModel == m.ID {
				return
			}
			a.VoiceCallProvider, a.VoiceCallModel = p.ID, m.ID
			logx.Noticef("voice", "call model=%s/%s", p.ID, m.ID)
			a.SaveSettings()
			return
		}
	}
}

// sayVoice 是一个系统语音合成音色。
type sayVoice struct {
	name  string // say -v 用的音色名
	label string // 下拉里显示的文字，带语言
}

// sayVoices 列出系统里可用的中文与英文音色，结果缓存到进程结束：音色表
// 在一次运行里不会变，而设置页每帧都会重组下拉项。
func sayVoices() []sayVoice {
	voiceListOnce.Do(func() {
		if runtime.GOOS != "darwin" {
			return
		}
		out, err := exec.Command("say", "-v", "?").Output()
		if err != nil {
			logx.Warnf("voice", "list say voices: %v", logx.SafeError(err))
			return
		}
		voiceList = parseSayVoices(string(out))
	})
	return voiceList
}

// parseSayVoices 解析 say -v '?' 的输出。每行形如：
//
//	Tingting            zh_CN    # 你好！我叫Tingting。
//
// 只留中文与英文；同名的只留第一个。
func parseSayVoices(out string) []sayVoice {
	var list []sayVoice
	seen := make(map[string]bool)
	for _, line := range strings.Split(out, "\n") {
		hash := strings.Index(line, "#")
		if hash >= 0 {
			line = line[:hash]
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		locale := fields[len(fields)-1]
		lang := locale[:min(len(locale), 2)]
		if lang != "zh" && lang != "en" {
			continue
		}
		// 名字可能带空格（如 "Grandma (Enhanced)"），取语言字段之前的全部。
		name := strings.TrimSpace(strings.Join(fields[:len(fields)-1], " "))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		list = append(list, sayVoice{name: name, label: name + " · " + langLabel(lang)})
	}
	return list
}

// langLabel 把语言代码写成中文。
func langLabel(lang string) string {
	if lang == "zh" {
		return "中文"
	}
	return "英文"
}
