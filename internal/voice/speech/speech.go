// Package speech 管理语音通话的流式分句清洗、句子级异步并发预合成与物理播放队列。
//
// 它通过窄接口 Synthesizer 与 AudioSink 同底层推理引擎和音频硬件解耦，使整个
// 播报管线可以在无音频硬件的环境下做 -race 确定性测试。关键不变式：
//   - 仅将 SplitStreaming 切出的完整句入队，流结束后再由 FinishUtterance 冲出尾巴；
//   - 每段 Utterance 具备 Active / Paused / Muted 三态，打断瞬间暂停旧回合入队；
//   - 用按 generation 归零的单调计数 queuedSentences == finishedSentences 判定
//     扬声器真实播空，彻底消除「提前退出播报态」与「在途合成误判空闲」竞态。
package speech

import (
	"context"
	"errors"
	"strings"
	"sync"

	"jagent/internal/logx"
	"jagent/internal/textutil"
)

// ErrUnsupported 表示当前平台或配置没有可用的语音合成器。
var ErrUnsupported = errors.New("当前没有可用的语音合成器")

// ErrNoVoice 表示系统里找不到语音合成程序。
var ErrNoVoice = errors.New("找不到系统语音合成程序")

// PlaybackEvent 是 AudioSink 回报的物理播放事件，与 voiceio.PlaybackEvent 同构。
type PlaybackEvent struct {
	Generation  uint64
	UtteranceID uint64
	SentenceIdx int
	Kind        string // "started" | "finished" | "flushed"
}

// Synthesizer 把单句可读文本合成为小端 16-bit 单声道 PCM 分片。
// onChunk 返回 false 或 ctx 被取消时，实现应尽快中止后续产出。
type Synthesizer interface {
	Synthesize(ctx context.Context, text string, onChunk func(sampleRate int, pcm16 []byte) bool) error
}

// AudioSink 是统一双工音频输出通道（如 voiceio.Session）的窄抽象。
type AudioSink interface {
	EnqueuePCM(generation, utteranceID uint64, sentenceIdx, sampleRate int, pcm16 []byte, finalChunk bool) error
	FlushPlayback() (uint64, error)
}

// UtteranceState 表示一段回答在播报队列里的状态。
type UtteranceState int

const (
	// UtteranceActive 表示正常接收流式新句并排播。
	UtteranceActive UtteranceState = iota
	// UtterancePaused 表示因抢话进入假打断观察窗：新句只静默记入 sentences，不送播。
	UtterancePaused
	// UtteranceMuted 表示确认真抢话后彻底静音：后续新句全部丢弃。
	UtteranceMuted
)

// Utterance 代表一轮模型回答的播报进度与全局句表。
type Utterance struct {
	id         uint64
	background bool
	state      UtteranceState
	splitCount int      // SplitStreaming 已消费的原始完整句数
	pending    string   // 尚未到达句末边界的流式尾巴
	sentences  []string // 经 CleanForSpeech 清洗后的全局句表，下标即全局句号 0..N-1
	finished   bool
}

// ID 返回这段回答的唯一标识。
func (u *Utterance) ID() uint64 {
	if u == nil {
		return 0
	}
	return u.id
}

// Callbacks 是播报队列向通话编排层回报状态变化的钩子。
type Callbacks struct {
	// OnPlaybackActive 在本代首次有句子入队准备播报时调用。
	OnPlaybackActive func()
	// OnPlaybackIdle 在本代全部已入队句子物理播完（或合成结束闭合）且无暂停续播时调用。
	OnPlaybackIdle func()
	// OnProgress 在某句开始播报或总句数变化时汇报全局进度（spoken 为已开播句数）。
	OnProgress func(utteranceID uint64, spoken, total int)
	// OnError 在合成或送播出错时调用（不含朗读正文）。
	OnError func(error)
}

type synthJob struct {
	gen         uint64
	utteranceID uint64
	sentenceIdx int
	text        string
}

type readyChunk struct {
	sampleRate int
	pcm16      []byte
}

type readySentence struct {
	gen         uint64
	utteranceID uint64
	sentenceIdx int
	chunks      []readyChunk
}

// Queue 是流式异步并发预合成与物理播报队列。
type Queue struct {
	synth Synthesizer
	sink  AudioSink
	cb    Callbacks

	mu                sync.Mutex
	closed            bool
	nextUtteranceID   uint64
	generation        uint64
	queuedSentences   int
	finishedSentences int
	playbackActive    bool
	userBusy          bool

	current  *Utterance
	spokenIn int

	paused     *Utterance
	resumeFrom int

	pendingJobs []synthJob
	deferredBg  []synthJob
	synthCancel context.CancelFunc
	synthGen    uint64

	jobNotify chan struct{}
	readyCh   chan readySentence
	doneCh    chan struct{}
	wg        sync.WaitGroup
}

// NewQueue 构造并启动一条双协程播报队列（合成协程超前预合成最多 2 句）。
func NewQueue(synth Synthesizer, sink AudioSink, cb Callbacks) *Queue {
	q := &Queue{
		synth:      synth,
		sink:       sink,
		cb:         cb,
		generation: 1,
		jobNotify:  make(chan struct{}, 1),
		readyCh:    make(chan readySentence, 2),
		doneCh:     make(chan struct{}),
	}
	q.wg.Add(2)
	go q.synthLoop()
	go q.feedLoop()
	return q
}

// NewUtterance 登记一段新的模型回答；background=true 表示来自后台工作通道，
// 在用户说话或假打断观察窗期间会自动礼让暂存。
func (q *Queue) NewUtterance(background bool) *Utterance {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.nextUtteranceID++
	return &Utterance{
		id:         q.nextUtteranceID,
		background: background,
		state:      UtteranceActive,
	}
}

// PushUtterance 接收流式累积全文，只将新增的完整句清洗后入队，尾巴暂留 u.pending。
func (q *Queue) PushUtterance(u *Utterance, fullText string) {
	if u == nil || strings.TrimSpace(fullText) == "" {
		return
	}
	complete, pending := textutil.SplitStreaming(fullText)

	q.mu.Lock()
	if q.closed || u.finished || u.state == UtteranceMuted {
		q.mu.Unlock()
		return
	}
	u.pending = pending
	var notifyActive bool
	var progressID uint64
	var progressSpoken, progressTotal int

	if len(complete) > u.splitCount {
		added := complete[u.splitCount:]
		u.splitCount = len(complete)
		notifyActive, progressID, progressSpoken, progressTotal = q.appendSentencesLocked(u, added)
	}
	q.mu.Unlock()

	if notifyActive && q.cb.OnPlaybackActive != nil {
		q.cb.OnPlaybackActive()
	}
	if progressID != 0 && q.cb.OnProgress != nil {
		q.cb.OnProgress(progressID, progressSpoken, progressTotal)
	}
}

// FinishUtterance 在一轮流式结束时冲出残留尾巴。
func (q *Queue) FinishUtterance(u *Utterance) {
	if u == nil {
		return
	}
	q.mu.Lock()
	if q.closed || u.finished {
		q.mu.Unlock()
		return
	}
	u.finished = true
	tail := strings.TrimSpace(u.pending)
	u.pending = ""
	if tail == "" || u.state == UtteranceMuted {
		q.mu.Unlock()
		return
	}
	notifyActive, progressID, progressSpoken, progressTotal := q.appendSentencesLocked(u, []string{tail})
	q.mu.Unlock()

	if notifyActive && q.cb.OnPlaybackActive != nil {
		q.cb.OnPlaybackActive()
	}
	if progressID != 0 && q.cb.OnProgress != nil {
		q.cb.OnProgress(progressID, progressSpoken, progressTotal)
	}
}

// MuteUtterance 永久静音指定回答（例如真抢话确认后终止旧回合输出）。
func (q *Queue) MuteUtterance(u *Utterance) {
	if u == nil {
		return
	}
	q.mu.Lock()
	u.state = UtteranceMuted
	if q.paused == u {
		q.paused = nil
	}
	q.mu.Unlock()
}

// Interrupt 立即打断当前播报与合成，将当前活跃回答置为 Paused 并记录全局断点。
func (q *Queue) Interrupt() {
	var newGen uint64
	if q.sink != nil {
		var err error
		newGen, err = q.sink.FlushPlayback()
		if err != nil {
			q.report(err)
		}
	}

	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	if newGen <= q.generation {
		newGen = q.generation + 1
	}
	q.generation = newGen
	q.queuedSentences = 0
	q.finishedSentences = 0
	q.playbackActive = false
	q.pendingJobs = nil
	cancel := q.synthCancel
	q.synthCancel = nil
	if q.current != nil && q.current.state == UtteranceActive {
		q.current.state = UtterancePaused
		q.paused = q.current
		q.resumeFrom = q.spokenIn
	}
	q.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	q.drainReady()
}

// Resume 在假打断观察窗到期后，从记录的全局断点恢复被暂停回答的剩余句子（含暂停期间
// 后台流式新补齐的句子）。若无剩余句可续播则返回 false。
func (q *Queue) Resume() bool {
	q.mu.Lock()
	if q.closed || q.paused == nil {
		q.mu.Unlock()
		return false
	}
	u := q.paused
	from := q.resumeFrom
	q.paused = nil
	if u.state != UtterancePaused || from >= len(u.sentences) {
		if u.state == UtterancePaused {
			u.state = UtteranceActive
		}
		q.mu.Unlock()
		return false
	}
	u.state = UtteranceActive
	q.current = u
	q.spokenIn = from
	notifyActive := false
	for idx := from; idx < len(u.sentences); idx++ {
		if q.enqueueJobLocked(synthJob{
			gen:         q.generation,
			utteranceID: u.id,
			sentenceIdx: idx,
			text:        u.sentences[idx],
		}) {
			notifyActive = true
		}
	}
	total := len(u.sentences)
	uid := u.id
	q.mu.Unlock()

	if notifyActive && q.cb.OnPlaybackActive != nil {
		q.cb.OnPlaybackActive()
	}
	if q.cb.OnProgress != nil {
		q.cb.OnProgress(uid, from, total)
	}
	return true
}

// DiscardPaused 在真抢话确认后永久放弃暂存的旧回答续播，并将其置为 Muted。
func (q *Queue) DiscardPaused() {
	q.mu.Lock()
	if q.paused != nil {
		q.paused.state = UtteranceMuted
		q.paused = nil
	}
	q.mu.Unlock()
}

// SetUserBusy 标记用户是否正在说话或处于假打断观察窗；为 true 时后台工作播报自动礼让
// 暂存，恢复为 false 时顺延排入播报队列。
func (q *Queue) SetUserBusy(busy bool) {
	q.mu.Lock()
	if q.closed || q.userBusy == busy {
		q.mu.Unlock()
		return
	}
	q.userBusy = busy
	notifyActive := false
	if !busy && len(q.deferredBg) > 0 {
		deferred := q.deferredBg
		q.deferredBg = nil
		for _, j := range deferred {
			j.gen = q.generation
			if q.enqueueJobLocked(j) {
				notifyActive = true
			}
		}
	}
	q.mu.Unlock()

	if notifyActive && q.cb.OnPlaybackActive != nil {
		q.cb.OnPlaybackActive()
	}
}

// HandlePlaybackEvent 消费底层 AudioSink 上报的物理播放进度事件。
func (q *Queue) HandlePlaybackEvent(ev PlaybackEvent) {
	var fireProgress bool
	var progressID uint64
	var spoken, total int
	var fireIdle bool

	q.mu.Lock()
	if q.closed || ev.Generation != q.generation {
		q.mu.Unlock()
		return
	}
	switch ev.Kind {
	case "started":
		if q.current != nil && q.current.id == ev.UtteranceID {
			if ev.SentenceIdx+1 > q.spokenIn {
				q.spokenIn = ev.SentenceIdx + 1
			}
			fireProgress = true
			progressID = ev.UtteranceID
			spoken = q.spokenIn
			total = len(q.current.sentences)
		}
	case "finished":
		fireIdle = q.closeSentenceLocked(ev.Generation)
	}
	q.mu.Unlock()

	if fireProgress && q.cb.OnProgress != nil {
		q.cb.OnProgress(progressID, spoken, total)
	}
	if fireIdle && q.cb.OnPlaybackIdle != nil {
		q.cb.OnPlaybackIdle()
	}
}

// Progress 返回当前主回答的全局已开播句数与总句数，供浮层显示。
func (q *Queue) Progress() (spoken, total int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.current == nil {
		return 0, 0
	}
	return q.spokenIn, len(q.current.sentences)
}

// PlaybackActive 报告扬声器是否仍有未播完的在途句子。
func (q *Queue) PlaybackActive() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.playbackActive
}

// Close 停止播放、取消在途合成并等待后台协程全部退出。
func (q *Queue) Close() error {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return nil
	}
	q.closed = true
	q.pendingJobs = nil
	q.deferredBg = nil
	cancel := q.synthCancel
	q.synthCancel = nil
	close(q.doneCh)
	q.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if q.sink != nil {
		_, _ = q.sink.FlushPlayback()
	}
	q.wg.Wait()
	return nil
}

func (q *Queue) appendSentencesLocked(u *Utterance, raw []string) (notifyActive bool, progressID uint64, spoken, total int) {
	addedAny := false
	for _, line := range raw {
		clean := textutil.CleanForSpeech(line)
		if clean == "" {
			continue
		}
		idx := len(u.sentences)
		u.sentences = append(u.sentences, clean)
		addedAny = true

		if u.state == UtterancePaused {
			// 假打断观察窗中：静默记录，不送播。
			continue
		}
		job := synthJob{
			gen:         q.generation,
			utteranceID: u.id,
			sentenceIdx: idx,
			text:        clean,
		}
		if u.background && q.userBusy {
			q.deferredBg = append(q.deferredBg, job)
			continue
		}
		if q.current != u {
			q.current = u
			q.spokenIn = idx
		}
		if q.enqueueJobLocked(job) {
			notifyActive = true
		}
	}
	if addedAny && q.current == u {
		return notifyActive, u.id, q.spokenIn, len(u.sentences)
	}
	return notifyActive, 0, 0, 0
}

func (q *Queue) enqueueJobLocked(j synthJob) bool {
	wasActive := q.playbackActive
	q.queuedSentences++
	q.playbackActive = true
	q.pendingJobs = append(q.pendingJobs, j)
	select {
	case q.jobNotify <- struct{}{}:
	default:
	}
	return !wasActive
}

func (q *Queue) closeSentenceLocked(gen uint64) bool {
	if gen != q.generation || q.queuedSentences == 0 {
		return false
	}
	q.finishedSentences++
	if q.finishedSentences >= q.queuedSentences {
		q.queuedSentences = 0
		q.finishedSentences = 0
		if q.playbackActive && q.paused == nil {
			q.playbackActive = false
			return true
		}
	}
	return false
}

func (q *Queue) synthLoop() {
	defer q.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			logx.Panicf("voice", "speech synthLoop", r)
		}
	}()
	for {
		job, ok := q.nextJob()
		if !ok {
			return
		}
		q.runSynthJob(job)
	}
}

func (q *Queue) nextJob() (synthJob, bool) {
	for {
		q.mu.Lock()
		if q.closed {
			q.mu.Unlock()
			return synthJob{}, false
		}
		if len(q.pendingJobs) > 0 {
			j := q.pendingJobs[0]
			q.pendingJobs = q.pendingJobs[1:]
			q.mu.Unlock()
			return j, true
		}
		q.mu.Unlock()

		select {
		case <-q.doneCh:
			return synthJob{}, false
		case <-q.jobNotify:
		}
	}
}

func (q *Queue) runSynthJob(job synthJob) {
	q.mu.Lock()
	if q.closed || job.gen != q.generation {
		q.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	q.synthCancel = cancel
	q.synthGen = job.gen
	q.mu.Unlock()

	defer func() {
		cancel()
		q.mu.Lock()
		if q.synthGen == job.gen {
			q.synthCancel = nil
		}
		q.mu.Unlock()
	}()

	if q.synth == nil {
		q.report(ErrUnsupported)
		q.closeFailedJob(job.gen)
		return
	}

	var chunks []readyChunk
	err := q.synth.Synthesize(ctx, job.text, func(sampleRate int, pcm16 []byte) bool {
		if ctx.Err() != nil {
			return false
		}
		if len(pcm16) == 0 {
			return true
		}
		cp := make([]byte, len(pcm16))
		copy(cp, pcm16)
		chunks = append(chunks, readyChunk{sampleRate: sampleRate, pcm16: cp})
		return true
	})
	if err != nil {
		if !errors.Is(err, context.Canceled) && ctx.Err() == nil {
			q.report(err)
			q.closeFailedJob(job.gen)
		}
		return
	}
	if len(chunks) == 0 {
		q.closeFailedJob(job.gen)
		return
	}

	ready := readySentence{
		gen:         job.gen,
		utteranceID: job.utteranceID,
		sentenceIdx: job.sentenceIdx,
		chunks:      chunks,
	}
	select {
	case q.readyCh <- ready:
	case <-ctx.Done():
	case <-q.doneCh:
	}
}

func (q *Queue) feedLoop() {
	defer q.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			logx.Panicf("voice", "speech feedLoop", r)
		}
	}()
	for {
		select {
		case <-q.doneCh:
			return
		case item := <-q.readyCh:
			q.mu.Lock()
			stale := q.closed || item.gen != q.generation
			q.mu.Unlock()
			if stale {
				continue
			}
			if q.sink == nil {
				q.closeFailedJob(item.gen)
				continue
			}
			var enqueueErr error
			for i, ch := range item.chunks {
				isLast := i == len(item.chunks)-1
				if err := q.sink.EnqueuePCM(item.gen, item.utteranceID, item.sentenceIdx, ch.sampleRate, ch.pcm16, isLast); err != nil {
					enqueueErr = err
					break
				}
			}
			if enqueueErr != nil {
				q.report(enqueueErr)
				q.closeFailedJob(item.gen)
			}
		}
	}
}

func (q *Queue) closeFailedJob(gen uint64) {
	q.mu.Lock()
	fireIdle := q.closeSentenceLocked(gen)
	q.mu.Unlock()
	if fireIdle && q.cb.OnPlaybackIdle != nil {
		q.cb.OnPlaybackIdle()
	}
}

func (q *Queue) drainReady() {
	for {
		select {
		case <-q.readyCh:
		default:
			return
		}
	}
}

func (q *Queue) report(err error) {
	if err == nil {
		return
	}
	logx.Warnf("voice", "speech: %v", logx.SafeError(err))
	if q.cb.OnError != nil {
		q.cb.OnError(err)
	}
}
