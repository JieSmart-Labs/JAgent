package speech

import (
	"context"
	"encoding/binary"
	"reflect"
	"sync"
	"testing"
	"time"
)

type fakeSynth struct {
	mu       sync.Mutex
	delay    time.Duration
	spoken   []string
	onCalled func(text string)
}

func (f *fakeSynth) Synthesize(ctx context.Context, text string, onChunk func(int, []byte) bool) error {
	f.mu.Lock()
	f.spoken = append(f.spoken, text)
	delay := f.delay
	cb := f.onCalled
	f.mu.Unlock()
	if cb != nil {
		cb(text)
	}
	if delay > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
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
	mu        sync.Mutex
	gen       uint64
	playDelay time.Duration
	q         *Queue
	enqueued  []int
	autoPlay  bool
	holdCh    chan struct{}
}

func newFakeSink(playDelay time.Duration) *fakeSink {
	return &fakeSink{gen: 1, playDelay: playDelay, autoPlay: true}
}

func (s *fakeSink) EnqueuePCM(gen, uid uint64, idx, rate int, pcm []byte, final bool) error {
	s.mu.Lock()
	if gen != s.gen {
		s.mu.Unlock()
		return nil
	}
	s.enqueued = append(s.enqueued, idx)
	q := s.q
	delay := s.playDelay
	auto := s.autoPlay
	hold := s.holdCh
	s.mu.Unlock()

	if !auto {
		return nil
	}
	go func() {
		q.HandlePlaybackEvent(PlaybackEvent{Generation: gen, UtteranceID: uid, SentenceIdx: idx, Kind: "started"})
		if hold != nil {
			<-hold
		}
		if delay > 0 {
			time.Sleep(delay)
		}
		if final {
			q.HandlePlaybackEvent(PlaybackEvent{Generation: gen, UtteranceID: uid, SentenceIdx: idx, Kind: "finished"})
		}
	}()
	return nil
}

func (s *fakeSink) FlushPlayback() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gen++
	return s.gen, nil
}

func waitCond(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", msg)
}

func TestStreamingTokenByTokenNoDrop(t *testing.T) {
	// 回归 B1：逐 token 喂入流式全文，每句话只播一次且零漏字，末尾由 FinishUtterance 冲出。
	synth := &fakeSynth{}
	sink := newFakeSink(2 * time.Millisecond)
	idleCh := make(chan struct{}, 2)
	q := NewQueue(synth, sink, Callbacks{
		OnPlaybackIdle: func() { idleCh <- struct{}{} },
	})
	sink.q = q
	defer q.Close()

	u := q.NewUtterance(false)
	tokens := []string{
		"你",
		"你好",
		"你好，今天天气",
		"你好，今天天气真不错。",
		"你好，今天天气真不错。晚上",
	}
	for _, full := range tokens {
		q.PushUtterance(u, full)
	}
	q.FinishUtterance(u)

	select {
	case <-idleCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for idle")
	}

	want := []string{"你好，今天天气真不错。", "晚上"}
	if got := synth.list(); !reflect.DeepEqual(got, want) {
		t.Fatalf("synthesized = %q, want %q", got, want)
	}
}

func TestInterruptPausesNewStreamingSentencesAndResumesCleanly(t *testing.T) {
	// 回归 B-6 + B2：打断瞬间暂停旧 Utterance，旧 LLM 后续新句只静默存档不送播；
	// 假打断恢复后从准确断点连同暂停期间新到的句子一起续播。
	synth := &fakeSynth{}
	sink := newFakeSink(0)
	sink.autoPlay = false
	idleCh := make(chan struct{}, 2)
	q := NewQueue(synth, sink, Callbacks{
		OnPlaybackIdle: func() { idleCh <- struct{}{} },
	})
	sink.q = q
	defer q.Close()

	u := q.NewUtterance(false)
	q.PushUtterance(u, "第一句。第二句。")
	waitCond(t, func() bool { return len(synth.list()) == 2 }, "two sentences queued")

	// 模拟第 0 句已经开始播放，此时打断。
	q.HandlePlaybackEvent(PlaybackEvent{Generation: 1, UtteranceID: u.ID(), SentenceIdx: 0, Kind: "started"})
	q.Interrupt()

	// 打断后旧 LLM 又流式吐出第 3 句：必须静默存档，绝不立刻送合成。
	q.PushUtterance(u, "第一句。第二句。第三句。")
	q.FinishUtterance(u)
	time.Sleep(30 * time.Millisecond)
	if len(synth.list()) != 2 {
		t.Fatalf("paused utterance leaked into synth: %q", synth.list())
	}

	// 假打断恢复：从断点 idx=1（第二句）起续播，并包含暂停期间到达的第三句。
	sink.autoPlay = true
	if !q.Resume() {
		t.Fatal("expected Resume to return true")
	}
	select {
	case <-idleCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for resumed playback idle")
	}

	want := []string{"第一句。", "第二句。", "第二句。", "第三句。"}
	if got := synth.list(); !reflect.DeepEqual(got, want) {
		t.Fatalf("resumed synth = %q, want %q", got, want)
	}
}

func TestQueuedVsFinishedPreventsPrematureIdleRace(t *testing.T) {
	// 回归 H-1 & B3：第 1 句播完时第 2 句仍在合成，绝不能提前触发 OnPlaybackIdle。
	secondSynthGate := make(chan struct{})
	var callNum int
	synth := &fakeSynth{}
	synth.onCalled = func(text string) {
		callNum++
		if callNum == 2 {
			<-secondSynthGate
		}
	}
	sink := newFakeSink(2 * time.Millisecond)
	idleCount := 0
	var idleMu sync.Mutex
	q := NewQueue(synth, sink, Callbacks{
		OnPlaybackIdle: func() {
			idleMu.Lock()
			idleCount++
			idleMu.Unlock()
		},
	})
	sink.q = q
	defer q.Close()

	u := q.NewUtterance(false)
	q.PushUtterance(u, "第一句。第二句。")
	// 等第 1 句真实播完。
	time.Sleep(40 * time.Millisecond)
	idleMu.Lock()
	premature := idleCount
	idleMu.Unlock()
	if premature != 0 {
		t.Fatalf("premature idle fired %d times while sentence 2 still synthesizing", premature)
	}

	// 放行第 2 句合成并等其播完。
	close(secondSynthGate)
	waitCond(t, func() bool {
		idleMu.Lock()
		defer idleMu.Unlock()
		return idleCount == 1
	}, "final idle after sentence 2")
}

func TestParallelPrefetchSynthesizesWhilePlaying(t *testing.T) {
	// 回归 B8：合成 80ms + 播放 120ms，3 句串行需 600ms，并行预合成应明显更快。
	synth := &fakeSynth{delay: 80 * time.Millisecond}
	sink := newFakeSink(120 * time.Millisecond)
	idleCh := make(chan struct{}, 1)
	q := NewQueue(synth, sink, Callbacks{
		OnPlaybackIdle: func() { idleCh <- struct{}{} },
	})
	sink.q = q
	defer q.Close()

	start := time.Now()
	u := q.NewUtterance(false)
	q.PushUtterance(u, "第一句。第二句。第三句。")
	select {
	case <-idleCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout")
	}
	elapsed := time.Since(start)
	// 串行理论耗时 3*(80+120)=600ms；并行预合成且各句异步播应显著低于 500ms。
	if elapsed > 480*time.Millisecond {
		t.Fatalf("expected parallel prefetch speedup, took %v", elapsed)
	}
}

func TestBackgroundWorkDefersWhileUserBusy(t *testing.T) {
	// 回归 B-6 补充：用户说话期间后台工作播报暂存礼让，空闲后自动顺延播报。
	synth := &fakeSynth{}
	sink := newFakeSink(2 * time.Millisecond)
	idleCh := make(chan struct{}, 2)
	q := NewQueue(synth, sink, Callbacks{
		OnPlaybackIdle: func() { idleCh <- struct{}{} },
	})
	sink.q = q
	defer q.Close()

	q.SetUserBusy(true)
	bg := q.NewUtterance(true)
	q.PushUtterance(bg, "后台测试全部通过。")
	time.Sleep(30 * time.Millisecond)
	if len(synth.list()) != 0 {
		t.Fatalf("background speech interrupted busy user: %q", synth.list())
	}

	q.SetUserBusy(false)
	select {
	case <-idleCh:
	case <-time.After(2 * time.Second):
		t.Fatal("deferred background speech did not play after user idle")
	}
	if got := synth.list(); !reflect.DeepEqual(got, []string{"后台测试全部通过。"}) {
		t.Fatalf("got %q", got)
	}
}

func TestExtractWAVPCM16WithExtraChunk(t *testing.T) {
	// 构造含 FLLR 扩展块的 WAVE（模拟 macOS say 输出），验证正确跳块提取 PCM。
	var buf []byte
	buf = append(buf, "RIFF"...)
	buf = append(buf, 0, 0, 0, 0)
	buf = append(buf, "WAVE"...)
	// fmt chunk (16 bytes)
	buf = append(buf, "fmt "...)
	var sz [4]byte
	binary.LittleEndian.PutUint32(sz[:], 16)
	buf = append(buf, sz[:]...)
	var fmtBody [16]byte
	binary.LittleEndian.PutUint16(fmtBody[0:2], 1)
	binary.LittleEndian.PutUint16(fmtBody[2:4], 1)
	binary.LittleEndian.PutUint32(fmtBody[4:8], 22050)
	buf = append(buf, fmtBody[:]...)
	// FLLR chunk (6 bytes)
	buf = append(buf, "FLLR"...)
	binary.LittleEndian.PutUint32(sz[:], 6)
	buf = append(buf, sz[:]...)
	buf = append(buf, 0, 0, 0, 0, 0, 0)
	// data chunk (4 bytes)
	buf = append(buf, "data"...)
	binary.LittleEndian.PutUint32(sz[:], 4)
	buf = append(buf, sz[:]...)
	buf = append(buf, 0x11, 0x22, 0x33, 0x44)

	rate, pcm, err := extractWAVPCM16(buf)
	if err != nil {
		t.Fatalf("extractWAVPCM16: %v", err)
	}
	if rate != 22050 || !reflect.DeepEqual(pcm, []byte{0x11, 0x22, 0x33, 0x44}) {
		t.Fatalf("rate=%d pcm=%x", rate, pcm)
	}
	if _, _, err := extractWAVPCM16([]byte("bad")); err == nil {
		t.Fatal("expected error for invalid wav")
	}
}

type errSynth struct{ err error }

func (e errSynth) Synthesize(context.Context, string, func(int, []byte) bool) error { return e.err }

func TestDiscardPausedMuteAndErrorClosure(t *testing.T) {
	// 1. DiscardPaused 与 MuteUtterance 永久阻断旧回合后续入队
	synth := &fakeSynth{}
	sink := newFakeSink(0)
	sink.autoPlay = false
	q := NewQueue(synth, sink, Callbacks{})
	sink.q = q
	defer q.Close()

	u := q.NewUtterance(false)
	q.PushUtterance(u, "第一句。")
	waitCond(t, func() bool { return len(synth.list()) == 1 }, "first sentence")
	q.Interrupt()
	q.DiscardPaused()
	if q.Resume() {
		t.Fatal("Resume must fail after DiscardPaused")
	}
	q.PushUtterance(u, "第一句。第二句。")
	time.Sleep(25 * time.Millisecond)
	if len(synth.list()) != 1 {
		t.Fatalf("muted utterance leaked: %q", synth.list())
	}

	// 2. 合成失败同样闭合 queued==finished 并触发 OnPlaybackIdle + OnError
	errCh := make(chan error, 1)
	idleCh := make(chan struct{}, 1)
	q2 := NewQueue(errSynth{err: ErrNoVoice}, newFakeSink(0), Callbacks{
		OnError:        func(err error) { errCh <- err },
		OnPlaybackIdle: func() { idleCh <- struct{}{} },
	})
	defer q2.Close()
	u2 := q2.NewUtterance(false)
	q2.PushUtterance(u2, "测试报错闭合。")
	select {
	case <-errCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected OnError")
	}
	select {
	case <-idleCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected OnPlaybackIdle after synth error closure")
	}
	if q2.PlaybackActive() {
		t.Fatal("PlaybackActive must be false after error closure")
	}
	if s, tot := q2.Progress(); s != 0 || tot != 1 {
		t.Fatalf("progress = %d/%d", s, tot)
	}
}
