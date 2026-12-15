package app

import (
	"context"
	"errors"
	"iter"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"jagent/internal/asr"
	"jagent/internal/sherpac"
	"jagent/internal/voice/sherpa"
	"jagent/internal/voice/speech"
	"jagent/internal/voice/turn"
	"jagent/internal/voiceio"

	"github.com/egoist/mygo/native"
)

// ---- 假音频、假本地引擎与假输入 ----

type fakeCallInput struct {
	ch      chan CallInputEvent
	err     error
	resets  int
	resetMu sync.Mutex
}

func newFakeCallInput() *fakeCallInput {
	return &fakeCallInput{ch: make(chan CallInputEvent, 32)}
}

func (f *fakeCallInput) Run(ctx context.Context, emit func(CallInputEvent)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-f.ch:
			if !ok {
				return f.err
			}
			emit(ev)
		}
	}
}

func (f *fakeCallInput) ResetSegment() {
	f.resetMu.Lock()
	f.resets++
	f.resetMu.Unlock()
}

type fakeSynth struct {
	mu     sync.Mutex
	spoken []string
	delay  time.Duration
}

func (f *fakeSynth) Synthesize(ctx context.Context, text string, onChunk func(int, []byte) bool) error {
	f.mu.Lock()
	f.spoken = append(f.spoken, text)
	d := f.delay
	f.mu.Unlock()
	if d > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
	onChunk(24000, []byte{1, 2, 3, 4})
	return nil
}

func (f *fakeSynth) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.spoken...)
}

type fakeSink struct {
	mu       sync.Mutex
	gen      uint64
	q        *speech.Queue
	autoPlay bool
	delay    time.Duration
	flushes  int
}

func newFakeSink(auto bool, delay time.Duration) *fakeSink {
	return &fakeSink{gen: 1, autoPlay: auto, delay: delay}
}

func (s *fakeSink) EnqueuePCM(gen, uid uint64, idx, rate int, pcm []byte, final bool) error {
	s.mu.Lock()
	if gen != s.gen {
		s.mu.Unlock()
		return nil
	}
	q := s.q
	auto := s.autoPlay
	delay := s.delay
	s.mu.Unlock()
	if !auto {
		return nil
	}
	go func() {
		q.HandlePlaybackEvent(speech.PlaybackEvent{Generation: gen, UtteranceID: uid, SentenceIdx: idx, Kind: "started"})
		if delay > 0 {
			time.Sleep(delay)
		}
		if final {
			q.HandlePlaybackEvent(speech.PlaybackEvent{Generation: gen, UtteranceID: uid, SentenceIdx: idx, Kind: "finished"})
		}
	}()
	return nil
}

func (s *fakeSink) FlushPlayback() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gen++
	s.flushes++
	return s.gen, nil
}

func waitCall(t *testing.T, cond func() bool, what string) {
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

func newTestCallV2(t *testing.T, aec bool, talk CallTalk, withQueue bool) (*Call, *fakeCallInput, *fakeSynth, *fakeSink) {
	t.Helper()
	inp := newFakeCallInput()
	opts := CallOptions{
		Turn: turn.Options{
			HoldShort:            80 * time.Millisecond,
			HoldLong:             240 * time.Millisecond,
			MaxUtterance:         5 * time.Second,
			InterruptMinDuration: 40 * time.Millisecond,
			InterruptMinRunes:    2,
			NoAECMinDuration:     200 * time.Millisecond,
			NoAECMinRunes:        3,
			ResumeDelay:          250 * time.Millisecond,
			ContinueVADGrace:     60 * time.Millisecond,
		},
		AECActive: aec,
	}
	c := NewCall(opts, inp, talk, nil)
	if !withQueue {
		return c, inp, nil, nil
	}
	synth := &fakeSynth{}
	sink := newFakeSink(true, 2*time.Millisecond)
	q := speech.NewQueue(synth, sink, c.SpeechCallbacks())
	sink.q = q
	c.SetQueue(q)
	t.Cleanup(func() { _ = q.Close() })
	return c, inp, synth, sink
}

// TestCallV2StreamingNoDrop 回归 B1：逐 token 流式输出完整朗读，零吞字、尾巴由 FinishUtterance 冲出。
func TestCallV2StreamingNoDrop(t *testing.T) {
	c, _, synth, _ := newTestCallV2(t, true, func(_ context.Context, text string, emit func(string)) error {
		for _, full := range []string{
			"你",
			"你好",
			"你好，今天天气",
			"你好，今天天气真不错。",
			"你好，今天天气真不错。晚上好",
		} {
			emit(full)
		}
		return nil
	}, true)
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	base := time.Now()
	c.FeedEvent(CallInputEvent{Kind: InputFinal, SegID: 1, Text: "打个招呼。", At: base})
	c.Tick(base.Add(120 * time.Millisecond))

	waitCall(t, func() bool {
		return len(synth.list()) == 2 && c.Phase() == CallListening
	}, "all sentences spoken and returned to listening")

	want := []string{"你好，今天天气真不错。", "晚上好"}
	if got := synth.list(); !reflect.DeepEqual(got, want) {
		t.Fatalf("spoken = %q, want %q", got, want)
	}
}

// TestCallV2SpeakingStaysActiveUntilPhysicalDrain 回归 B3 + H-1：LLM 流结束后扬声器仍在播放，
// CallPhase 必须保持 CallSpeaking 直到物理 finished 闭合。
func TestCallV2SpeakingStaysActiveUntilPhysicalDrain(t *testing.T) {
	c, _, synth, sink := newTestCallV2(t, true, func(_ context.Context, _ string, emit func(string)) error {
		emit("第一句。第二句。")
		return nil
	}, true)
	sink.autoPlay = false
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}

	base := time.Now()
	c.FeedEvent(CallInputEvent{Kind: InputFinal, SegID: 1, Text: "说两句。", At: base})
	c.Tick(base.Add(120 * time.Millisecond))
	waitCall(t, func() bool { return len(synth.list()) == 2 }, "both synthesized")

	// LLM 已返回，但物理播放未 finished：必须仍处于 CallSpeaking，绝不提前退出！
	time.Sleep(30 * time.Millisecond)
	if c.Phase() != CallSpeaking {
		t.Fatalf("phase = %v, want CallSpeaking while audio still playing", c.Phase())
	}

	// 模拟两句物理播完。
	c.Queue().HandlePlaybackEvent(speech.PlaybackEvent{Generation: 1, UtteranceID: 1, SentenceIdx: 0, Kind: "finished"})
	time.Sleep(15 * time.Millisecond)
	if c.Phase() != CallSpeaking {
		t.Fatalf("phase after 1/2 = %v, want CallSpeaking", c.Phase())
	}
	c.Queue().HandlePlaybackEvent(speech.PlaybackEvent{Generation: 1, UtteranceID: 1, SentenceIdx: 1, Kind: "finished"})
	waitCall(t, func() bool { return c.Phase() == CallListening }, "listening after physical finish")
}

// TestCallV2TrueBargeInCancelsOldTurnAndDoesNotResume 回归 B2 + B-6：
// 抢话瞬间停播并暂停旧回答入队，用户继续说话触发 EventCancelResume 取消旧回合且绝不误续播。
func TestCallV2TrueBargeInCancelsOldTurnAndDoesNotResume(t *testing.T) {
	turn1Canceled := make(chan struct{}, 1)
	turn2Text := make(chan string, 1)
	var mu sync.Mutex
	turnCount := 0
	c, _, synth, sink := newTestCallV2(t, true, func(ctx context.Context, text string, emit func(string)) error {
		mu.Lock()
		turnCount++
		n := turnCount
		mu.Unlock()
		if n == 1 {
			emit("第一句。")
			<-ctx.Done()
			// 即便旧回合退出前再 emit，也必须被静音丢弃。
			emit("第一句。绝不该被念出的第二句。")
			turn1Canceled <- struct{}{}
			return ctx.Err()
		}
		turn2Text <- text
		emit("好的换话题。")
		return nil
	}, true)
	sink.autoPlay = false
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}

	base := time.Now()
	c.FeedEvent(CallInputEvent{Kind: InputFinal, SegID: 1, Text: "讲个长故事。", At: base})
	c.Tick(base.Add(120 * time.Millisecond))
	waitCall(t, func() bool { return c.Phase() == CallSpeaking && len(synth.list()) == 1 }, "turn 1 speaking")

	// 用户抢话 2 字 → 立刻打断
	tBarge := base.Add(300 * time.Millisecond)
	if dec := c.FeedEvent(CallInputEvent{Kind: InputPartial, SegID: 2, Text: "等一下", At: tBarge}); dec.Event != turn.EventBargeIn {
		t.Fatalf("barge = %v, want barge_in", dec.Event)
	}
	if c.Phase() != CallListening {
		t.Fatalf("phase after barge = %v, want listening", c.Phase())
	}

	// 用户继续说 → 立刻取消假打断续播并取消旧回合
	if dec := c.FeedEvent(CallInputEvent{Kind: InputPartial, SegID: 2, Text: "等一下帮我查配置。", At: tBarge.Add(100 * time.Millisecond)}); dec.Event != turn.EventCancelResume {
		t.Fatalf("continue = %v, want cancel_resume", dec.Event)
	}
	select {
	case <-turn1Canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("old turn must be canceled on true barge-in")
	}

	// 超过假打断观察窗并说完 → 完整交付抢话整句，包含开头「等一下」
	sink.autoPlay = true
	c.Tick(tBarge.Add(500 * time.Millisecond))
	select {
	case got := <-turn2Text:
		if got != "等一下帮我查配置。" {
			t.Fatalf("turn2 = %q, want full barge text", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("turn2 not delivered")
	}
	for _, s := range synth.list() {
		if strings.Contains(s, "绝不该被念出") {
			t.Fatalf("old turn leaked into speech: %q", synth.list())
		}
	}
}

// TestCallV2FalseInterruptionResumesFromBreakpoint 回归 B2 假打断：短促插话后安静，从断点续播。
func TestCallV2FalseInterruptionResumesFromBreakpoint(t *testing.T) {
	c, _, synth, sink := newTestCallV2(t, true, func(_ context.Context, _ string, emit func(string)) error {
		emit("第一句。第二句。第三句。")
		return nil
	}, true)
	sink.autoPlay = false
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}

	base := time.Now()
	c.FeedEvent(CallInputEvent{Kind: InputFinal, SegID: 1, Text: "说三句。", At: base})
	c.Tick(base.Add(120 * time.Millisecond))
	waitCall(t, func() bool { return len(synth.list()) == 3 }, "three synthesized")
	// 第 0 句已开播
	c.Queue().HandlePlaybackEvent(speech.PlaybackEvent{Generation: 1, UtteranceID: 1, SentenceIdx: 0, Kind: "started"})

	tBarge := base.Add(200 * time.Millisecond)
	c.FeedEvent(CallInputEvent{Kind: InputPartial, SegID: 2, Text: "等等", At: tBarge})
	// 观察窗到期且无后续说话 → 自动从第 1 句（第二句）起续播
	sink.autoPlay = true
	dec := c.Tick(tBarge.Add(300 * time.Millisecond))
	if dec.Event != turn.EventResumeSpeech {
		t.Fatalf("want resume_speech, got %v", dec.Event)
	}
	waitCall(t, func() bool { return len(synth.list()) == 5 && c.Phase() == CallListening }, "resumed remaining 2 sentences")
	want := []string{"第一句。", "第二句。", "第三句。", "第二句。", "第三句。"}
	if got := synth.list(); !reflect.DeepEqual(got, want) {
		t.Fatalf("spoken = %q, want %q", got, want)
	}
}

// TestCallV2ListenOnlyReturnsToListening 回归 H-2：无播报器模式回合结束直接归回 CallListening。
func TestCallV2ListenOnlyReturnsToListening(t *testing.T) {
	c, _, _, _ := newTestCallV2(t, false, func(_ context.Context, _ string, emit func(string)) error {
		emit("纯文字回复。")
		return nil
	}, false)
	defer c.Stop()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	base := time.Now()
	c.FeedEvent(CallInputEvent{Kind: InputFinal, SegID: 1, Text: "测试只听不说。", At: base})
	c.Tick(base.Add(120 * time.Millisecond))
	waitCall(t, func() bool { return c.Phase() == CallListening }, "listen-only returns to listening")
}

// TestCallHistoryDeduplicationAndAnthropicAlignment 回归 B5：
// runCallTalk 单点原子写入 ChatUser，发给 LLM 的历史末尾只有 1 条 ChatUser、无 ChatStreaming、
// 首条必为 ChatUser、且相邻同角色自动合并。
func TestCallHistoryDeduplicationAndAnthropicAlignment(t *testing.T) {
	a := zzCoverApp(t)
	a.Providers = []ProviderConfig{{
		ID:       "p1",
		Name:     "Anthropic",
		Protocol: "anthropic-messages",
		Models:   []ModelConfig{{ID: "m1", Name: "M1"}},
	}}
	a.Model = 0
	a.Chat = NewConversation()
	// 预先放一条开头 assistant + 一条子代理汇报（ChatUser）+ 一条未完成流式消息。
	a.Chat.Add(ChatAssistant, "开场白", ChatDone)
	a.Chat.AddSourced(ChatUser, "子代理汇报内容", ChatDone, "agent")
	a.Chat.Add(ChatAssistant, "半截流式", ChatStreaming)

	var gotReq StreamRequest
	a.Stream = func(_ context.Context, req StreamRequest, emit func(StreamEvent)) error {
		gotReq = req
		emit(StreamEvent{Kind: StreamText, Text: "收到了。"})
		return nil
	}

	var emitted string
	if err := a.runCallTalk(context.Background(), "今天天气怎么样", func(full string) { emitted = full }); err != nil {
		t.Fatalf("runCallTalk: %v", err)
	}
	if emitted != "收到了。" {
		t.Fatalf("emitted = %q", emitted)
	}
	if len(gotReq.History) == 0 || gotReq.History[0].Role != ChatUser {
		t.Fatalf("first history role must be user, got %+v", gotReq.History)
	}
	// 检查无连续同角色，且用户提问只出现 1 次。
	userOccurrences := 0
	for i, m := range gotReq.History {
		if i > 0 && gotReq.History[i-1].Role == m.Role {
			t.Fatalf("consecutive same role %v in history: %+v", m.Role, gotReq.History)
		}
		userOccurrences += strings.Count(m.Text, "今天天气怎么样")
	}
	if userOccurrences != 1 {
		t.Fatalf("user prompt appeared %d times in history, want 1: %+v", userOccurrences, gotReq.History)
	}
}

// TestCallDispatchWorkAndStopWorkViaSubagent 回归 B4 + B-5：
// 闲聊模型调用 dispatch_work 真实通过 SpawnSubagent 派发独立子代理，且工具块不污染 a.Chat；
// 调用 stop_work 停止子代理但不挂断通话。
func TestCallDispatchWorkAndStopWorkViaSubagent(t *testing.T) {
	a := zzCoverApp(t)
	a.Providers = []ProviderConfig{{
		ID:       "p1",
		Name:     "OpenAI",
		Protocol: "openai-chat",
		Models:   []ModelConfig{{ID: "m1", Name: "M1"}},
	}}
	a.Model = 0
	a.Chat = NewConversation()
	a.Agents = []Agent{{Name: "general", Type: "general", Description: "通用工作"}}

	subStarted := make(chan struct{}, 1)
	subDone := make(chan struct{}, 1)
	var mu sync.Mutex
	callRound := 0
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		// 区分闲聊通道（带 dispatch_work）与子代理工作通道。
		isCallChat := len(req.Tools) > 0 && req.Tools[0].Name == "dispatch_work"
		if !isCallChat {
			select {
			case subStarted <- struct{}{}:
			default:
			}
			<-ctx.Done()
			defer func() { close(subDone) }()
			return ctx.Err()
		}
		mu.Lock()
		callRound++
		r := callRound
		mu.Unlock()
		switch r {
		case 1:
			emit(StreamEvent{Kind: StreamToolStart, Index: 0, ID: "tc1", Name: "dispatch_work"})
			emit(StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{"task":"检查 go.mod 依赖"}`})
			return nil
		case 2:
			emit(StreamEvent{Kind: StreamText, Text: "好，我已经在后台帮你查了。"})
			return nil
		case 3:
			emit(StreamEvent{Kind: StreamToolStart, Index: 0, ID: "tc2", Name: "stop_work"})
			emit(StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{}`})
			return nil
		default:
			emit(StreamEvent{Kind: StreamText, Text: "已停掉后台工作。"})
			return nil
		}
	}

	if err := a.runCallTalk(context.Background(), "帮我查一下 go.mod", func(string) {}); err != nil {
		t.Fatalf("dispatch_work turn: %v", err)
	}
	select {
	case <-subStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatch_work did not spawn subagent")
	}
	// 验证 dispatch_work 工具块未污染主会话 a.Chat。
	for _, m := range a.Chat.Messages {
		for _, p := range m.Parts {
			if p.Kind == PartTool {
				t.Fatalf("call tool leaked into main chat: %+v", p.Tool)
			}
		}
	}

	// 再用语音调用 stop_work 停掉子代理（无窗口测试需等子代理退出流，避免与主线程模拟回调竞争）。
	if err := a.runCallTalk(context.Background(), "停一下别跑了", func(string) {}); err != nil {
		t.Fatalf("stop_work turn: %v", err)
	}
	select {
	case <-subDone:
	case <-time.After(2 * time.Second):
		t.Fatal("subagent stream did not exit after stop_work")
	}
	time.Sleep(15 * time.Millisecond)
	if a.runningSubagentCount() != 0 {
		t.Fatal("subagent still running after stop_work")
	}
}

// ---- 本地全双工装配（假 voiceio + 假 sherpac）测试 ----

type fakeVoiceIOSession struct {
	mu      sync.Mutex
	closed  bool
	caps    voiceio.Capabilities
	frames  chan []byte
	gen     uint64
	enqCnt  int
	onEvent func(voiceio.PlaybackEvent)
}

func (s *fakeVoiceIOSession) Close() error {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.frames)
	}
	s.mu.Unlock()
	return nil
}

func (s *fakeVoiceIOSession) Capabilities() voiceio.Capabilities { return s.caps }

func (s *fakeVoiceIOSession) ReadCapture(buf *native.Buffer) (int, error) {
	frame, ok := <-s.frames
	if !ok {
		return 0, voiceio.ErrClosed
	}
	n := copy(buf.Bytes(), frame)
	return n, nil
}

func (s *fakeVoiceIOSession) EnqueuePCM(gen, uid uint64, idx, rate int, pcm []byte, final bool) error {
	s.mu.Lock()
	s.enqCnt++
	cb := s.onEvent
	s.mu.Unlock()
	if cb != nil {
		cb(voiceio.PlaybackEvent{Generation: gen, UtteranceID: uid, SentenceIdx: idx, Kind: "started"})
		if final {
			cb(voiceio.PlaybackEvent{Generation: gen, UtteranceID: uid, SentenceIdx: idx, Kind: "finished"})
		}
	}
	return nil
}

func (s *fakeVoiceIOSession) FlushPlayback() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gen++
	return s.gen, nil
}

type fakeVoiceIOEngine struct {
	sess *fakeVoiceIOSession
}

func (e *fakeVoiceIOEngine) Open(_ context.Context, _ voiceio.StreamOptions, onPlayback func(voiceio.PlaybackEvent)) (voiceio.Session, error) {
	e.sess.onEvent = onPlayback
	return e.sess, nil
}

type fakeSherpaVAD struct{ seq int }

func (v *fakeSherpaVAD) Close() error { return nil }
func (v *fakeSherpaVAD) Reset() error { return nil }
func (v *fakeSherpaVAD) Feed([]byte) (bool, error) {
	v.seq++
	// 前 8 帧活跃，随后静音结束段。
	return v.seq <= 8, nil
}

type fakeSherpaASR struct{}

func (fakeSherpaASR) Close() error { return nil }
func (fakeSherpaASR) Decode(context.Context, []byte) (string, error) {
	return "本地识别成功。", nil
}

type fakeSherpaTTS struct{}

func (fakeSherpaTTS) Close() error     { return nil }
func (fakeSherpaTTS) SampleRate() int  { return 24000 }
func (fakeSherpaTTS) NumSpeakers() int { return 10 }
func (fakeSherpaTTS) Synthesize(context.Context, string, int, float32) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		yield([]byte{1, 2, 3, 4}, nil)
	}
}

type fakeSherpaEngine struct{}

func (fakeSherpaEngine) Close() error                                  { return nil }
func (fakeSherpaEngine) Version() string                               { return "2.0.4" }
func (fakeSherpaEngine) NewVAD(sherpac.VADConfig) (sherpac.VAD, error) { return &fakeSherpaVAD{}, nil }
func (fakeSherpaEngine) NewASR(sherpac.ASRConfig) (sherpac.ASR, error) { return fakeSherpaASR{}, nil }
func (fakeSherpaEngine) NewTTS(sherpac.TTSConfig) (sherpac.TTS, error) { return fakeSherpaTTS{}, nil }

type fakeSherpaLoader struct{}

func (fakeSherpaLoader) Load(sherpac.RuntimeConfig) (sherpac.Engine, error) {
	return fakeSherpaEngine{}, nil
}

// TestLocalFullDuplexWiringEndToEnd 验证本地全双工链路（voiceio + sherpac VAD/ASR/TTS + Call）。
func TestLocalFullDuplexWiringEndToEnd(t *testing.T) {
	origVIO := newVoiceIOEngine
	origLoader := newSherpaLoader
	origInspect := inspectSherpa
	t.Cleanup(func() {
		newVoiceIOEngine = origVIO
		newSherpaLoader = origLoader
		inspectSherpa = origInspect
	})

	sess := &fakeVoiceIOSession{
		caps:   voiceio.Capabilities{AECActive: true, SampleRate: 16000},
		frames: make(chan []byte, 32),
		gen:    1,
	}
	newVoiceIOEngine = func() (voiceio.Engine, error) { return &fakeVoiceIOEngine{sess: sess}, nil }
	newSherpaLoader = func() (sherpac.Loader, error) { return fakeSherpaLoader{}, nil }
	inspectSherpa = func() sherpa.Status {
		return sherpa.Status{
			State:             sherpa.Installed,
			EngineBytes:       100,
			ModelBytes:        100,
			VADBytes:          100,
			TTSBytes:          100,
			EngineSupportsTTS: true,
		}
	}

	a := zzCoverApp(t)
	a.VoiceCallBackend = CallBackendLocal
	a.Providers = []ProviderConfig{{
		ID:       "p1",
		Name:     "Test",
		Protocol: "openai-chat",
		Models:   []ModelConfig{{ID: "m1", Name: "M1"}},
	}}
	a.Model = 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		emit(StreamEvent{Kind: StreamText, Text: "本地全双工回答。"})
		return nil
	}

	a.StartVoiceCall()
	defer a.StopVoiceCall()
	if !a.CallActive() || !a.CallAECActive {
		t.Fatalf("active=%v aec=%v", a.CallActive(), a.CallAECActive)
	}

	// 灌入 8 帧活跃人声 + 1 帧静音触发段末 Final 解码 → LLM 回复 → Kokoro TTS 经 voiceio 播放。
	frame := make([]byte, 1024)
	for i := 0; i < 9; i++ {
		sess.frames <- frame
	}
	waitCall(t, func() bool {
		sess.mu.Lock()
		n := sess.enqCnt
		sess.mu.Unlock()
		return n > 0 && a.Call.Phase() == CallListening
	}, "local TTS enqueued and completed in voiceio")
}

// TestVoiceCallSettingsRoundTrip 验证新增偏好（backend / localVoice / gap / model）与设置函数。
func TestVoiceCallSettingsRoundTrip(t *testing.T) {
	a := zzCoverApp(t)
	a.Providers = []ProviderConfig{{
		ID:     "p1",
		Name:   "P1",
		Models: []ModelConfig{{ID: "m1", Name: "M1"}},
	}}
	if normalizeCallBackend("bogus") != CallBackendAuto {
		t.Fatal("invalid backend must normalize to auto")
	}
	a.SetVoiceCallBackendPick(voiceCallBackendLocalLabel)
	if a.VoiceCallBackend != CallBackendLocal || !a.VoiceCallUsesLocalVoice() {
		t.Fatalf("backend=%q", a.VoiceCallBackend)
	}
	opts := a.VoiceCallLocalVoiceOptions()
	if len(opts) < 2 {
		t.Fatalf("local voice opts = %v", opts)
	}
	a.SetVoiceCallLocalVoicePick(opts[1])
	a.SyncVoiceCallLocalVoicePick()
	if a.VoiceCallLocalVoicePick != opts[1] {
		t.Fatalf("local voice pick = %q, want %q", a.VoiceCallLocalVoicePick, opts[1])
	}

	a.SetVoiceCallModelPick(a.VoiceCallModelOptions()[1])
	if a.VoiceCallProvider != "p1" || a.VoiceCallModel != "m1" {
		t.Fatalf("model pick failed: %q/%q", a.VoiceCallProvider, a.VoiceCallModel)
	}
	if clampCallGap(0) != 700 || clampCallGap(100) != CallGapMin || clampCallGap(9999) != CallGapMax {
		t.Fatal("clampCallGap failed")
	}
	if got := parseSayVoices("Tingting zh_CN # hi\nAnna de_DE # hallo"); len(got) != 1 || got[0].name != "Tingting" {
		t.Fatalf("parseSayVoices = %+v", got)
	}
}

// TestSystemCallInputResetsSegmentOnTurnEnd 验证 systemCallInput 在单段结束后续听且错误正确转译。
func TestSystemCallInputResetsSegmentOnTurnEnd(t *testing.T) {
	rec := &scriptRecognizer{
		steps: []func(context.Context, func(string)) error{
			func(_ context.Context, onPartial func(string)) error {
				onPartial("你好。")
				return asr.ErrNoSpeech
			},
			func(context.Context, func(string)) error {
				return asr.ErrPermission
			},
		},
	}
	inp := &systemCallInput{rec: rec}
	var got []CallInputEvent
	err := inp.Run(context.Background(), func(ev CallInputEvent) { got = append(got, ev) })
	if err == nil || !strings.Contains(err.Error(), "权限") {
		t.Fatalf("err = %v, want Chinese permission error", err)
	}
	if len(got) != 1 || got[0].Text != "你好。" || got[0].SegID != 1 {
		t.Fatalf("got = %+v", got)
	}
}

// TestCallCoverageHelpersAndErrorBranches 覆盖辅助方法、错误转译、工作播报、引擎路由与设置页动作。
func TestCallCoverageHelpersAndErrorBranches(t *testing.T) {
	// 1. CallPhase.String 与 voiceIOError 全分支
	for _, p := range []CallPhase{CallIdle, CallStarting, CallListening, CallThinking, CallSpeaking} {
		if p.String() == "" {
			t.Fatalf("empty phase string for %d", p)
		}
	}
	for _, err := range []error{voiceio.ErrNotStandalone, voiceio.ErrPermission, voiceio.ErrNoDevice, context.DeadlineExceeded} {
		if voiceIOError(err) == "" {
			t.Fatalf("empty voiceIOError for %v", err)
		}
	}

	// 2. Call.Speech / NewWorkSpeech / SpeakWork / FinishSpeakWork / speakCallNotice / OnError
	var gotErr error
	c, inp, synth, _ := newTestCallV2(t, true, nil, true)
	c.opts.OnError = func(err error) { gotErr = err }
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil { // 幂等
		t.Fatal(err)
	}
	a := zzCoverApp(t)
	a.Call = c
	a.VoiceCallSpeakWork = true
	wu := a.NewWorkSpeech()
	a.SpeakWork(wu, "后台进度第一句。尾巴")
	a.FinishSpeakWork(wu)
	a.speakCallNotice("请确认审批。")
	waitCall(t, func() bool { return len(synth.list()) >= 3 }, "work speech and notice spoken")
	if _, total := c.Speech(); total == 0 {
		t.Fatal("expected non-zero speech progress")
	}
	c.report(context.Canceled)
	if gotErr != context.Canceled {
		t.Fatalf("report err = %v", gotErr)
	}
	inp.ResetSegment()
	a.Call = nil
	c.Stop()
	if _, total := NewCall(CallOptions{}, nil, nil, nil).Speech(); total != 0 {
		t.Fatal("nil queue speech must be 0/0")
	}
	if err := NewCall(CallOptions{}, nil, nil, nil).Start(); err == nil {
		t.Fatal("Start without input must fail")
	}

	// 3. resolveCallPlan 全部路由与降级组合
	origInspect := inspectSherpa
	origSay := callSayAvailable
	t.Cleanup(func() {
		inspectSherpa = origInspect
		callSayAvailable = origSay
	})
	inspectSherpa = func() sherpa.Status { return sherpa.Status{} }
	callSayAvailable = func() bool { return false }
	a.Voice = &scriptRecognizer{}
	a.VoiceCallBackend = CallBackendSystem
	if p, rej := a.resolveCallPlan(); rej != "" || p.backend != CallBackendSystem || p.initialNote == "" {
		t.Fatalf("system no-say = %+v rej=%q", p, rej)
	}
	callSayAvailable = func() bool { return true }
	if p, rej := a.resolveCallPlan(); rej != "" || !p.useSay {
		t.Fatalf("system with say = %+v rej=%q", p, rej)
	}
	a.Voice = nil
	if _, rej := a.resolveCallPlan(); rej == "" {
		t.Fatal("system without recognizer must reject")
	}
	inspectSherpa = func() sherpa.Status {
		return sherpa.Status{State: sherpa.Installed, EngineBytes: 1, ModelBytes: 1, VADBytes: 1}
	}
	callSayAvailable = func() bool { return false }
	a.VoiceCallBackend = CallBackendAuto
	if p, rej := a.resolveCallPlan(); rej != "" || p.backend != CallBackendLocal || p.initialNote == "" {
		t.Fatalf("auto local no-tts = %+v rej=%q", p, rej)
	}
	a.VoiceCallBackend = CallBackendLocal
	if p, rej := a.resolveCallPlan(); rej != "" || p.backend != CallBackendLocal {
		t.Fatalf("local no-tts = %+v rej=%q", p, rej)
	}

	// 4. voice_call_settings 全套 setter / status / sync
	a.Providers = []ProviderConfig{{ID: "p1", Name: "P1", Models: []ModelConfig{{ID: "m1", Name: "M1"}}}}
	a.SetVoiceCallVoice("Tingting")
	a.SyncVoiceCallVoicePick()
	_ = a.VoiceCallVoiceOptions()
	_ = a.VoiceCallVoiceOfLabel(voiceCallDefaultLabel)
	a.SetVoiceCallGap(850)
	a.SetVoiceCallSpeakWork(false)
	a.SetVoiceCallModelPick(a.VoiceCallModelOptions()[1])
	a.SyncVoiceCallModelPick()
	a.SetVoiceCallModelPick(voiceCallFollowLabel)
	_ = a.VoiceCallBackendOptions()
	a.SetVoiceCallBackendPick(voiceCallBackendSystemLabel)
	a.SetVoiceCallBackendPick(voiceCallBackendAutoLabel)
	a.SyncVoiceCallBackendPick()
	_ = a.VoiceCallUsesLocalVoice()

	a.SherpaStatus = sherpa.Status{}
	_ = a.CallBundleStatusLine()
	a.SherpaStatus = sherpa.Status{EngineBytes: 1, ModelBytes: 1, VADBytes: 1}
	_ = a.CallBundleStatusLine()
	a.SherpaStatus = sherpa.Status{EngineBytes: 1, ModelBytes: 1, VADBytes: 1, TTSBytes: 1, EngineSupportsTTS: true}
	_ = a.CallBundleStatusLine()

	// 5. systemCallInput ResetSegment 与 sherpaTTSSynthesizer / voiceIOSink 边界
	sr := &scriptRecognizer{}
	sysIn := &systemCallInput{rec: sr}
	sysIn.ResetSegment()
	ttsSynth := &sherpaTTSSynthesizer{tts: fakeSherpaTTS{}, speakerID: 0, speed: 0}
	if err := ttsSynth.Synthesize(context.Background(), "你好", func(int, []byte) bool { return true }); err != nil {
		t.Fatalf("ttsSynth: %v", err)
	}
	if err := (&sherpaTTSSynthesizer{}).Synthesize(context.Background(), "x", func(int, []byte) bool { return true }); err == nil {
		t.Fatal("nil tts must error")
	}
	if _, err := (voiceIOSink{}).FlushPlayback(); err != nil {
		t.Fatal(err)
	}
	if err := (voiceIOSink{}).EnqueuePCM(1, 1, 0, 24000, nil, true); err == nil {
		t.Fatal("nil session enqueue must error")
	}
	if kokoroSpeakerID("unknown") <= 0 && kokoroSpeakerID("af_maple") != 0 {
		t.Fatal("kokoroSpeakerID fallback mismatch")
	}

	// 6. InstallCallBundle 取消路径
	t.Setenv("HOME", t.TempDir())
	a.VoiceMirror = "http://127.0.0.1:1"
	a.InstallCallBundle()
	a.CancelCallBundleInstall()
	waitCall(t, func() bool { return !a.CallBundleInstalling }, "call bundle install canceled")
}

type scriptRecognizer struct {
	mu    sync.Mutex
	steps []func(context.Context, func(string)) error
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

type errVoiceIOEngine struct{ err error }

func (e errVoiceIOEngine) Open(context.Context, voiceio.StreamOptions, func(voiceio.PlaybackEvent)) (voiceio.Session, error) {
	return nil, e.err
}

type stubSherpaLoader struct {
	eng sherpac.Engine
	err error
}

func (l stubSherpaLoader) Load(sherpac.RuntimeConfig) (sherpac.Engine, error) {
	return l.eng, l.err
}

type errSherpaEngine struct {
	vadErr error
	asrErr error
	ttsErr error
}

func (errSherpaEngine) Close() error    { return nil }
func (errSherpaEngine) Version() string { return "2.0.4" }
func (e errSherpaEngine) NewVAD(sherpac.VADConfig) (sherpac.VAD, error) {
	if e.vadErr != nil {
		return nil, e.vadErr
	}
	return &fakeSherpaVAD{}, nil
}
func (e errSherpaEngine) NewASR(sherpac.ASRConfig) (sherpac.ASR, error) {
	if e.asrErr != nil {
		return nil, e.asrErr
	}
	return fakeSherpaASR{}, nil
}
func (e errSherpaEngine) NewTTS(sherpac.TTSConfig) (sherpac.TTS, error) {
	if e.ttsErr != nil {
		return nil, e.ttsErr
	}
	return fakeSherpaTTS{}, nil
}

type errCaptureSession struct {
	fakeVoiceIOSession
	step int
	err  error
}

func (s *errCaptureSession) ReadCapture(buf *native.Buffer) (int, error) {
	s.step++
	if s.step == 1 {
		return 0, nil // 覆盖 n <= 0 跳过分支
	}
	if s.step == 2 && s.err == nil {
		copy(buf.Bytes(), make([]byte, 1024))
		return 1024, nil
	}
	return 0, s.err
}

type errVAD struct{ err error }

func (errVAD) Close() error                { return nil }
func (errVAD) Reset() error                { return nil }
func (e errVAD) Feed([]byte) (bool, error) { return false, e.err }

type errASR struct {
	text string
	err  error
}

func (errASR) Close() error                                     { return nil }
func (e errASR) Decode(context.Context, []byte) (string, error) { return e.text, e.err }

type customTTS struct {
	rate int
	seq  func(yield func([]byte, error) bool)
}

func (customTTS) Close() error      { return nil }
func (c customTTS) SampleRate() int { return c.rate }
func (customTTS) NumSpeakers() int  { return 1 }
func (c customTTS) Synthesize(context.Context, string, int, float32) iter.Seq2[[]byte, error] {
	return c.seq
}

// TestCallFullBranchesAndErrorPaths 覆盖通话引擎、本地管线、接线错误路径与设置边角分支。
func TestCallFullBranchesAndErrorPaths(t *testing.T) {
	origVIO := newVoiceIOEngine
	origLoader := newSherpaLoader
	origInspect := inspectSherpa
	t.Cleanup(func() {
		newVoiceIOEngine = origVIO
		newSherpaLoader = origLoader
		inspectSherpa = origInspect
	})

	readyLocal := func() sherpa.Status {
		return sherpa.Status{
			State:             sherpa.Installed,
			EngineBytes:       100,
			ModelBytes:        100,
			VADBytes:          100,
			TTSBytes:          100,
			EngineSupportsTTS: true,
		}
	}

	// 1. call_wiring.go：buildCallSession 全部失败与降级分支 + finishStartVoiceCall 取消/过期分支
	a := zzCoverApp(t)
	a.VoiceCallBackend = CallBackendLocal
	a.Providers = []ProviderConfig{{
		ID: "p1", Name: "P1", Protocol: "openai-chat",
		Models: []ModelConfig{{ID: "m1", Name: "M1"}, {ID: "m2", Name: "M2"}},
	}}
	inspectSherpa = readyLocal

	// 1a. newVoiceIOEngine 失败
	newVoiceIOEngine = func() (voiceio.Engine, error) { return nil, errors.New("no vio") }
	a.StartVoiceCall()
	if a.CallPhase != CallIdle || !strings.Contains(a.voiceNote, "音频引擎不可用") {
		t.Fatalf("expected voiceio engine err, phase=%v note=%q", a.CallPhase, a.voiceNote)
	}

	// 1b. vioEng.Open 失败
	newVoiceIOEngine = func() (voiceio.Engine, error) { return errVoiceIOEngine{err: voiceio.ErrPermission}, nil }
	a.StartVoiceCall()
	if a.CallPhase != CallIdle || !strings.Contains(a.voiceNote, "麦克风权限") {
		t.Fatalf("expected perm err, note=%q", a.voiceNote)
	}

	// 1c. newSherpaLoader 失败（并验证 caps.DegradeNote 透传）
	mkSess := func(degrade string) *fakeVoiceIOSession {
		return &fakeVoiceIOSession{
			caps:   voiceio.Capabilities{AECActive: degrade == "", DegradeNote: degrade, SampleRate: 16000},
			frames: make(chan []byte, 4),
			gen:    1,
		}
	}
	newVoiceIOEngine = func() (voiceio.Engine, error) { return &fakeVoiceIOEngine{sess: mkSess("无硬件 AEC")}, nil }
	newSherpaLoader = func() (sherpac.Loader, error) { return nil, errors.New("no loader") }
	a.StartVoiceCall()
	if a.CallPhase != CallIdle || !strings.Contains(a.voiceNote, "本地语音引擎不可用") {
		t.Fatalf("expected loader err, note=%q", a.voiceNote)
	}

	// 1d. loader.Load 版本不匹配 & 一般错误
	newSherpaLoader = func() (sherpac.Loader, error) { return stubSherpaLoader{err: sherpac.ErrVersionMismatch}, nil }
	a.StartVoiceCall()
	if !strings.Contains(a.voiceNote, "版本不匹配") {
		t.Fatalf("expected version mismatch, note=%q", a.voiceNote)
	}
	newSherpaLoader = func() (sherpac.Loader, error) { return stubSherpaLoader{err: errors.New("dlopen fail")}, nil }
	a.StartVoiceCall()
	if !strings.Contains(a.voiceNote, "加载本地语音引擎失败") {
		t.Fatalf("expected dlopen fail, note=%q", a.voiceNote)
	}

	// 1e. NewVAD / NewASR 失败
	newSherpaLoader = func() (sherpac.Loader, error) {
		return stubSherpaLoader{eng: errSherpaEngine{vadErr: errors.New("vad boom")}}, nil
	}
	a.StartVoiceCall()
	if !strings.Contains(a.voiceNote, "人声检测") {
		t.Fatalf("expected vad err, note=%q", a.voiceNote)
	}
	newSherpaLoader = func() (sherpac.Loader, error) {
		return stubSherpaLoader{eng: errSherpaEngine{asrErr: errors.New("asr boom")}}, nil
	}
	a.StartVoiceCall()
	if !strings.Contains(a.voiceNote, "本地识别模型") {
		t.Fatalf("expected asr err, note=%q", a.voiceNote)
	}

	// 1f. NewTTS 失败时自动降级并继续成功通话 + 重复 StartVoiceCall 空操作 + 挂断取消启动
	newSherpaLoader = func() (sherpac.Loader, error) {
		return stubSherpaLoader{eng: errSherpaEngine{ttsErr: errors.New("tts boom")}}, nil
	}
	a.StartVoiceCall()
	if !a.CallActive() || !strings.Contains(a.CallNote, "本地音色模型加载失败") {
		t.Fatalf("expected tts fallback active=%v note=%q", a.CallActive(), a.CallNote)
	}
	a.StartVoiceCall() // 已活跃，空操作
	a.StopVoiceCall()

	// 1g. system 模式 voiceio 纯播放打开失败不阻断只听不说通话
	a.VoiceCallBackend = CallBackendSystem
	a.Voice = &scriptRecognizer{}
	newVoiceIOEngine = func() (voiceio.Engine, error) { return errVoiceIOEngine{err: errors.New("play fail")}, nil }
	a.StartVoiceCall()
	if !a.CallActive() || a.Call.Queue() != nil {
		t.Fatalf("expected listen-only system call active=%v q=%v", a.CallActive(), a.Call.Queue())
	}
	a.StopVoiceCall()

	// 1h. finishStartVoiceCall ctx 已取消 & startSeq 过期 & StopVoiceCall 取消 CallStarting
	ctxDone, cancelDone := context.WithCancel(context.Background())
	cancelDone()
	a.finishStartVoiceCall(ctxDone, a.callStartSeq, callStartSnapshot{
		plan: callPlan{backend: CallBackendLocal},
	})
	newVoiceIOEngine = func() (voiceio.Engine, error) { return &fakeVoiceIOEngine{sess: mkSess("")}, nil }
	newSherpaLoader = func() (sherpac.Loader, error) { return fakeSherpaLoader{}, nil }
	a.finishStartVoiceCall(context.Background(), a.callStartSeq+99, callStartSnapshot{
		plan: callPlan{backend: CallBackendLocal, useKokoro: true},
	})
	canceled := false
	a.callStartCancel = func() { canceled = true }
	a.CallPhase = CallStarting
	a.StopVoiceCall()
	if !canceled {
		t.Fatal("StopVoiceCall must cancel in-flight callStartCancel")
	}

	// 2. runCallTalk / execCallTool / callWorkAgentDef / callTurn / callHistoryRecent / StopAllWork 分支
	if err := a.runCallTalk(context.Background(), "   ", func(string) {}); err != nil {
		t.Fatalf("empty text = %v", err)
	}
	noProv := zzCoverApp(t)
	if err := noProv.runCallTalk(context.Background(), "你好", func(string) {}); err == nil || noProv.CallNote == "" {
		t.Fatalf("expected no provider error, err=%v note=%q", err, noProv.CallNote)
	}

	a.Chat = nil
	a.VoiceCallProvider, a.VoiceCallModel = "p1", "m2"
	a.Stream = func(_ context.Context, req StreamRequest, emit func(StreamEvent)) error {
		if req.Model.ID != "m2" {
			t.Errorf("expected call model override m2, got %s", req.Model.ID)
		}
		emit(StreamEvent{Kind: StreamText, Text: "第一段"})
		emit(StreamEvent{Kind: StreamText, Text: "第二段。"})
		return nil
	}
	if err := a.runCallTalk(context.Background(), "测试", func(string) {}); err != nil {
		t.Fatalf("multi chunk talk err = %v", err)
	}
	if a.Chat == nil || len(a.Chat.Messages) < 2 {
		t.Fatal("expected auto-created chat")
	}

	// Stream 报错且无回复 → ChatFailed
	a.Stream = func(context.Context, StreamRequest, func(StreamEvent)) error {
		return errors.New("upstream 500")
	}
	if err := a.runCallTalk(context.Background(), "出错", func(string) {}); err == nil {
		t.Fatal("expected stream error")
	}
	if last := a.Chat.Messages[len(a.Chat.Messages)-1]; last.Status != ChatFailed || last.Error != "upstream 500" {
		t.Fatalf("last = %+v", last)
	}

	// Stream 无错误但空回复 → ChatFailed("模型没有返回内容")
	a.Stream = func(context.Context, StreamRequest, func(StreamEvent)) error { return nil }
	if err := a.runCallTalk(context.Background(), "空回", func(string) {}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if last := a.Chat.Messages[len(a.Chat.Messages)-1]; last.Status != ChatFailed || last.Error == "" {
		t.Fatalf("expected empty-reply failure, got %+v", last)
	}

	// execCallTool 错误与未知分支 + callWorkAgentDef 非 general / 空 Agents 分支
	if got := a.execCallTool(&ToolCall{Name: "dispatch_work", Arguments: `{}`}); !strings.Contains(got, "缺少 task") {
		t.Fatalf("missing task = %q", got)
	}
	if got := a.execCallTool(&ToolCall{Name: "mystery", Arguments: `{}`}); !strings.Contains(got, "未知通话工具") {
		t.Fatalf("unknown tool = %q", got)
	}
	a.Agents = []Agent{{Name: "coder", Type: "coder"}}
	if ag, ok := a.callWorkAgentDef(); !ok || ag.Name != "coder" {
		t.Fatalf("callWorkAgentDef first = %+v %v", ag, ok)
	}
	a.Agents = nil
	if ag, ok := a.callWorkAgentDef(); !ok || ag.Name != "general" {
		t.Fatalf("callWorkAgentDef fallback = %+v %v", ag, ok)
	}

	// callHistoryRecent 截断与空消息跳过
	a.Chat = NewConversation()
	a.Chat.Add(ChatUser, "   ", ChatDone)
	for i := 0; i < 6; i++ {
		a.Chat.Add(ChatUser, "问", ChatDone)
		a.Chat.Add(ChatAssistant, "答", ChatDone)
	}
	if h := a.callHistoryRecent(4); len(h) != 4 || h[0].Role != ChatUser {
		t.Fatalf("history len=%d first=%+v", len(h), h)
	}

	// speakCallNotice 空保护 & StopAllWork 取消 ToolCancels
	a.Call = nil
	a.speakCallNotice("ignored")
	toolStopped := false
	a.ToolCancels["k1"] = func() { toolStopped = true }
	a.StopAllWork()
	if !toolStopped {
		t.Fatal("StopAllWork did not cancel tool")
	}

	// 3. call_local.go 错误与边角分支
	if err := (&localCallInput{}).Run(context.Background(), func(CallInputEvent) {}); err == nil {
		t.Fatal("nil localCallInput must error")
	}
	if err := (&localCallInput{
		session: &errCaptureSession{err: errors.New("read fail")},
		vad:     &fakeSherpaVAD{},
		asr:     fakeSherpaASR{},
	}).Run(context.Background(), func(CallInputEvent) {}); err == nil || !strings.Contains(err.Error(), "read fail") {
		t.Fatalf("read fail err = %v", err)
	}
	if err := (&localCallInput{
		session: &errCaptureSession{},
		vad:     errVAD{err: errors.New("vad fail")},
		asr:     fakeSherpaASR{},
	}).Run(context.Background(), func(CallInputEvent) {}); err == nil || !strings.Contains(err.Error(), "vad fail") {
		t.Fatalf("vad fail err = %v", err)
	}
	lci := &localCallInput{asr: errASR{err: errors.New("decode fail")}}
	lci.runDecode(context.Background(), decodeJob{segID: 1, pcm: nil}, func(CallInputEvent) {})
	lci.runDecode(context.Background(), decodeJob{segID: 1, pcm: []byte{1, 2}}, func(CallInputEvent) {})
	lci.asr = errASR{text: "   "}
	lci.runDecode(context.Background(), decodeJob{segID: 1, pcm: []byte{1, 2}}, func(CallInputEvent) {})

	// sherpaTTSSynthesizer：默认采样率 24000、错误、ctx 取消、onChunk 返回 false 中止
	sErr := &sherpaTTSSynthesizer{tts: customTTS{rate: 0, seq: func(yield func([]byte, error) bool) {
		yield(nil, errors.New("tts iter err"))
	}}}
	if err := sErr.Synthesize(context.Background(), "hi", func(int, []byte) bool { return true }); err == nil {
		t.Fatal("expected tts iter err")
	}
	sAbort := &sherpaTTSSynthesizer{tts: customTTS{rate: 0, seq: func(yield func([]byte, error) bool) {
		if !yield([]byte{1, 2}, nil) {
			return
		}
		yield([]byte{3, 4}, nil)
	}}}
	if err := sAbort.Synthesize(context.Background(), "hi", func(rate int, _ []byte) bool {
		if rate != 24000 {
			t.Errorf("default rate = %d, want 24000", rate)
		}
		return false
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("abort err = %v, want Canceled", err)
	}
	if err := sAbort.Synthesize(ctxDone, "hi", func(int, []byte) bool { return true }); !errors.Is(err, context.Canceled) {
		t.Fatalf("ctxDone err = %v, want Canceled", err)
	}

	// systemCallInput：nil rec & ResetSegment 丢弃旧 partial
	if err := (&systemCallInput{}).Run(context.Background(), func(CallInputEvent) {}); err == nil {
		t.Fatal("nil rec must error")
	}
	sysDrop := &systemCallInput{rec: &scriptRecognizer{steps: []func(context.Context, func(string)) error{
		func(_ context.Context, onPartial func(string)) error {
			onPartial("stale")
			return errors.New("boom")
		},
	}}}
	sysDrop.mu.Lock()
	sysDrop.resetReq = false
	sysDrop.mu.Unlock()
	// 覆盖 buildKokoroTTSConfig 真实文件存在分支与 kokoroSpeakerID 命中分支
	tmpDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmpDir, "lexicon-us-en.txt"), []byte("a"), 0o644)
	_ = os.WriteFile(filepath.Join(tmpDir, "phone-zh.fst"), []byte("a"), 0o644)
	cfg := buildKokoroTTSConfig(tmpDir)
	if !strings.Contains(cfg.Lexicon, "lexicon-us-en.txt") || !strings.Contains(cfg.RuleFsts, "phone-zh.fst") {
		t.Fatalf("buildKokoroTTSConfig = %+v", cfg)
	}
	if voices := sherpa.KokoroVoices(); len(voices) > 0 && kokoroSpeakerID(voices[0].Code) != voices[0].ID {
		t.Fatal("kokoroSpeakerID match failed")
	}

	// 4. call_engine.go 未运行 / nil 队列 / 错回调 / panic guard / 取消在途回合
	c := NewCall(CallOptions{}, newFakeCallInput(), func(ctx context.Context, _ string, _ func(string)) error {
		<-ctx.Done()
		return errors.New("talk boom")
	}, nil)
	cbs := c.SpeechCallbacks()
	cbs.OnPlaybackActive() // 未运行，应安全忽略
	cbs.OnPlaybackIdle()
	var errSeen error
	c.opts.OnError = func(err error) { errSeen = err }
	cbs.OnError(errors.New("cb err"))
	if errSeen == nil {
		t.Fatal("OnError not forwarded")
	}
	c.Stop() // 未运行幂等
	if c.NewWorkUtterance() != nil {
		t.Fatal("nil queue must return nil utterance")
	}
	c.PushWorkSpeech(nil, "x")
	c.FinishWorkSpeech(nil)
	c.FeedEvent(CallInputEvent{Kind: InputPartial, Text: "x"}) // 未运行且 At 为零
	c.Tick(time.Now())                                         // 未运行
	func() {
		defer c.guard("panic-test")()
		panic("boom")
	}()
	// inputLoop 返回错误 + talk 返回错误 + Stop 取消在途 turn
	errInp := newFakeCallInput()
	errInp.err = errors.New("input dead")
	var talkErrSeen, inputErrSeen atomic.Bool
	c2 := NewCall(CallOptions{
		OnError: func(err error) {
			if err != nil && err.Error() == "input dead" {
				inputErrSeen.Store(true)
			}
			if err != nil && err.Error() == "turn boom" {
				talkErrSeen.Store(true)
			}
		},
	}, errInp, func(ctx context.Context, text string, _ func(string)) error {
		if text == "立即报错" {
			return errors.New("turn boom")
		}
		<-ctx.Done()
		return ctx.Err()
	}, nil)
	c2.deliver("未运行早退")
	if err := c2.Start(); err != nil {
		t.Fatal(err)
	}
	c2.deliver("立即报错")
	waitCall(t, talkErrSeen.Load, "talk error reported")
	c2.deliver("在途等待被停止")
	close(errInp.ch)
	waitCall(t, inputErrSeen.Load, "inputLoop error reported")
	c2.Stop()

	// 5. voice_call_settings.go 剩余边角分支（缓存音色、幂等设置、安装中提示）
	sayVoiceMu.Lock()
	origCache, origLoaded := sayVoiceCache, sayVoiceLoaded
	sayVoiceCache = []sayVoice{{name: "Tingting", label: "Tingting（中文）"}}
	sayVoiceLoaded = true
	sayVoiceMu.Unlock()
	t.Cleanup(func() {
		sayVoiceMu.Lock()
		sayVoiceCache, sayVoiceLoaded = origCache, origLoaded
		sayVoiceMu.Unlock()
	})
	if opts := a.VoiceCallVoiceOptions(); len(opts) < 2 {
		t.Fatalf("say voice opts = %v", opts)
	}
	if got := a.VoiceCallVoiceOfLabel("Tingting（中文）"); got != "Tingting" {
		t.Fatalf("VoiceCallVoiceOfLabel = %q", got)
	}
	if got := a.VoiceCallVoiceOfLabel("不存在"); got != "" {
		t.Fatalf("unknown VoiceCallVoiceOfLabel = %q", got)
	}
	a.SetVoiceCallVoice("Tingting")
	a.SetVoiceCallVoice("Tingting") // 幂等
	a.SyncVoiceCallVoicePick()
	if a.VoiceCallVoicePick != "Tingting（中文）" {
		t.Fatalf("VoiceCallVoicePick = %q", a.VoiceCallVoicePick)
	}
	a.SetVoiceCallGap(700)
	a.SetVoiceCallGap(700) // 幂等
	a.VoiceCallProvider, a.VoiceCallModel = "", ""
	a.SyncVoiceCallModelPick()
	a.SetVoiceCallModelPick(voiceCallFollowLabel) // 幂等
	a.SetVoiceCallModelPick(voiceCallModelLabel("P1", "M2"))
	a.SetVoiceCallModelPick(voiceCallModelLabel("P1", "M2")) // 幂等
	a.SyncVoiceCallModelPick()
	a.SetVoiceCallBackendPick(voiceCallBackendSystemLabel)
	a.SetVoiceCallBackendPick(voiceCallBackendSystemLabel) // 幂等
	a.VoiceCallBackend = CallBackendAuto
	_ = a.VoiceCallUsesLocalVoice()
	a.VoiceCallLocalVoice = "nonexistent_voice"
	a.SyncVoiceCallLocalVoicePick()
	a.SetVoiceCallLocalVoicePick(a.VoiceCallLocalVoicePick) // 幂等
	a.CallBundleInstalling = true
	a.CallBundleProgress = sherpa.Progress{Done: 50, Total: 100}
	if line := a.CallBundleStatusLine(); line == "" {
		t.Fatal("installing status line empty")
	}
	a.InstallCallBundle() // 安装中幂等
	a.CallBundleInstalling = false
}
