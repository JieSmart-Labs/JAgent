package app_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"jagent/internal/app"
	"jagent/internal/asr"
)

// fakeVoice 是测试用的识别引擎：它把 Transcribe 卡住，直到测试调用
// Stop 或给出结果，行为可控且不碰麦克风。
type fakeVoice struct {
	mu      sync.Mutex
	started chan struct{}
	stop    chan struct{}
	result  asr.Result
	err     error
	devices []asr.Device
	status  asr.Status

	startOnce sync.Once
	stopOnce  sync.Once
}

func newFakeVoice() *fakeVoice {
	return &fakeVoice{
		started: make(chan struct{}),
		stop:    make(chan struct{}),
		result:  asr.Result{Text: "你好世界", Engine: asr.EngineApple, Locale: "zh-CN"},
		status:  asr.Status{Engine: asr.EngineApple, Locale: "zh-CN", Ready: true},
	}
}

func (f *fakeVoice) Devices() ([]asr.Device, error) { return f.devices, nil }

func (f *fakeVoice) Status(context.Context, string) (asr.Status, error) { return f.status, nil }

func (f *fakeVoice) Transcribe(ctx context.Context, _ asr.Options, _ func(string)) (asr.Result, error) {
	f.startOnce.Do(func() { close(f.started) })
	select {
	case <-f.stop:
		return f.result, f.err
	case <-ctx.Done():
		return asr.Result{}, ctx.Err()
	}
}

func (f *fakeVoice) Stop() error {
	f.stopOnce.Do(func() { close(f.stop) })
	return nil
}

// waitVoiceStarted 等到引擎真的开始录音，避免测试和后台 goroutine 抢时序。
func waitVoiceStarted(t *testing.T, f *fakeVoice) {
	t.Helper()
	select {
	case <-f.started:
	case <-time.After(2 * time.Second):
		t.Fatal("voice never started")
	}
}

// voiceApp 是装好假引擎的应用；VoiceLocale 清空以免测试受系统语言影响。
func voiceApp(t *testing.T) (*App, *fakeVoice) {
	t.Helper()
	a, _ := newTester(t)
	f := newFakeVoice()
	a.Voice = f
	a.VoiceLocale = ""
	return a, f
}

// waitVoiceIdle 等到识别结束、状态回到空闲。finishVoice 在后台 goroutine
// 里经 onMain 收尾，测试不能立刻断言。
func waitVoiceIdle(t *testing.T, a *App) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if a.VoicePhase() == app.VoiceIdle {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("voice never returned to idle (phase=%v)", a.VoicePhase())
}

// TestVoiceHoldToTalk 覆盖「按住说话」：按下开始录音，按住超过阈值后松开
// 立即停止，识别结果插进输入框。
func TestVoiceHoldToTalk(t *testing.T) {
	a, f := voiceApp(t)

	a.VoicePress(true)
	waitVoiceStarted(t, f)
	a.Now = a.Now.Add(500 * time.Millisecond)
	a.VoicePress(false)
	waitVoiceIdle(t, a)

	if got := a.VoiceNote(); got != "" {
		t.Fatalf("unexpected note %q", got)
	}
	if got := a.Doc.Text().PlainText(); got != "你好世界" {
		t.Fatalf("doc = %q, want the transcript", got)
	}
	if phase := a.VoicePhase(); phase != app.VoiceIdle {
		t.Fatalf("phase = %v, want idle", phase)
	}
}

// TestVoiceTapToLock 覆盖「点按切换」：短点松开后继续录音，再点一次才停止。
func TestVoiceTapToLock(t *testing.T) {
	a, f := voiceApp(t)

	a.VoicePress(true)
	waitVoiceStarted(t, f)
	// 短于阈值就松开：应当锁定，而不是停止。
	a.Now = a.Now.Add(80 * time.Millisecond)
	a.VoicePress(false)
	if phase := a.VoicePhase(); phase != app.VoiceRecording {
		t.Fatalf("phase after tap = %v, want recording", phase)
	}
	select {
	case <-f.stop:
		t.Fatal("tap stopped the recording, want it locked")
	default:
	}

	a.ToggleVoice()
	waitVoiceIdle(t, a)
	if got := a.Doc.Text().PlainText(); got != "你好世界" {
		t.Fatalf("doc = %q, want the transcript", got)
	}
}

// TestVoiceEmptyResult 说明没听清时给提示，不往输入框里写空串。
func TestVoiceEmptyResult(t *testing.T) {
	a, f := voiceApp(t)
	f.result = asr.Result{Text: "   ", Engine: asr.EngineApple}

	a.VoicePress(true)
	waitVoiceStarted(t, f)
	a.Now = a.Now.Add(400 * time.Millisecond)
	a.VoicePress(false)
	waitVoiceIdle(t, a)

	if got := a.Doc.Text().PlainText(); got != "" {
		t.Fatalf("doc = %q, want empty", got)
	}
	if a.VoiceNote() == "" {
		t.Fatal("empty result should leave a note")
	}
}

// TestVoicePermissionError 说明权限被拒时的文案可操作。
func TestVoicePermissionError(t *testing.T) {
	a, f := voiceApp(t)
	f.err = asr.ErrPermission

	a.VoicePress(true)
	waitVoiceStarted(t, f)
	a.Now = a.Now.Add(400 * time.Millisecond)
	a.VoicePress(false)
	waitVoiceIdle(t, a)

	note := a.VoiceNote()
	if note == "" {
		t.Fatal("permission error should leave a note")
	}
	if !contains(note, "权限") {
		t.Fatalf("note = %q, want it to mention permission", note)
	}
}

// TestVoiceUnavailableWithoutEngine 说明没有引擎时按钮状态是禁用，并且点它
// 不会留下任何状态。
func TestVoiceUnavailableWithoutEngine(t *testing.T) {
	a, _ := newTester(t)
	if phase := a.VoicePhase(); phase != app.VoiceUnavailable {
		t.Fatalf("phase = %v, want unavailable", phase)
	}
	a.ToggleVoice()
	if phase := a.VoicePhase(); phase != app.VoiceUnavailable {
		t.Fatalf("phase after toggle = %v, want unavailable", phase)
	}
}

// TestVoiceCancelKeepsQuiet 说明应用退出取消时不留下提示。
func TestVoiceCancelKeepsQuiet(t *testing.T) {
	a, f := voiceApp(t)

	a.VoicePress(true)
	waitVoiceStarted(t, f)
	a.Now = a.Now.Add(400 * time.Millisecond)
	f.err = context.Canceled
	a.VoicePress(false)
	waitVoiceIdle(t, a)

	if note := a.VoiceNote(); note != "" {
		t.Fatalf("note = %q, want none after cancel", note)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// TestVoiceButtonPlacement 说明麦克风按钮在输入卡的模型胶囊与发送按钮之间。
// 没有引擎时它的标签说明平台不支持。
func TestVoiceButtonPlacement(t *testing.T) {
	_, tt := newTester(t)
	mic, ok := tt.Find("当前平台不支持语音输入")
	if !ok {
		t.Fatalf("no mic button: texts %q", tt.Texts())
	}
	send, ok := tt.Find("发送")
	if !ok {
		t.Fatalf("no send button: texts %q", tt.Texts())
	}
	model, ok := tt.Find("选择模型")
	if !ok {
		t.Fatalf("no model button: texts %q", tt.Texts())
	}
	if mic.X <= model.X || mic.X >= send.X {
		t.Fatalf("mic at %v should sit between model %v and send %v", mic, model, send)
	}
}

// TestPlusMenuVoiceCallRejectedWithUninstalledLocal 验证强制本地模式但未装语音包时，
// 点加号菜单里的「语音通话」会在输入卡上弹出可读提示且可关闭。
func TestPlusMenuVoiceCallRejectedWithUninstalledLocal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, tt := newTester(t)
	a.Voice = newFakeVoice()
	a.VoiceCallBackend = app.CallBackendLocal

	click(t, tt, "添加")
	click(t, tt, "语音通话")
	tt.Frame()
	if a.CallActive() {
		t.Fatal("call must not open when local bundle is missing")
	}
	if !contains(a.VoiceNote(), "本地全双工语音包") {
		t.Fatalf("VoiceNote = %q, want local bundle prompt", a.VoiceNote())
	}
	if !tt.HasText(a.VoiceNote()) {
		t.Fatalf("composer did not render voice call prompt; texts %q", tt.Texts())
	}
	click(t, tt, "关闭提示")
	tt.Frame()
	if a.VoiceNote() != "" {
		t.Fatalf("VoiceNote = %q after dismiss", a.VoiceNote())
	}
}

// TestPlusMenuVoiceCallRejectedWithoutRecognizer 验证无本地包且缺少系统识别时点「语音通话」
// 会在输入卡上给出明确提示。
func TestPlusMenuVoiceCallRejectedWithoutRecognizer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, tt := newTester(t)
	a.Voice = nil
	a.VoiceCallBackend = app.CallBackendAuto

	click(t, tt, "添加")
	click(t, tt, "语音通话")
	tt.Frame()
	if a.CallActive() {
		t.Fatal("call must not open without recognizer")
	}
	if !contains(a.VoiceNote(), "语音识别") {
		t.Fatalf("VoiceNote = %q, want recognizer prompt", a.VoiceNote())
	}
}

// TestPlusMenuVoiceCallOpensOverlayAndHangup 验证系统识别可用时点「语音通话」会
// 清除旧提示、打开通话浮层并显示「在听」「挂断」，点「挂断」后收起浮层。
func TestPlusMenuVoiceCallOpensOverlayAndHangup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, tt := newTester(t)
	a.Voice = newFakeVoice()
	// 先触发一次本地包缺失拒绝，确认切回自动模式再开通话时会把旧提示清掉。
	a.VoiceCallBackend = app.CallBackendLocal
	a.StartVoiceCall()
	a.VoiceCallBackend = app.CallBackendAuto
	tt.Frame()

	click(t, tt, "添加")
	click(t, tt, "语音通话")
	defer a.StopVoiceCall()
	tt.Frame()
	if !a.CallActive() {
		t.Fatal("call did not open")
	}
	if a.VoiceNote() != "" {
		t.Fatalf("VoiceNote = %q, want cleared after call opens", a.VoiceNote())
	}
	if !tt.HasText("在听") || !tt.HasText("挂断") {
		t.Fatalf("call overlay missing expected text; texts %q", tt.Texts())
	}
	click(t, tt, "挂断")
	tt.Frame()
	if a.CallActive() {
		t.Fatal("call stayed active after hangup")
	}
}

// TestChatRendersCallSourceBadge 验证通话来源消息在对话列表渲染「语音」角标（回归 B9）。
func TestChatRendersCallSourceBadge(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.AddSourced(app.ChatUser, "你好语音", app.ChatDone, "call")
	a.Chat.AddSourced(app.ChatAssistant, "收到语音回复", app.ChatDone, "call")
	tt.Frame()
	if !tt.HasText("语音") {
		t.Fatalf("expected call badge text '语音' in chat; texts=%q", tt.Texts())
	}
}
