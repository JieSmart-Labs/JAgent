package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
	"unicode"

	"jagent/internal/asr"
	"jagent/internal/logx"
	"jagent/internal/voice/recorder"
	"jagent/internal/voice/sherpa"

	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui/richtext"
)

// VoiceRecognizer 是语音输入使用的识别引擎。它把 asr.Recognizer 收窄成
// 应用需要的三项：列设备、查语言资产、录一次音。测试用它换成假实现。
type VoiceRecognizer interface {
	Devices() ([]asr.Device, error)
	Status(ctx context.Context, locale string) (asr.Status, error)
	Transcribe(ctx context.Context, opts asr.Options, onPartial func(text string)) (asr.Result, error)
	Stop() error
}

// VoicePhase 是麦克风按钮所处的状态。
type VoicePhase int

// 状态值：VoiceIdle 是零值，代表引擎就绪且没有在录音。VoiceUnavailable
// 不存进状态，由 Voice 为空推导出来，所以不参与零值语义。
const (
	VoiceIdle VoicePhase = iota
	VoiceStarting
	VoiceRecording
	VoiceTranscribing
	VoiceUnavailable
)

// voiceTapThreshold 区分「点按切换」与「按住说话」：按下时间短于它、并且
// 在松开时仍按住过短，就锁定为持续录音；否则松开即结束。
const voiceTapThreshold = 300 * time.Millisecond

// VoiceEngineName 是当前选中引擎的显示名。选了外挂引擎但没装好时也如实
// 说出它，让设置页的提示与选择一致。
func (a *App) VoiceEngineName() string {
	if a.VoiceEngine == EngineSherpa {
		return EngineName(EngineSherpa)
	}
	if a.Voice == nil {
		return ""
	}
	return asr.EngineName(a.VoiceStatus.Engine)
}

// SetVoiceEngine 切换引擎并存进偏好；切到外挂引擎时顺带刷一次安装状态。
func (a *App) SetVoiceEngine(k EngineKind) {
	if a.VoiceEngine == k {
		return
	}
	a.VoiceEngine = k
	logx.Noticef("voice", "engine=%s", k)
	a.SaveSettings()
	a.RefreshSherpaStatus()
}

// RefreshSherpaStatus 重新统计外挂引擎的安装状态。
func (a *App) RefreshSherpaStatus() {
	go func() {
		defer a.Guard("voice", "检查 sherpa 安装状态")()
		st := sherpa.Inspect()
		a.onMain(func() { a.SherpaStatus = st })
	}()
}

// InstallSherpa 在后台下载并安装外挂引擎与模型，进度写进 SherpaProgress。
func (a *App) InstallSherpa() {
	if a.SherpaInstalling {
		return
	}
	a.SherpaInstalling = true
	a.SherpaProgress = sherpa.Progress{}
	a.SherpaNote = ""
	ctx, cancel := context.WithCancel(context.Background())
	a.sherpaCancel = cancel
	mirror := a.VoiceMirror
	go func() {
		defer a.Guard("voice", "下载 sherpa 引擎")()
		err := sherpa.Install(ctx, sherpa.InstallOptions{
			Mirror: mirror,
			Progress: func(p sherpa.Progress) {
				a.onMain(func() { a.SherpaProgress = p })
			},
		})
		cancel()
		st := sherpa.Inspect()
		a.onMain(func() {
			a.SherpaInstalling = false
			a.sherpaCancel = nil
			a.SherpaStatus = st
			switch {
			case err == nil:
				a.SherpaNote = "安装完成。"
				a.SherpaProgress = sherpa.Progress{}
			case errors.Is(err, context.Canceled):
				a.SherpaNote = "已取消下载。"
			default:
				a.SherpaNote = "安装失败：" + err.Error()
			}
		})
	}()
}

// CancelSherpaInstall 取消正在进行的下载。
func (a *App) CancelSherpaInstall() {
	if a.sherpaCancel != nil {
		a.sherpaCancel()
	}
}

// RemoveSherpa 删除已安装的引擎与模型；先挂断通话释放可能占用的动态库句柄
// （Windows 下未关闭 DLL 会导致删除失败）。
func (a *App) RemoveSherpa() {
	if a.CallActive() {
		a.StopVoiceCall()
	}
	if err := sherpa.Remove(); err != nil {
		a.SherpaNote = "删除失败：" + err.Error()
		logx.Warnf("voice", "remove sherpa: %v", logx.SafeError(err))
		return
	}
	a.SherpaNote = "已删除。"
	a.CallBundleNote = ""
	logx.Noticef("voice", "remove sherpa")
	a.RefreshSherpaStatus()
}

// EngineKind 是选中的语音引擎。
type EngineKind string

const (
	// EngineApple 是系统内置识别：零配置、在本机识别，是所有平台的默认。
	EngineApple EngineKind = "apple"
	// EngineSherpa 是外挂的 sherpa-onnx 引擎，需要先下载引擎库与模型。
	EngineSherpa EngineKind = "sherpa"
)

// EngineName 是引擎的显示名。
func EngineName(k EngineKind) string {
	if k == EngineSherpa {
		return "sherpa-onnx（外挂）"
	}
	return "系统语音识别"
}

// SherpaReady 报告外挂引擎是否已装好可用。
func (a *App) SherpaReady() bool { return sherpa.Inspect().Ready() }

// SherpaVersionLabel 是外挂引擎的版本标签。
func SherpaVersionLabel() string { return "sherpa-onnx " + sherpa.Version }

// SherpaStatusLine 是安装状态的一句话说明。
func (a *App) SherpaStatusLine() string {
	if !a.SherpaAvailable() {
		return "这个平台没有对应的引擎包，暂时只能用系统识别。"
	}
	st := a.SherpaStatus
	switch st.State {
	case sherpa.Installed:
		return "已安装 " + SherpaVersionLabel() + "，占用 " + FormatMB(st.Total()) + "。"
	case sherpa.Partial:
		return "安装不完整（引擎 " + FormatMB(st.EngineBytes) + "，模型 " + FormatMB(st.ModelBytes) + "），重新下载即可修复。"
	default:
		return "需要下载引擎（约 43MB）与中文模型（约 158MB）。"
	}
}

// SherpaAvailable 报告当前平台有没有可下载的引擎包。
func (a *App) SherpaAvailable() bool {
	_, err := sherpa.Engine()
	return err == nil
}

// RequestRemoveSherpa 打开统一的删除确认框，确认后才删引擎与模型。
func (a *App) RequestRemoveSherpa() {
	status := sherpa.Inspect()
	if status.State == sherpa.Missing {
		return
	}
	a.ConfirmKind = ConfirmSherpa
	a.ConfirmID = ""
	a.ConfirmName = SherpaVersionLabel()
	a.ConfirmIndex = -1
	a.ConfirmOpen = true
}

// FormatMB 把字节数写成 MB 或 GB，供设置页显示体积。
func FormatMB(n int64) string {
	if n <= 0 {
		return "0 MB"
	}
	mb := float64(n) / (1 << 20)
	if mb >= 1024 {
		return fmt.Sprintf("%.1f GB", mb/1024)
	}
	return fmt.Sprintf("%.0f MB", mb)
}

// VoicePhase 返回麦克风按钮应显示的状态。
func (a *App) VoicePhase() VoicePhase {
	if a.Voice == nil && a.VoiceEngine != EngineSherpa {
		return VoiceUnavailable
	}
	return a.voicePhase
}

// VoiceElapsed 是当前这次录音已经持续的时长，用于按钮上的计时。
func (a *App) VoiceElapsed() time.Duration {
	if a.voicePhase != VoiceRecording || a.voiceStartedAt.IsZero() {
		return 0
	}
	return a.Now.Sub(a.voiceStartedAt)
}

// VoiceNote 是输入卡上要提示的一句话，空表示没有提示。
func (a *App) VoiceNote() string { return a.voiceNote }

// DismissVoiceNote 收起输入卡上的语音提示。
func (a *App) DismissVoiceNote() { a.voiceNote = "" }

// InitVoice 建立识别引擎。系统识别不可用时保持 a.Voice 为空；外挂引擎的
// 安装状态无论如何都查一次，因为它不依赖系统识别。
func (a *App) InitVoice() {
	a.RefreshSherpaStatus()
	rec, err := asr.NewRecognizer()
	if errors.Is(err, errors.ErrUnsupported) {
		logx.Infof("voice", "no system recognizer on this platform")
		return
	}
	if err != nil {
		logx.Warnf("voice", "recognizer unavailable: %v", logx.SafeError(err))
		return
	}
	a.Voice = rec
	a.voicePhase = VoiceIdle
	// 语言在主线程取一份快照再交给协程：偏好在视图线程改，后台协程直读
	// 字段会与它竞争。
	locale := a.VoiceLocale
	go func() {
		defer a.Guard("voice", "读取语音识别状态")()
		st, err := rec.Status(context.Background(), locale)
		if err != nil {
			logx.Warnf("voice", "status: %v", logx.SafeError(err))
			return
		}
		a.onMain(func() { a.VoiceStatus = st })
	}()
}

// RefreshVoiceDevices 在后台读一次输入设备列表，供设置页的下拉框使用。
func (a *App) RefreshVoiceDevices() {
	rec := a.Voice
	if rec == nil {
		return
	}
	a.VoiceDeviceBusy = true
	go func() {
		defer a.Guard("voice", "读取输入设备")()
		devices, err := rec.Devices()
		a.onMain(func() {
			a.VoiceDeviceBusy = false
			if err != nil {
				a.VoiceDevicesErr = err.Error()
				logx.Warnf("voice", "devices: %v", logx.SafeError(err))
				return
			}
			a.VoiceDevices = devices
			a.VoiceDevicesErr = ""
		})
	}()
}

// RefreshVoiceStatus 在后台重新查一次引擎与语言资产，供设置页显示。
func (a *App) RefreshVoiceStatus() {
	rec := a.Voice
	if rec == nil {
		return
	}
	locale := a.VoiceLocale
	go func() {
		defer a.Guard("voice", "读取语音识别状态")()
		st, err := rec.Status(context.Background(), locale)
		if err != nil {
			logx.Warnf("voice", "status: %v", logx.SafeError(err))
			return
		}
		a.onMain(func() { a.VoiceStatus = st })
	}()
}

// SetVoiceLocale 切换识别语言并存进偏好；空值表示跟随系统。
//
// 系统引擎对部分语言只能联网识别，这时先弹出确认框问一次，避免在用户不知情
// 时把音频发给 Apple；确认后才写入。sherpa 是离线引擎，直接生效。
func (a *App) SetVoiceLocale(locale string) {
	if a.VoiceLocale == locale {
		return
	}
	if a.VoiceEngine != EngineSherpa && a.voiceLocaleNeedsRemote(locale) {
		a.ConfirmKind = ConfirmRemoteLocale
		a.ConfirmID = locale
		a.ConfirmName = VoiceLocaleLabel(locale)
		a.ConfirmIndex = -1
		a.ConfirmOpen = true
		return
	}
	a.applyVoiceLocale(locale)
}

// applyVoiceLocale 直接把语言写进偏好并刷新状态，不再问一次。
func (a *App) applyVoiceLocale(locale string) {
	a.VoiceLocale = locale
	logx.Noticef("voice", "locale=%q", locale)
	a.SaveSettings()
	a.RefreshVoiceStatus()
}

// voiceLocaleNeedsRemote 同步问一次引擎：这个语言是否只能联网识别。查询失败
// 时按需要联网处理，宁可多问一次，也不静默上传。
func (a *App) voiceLocaleNeedsRemote(locale string) bool {
	if a.Voice == nil {
		return false
	}
	st, err := a.Voice.Status(context.Background(), locale)
	if err != nil {
		logx.Warnf("voice", "status for locale: %v", logx.SafeError(err))
		return true
	}
	return st.Remote
}

// SetVoiceDevice 切换输入设备并存进偏好；空值表示系统默认。
func (a *App) SetVoiceDevice(id string) {
	if a.VoiceDevice == id {
		return
	}
	a.VoiceDevice = id
	logx.Noticef("voice", "device=%q", logx.SafeText(id, 60))
	a.SaveSettings()
}

// ToggleVoice 是麦克风按钮被点击时的动作。它处理「点按」语义：从空闲开始
// 录音、录音中停止；按住与松开由 VoicePress 处理。
func (a *App) ToggleVoice() {
	switch a.voicePhase {
	case VoiceIdle:
		a.startVoiceLocked()
	case VoiceRecording:
		a.stopVoice()
	}
}

// VoicePress 由视图每帧传入麦克风按钮是否被按住，用边沿驱动「按住说话」：
// 按下开始录音，按住满阈值后松开即结束；短点松开则锁定继续录音。
func (a *App) VoicePress(pressed bool) {
	switch {
	case pressed && !a.voiceDown:
		a.voiceDown = true
		a.voicePressAt = a.Now
		if a.voicePhase == VoiceIdle {
			a.startVoice()
		}
	case !pressed && a.voiceDown:
		a.voiceDown = false
		if a.voiceLocked {
			// 锁定录音时，松开不代表结束；再点一次才停。
			return
		}
		if a.voicePhase == VoiceStarting || a.voicePhase == VoiceRecording {
			if a.Now.Sub(a.voicePressAt) < voiceTapThreshold {
				// 短点：锁定录音，用户再点一下才结束。
				a.voiceLocked = true
				return
			}
			a.stopVoice()
		}
	}
}

// voiceReady 报告现在可以开始一次新的录音。
func (a *App) voiceReady() bool { return a.voicePhase == VoiceIdle }

// startVoiceLocked 让一次点击直接进入锁定录音，跳过「按住松开即停」的路径。
func (a *App) startVoiceLocked() {
	a.voiceLocked = true
	a.startVoice()
}

// startVoice 按选中的引擎开始一次识别，不阻塞视图线程。Apple 引擎在原生侧
// 自己采集与识别；sherpa 引擎先由 ffmpeg 录音成 WAV，再交给子进程识别。
func (a *App) startVoice() {
	if !a.voiceReady() {
		return
	}
	if a.VoiceEngine == EngineSherpa && !a.SherpaReady() {
		// 引擎没装好时直接提示，不去起录音进程。
		a.voiceNote = "sherpa-onnx 还没下载完，请到设置的「语音」里安装。"
		return
	}
	if a.VoiceEngine == EngineSherpa {
		a.startSherpaVoice()
		return
	}
	rec := a.Voice
	if rec == nil {
		return
	}
	a.voicePhase = VoiceStarting
	a.voiceNote = ""
	a.voiceStartedAt = a.Now
	// 序号在发起时取：切会话或新建对话会自增它，让这次的结果作废。
	seq := a.voiceSeq
	// 语言、设备与识别器引用都在主线程取快照再交给协程：偏好在视图线程
	// 改，后台直读字段会与它竞争。
	locale, device := a.VoiceLocale, a.VoiceDevice
	logx.Noticef("voice", "start engine=apple locale=%q device=%q", locale, logx.SafeText(device, 60))
	go func() {
		defer a.Guard("voice", "录音与识别")()
		a.requestVoicePermission()
		a.onMain(func() {
			if a.voicePhase != VoiceStarting {
				// 权限申请期间用户已经取消，不再开始。
				return
			}
			a.voicePhase = VoiceRecording
			a.voiceStartedAt = a.Now
		})
		ctx, cancel := context.WithCancel(context.Background())
		a.onMain(func() { a.voiceCancel = cancel })
		// 语音输入是一次性听写，不需要中间结果；语音通话走自己的监听实现。
		res, err := rec.Transcribe(ctx, asr.Options{DeviceID: device, Locale: locale}, nil)
		cancel()
		a.onMain(func() { a.finishVoice(seq, res, err) })
	}()
}

// startSherpaVoice 走外挂引擎：ffmpeg 录音到 WAV，停下后交给子进程识别。
func (a *App) startSherpaVoice() {
	a.voicePhase = VoiceStarting
	a.voiceNote = ""
	a.voiceStartedAt = a.Now
	// ffmpeg 的 avfoundation 序号与系统识别的 CoreAudio ID 不是一套，
	// 这里换算成它认的形式；算不出来就用系统默认输入。
	device := a.sherpaDevice()
	stop := make(chan struct{})
	a.voiceStop = stop
	seq := a.voiceSeq
	logx.Noticef("voice", "start engine=sherpa device=%q", logx.SafeText(device, 60))

	ctx, cancel := context.WithCancel(context.Background())
	a.onMain(func() { a.voiceCancel = cancel })

	// 识别语言同样先快照：sherpaLanguage 读的是偏好里的识别语言。
	language := a.sherpaLanguage()
	go func() {
		defer a.Guard("voice", "sherpa 录音与识别")()
		session, err := recorder.Start(ctx, recorder.Options{Device: device})
		if err != nil {
			a.onMain(func() {
				cancel()
				a.finishSherpa(seq, "", 0, err)
			})
			return
		}
		started := time.Now()
		a.onMain(func() {
			if a.voicePhase != VoiceStarting || a.voiceStop != stop {
				// 启动期间用户已经取消，别再录下去。
				return
			}
			a.voicePhase = VoiceRecording
			a.voiceStartedAt = a.Now
		})
		// 等用户停下：stopVoice 会关闭这次会话的 voiceStop。
		select {
		case <-stop:
		case <-ctx.Done():
			session.Discard()
			return
		}
		path, err := session.Stop(started)
		if err != nil {
			a.onMain(func() {
				cancel()
				a.finishSherpa(seq, "", time.Since(started), err)
			})
			return
		}
		a.onMain(func() { a.voicePhase = VoiceTranscribing })
		res, err := sherpa.Transcribe(ctx, path, sherpa.Options{Language: language})
		_ = os.Remove(path)
		cancel()
		a.onMain(func() { a.finishSherpa(seq, res.Text, time.Since(started), err) })
	}()
}

// sherpaDevice 把偏好里的输入设备换成 ffmpeg avfoundation 认的序号。
//
// 两种引擎的编号体系不同：系统识别用 CoreAudio 的设备 ID（如 112），ffmpeg
// 用 avfoundation 的枚举序号（如 1）。拿 CoreAudio 的 ID 当序号传给 ffmpeg
// 会录出空文件，所以外挂引擎先把名字对上，再换成序号；对不上时留空，用
// 系统默认输入。
func (a *App) sherpaDevice() string {
	if a.VoiceDevice == "" {
		return ""
	}
	if runtime.GOOS != "darwin" {
		// Windows 上 dshow 用设备名，偏好里存的正是名字，直接传。
		return a.VoiceDevice
	}
	name := ""
	for _, d := range a.VoiceDevices {
		if d.ID == a.VoiceDevice {
			name = d.Name
			break
		}
	}
	if name == "" {
		// 设备列表还没读出来，或存的 ID 已经不在了：宁可回退系统默认，也
		// 不要把 CoreAudio 的 ID 当序号传给 ffmpeg。
		return ""
	}
	return recorder.AvIndexFromName(name)
}

// sherpaLanguage 把偏好里的语言标记换成 SenseVoice 接受的值。
func (a *App) sherpaLanguage() string {
	locale := strings.ToLower(strings.TrimSpace(a.VoiceLocale))
	switch {
	case locale == "":
		return "auto"
	case strings.HasPrefix(locale, "zh"):
		return "zh"
	case strings.HasPrefix(locale, "en"):
		return "en"
	case strings.HasPrefix(locale, "ja"):
		return "ja"
	case strings.HasPrefix(locale, "ko"):
		return "ko"
	case strings.HasPrefix(locale, "yue") || strings.Contains(locale, "hk"):
		return "yue"
	}
	return "auto"
}

// finishSherpa 收尾一次外挂引擎识别。
func (a *App) finishSherpa(seq uint64, text string, elapsed time.Duration, err error) {
	if seq != a.voiceSeq {
		// 这次录音已经被丢弃（切会话、新建对话或退出），结果不再插入。
		return
	}
	a.voicePhase = VoiceIdle
	a.voiceLocked = false
	a.voiceDown = false
	a.voiceCancel = nil
	a.voiceStop = nil
	a.voiceStartedAt = time.Time{}

	if err != nil {
		switch {
		case errors.Is(err, recorder.ErrTooShort):
			a.voiceNote = "录音太短，按住多说一会儿。"
		case errors.Is(err, recorder.ErrNoFFmpeg):
			a.voiceNote = recorder.ErrNoFFmpeg.Error()
		case errors.Is(err, sherpa.ErrNotInstalled):
			a.voiceNote = "sherpa-onnx 还没安装完，请到设置的「语音」里下载。"
		case errors.Is(err, sherpa.ErrNoSpeech):
			a.voiceNote = "没有听清，再说一次试试。"
		case errors.Is(err, context.Canceled):
			return
		default:
			a.voiceNote = "语音识别失败：" + err.Error()
		}
		logx.Warnf("voice", "sherpa recognize after %v: %v", elapsed.Round(time.Millisecond), logx.SafeError(err))
		return
	}

	text = strings.TrimSpace(text)
	if text == "" {
		a.voiceNote = "没有听清，再说一次试试。"
		return
	}
	a.insertAtCaret(text)
	a.FocusComposer = true
	logx.Noticef("voice", "sherpa recognized %d chars in %v", len([]rune(text)), elapsed.Round(time.Millisecond))
}

// requestVoicePermission 在 macOS 上先要麦克风授权，其余平台由引擎自己处理。
func (a *App) requestVoicePermission() {
	ctx := context.Background()
	st, err := permissionflow.Check(permissionflow.Microphone)
	if err != nil || st == permissionflow.Granted {
		return
	}
	if _, err := permissionflow.Request(ctx, permissionflow.Microphone); err != nil {
		logx.Warnf("voice", "microphone permission: %v", logx.SafeError(err))
	}
}

// discardVoice 放弃这次录音：取消在途识别、丢弃已识别的内容，并清掉相位与
// 提示。切换会话或新建对话时调用——识别结果属于发起它的那个草稿，不能插进
// 另一条会话。没有录音在进行时是空操作。
func (a *App) discardVoice() {
	// 通话绑定发起它的会话：切会话或新建对话时一起挂断，否则识别结果会
	// 写进另一条会话，播报也还在念旧话题。
	a.StopVoiceCall()
	a.voiceSeq++
	a.voicePhase = VoiceIdle
	a.voiceLocked = false
	a.voiceDown = false
	a.voiceStartedAt = time.Time{}
	a.voiceNote = ""
	if a.voiceStop != nil {
		// 录制协程看到 ctx 取消会 Discard，不会再写回结果。
		close(a.voiceStop)
		a.voiceStop = nil
	}
	if a.voiceCancel != nil {
		a.voiceCancel()
		a.voiceCancel = nil
	}
}

// stopVoice 结束当前录音。引擎交回文本后由 finishVoice 收尾。
func (a *App) stopVoice() {
	switch a.voicePhase {
	case VoiceStarting:
		// 还没真正开始录，直接回到空闲。
		a.voicePhase = VoiceIdle
		a.voiceLocked = false
		a.voiceDown = false
		if a.voiceCancel != nil {
			a.voiceCancel()
			a.voiceCancel = nil
		}
		return
	case VoiceRecording:
		a.voicePhase = VoiceTranscribing
		if a.VoiceEngine == EngineSherpa {
			// 关掉这次会话的停止信号，录制协程会自己收尾并去识别。
			if a.voiceStop != nil {
				close(a.voiceStop)
				a.voiceStop = nil
			}
		} else if a.Voice != nil {
			if err := a.Voice.Stop(); err != nil {
				logx.Warnf("voice", "stop: %v", logx.SafeError(err))
			}
		}
	}
	a.voiceLocked = false
}

// finishVoice 处理一次识别的结果：把文本插入输入框，或把原因写进提示。
func (a *App) finishVoice(seq uint64, res asr.Result, err error) {
	if seq != a.voiceSeq {
		// 这次录音已经被丢弃（切会话、新建对话或退出），结果不再插入。
		return
	}
	elapsed := a.Now.Sub(a.voiceStartedAt).Round(time.Second)
	a.voicePhase = VoiceIdle
	a.voiceLocked = false
	a.voiceDown = false
	a.voiceCancel = nil
	a.voiceStartedAt = time.Time{}

	if err != nil {
		if errors.Is(err, context.Canceled) {
			// 应用退出或用户放弃，不打扰。
			return
		}
		a.voiceNote = voiceASRError("语音输入", err)
		logx.Warnf("voice", "recognize after %v: %v", elapsed, logx.SafeError(err))
		return
	}

	text := strings.TrimSpace(res.Text)
	if text == "" {
		a.voiceNote = "没有听清，再说一次试试。"
		logx.Infof("voice", "empty result after %v", elapsed)
		return
	}
	a.insertAtCaret(text)
	a.FocusComposer = true
	logx.Noticef("voice", "recognized %d chars in %v via %s", len([]rune(text)), elapsed, res.Engine)
}

// voiceASRError 把系统识别器返回的平台错误翻译成面向用户的中文提示；subject
// 区分「语音输入」与「语音通话」两条入口。
func voiceASRError(subject string, err error) string {
	switch {
	case errors.Is(err, asr.ErrNotStandalone):
		return subject + "需要在独立的应用里运行。请从访达双击 JAgent 启动，而不是在终端里喊它。"
	case errors.Is(err, asr.ErrNoSpeech):
		return "没有听清，再说一次试试。"
	case errors.Is(err, asr.ErrPermission):
		return "麦克风或语音识别权限被拒绝，请在系统设置里允许 JAgent。"
	case errors.Is(err, asr.ErrNoDevice):
		return "找不到可用的麦克风。"
	case errors.Is(err, asr.ErrLocale):
		return "这个语言还没有语音包，请在设置的「语音」里换一种语言。"
	default:
		return "语音识别失败：" + err.Error()
	}
}

// insertAtCaret 把识别出的文本插到输入框的光标处，两侧按需补空格，让前后
// 已有的文字不被粘在一起。文档的索引按 rune 计。
func (a *App) insertAtCaret(text string) {
	if a.Doc == nil || text == "" {
		return
	}
	anchor, caret := a.Doc.Selection()
	start, end := anchor, caret
	if start > end {
		start, end = end, start
	}
	plain := []rune(a.Doc.Text().PlainText())
	if start > len(plain) {
		start = len(plain)
	}
	if end > len(plain) {
		end = len(plain)
	}
	insert := text
	// 替换选区是用户明确的选择，原样落字；只在光标处插入时才按需补空格，
	// 免得和前后已有文字粘在一起。
	if start == end {
		if start > 0 && !isVoiceSpace(plain[start-1]) {
			insert = " " + insert
		}
		if end < len(plain) && !isVoiceSpace(plain[end]) {
			insert += " "
		}
	}
	n := len([]rune(insert))
	a.Doc.Edit(func(e *richtext.Edit) {
		e.ReplaceString(start, end, insert, richtext.Attributes{})
		e.Select(start+n, start+n)
	})
}

// isVoiceSpace 判断一个字符是否已经能把两段文字隔开，就不用再补空格。
func isVoiceSpace(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '，', '。', '、', '；', '：', '！', '？', '（', '）', ',', '.', ';', ':', '!', '?', '(', ')':
		return true
	}
	return false
}

// VoiceLocaleLabel 返回语言标记的显示名，空值显示为跟随系统。
func VoiceLocaleLabel(locale string) string {
	if strings.TrimSpace(locale) == "" {
		return "跟随系统"
	}
	return locale
}

// voiceLocales 是设置页可选的语言，空值表示跟随系统。
var voiceLocales = []string{"", "zh-CN", "en-US", "ja-JP"}

// VoiceLocaleOptions 是识别语言下拉框的选项。
func VoiceLocaleOptions() []string {
	out := make([]string, len(voiceLocales))
	for i, locale := range voiceLocales {
		out[i] = VoiceLocaleLabel(locale)
	}
	return out
}

// VoiceLocaleOfLabel 把下拉框选项还原成语言标记。
func VoiceLocaleOfLabel(label string) string {
	for _, locale := range voiceLocales {
		if VoiceLocaleLabel(locale) == label {
			return locale
		}
	}
	return ""
}

// voiceDeviceCustom 是下拉框里表示「手动填写的设备」的选项，仅在保存的设备
// 不在当前列表里时出现。
const voiceDeviceDefaultLabel = "系统默认"

// VoiceDeviceOptions 是输入设备下拉框的选项：系统默认在前，其余按设备名。
func VoiceDeviceOptions(devices []asr.Device) []string {
	out := []string{voiceDeviceDefaultLabel}
	for _, d := range devices {
		if d.Name != "" {
			out = append(out, d.Name)
			continue
		}
		out = append(out, d.ID)
	}
	return out
}

// VoiceDeviceOfLabel 把下拉框选项还原成设备 ID；系统默认是空串。
func VoiceDeviceOfLabel(label string, devices []asr.Device) string {
	if label == voiceDeviceDefaultLabel {
		return ""
	}
	for _, d := range devices {
		if d.Name == label || (d.Name == "" && d.ID == label) {
			return d.ID
		}
	}
	return ""
}

// SyncVoicePicks 在设备列表变化或翻回设置页时，把两个下拉框的选中项对齐到
// 真实状态。下拉框持有的是选项文字，它会随列表刷新而变化。
func (a *App) SyncVoicePicks() {
	locale := VoiceLocaleLabel(a.VoiceLocale)
	if a.VoiceLocalePick != locale {
		a.VoiceLocalePick = locale
	}
	want := voiceDeviceDefaultLabel
	for _, d := range a.VoiceDevices {
		if d.ID == a.VoiceDevice {
			want = d.Name
			if want == "" {
				want = d.ID
			}
			break
		}
	}
	if a.VoiceDevicePick != want {
		a.VoiceDevicePick = want
	}
}

// VoiceStatusLine 是设置页显示的一行状态：语言资产是否就绪。
func (a *App) VoiceStatusLine() string {
	if a.Voice == nil {
		return "当前平台没有内置的语音识别。"
	}
	st := a.VoiceStatus
	if st.Message != "" {
		return st.Message
	}
	if st.Locale == "" {
		return "还没有查询语音识别状态。"
	}
	if st.Ready {
		return fmt.Sprintf("「%s」的语音识别已就绪。", st.Locale)
	}
	return fmt.Sprintf("「%s」的语音识别不可用。", st.Locale)
}
