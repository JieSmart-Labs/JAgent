package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"jagent/internal/logx"
	"jagent/internal/voice/speech"
	"jagent/internal/voice/turn"
)

// CallPhase 是语音通话所处的阶段。
type CallPhase int

const (
	// CallIdle 表示通话未开启。
	CallIdle CallPhase = iota
	// CallStarting 表示正在异步请求音频权限与初始化本地引擎，界面不冻结。
	CallStarting
	// CallListening 表示正在持续听写用户说话。
	CallListening
	// CallThinking 表示一句话已交给闲聊模型，等待回复。
	CallThinking
	// CallSpeaking 表示扬声器正在播报回答。
	CallSpeaking
)

// String 返回阶段的可读名，供日志与浮层使用。
func (p CallPhase) String() string {
	switch p {
	case CallStarting:
		return "starting"
	case CallListening:
		return "listening"
	case CallThinking:
		return "thinking"
	case CallSpeaking:
		return "speaking"
	default:
		return "idle"
	}
}

// CallInputKind 区分音频输入事件的类型。
type CallInputKind int

const (
	// InputVAD 表示声学 VAD 人声活跃态变化。
	InputVAD CallInputKind = iota
	// InputPartial 表示指定 segID 的流式中间文本。
	InputPartial
	// InputFinal 表示指定 segID 的段末最终文本。
	InputFinal
)

// CallInputEvent 是底层听写源（本地 VAD+SenseVoice 或系统识别）送入通话引擎的结构化事件。
type CallInputEvent struct {
	Kind   CallInputKind
	Active bool
	SegID  uint64
	Text   string
	At     time.Time
}

// CallInput 是通话使用的结构化输入源，持续推送 VAD 与分段文本事件直到 ctx 取消。
type CallInput interface {
	Run(ctx context.Context, emit func(CallInputEvent)) error
}

// CallInputSegmentResetter 是可选接口：当一轮发言结束时通知系统识别器切开下一段，
// 避免长时识别累积文本回改造成重复发送。
type CallInputSegmentResetter interface {
	ResetSegment()
}

// CallTalk 是通话将一句话交给闲聊通道并流式取回全文的入口。
// emit 参数是「到目前为止」的累积全文；允许并发调用。
type CallTalk func(ctx context.Context, text string, emit func(full string)) error

// CallOptions 是通话引擎的配置与回调。
type CallOptions struct {
	// Turn 是判停参数，零值字段由 turn.DefaultOptions 兜底。
	Turn turn.Options
	// AECActive 报告当前音频通道是否启用了同源回声消除；为假时判停器自动抬高打断门槛。
	AECActive bool
	// OnPhase 在相位变化时调用，供浮层更新。
	OnPhase func(CallPhase)
	// OnPartial 在当前实时识别文字变化时调用，供浮层显示。
	OnPartial func(text string)
	// OnError 在听写、合成或模型出错时调用。
	OnError func(error)
}

const callTickInterval = 100 * time.Millisecond

// CallGapMin / CallGapMax 是设置页「判停灵敏度」滑杆的合法区间（毫秒）。
const (
	CallGapMin = 400
	CallGapMax = 1500
)

// clampCallGap 将判停阈值夹入合法区间，零值或负数取默认值。
func clampCallGap(ms int) int {
	if ms <= 0 {
		return int(turn.DefaultOptions().HoldShort / time.Millisecond)
	}
	return min(max(ms, CallGapMin), CallGapMax)
}

type activeTurn struct {
	cancel    context.CancelFunc
	utterance *speech.Utterance
}

// Call 把听（CallInput）、判（turn.Detector）、聊（CallTalk）与播（speech.Queue）
// 编排为全双工通话循环。
//
// 并发安全：所有导出方法均可在任意 goroutine 调用。锁纪律：锁内只读状态与推演
// turn.Detector，锁外才触发 speech / CallTalk / 回调动作。
type Call struct {
	opts      CallOptions
	input     CallInput
	talk      CallTalk
	queue     *speech.Queue
	aecActive bool

	mu       sync.Mutex
	phase    CallPhase
	seq      uint64
	running  bool
	ctx      context.Context
	cancel   context.CancelFunc
	detector *turn.Detector

	turns      map[uint64]*activeTurn
	pausedTurn uint64
	lastTurnID uint64
	turnSeq    uint64
}

// NewCall 构造一个通话引擎。queue 允许为 nil（无语音合成平台下的只听不说模式）。
func NewCall(opts CallOptions, input CallInput, talk CallTalk, queue *speech.Queue) *Call {
	det := turn.New(opts.Turn)
	det.SetPlayback(false, opts.AECActive)
	return &Call{
		opts:      opts,
		input:     input,
		talk:      talk,
		queue:     queue,
		aecActive: opts.AECActive,
		detector:  det,
		turns:     make(map[uint64]*activeTurn),
	}
}

// SpeechCallbacks 返回应当接给 speech.Queue 的标准回调，确保扬声器真实物理播报态
// 与判停器、通话相位严格同步（绝不因 LLM 提前结束而退出播报态）。
func (c *Call) SpeechCallbacks() speech.Callbacks {
	return speech.Callbacks{
		OnPlaybackActive: func() {
			c.mu.Lock()
			if !c.running {
				c.mu.Unlock()
				return
			}
			c.detector.SetPlayback(true, c.aecActive)
			c.mu.Unlock()
			c.setPhase(CallSpeaking)
		},
		OnPlaybackIdle: func() {
			c.mu.Lock()
			if !c.running {
				c.mu.Unlock()
				return
			}
			c.detector.SetPlayback(false, c.aecActive)
			phase := c.phase
			c.mu.Unlock()
			if phase == CallSpeaking {
				c.setPhase(CallListening)
			}
		},
		OnProgress: func(uint64, int, int) {},
		OnError:    func(err error) { c.report(err) },
	}
}

// SetQueue 在 Start 之前注入播报队列，避免 Call 与 speech.Queue 互为构造依赖。
func (c *Call) SetQueue(q *speech.Queue) {
	c.mu.Lock()
	c.queue = q
	c.mu.Unlock()
}

// Queue 返回当前播报队列（只听不说模式为 nil）。
func (c *Call) Queue() *speech.Queue {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.queue
}

// Phase 返回当前通话阶段。
func (c *Call) Phase() CallPhase {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.phase
}

// Active 报告通话循环是否正在运行。
func (c *Call) Active() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.running
}

// Speech 返回当前主回答的全局已开播句数与总句数，供浮层展示进度。
func (c *Call) Speech() (spoken, total int) {
	q := c.Queue()
	if q == nil {
		return 0, 0
	}
	return q.Progress()
}

// Start 启动通话听写与判停循环。重复调用为空操作。
func (c *Call) Start() error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return nil
	}
	if c.input == nil {
		c.mu.Unlock()
		return errors.New("当前平台没有可用的通话听写源")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.ctx, c.cancel = ctx, cancel
	c.running = true
	c.seq++
	seq := c.seq
	c.detector.Reset()
	c.detector.SetPlayback(false, c.aecActive)
	c.pausedTurn = 0
	c.lastTurnID = 0
	c.mu.Unlock()

	logx.Noticef("voice", "call start seq=%d aec=%v", seq, c.aecActive)
	c.setPhase(CallListening)
	go c.inputLoop(ctx, seq)
	go c.tickLoop(ctx, seq)
	return nil
}

// Stop 挂断通话：停听写、停播报、取消全部在途闲聊回合。
func (c *Call) Stop() {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	c.running = false
	c.seq++
	cancel := c.cancel
	c.cancel = nil
	turns := c.turns
	c.turns = make(map[uint64]*activeTurn)
	c.pausedTurn = 0
	c.lastTurnID = 0
	c.detector.Reset()
	q := c.queue
	c.mu.Unlock()

	if q != nil {
		q.Interrupt()
		q.DiscardPaused()
	}
	if cancel != nil {
		cancel()
	}
	for _, t := range turns {
		if t.cancel != nil {
			t.cancel()
		}
	}
	logx.Noticef("voice", "call stop")
	c.setPhase(CallIdle)
}

// NewWorkUtterance 为工作通道或子代理新建一段后台优先级的播报进度对象。
func (c *Call) NewWorkUtterance() *speech.Utterance {
	q := c.Queue()
	if q == nil {
		return nil
	}
	return q.NewUtterance(true)
}

// PushWorkSpeech 把工作通道或子代理的流式全文按完整句排入播报队列。
func (c *Call) PushWorkSpeech(u *speech.Utterance, fullText string) {
	q := c.Queue()
	if q == nil || u == nil || !c.Active() {
		return
	}
	q.PushUtterance(u, fullText)
}

// FinishWorkSpeech 冲出工作通道或子代理本轮末尾的残留尾巴。
func (c *Call) FinishWorkSpeech(u *speech.Utterance) {
	q := c.Queue()
	if q == nil || u == nil || !c.Active() {
		return
	}
	q.FinishUtterance(u)
}

// FeedEvent 向通话状态机送入一条结构化输入事件（测试可直接调用，生产由 inputLoop 调用）。
func (c *Call) FeedEvent(ev CallInputEvent) turn.Decision {
	if ev.At.IsZero() {
		ev.At = time.Now()
	}
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return turn.Decision{}
	}
	var dec turn.Decision
	switch ev.Kind {
	case InputVAD:
		dec = c.detector.OnVAD(ev.Active, ev.At)
	case InputPartial:
		dec = c.detector.OnPartial(ev.SegID, ev.Text, ev.At)
	case InputFinal:
		dec = c.detector.OnFinal(ev.SegID, ev.Text, ev.At)
	}
	partialText := c.detector.CurrentText()
	c.mu.Unlock()

	if ev.Kind != InputVAD && c.opts.OnPartial != nil && partialText != "" {
		c.opts.OnPartial(partialText)
	}
	c.applyDecision(dec)
	return dec
}

// Tick 推进判停与假打断恢复计时（测试可直接调用，生产由 tickLoop 调用）。
func (c *Call) Tick(at time.Time) turn.Decision {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return turn.Decision{}
	}
	dec := c.detector.Tick(at)
	c.mu.Unlock()

	c.applyDecision(dec)
	return dec
}

func (c *Call) applyDecision(dec turn.Decision) {
	q := c.Queue()
	switch dec.Event {
	case turn.EventOnset:
		if q != nil {
			q.SetUserBusy(true)
		}
	case turn.EventBargeIn:
		// 立即掐断播放并暂停旧回答后续入队，避免旧 LLM 流式继续发声压着用户。
		c.mu.Lock()
		c.pausedTurn = c.lastTurnID
		c.mu.Unlock()
		if q != nil {
			q.Interrupt()
			q.SetUserBusy(true)
		}
		c.setPhase(CallListening)
	case turn.EventCancelResume:
		// 确认是真抢话：永久放弃旧回答续播并取消旧回合，释放算力与防漏播。
		c.discardPausedTurn()
	case turn.EventResumeSpeech:
		// 假打断观察窗到期且用户未继续说：从准确全局断点恢复旧回答。
		if q != nil && q.Resume() {
			c.mu.Lock()
			c.pausedTurn = 0
			c.detector.SetPlayback(true, c.aecActive)
			c.mu.Unlock()
			q.SetUserBusy(false)
			c.setPhase(CallSpeaking)
		} else if q != nil {
			q.SetUserBusy(false)
		}
	case turn.EventEnded:
		c.discardPausedTurn()
		if q != nil {
			q.SetUserBusy(false)
		}
		if r, ok := c.input.(CallInputSegmentResetter); ok {
			r.ResetSegment()
		}
		if strings.TrimSpace(dec.Text) != "" {
			c.setPhase(CallThinking)
			c.deliver(dec.Text)
		}
	}
}

func (c *Call) discardPausedTurn() {
	c.mu.Lock()
	pid := c.pausedTurn
	c.pausedTurn = 0
	var cancel context.CancelFunc
	var utt *speech.Utterance
	if pid != 0 {
		if t := c.turns[pid]; t != nil {
			cancel = t.cancel
			utt = t.utterance
		}
	}
	q := c.queue
	c.mu.Unlock()

	if q != nil {
		q.DiscardPaused()
		if utt != nil {
			q.MuteUtterance(utt)
		}
	}
	if cancel != nil {
		cancel()
	}
}

func (c *Call) deliver(text string) {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.turnSeq++
	id := c.turnSeq
	var u *speech.Utterance
	if c.queue != nil {
		u = c.queue.NewUtterance(false)
	}
	c.turns[id] = &activeTurn{cancel: cancel, utterance: u}
	c.lastTurnID = id
	seq := c.seq
	q := c.queue
	c.mu.Unlock()

	logx.Noticef("voice", "call turn start id=%d bytes=%d", id, len([]byte(text)))
	go func() {
		defer c.guard("回合")()
		if c.talk != nil {
			err := c.talk(ctx, text, func(full string) {
				if q != nil && u != nil {
					q.PushUtterance(u, full)
				} else {
					// 只听不说模式也如实呈现模型正在输出。
					c.setPhase(CallSpeaking)
				}
			})
			if q != nil && u != nil && err == nil {
				q.FinishUtterance(u)
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				logx.Warnf("voice", "call turn id=%d failed: %v", id, logx.SafeError(err))
				c.report(err)
			}
		}
		c.finishTurn(id, seq)
	}()
}

// finishTurn 清理本轮登记。有播报队列时绝不提前退出 CallSpeaking（由扬声器物理播完
// 回调 OnPlaybackIdle 切换，根除 B3）；仅在无播报器（只听不说）或本轮未产生任何播报
// 且已无在途回合时归回 CallListening（关闭 H-2）。
func (c *Call) finishTurn(id, seq uint64) {
	c.mu.Lock()
	t := c.turns[id]
	delete(c.turns, id)
	if c.pausedTurn == id {
		c.pausedTurn = 0
	}
	remaining := len(c.turns)
	running := c.running && c.seq == seq
	phase := c.phase
	q := c.queue
	c.mu.Unlock()

	if t != nil && t.cancel != nil {
		t.cancel()
	}
	if !running || remaining > 0 {
		return
	}
	if q == nil || !q.PlaybackActive() {
		if phase == CallThinking || phase == CallSpeaking {
			c.mu.Lock()
			c.detector.SetPlayback(false, c.aecActive)
			c.mu.Unlock()
			c.setPhase(CallListening)
		}
	}
}

func (c *Call) inputLoop(ctx context.Context, seq uint64) {
	defer c.guard("听写")()
	err := c.input.Run(ctx, func(ev CallInputEvent) {
		c.mu.Lock()
		stale := !c.running || c.seq != seq
		c.mu.Unlock()
		if stale {
			return
		}
		c.FeedEvent(ev)
	})
	if err != nil && !errors.Is(err, context.Canceled) && ctx.Err() == nil {
		logx.Warnf("voice", "call input: %v", logx.SafeError(err))
		c.report(err)
	}
}

func (c *Call) tickLoop(ctx context.Context, seq uint64) {
	defer c.guard("判停")()
	ticker := time.NewTicker(callTickInterval)
	defer ticker.Stop()
	for {
		var now time.Time
		select {
		case <-ctx.Done():
			return
		case now = <-ticker.C:
		}
		c.mu.Lock()
		stale := !c.running || c.seq != seq
		c.mu.Unlock()
		if stale {
			return
		}
		c.Tick(now)
	}
}

func (c *Call) setPhase(p CallPhase) {
	c.mu.Lock()
	changed := c.phase != p
	c.phase = p
	cb := c.opts.OnPhase
	c.mu.Unlock()
	if changed && cb != nil {
		cb(p)
	}
}

func (c *Call) report(err error) {
	if err == nil {
		return
	}
	if c.opts.OnError != nil {
		c.opts.OnError(err)
	}
}

func (c *Call) guard(what string) func() {
	return func() {
		if r := recover(); r != nil {
			logx.Panicf("voice", "call "+what, r)
			c.report(errors.New("通话中途出错：" + what))
		}
	}
}
