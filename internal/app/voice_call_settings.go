package app

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"jagent/internal/logx"
	"jagent/internal/voice/sherpa"
)

// 系统音色表的缓存。
//
// 设置页每帧都会重组下拉项，而读取音色要起一次 `say -v '?'` 子进程，几十
// 毫秒起步；在视图线程上同步做会把设置页卡一下。因此加载放在后台协程里，
// 视图只读快照，首次打开时下拉暂时只有「系统默认」，读回来后在下一帧补上。
// 三份状态都由 sayVoiceMu 保护：视图每帧读，后台协程与 onMain 写。
var (
	sayVoiceMu      sync.Mutex
	sayVoiceCache   []sayVoice
	sayVoiceLoaded  bool
	sayVoiceLoading bool
)

// VoiceCallVoiceOptions 返回可选的播报音色下拉项，第一项是「系统默认」。
//
// 音色来自系统的 say -v '?'（macOS），只列出中文与英文，按系统给出的顺序。
// 音色表还没读回来时只有第一项，让用户至少能改回默认而不是看到一个空下拉。
func (a *App) VoiceCallVoiceOptions() []string {
	a.ensureSayVoices()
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
//
// 不做「与当前值相等就返回」的判断：调用方是开关控件，它在 Changed() 被
// 读取之前就把新值写进了 a.VoiceCallSpeakWork，等值判断恒为真，落盘永远
// 不会发生。这里无条件写入——开关只在新值与旧值不同时才回调。
func (a *App) SetVoiceCallSpeakWork(on bool) {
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

// sayVoices 返回当前缓存的音色表副本。视图线程每帧调用，读取开销只有
// 一次加锁与切片拷贝。
func sayVoices() []sayVoice {
	sayVoiceMu.Lock()
	defer sayVoiceMu.Unlock()
	if len(sayVoiceCache) == 0 {
		return nil
	}
	out := make([]sayVoice, len(sayVoiceCache))
	copy(out, sayVoiceCache)
	return out
}

// ensureSayVoices 在首次需要时启动一次音色表加载，之后不再重复。它必须由
// 视图线程调用：中间的 loading 标记与结果写回都在主线程串行完成，后台协程
// 只做 exec。应用退出时不需要单独取消：`say -v '?'` 是一次性的短查询，
// Shutdown 不等待它，读到结果也只会写进缓存。
func (a *App) ensureSayVoices() {
	sayVoiceMu.Lock()
	if sayVoiceLoaded || sayVoiceLoading {
		sayVoiceMu.Unlock()
		return
	}
	sayVoiceLoading = true
	sayVoiceMu.Unlock()

	go func() {
		defer a.Guard("voice", "读取系统音色")()
		list, ok := loadSayVoices()
		sayVoiceMu.Lock()
		sayVoiceCache = list
		// 只在真的拿到音色表时收尾：读取失败（say 缺失、超时）时保持
		// loaded=false，下次打开设置页还能重试。否则一次失败会把下拉永久
		// 锁在「系统默认」上，用户既看不到原因也没法恢复。
		sayVoiceLoaded = ok
		sayVoiceLoading = false
		sayVoiceMu.Unlock()
		// 音色表在设置页首次打开时才读回来；把当前音色重新对一遍，下拉
		// 才不会停留在「系统默认」。
		a.onMain(func() { a.SyncVoiceCallVoicePick() })
	}()
}

// loadSayVoices 起一次 say 列出系统音色。第二个返回值报告这次是否真的读到了
// 结果：非 macOS 与执行失败都返回 false，调用方据此决定要不要允许下次重试。
func loadSayVoices() ([]sayVoice, bool) {
	if runtime.GOOS != "darwin" {
		return nil, true // 平台不支持不是失败，不必重试
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "say", "-v", "?").Output()
	if err != nil {
		logx.Warnf("voice", "list say voices: %v", logx.SafeError(err))
		return nil, false
	}
	return parseSayVoices(string(out)), true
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

// 通话引擎下拉显示文案。
const (
	voiceCallBackendAutoLabel   = "自动（优先本地全双工）"
	voiceCallBackendLocalLabel  = "本地离线全双工"
	voiceCallBackendSystemLabel = "系统语音识别"
)

// VoiceCallBackendOptions 返回通话引擎下拉选项。
func (a *App) VoiceCallBackendOptions() []string {
	return []string{
		voiceCallBackendAutoLabel,
		voiceCallBackendLocalLabel,
		voiceCallBackendSystemLabel,
	}
}

// SyncVoiceCallBackendPick 让引擎下拉显示当前偏好。
func (a *App) SyncVoiceCallBackendPick() {
	switch normalizeCallBackend(a.VoiceCallBackend) {
	case CallBackendLocal:
		a.VoiceCallBackendPick = voiceCallBackendLocalLabel
	case CallBackendSystem:
		a.VoiceCallBackendPick = voiceCallBackendSystemLabel
	default:
		a.VoiceCallBackendPick = voiceCallBackendAutoLabel
	}
}

// SetVoiceCallBackendPick 按下拉文字切换通话引擎并落盘。
func (a *App) SetVoiceCallBackendPick(label string) {
	mode := CallBackendAuto
	switch label {
	case voiceCallBackendLocalLabel:
		mode = CallBackendLocal
	case voiceCallBackendSystemLabel:
		mode = CallBackendSystem
	}
	if normalizeCallBackend(a.VoiceCallBackend) == mode {
		return
	}
	a.VoiceCallBackend = mode
	a.SyncVoiceCallBackendPick()
	logx.Noticef("voice", "call backend=%s", mode)
	a.SaveSettings()
}

// VoiceCallUsesLocalVoice 报告当前通话设置是否优先使用本地 Kokoro 音色。
func (a *App) VoiceCallUsesLocalVoice() bool {
	mode := normalizeCallBackend(a.VoiceCallBackend)
	if mode == CallBackendLocal {
		return true
	}
	if mode == CallBackendSystem {
		return false
	}
	return a.SherpaStatus.CallTTSReady()
}

// VoiceCallLocalVoiceOptions 返回本地 Kokoro 音色下拉选项。
func (a *App) VoiceCallLocalVoiceOptions() []string {
	voices := sherpa.KokoroVoices()
	labels := make([]string, 0, len(voices))
	for _, v := range voices {
		labels = append(labels, v.Label)
	}
	return labels
}

// SyncVoiceCallLocalVoicePick 让本地音色下拉显示当前选中音色。
func (a *App) SyncVoiceCallLocalVoicePick() {
	voices := sherpa.KokoroVoices()
	if len(voices) == 0 {
		a.VoiceCallLocalVoicePick = ""
		return
	}
	a.VoiceCallLocalVoicePick = voices[0].Label
	for _, v := range voices {
		if v.Code == a.VoiceCallLocalVoice {
			a.VoiceCallLocalVoicePick = v.Label
			break
		}
	}
}

// SetVoiceCallLocalVoicePick 按下拉文字选择本地 Kokoro 音色并落盘。
func (a *App) SetVoiceCallLocalVoicePick(label string) {
	for _, v := range sherpa.KokoroVoices() {
		if v.Label != label {
			continue
		}
		if a.VoiceCallLocalVoice == v.Code {
			return
		}
		a.VoiceCallLocalVoice = v.Code
		a.VoiceCallLocalVoicePick = v.Label
		logx.Noticef("voice", "call local voice=%s", v.Code)
		a.SaveSettings()
		return
	}
}

// CallBundleStatusLine 返回本地全双工通话语音包的一句话安装状态。
func (a *App) CallBundleStatusLine() string {
	if !a.SherpaAvailable() {
		return "当前平台没有对应的 sherpa-onnx 本地引擎包，将使用系统语音识别。"
	}
	st := a.SherpaStatus
	if st.CallBundleReady() {
		return "已就绪（VAD + SenseVoice + Kokoro TTS），共占用 " + FormatMB(st.Total()) + "。"
	}
	if st.CallASRReady() {
		return "本地识别已就绪，还差 Kokoro 音色模型（约 140MB）。"
	}
	return "一键下载后可完全离线全双工通话（含硬件/软件回声消除，约 350MB）。"
}

// InstallCallBundle 在后台下载并安装本地全双工通话所需的全部模型包。
func (a *App) InstallCallBundle() {
	if a.CallBundleInstalling {
		return
	}
	a.CallBundleInstalling = true
	a.CallBundleProgress = sherpa.Progress{}
	a.CallBundleNote = ""
	ctx, cancel := context.WithCancel(context.Background())
	a.callBundleCancel = cancel
	mirror := a.VoiceMirror
	go func() {
		defer a.Guard("voice", "下载本地通话语音包")()
		err := sherpa.InstallCallBundle(ctx, sherpa.InstallOptions{
			Mirror: mirror,
			Progress: func(p sherpa.Progress) {
				a.onMain(func() { a.CallBundleProgress = p })
			},
		})
		cancel()
		st := sherpa.Inspect()
		a.onMain(func() {
			a.CallBundleInstalling = false
			a.callBundleCancel = nil
			a.SherpaStatus = st
			a.SyncVoiceCallLocalVoicePick()
			switch {
			case err == nil:
				a.CallBundleNote = "本地通话语音包安装完成。"
				a.CallBundleProgress = sherpa.Progress{}
			case errors.Is(err, context.Canceled):
				a.CallBundleNote = "已取消下载。"
			default:
				a.CallBundleNote = "安装失败：" + err.Error()
			}
		})
	}()
}

// CancelCallBundleInstall 取消正在进行的本地通话语音包下载。
func (a *App) CancelCallBundleInstall() {
	if a.callBundleCancel != nil {
		a.callBundleCancel()
	}
}
