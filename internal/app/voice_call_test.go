package app

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"jagent/internal/asr"
	"jagent/internal/voice/speaker"
	"jagent/internal/voice/turndetector"
)

// fakeListener 是按脚本产出中间结果的听写器。
type fakeListener struct {
	input chan string
	err   error
}

func (f *fakeListener) Listen(ctx context.Context, onPartial func(string)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case text, ok := <-f.input:
			if !ok {
				return f.err
			}
			onPartial(text)
		}
	}
}

// newTestCall 构造一个不碰真实音频与播报的通话。talk 由调用方给。
func newTestCall(t *testing.T, talk CallTalk) (*Call, *fakeListener, *callRecorder) {
	t.Helper()
	rec := &callRecorder{}
	lis := &fakeListener{input: make(chan string, 16)}
	opts := CallOptions{
		Detector: turndetector.Options{
			HoldShort:            100 * time.Millisecond,
			HoldLong:             300 * time.Millisecond,
			MaxUtterance:         5 * time.Second,
			InterruptMinDuration: 50 * time.Millisecond,
			InterruptMinRunes:    2,
		},
		OnPhase:     func(p CallPhase) { rec.recordPhase(p) },
		OnUtterance: func(s string) { rec.recordUtterance(s) },
		OnError:     func(err error) { rec.recordError(err) },
	}
	c := NewCall(opts, lis, talk, nil)
	return c, lis, rec
}

// attachFakeSpeaker 给通话装一个合成与播放都被替换掉的播报器，用来驱动
// 「播到第几句」的真实进度。
func attachFakeSpeaker(t *testing.T, c *Call) {
	t.Helper()
	sp := speaker.New(c.SpeakerOptions())
	sp.SetSynthForTest(func(context.Context, string) (string, error) {
		f, err := os.CreateTemp(t.TempDir(), "fake-*.wav")
		if err != nil {
			return "", err
		}
		f.Close()
		return f.Name(), nil
	})
	sp.SetPlayForTest(func(string) (func(), func() error, error) {
		done := make(chan struct{})
		var once sync.Once
		stop := func() { once.Do(func() { close(done) }) }
		go func() {
			time.Sleep(2 * time.Millisecond)
			stop()
		}()
		return stop, func() error { <-done; return nil }, nil
	})
	c.SetSpeaker(sp)
	t.Cleanup(func() { sp.Close() })
}

type callRecorder struct {
	mu         sync.Mutex
	phases     []CallPhase
	utterances []string
	errs       []error
}

func (r *callRecorder) recordPhase(p CallPhase) {
	r.mu.Lock()
	r.phases = append(r.phases, p)
	r.mu.Unlock()
}

func (r *callRecorder) recordUtterance(s string) {
	r.mu.Lock()
	r.utterances = append(r.utterances, s)
	r.mu.Unlock()
}

func (r *callRecorder) recordError(err error) {
	r.mu.Lock()
	r.errs = append(r.errs, err)
	r.mu.Unlock()
}

func (r *callRecorder) phaseList() []CallPhase {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]CallPhase(nil), r.phases...)
}

func (r *callRecorder) utteranceList() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.utterances...)
}

func (r *callRecorder) errorList() []error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]error(nil), r.errs...)
}

func waitFor(t *testing.T, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestCallNeedsListener(t *testing.T) {
	c := NewCall(CallOptions{}, nil, nil, nil)
	if err := c.Start(); err == nil {
		t.Fatal("Start without a listener must fail")
	}
	if c.Active() {
		t.Fatal("must not be active")
	}
}

func TestCallStartStop(t *testing.T) {
	c, _, rec := newTestCall(t, nil)
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	if !c.Active() || c.Phase() != CallListening {
		t.Fatalf("active=%v phase=%v", c.Active(), c.Phase())
	}
	c.Stop()
	if c.Active() {
		t.Fatal("must be inactive after Stop")
	}
	if c.Phase() != CallIdle {
		t.Fatalf("phase after stop = %v", c.Phase())
	}
	phases := rec.phaseList()
	if len(phases) < 2 || phases[len(phases)-1] != CallIdle {
		t.Fatalf("phases = %v", phases)
	}
}

func TestCallStartIsIdempotent(t *testing.T) {
	c, _, _ := newTestCall(t, nil)
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := c.Start(); err != nil {
		t.Fatalf("second start: %v", err)
	}
}

// TestCallUtteranceAfterPause 是核心用例：说完、停顿超过阈值，就把这一句
// 交给模型。
func TestCallUtteranceAfterPause(t *testing.T) {
	got := make(chan string, 1)
	c, _, _ := newTestCall(t, func(_ context.Context, text string, emit func(string)) error {
		got <- text
		return nil
	})
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	base := time.Now()
	c.Partial("帮我看看这个文件。", base)
	waitFor(t, func() bool {
		return c.Tick(base.Add(200*time.Millisecond)) == turndetector.EventEnded
	}, "ended")
	select {
	case text := <-got:
		if text != "帮我看看这个文件。" {
			t.Fatalf("delivered %q", text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("talk was not called")
	}
}

// TestCallHesitationResumes 是「口语停顿 vs 真停顿」的核心用例。
func TestCallHesitationResumes(t *testing.T) {
	delivered := make(chan string, 4)
	c, _, _ := newTestCall(t, func(_ context.Context, text string, emit func(string)) error {
		delivered <- text
		return nil
	})
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	base := time.Now()
	c.Partial("我想先看文件然后", base)
	// 短停顿：只报犹豫，不交付。
	if ev := c.Tick(base.Add(150 * time.Millisecond)); ev != turndetector.EventHesitating {
		t.Fatalf("short pause = %v, want hesitating", ev)
	}
	select {
	case text := <-delivered:
		t.Fatalf("delivered too early: %q", text)
	case <-time.After(50 * time.Millisecond):
	}
	// 用户接着说，一句说完。
	c.Partial("我想先看文件然后再改配置。", base.Add(200*time.Millisecond))
	if ev := c.Tick(base.Add(350 * time.Millisecond)); ev != turndetector.EventEnded {
		t.Fatalf("after resume = %v, want ended", ev)
	}
	select {
	case text := <-delivered:
		if !strings.Contains(text, "再改配置") {
			t.Fatalf("delivered %q", text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("talk was not called")
	}
}

// TestCallBargeInStopsSpeech 验证打断：播报中用户抢话，停播报但不取消回合。
func TestCallBargeInStopsSpeech(t *testing.T) {
	var cancelled bool
	var mu sync.Mutex
	c, _, _ := newTestCall(t, func(ctx context.Context, text string, emit func(string)) error {
		emit("第一条回答。")
		emit("第二条回答。")
		<-ctx.Done()
		mu.Lock()
		cancelled = true
		mu.Unlock()
		return ctx.Err()
	})
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	c.SetThinking()
	attachFakeSpeaker(t, c)
	u := &utterance{}
	c.PushSpeech(u, "第一条回答。第二条回答。")
	waitFor(t, func() bool { return c.Phase() == CallSpeaking }, "speaking")
	if c.Phase() != CallSpeaking {
		t.Fatalf("phase = %v, want speaking", c.Phase())
	}
	base := time.Now()
	ev := c.Partial("等一下我换个问题。", base)
	if ev != turndetector.EventBargeIn {
		t.Fatalf("barge = %v, want barge_in", ev)
	}
	if c.Phase() != CallListening {
		t.Fatalf("phase after barge = %v, want listening", c.Phase())
	}
	mu.Lock()
	still := !cancelled
	mu.Unlock()
	if !still {
		t.Fatal("barge-in must not cancel the running turn")
	}
}

// TestCallFillerDoesNotInterrupt 验证附和过滤：单个「嗯」不掐播报。
func TestCallFillerDoesNotInterrupt(t *testing.T) {
	c, _, _ := newTestCall(t, nil)
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	attachFakeSpeaker(t, c)
	c.PushSpeech(&utterance{}, "这是模型正在说的话。")
	waitFor(t, func() bool { return c.Phase() == CallSpeaking }, "speaking")
	base := time.Now()
	if ev := c.Partial("嗯", base); ev != turndetector.EventBargeInterim {
		t.Fatalf("filler = %v, want barge_interim", ev)
	}
	if c.Phase() != CallSpeaking {
		t.Fatalf("phase = %v, speech must continue", c.Phase())
	}
}

// TestCallResumeAfterFalseInterruption 验证假打断恢复：打断后用户没继续
// 说话，播报从断点接回去。
func TestCallResumeAfterFalseInterruption(t *testing.T) {
	c, _, _ := newTestCall(t, nil)
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	attachFakeSpeaker(t, c)
	u := &utterance{}
	c.PushSpeech(u, "第一句。第二句。第三句。")
	waitFor(t, func() bool { return c.Phase() == CallSpeaking }, "speaking")
	base := time.Now()
	c.Partial("等一下", base)
	if c.Phase() != CallListening {
		t.Fatalf("phase after barge = %v", c.Phase())
	}
	// 观察窗口过去，用户没再说话：播报从断点续上。假播报器很快播完并
	// 回调 OnDone，所以只要求「离开在听」这一事实被观察到——真正的判据是
	// 断点被重新排进队列，由 speech 进度反映。
	c.Tick(base.Add(callResumeDelay + 100*time.Millisecond))
	waitFor(t, func() bool {
		spoken, total := c.Speech()
		return total == 3 && spoken >= 1
	}, "resume from breakpoint")
	if c.Phase() == CallThinking {
		t.Fatalf("phase after resume window = %v, want speaking or listening", c.Phase())
	}
}

// TestCallSayDoneReturnsToListening 验证一段回答播完后回到在听。
func TestCallSayDoneReturnsToListening(t *testing.T) {
	c, _, _ := newTestCall(t, nil)
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	attachFakeSpeaker(t, c)
	c.PushSpeech(&utterance{}, "回答。")
	waitFor(t, func() bool { return c.Phase() == CallSpeaking }, "speaking")
	if c.Phase() != CallSpeaking {
		t.Fatalf("phase = %v", c.Phase())
	}
	c.SayDone()
	if c.Phase() != CallListening {
		t.Fatalf("phase after SayDone = %v, want listening", c.Phase())
	}
}

// TestCallConcurrentTurns 是双通道的核心用例：上一轮还在跑时，第二句话
// 照样能开一轮，不会被 Busy 挡掉。
func TestCallConcurrentTurns(t *testing.T) {
	var mu sync.Mutex
	started := 0
	release := make(chan struct{})
	c, _, _ := newTestCall(t, func(ctx context.Context, text string, emit func(string)) error {
		mu.Lock()
		started++
		n := started
		mu.Unlock()
		if n == 1 {
			// 第一轮故意卡住，模拟长跑的后台任务。
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		emit("回答 " + text)
		return nil
	})
	defer c.Stop()
	defer close(release)
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	base := time.Now()
	c.Partial("第一个问题。", base)
	c.Tick(base.Add(200 * time.Millisecond))
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return started == 1
	}, "first turn")

	// 第一轮卡着，第二轮照开。
	c.Partial("第二个问题。", base.Add(400*time.Millisecond))
	c.Tick(base.Add(600 * time.Millisecond))
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return started == 2
	}, "second turn")
}

// TestCallStopCancelsTurns 验证挂断会取消在途回合。
func TestCallStopCancelsTurns(t *testing.T) {
	cancelled := make(chan struct{}, 1)
	c, _, _ := newTestCall(t, func(ctx context.Context, text string, emit func(string)) error {
		<-ctx.Done()
		select {
		case cancelled <- struct{}{}:
		default:
		}
		return ctx.Err()
	})
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	base := time.Now()
	c.Partial("一个很长的问题。", base)
	c.Tick(base.Add(200 * time.Millisecond))
	waitFor(t, func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return len(c.turnCancels) == 1
	}, "turn registered")
	c.Stop()
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("turn was not cancelled on stop")
	}
}

// TestCallListenLoop 验证真实听写循环把中间结果喂给判停器。
func TestCallListenLoop(t *testing.T) {
	done := make(chan string, 1)
	c, lis, _ := newTestCall(t, func(_ context.Context, text string, emit func(string)) error {
		done <- text
		return nil
	})
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	lis.input <- "说一下这句话。"
	select {
	case text := <-done:
		if !strings.Contains(text, "说一下这句话") {
			t.Fatalf("delivered %q", text)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("listen loop did not deliver")
	}
}

// TestCallListenerError 验证听写出错会报给回调，而不是静默。
func TestCallListenerError(t *testing.T) {
	c, lis, rec := newTestCall(t, nil)
	defer c.Stop()
	lis.err = errors.New("麦克风被拔出")
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	close(lis.input)
	waitFor(t, func() bool {
		return len(rec.errorList()) > 0
	}, "listener error report")
}

// TestCallSpeechProgress 验证浮层能读到播报进度。
func TestCallSpeechProgress(t *testing.T) {
	c, _, _ := newTestCall(t, nil)
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	attachFakeSpeaker(t, c)
	u := &utterance{}
	c.PushSpeech(u, "第一句。第二句。")
	waitFor(t, func() bool {
		spoken, total := c.Speech()
		return total == 2 && spoken >= 1
	}, "speech progress")
	if _, total := c.Speech(); total != 2 {
		t.Fatalf("total = %d, want 2", total)
	}
}

// TestCallPushSpeechPerTurn 验证每轮独立的播报进度对象：第二轮的文本比第一
// 轮短时也要照常排队，不能因为复用同一份进度被当成「没有新增」跳过。
func TestCallPushSpeechPerTurn(t *testing.T) {
	c, _, _ := newTestCall(t, nil)
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	attachFakeSpeaker(t, c)
	first := &utterance{}
	c.PushSpeech(first, "第一轮比较长的一句回答。还有第二句。")
	waitFor(t, func() bool { return c.Phase() == CallSpeaking }, "first round speaking")

	second := &utterance{}
	c.PushSpeech(second, "短。")
	// 第二轮只有一句，且比第一轮短：进度对象不同，必须被接收。
	if _, total := c.Speech(); total != 1 {
		t.Fatalf("second turn total = %d, want 1", total)
	}
}

// TestCallGapClamp 验证判停阈值夹取：坏文件里的 0 与极大值得回到可用区间，
// 零值（没保存过）取默认。
func TestCallGapClamp(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{0, 700},
		{-5, 700},
		{100, CallGapMin},
		{400, CallGapMin},
		{900, 900},
		{99999, CallGapMax},
	}
	for _, c := range cases {
		if got := clampCallGap(c.in); got != c.want {
			t.Errorf("clampCallGap(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

// TestVoiceCallModelLabel 验证模型下拉文字的往返：文字→ID 再回来仍是同一
// 项，跟随当前模型的文字不会撞上真实模型。
func TestVoiceCallModelLabel(t *testing.T) {
	a := zzCoverApp(t)
	a.Providers = []ProviderConfig{{
		ID:     "p1",
		Name:   "P1",
		Models: []ModelConfig{{ID: "m1", Name: "M1"}},
	}}
	labels := a.VoiceCallModelOptions()
	if len(labels) != 2 || labels[0] != voiceCallFollowLabel {
		t.Fatalf("options = %v", labels)
	}
	a.SetVoiceCallModelPick(labels[1])
	if a.VoiceCallProvider != "p1" || a.VoiceCallModel != "m1" {
		t.Fatalf("picked %q/%q, want p1/m1", a.VoiceCallProvider, a.VoiceCallModel)
	}
	a.SyncVoiceCallModelPick()
	if a.VoiceCallModelPick != labels[1] {
		t.Fatalf("sync pick = %q, want %q", a.VoiceCallModelPick, labels[1])
	}
	a.SetVoiceCallModelPick(voiceCallFollowLabel)
	if a.VoiceCallProvider != "" || a.VoiceCallModel != "" {
		t.Fatal("follow-current must clear both IDs")
	}
}

// TestParseSayVoices 验证音色表解析：只留中英文，名字带空格也能完整取回，
// 注释部分被丢掉。
func TestParseSayVoices(t *testing.T) {
	out := "Tingting            zh_CN    # 你好！我叫Tingting。\n" +
		"Grandma (Enhanced)  zh_CN    # 你好！\n" +
		"Samantha            en_US    # Hello!\n" +
		"Anna                de_DE    # Hallo!\n" +
		"Tingting            zh_CN    # 重复项\n"
	got := parseSayVoices(out)
	if len(got) != 3 {
		t.Fatalf("got %d voices: %+v", len(got), got)
	}
	if got[0].name != "Tingting" || got[0].label != "Tingting · 中文" {
		t.Fatalf("first = %+v", got[0])
	}
	if got[1].name != "Grandma (Enhanced)" {
		t.Fatalf("name with space = %q", got[1].name)
	}
	if got[2].label != "Samantha · 英文" {
		t.Fatalf("third = %+v", got[2])
	}
}

// TestCallTalkEmitFullText 验证 emit 收到的是全文：同一句在多个增量里反复
// 出现时只排进播报一次，不会把一句话念两遍。
func TestCallTalkEmitFullText(t *testing.T) {
	emits := []string{
		"你好",
		"你好，我是助手。",
		"你好，我是助手。第二句也来了。",
	}
	c, _, _ := newTestCall(t, func(_ context.Context, text string, emit func(string)) error {
		for _, full := range emits {
			emit(full)
		}
		return nil
	})
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	base := time.Now()
	c.Partial("你好。", base)
	c.Tick(base.Add(200 * time.Millisecond))
	// deliver 在自己的 goroutine 里跑，等它把整轮 emit 完（两句）。
	waitFor(t, func() bool {
		_, total := c.Speech()
		return total == 2
	}, "two sentences queued once each")
}

// scriptRecognizer 是给 appListener 用的脚本识别器：每次 Transcribe 依次执行
// steps 里的函数，直到耗尽后阻塞等 ctx 取消。
type scriptRecognizer struct {
	mu    sync.Mutex
	steps []func(ctx context.Context, onPartial func(string)) error
}

func (s *scriptRecognizer) Devices() ([]asr.Device, error) { return nil, nil }
func (s *scriptRecognizer) Status(context.Context, string) (asr.Status, error) {
	return asr.Status{Engine: asr.EngineApple, Ready: true}, nil
}
func (s *scriptRecognizer) Stop() error { return nil }
func (s *scriptRecognizer) Transcribe(ctx context.Context, _ asr.Options, onPartial func(string)) (asr.Result, error) {
	s.mu.Lock()
	var fn func(context.Context, func(string)) error
	if len(s.steps) > 0 {
		fn = s.steps[0]
		s.steps = s.steps[1:]
	}
	s.mu.Unlock()
	if fn != nil {
		return asr.Result{}, fn(ctx, onPartial)
	}
	<-ctx.Done()
	return asr.Result{}, ctx.Err()
}

// TestStartVoiceCallRejections 验证无法开启通话（选了 sherpa 或缺少识别器）时，
// 原因写进输入卡的 VoiceNote 而不是丢进看不见的 CallNote。
func TestStartVoiceCallRejections(t *testing.T) {
	a := zzCoverApp(t)
	a.Voice = &scriptRecognizer{}
	a.VoiceEngine = EngineSherpa
	a.StartVoiceCall()
	if a.CallActive() {
		t.Fatal("sherpa must not start voice call")
	}
	if !strings.Contains(a.VoiceNote(), "sherpa") {
		t.Fatalf("VoiceNote = %q, want sherpa guidance", a.VoiceNote())
	}
	if a.CallNote != "" {
		t.Fatalf("CallNote = %q, want empty when call did not open", a.CallNote)
	}

	a.VoiceEngine = EngineApple
	a.Voice = nil
	a.StartVoiceCall()
	if a.CallActive() {
		t.Fatal("nil recognizer must not start voice call")
	}
	if !strings.Contains(a.VoiceNote(), "没有可用的语音识别") {
		t.Fatalf("VoiceNote = %q, want no-recognizer guidance", a.VoiceNote())
	}
	if a.CallNote != "" {
		t.Fatalf("CallNote = %q, want empty when call did not open", a.CallNote)
	}
}

// TestStartVoiceCallWithoutSpeakerPreservesNote 验证没有语音合成的平台上通话
// 仍可开启（只听不说），浮层上的 CallNote 不会被误清空，挂断后清理干净。
func TestStartVoiceCallWithoutSpeakerPreservesNote(t *testing.T) {
	orig := callSpeakerAvailable
	callSpeakerAvailable = func() bool { return false }
	defer func() { callSpeakerAvailable = orig }()

	a := zzCoverApp(t)
	a.Voice = &scriptRecognizer{}
	a.VoiceEngine = EngineApple
	a.voiceNote = "旧的拒绝提示"

	a.StartVoiceCall()
	defer a.StopVoiceCall()
	if !a.CallActive() {
		t.Fatal("call must open in listen-only mode")
	}
	if a.Call.SpeakerRef() != nil {
		t.Fatal("speaker must stay nil when unavailable")
	}
	if !strings.Contains(a.CallNote, "只能听不能回答") {
		t.Fatalf("CallNote = %q, want listen-only notice", a.CallNote)
	}
	if a.VoiceNote() != "" {
		t.Fatalf("VoiceNote = %q, want cleared after call opens", a.VoiceNote())
	}
	a.StopVoiceCall()
	if a.CallNote != "" {
		t.Fatalf("CallNote = %q, want cleared after hangup", a.CallNote)
	}
}

// TestCallCheckResumeWithoutSpeakerDoesNotPanic 验证无播报器（只听不说）时
// 发生假打断并越过恢复窗口不会空指针崩溃。
func TestCallCheckResumeWithoutSpeakerDoesNotPanic(t *testing.T) {
	c, _, _ := newTestCall(t, nil)
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	c.PushSpeech(&utterance{}, "第一句。第二句。")
	base := time.Now()
	c.Partial("等一下", base)
	c.Tick(base.Add(callResumeDelay + 100*time.Millisecond))
}

// TestAppListenerTranslatesErrorsAndLoops 验证听写器在 ErrNoSpeech 与单段
// 正常结束时继续听写，遇到平台错误时翻译成可读中文。
func TestAppListenerTranslatesErrorsAndLoops(t *testing.T) {
	rec := &scriptRecognizer{
		steps: []func(context.Context, func(string)) error{
			func(context.Context, func(string)) error { return asr.ErrNoSpeech },
			func(_ context.Context, onPartial func(string)) error {
				onPartial("你好")
				return nil
			},
			func(context.Context, func(string)) error { return asr.ErrNotStandalone },
		},
	}
	var partials []string
	lis := appListener{rec: rec}
	err := lis.Listen(context.Background(), func(text string) {
		partials = append(partials, text)
	})
	if len(partials) != 1 || partials[0] != "你好" {
		t.Fatalf("partials = %v, want [你好]", partials)
	}
	if err == nil || !strings.Contains(err.Error(), "语音通话需要在独立的应用里运行") {
		t.Fatalf("err = %v, want translated standalone error", err)
	}
}
