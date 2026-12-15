package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"jagent/internal/logx"
	"jagent/internal/textutil"
	"jagent/internal/voice/speaker"
	"jagent/internal/voice/turndetector"
)

// CallPhase 是语音通话所处的一拍。
type CallPhase int

const (
	// CallIdle 表示通话没开。
	CallIdle CallPhase = iota
	// CallListening 表示在听用户说话。
	CallListening
	// CallThinking 表示话已经交给模型，等第一个字。
	CallThinking
	// CallSpeaking 表示正在播报模型的回答。
	CallSpeaking
)

// String 是相位的可读名，日志与浮层文案用。
func (p CallPhase) String() string {
	switch p {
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

// CallListener 是通话使用的听写器：持续把麦克风的识别结果送出来，直到
// ctx 结束。
//
// 它是通话唯一依赖的音频输入。onPartial 收到的是「到目前为止」的全文，
// 不是增量；实现可以是系统语音识别的中间结果，将来也可以是云端 realtime
// 会话的输入转写。
type CallListener interface {
	Listen(ctx context.Context, onPartial func(text string)) error
}

// CallTalk 是通话把一句话交给模型并拿回回答的入口。
//
// text 是这一轮用户说的话。emit 由实现在流式过程中反复调用，参数是「到目前
// 为止」的回答全文（不是增量，也不是单句）：通话按句切开只播新增的句子，这
// 样同一句不会因为增量到达多次而被重复朗读。返回的 error 会以一条可读提示
// 显示在浮层上。
//
// 实现必须支持并发调用——上一轮还在跑时用户又说完一句，是两轮并行，不是
// 排队。
type CallTalk func(ctx context.Context, text string, emit func(sentence string)) error

// CallOptions 是通话的配置。
type CallOptions struct {
	// Detector 是判停参数，零值时用 turndetector.DefaultOptions。
	Detector turndetector.Options
	// Voice 是播报音色，空表示系统默认。
	Voice string
	// OnPhase 在相位变化时调用，供浮层使用。
	OnPhase func(CallPhase)
	// OnPartial 在每次中间结果到达时调用，供浮层显示正在识别的话。
	OnPartial func(text string)
	// OnUtterance 在判定一轮说完时调用，参数是这一轮要交给模型的文本。
	OnUtterance func(text string)
	// OnError 在听写出错或播报出错时调用。
	OnError func(error)
}

// callResumeDelay 是「假打断」的观察窗口：被打断后这段时间内用户没有继续
// 说话，就认为那声只是附和或噪声，把播报接回去。对应 LiveKit 的
// false_interruption_timeout。
const callResumeDelay = 1500 * time.Millisecond

// callTickInterval 是判停与计时推进的节拍。100ms 足够细，不会让用户感到
// 判停迟滞，也不至于空转。
const callTickInterval = 100 * time.Millisecond

// Call 把听、判、播三件事串成一条通话循环。
//
// 它不持有界面状态，也不直接改会话：说的话通过 OnUtterance 交出去，回答
// 通过 PushSpeech 排进播报。所以它既能被独立测试，也能在 app 层接进真实
// 的回合循环。
//
// 并发安全：Start、Stop、SayDone 与 PushSpeech 都可以在任意 goroutine 上
// 调用。锁纪律是「锁内只读状态、算决策，锁外才触发动作」——播报与模型请求
// 都不在锁内跑。
type Call struct {
	opts     CallOptions
	talk     CallTalk
	speaker  *speaker.Speaker
	listener CallListener

	mu       sync.Mutex
	phase    CallPhase
	seq      uint64
	ctx      context.Context
	cancel   context.CancelFunc
	running  bool
	detector turndetector.Detector

	// current 是正在播的那一段回答。多段回答（工作通道与闲聊通道）先后
	// 覆盖它，最新的一段为准；spokenIn 记录 current 里已经开播的句子数，
	// 由播报器的 OnSentence 回调推进，打断时用它定位续播起点。
	current  *utterance
	spokenIn int
	// interrupted 表示播报被打断且仍在观察窗口里，resumeAt 是窗口截止时间，
	// resumeFrom 是恢复时要从第几句接着播。
	interrupted bool
	resumeAt    time.Time
	resumeFrom  int

	// turnCancels 是每一轮 talk 请求的取消函数，挂断时全部取消。
	turnCancels map[uint64]context.CancelFunc
	turnSeq     uint64
}

// utterance 是一段回答的播报进度。它归产生它的那一轮 goroutine 所有，只有
// 在登记为 Call.current 之后才被别的 goroutine 读。
type utterance struct {
	sentences []string // 已切出来的句子
	queued    int      // 已经排进播报器的句子数
}

// NewCall 构造一个通话。listener 与 talk 是必需依赖；sp 可以为 nil，此时
// 只做听写与文字回答，不出声（平台不支持播报时）。
func NewCall(opts CallOptions, listener CallListener, talk CallTalk, sp *speaker.Speaker) *Call {
	det := opts.Detector
	if det.HoldShort == 0 {
		det = turndetector.DefaultOptions()
	}
	return &Call{
		opts:        opts,
		talk:        talk,
		speaker:     sp,
		listener:    listener,
		detector:    *turndetector.New(det),
		turnCancels: make(map[uint64]context.CancelFunc),
	}
}

// SpeakerOptions 返回通话期望播报器使用的回调。app 层在构造播报器时必须
// 把这些回调接上，通话才知道「播到第几句」与「一批是否播完」——打断续播
// 与相位切换都依赖它们。
//
// 它们是 Call 的方法而不是字段，避免播报器与 Call 互为构造依赖：先建
// Call，再用它的回调建播报器，最后 SetSpeaker。
func (c *Call) SpeakerOptions() speaker.Options {
	return speaker.Options{
		OnSentence: func(batch, index int, text string) {
			c.mu.Lock()
			if c.running {
				c.spokenIn = index + 1
			}
			c.mu.Unlock()
		},
		OnDone: func(batch int, complete bool) {
			c.SayDone()
		},
		OnError: func(err error) { c.report(err) },
	}
}

// SetSpeaker 换掉播报器，并把通话期望的回调接上。sp 为 nil 表示不出声。
//
// 它必须在 Start 之前调用：播报器是通话的外设，通话本身不构造它，因为
// 音色属于设置，而 speaker 包不认识 app 的状态。
func (c *Call) SetSpeaker(sp *speaker.Speaker) {
	c.mu.Lock()
	c.speaker = sp
	c.mu.Unlock()
}

// Phase 返回当前相位。
func (c *Call) Phase() CallPhase {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.phase
}

// Active 报告通话是否开着。
func (c *Call) Active() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.running
}

// Speech 返回正在播的那一段回答里已经开播的句数与总句数，供浮层显示进度。
func (c *Call) Speech() (spoken, total int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current == nil {
		return 0, 0
	}
	return c.spokenIn, len(c.current.sentences)
}

// Start 开启通话：起听写与判停循环。重复调用是空操作。
func (c *Call) Start() error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return nil
	}
	if c.listener == nil {
		c.mu.Unlock()
		return errors.New("当前平台无法开始语音通话")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.ctx, c.cancel = ctx, cancel
	c.running = true
	c.seq++
	seq := c.seq
	c.detector.Reset()
	c.current = nil
	c.spokenIn = 0
	c.interrupted = false
	c.mu.Unlock()

	logx.Noticef("voice", "call start seq=%d", seq)
	c.setPhase(CallListening)
	go c.listenLoop(ctx, seq)
	go c.tickLoop(ctx, seq)
	return nil
}

// Stop 挂断：停播报、停听写、取消全部在途回合。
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
	cancels := c.turnCancels
	c.turnCancels = make(map[uint64]context.CancelFunc)
	c.detector.Reset()
	c.current = nil
	c.spokenIn = 0
	c.interrupted = false
	c.mu.Unlock()

	if c.speaker != nil {
		c.speaker.Stop()
	}
	if cancel != nil {
		cancel()
	}
	for _, fn := range cancels {
		fn()
	}
	logx.Noticef("voice", "call stop")
	c.setPhase(CallIdle)
}

// PushSpeech 把一段回答的最新全文排进播报。同一段内容可以反复调用（流式），
// 只播新增的句子。
//
// 后台任务的结论也走这里：当前正在播时它接在队尾，不硬插。queued 只在
// 本函数里推进，且与读它的地方同在 c.mu 之下。
func (c *Call) PushSpeech(u *utterance, fullText string) {
	if u == nil || strings.TrimSpace(fullText) == "" {
		return
	}
	next := textutil.SplitSentences(fullText)

	c.mu.Lock()
	if !c.running || len(next) <= u.queued {
		c.mu.Unlock()
		return
	}
	added := append([]string(nil), next[u.queued:]...)
	u.sentences = next
	u.queued = len(next)
	c.current = u
	// 被打断后又来了新内容：用户确实在抢话，不恢复旧播报。
	c.interrupted = false
	c.detector.SetSpeaking(true)
	sp := c.speaker
	c.mu.Unlock()

	// 相位与播报器无关：没有播报器时（平台不支持出声）同样是从「思考中」
	// 进入「说话中」，浮层要如实显示模型正在输出。
	c.setPhase(CallSpeaking)
	if sp == nil {
		return
	}
	sp.Speak(added)
}

// SetThinking 把相位改成「思考中」，在把话交给模型之后调用。
func (c *Call) SetThinking() {
	c.mu.Lock()
	ok := c.running
	c.mu.Unlock()
	if ok {
		c.setPhase(CallThinking)
	}
}

// SayDone 告诉通话当前这段回答已经不再产出：播报器播完后把相位改回「在听」。
func (c *Call) SayDone() {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	c.detector.SetSpeaking(false)
	phase := c.phase
	c.mu.Unlock()
	if phase == CallSpeaking {
		c.setPhase(CallListening)
	}
}

// Partial 把识别中间结果喂进判停器，返回这一拍得出的结论。测试用；真实链路
// 在 listenLoop 里直接调。
func (c *Call) Partial(text string, at time.Time) turndetector.Event {
	ev, ended := c.feedPartial(text, at)
	if ev != turndetector.EventNone && c.opts.OnPartial != nil && strings.TrimSpace(text) != "" {
		c.opts.OnPartial(text)
	}
	if ev == turndetector.EventBargeIn {
		c.stopSpeaking()
	}
	if ended != "" {
		c.deliver(ended)
	}
	return ev
}

// Tick 推进时间，返回这一拍得出的结论。测试用；真实链路在 tickLoop 里直接
// 调。
func (c *Call) Tick(at time.Time) turndetector.Event {
	c.mu.Lock()
	ev := c.detector.Tick(at)
	c.mu.Unlock()
	return c.applyEvent(ev, at)
}

// feedPartial 在锁内喂一条中间结果，返回事件与「若已收尾则要交付的文本」。
func (c *Call) feedPartial(text string, at time.Time) (turndetector.Event, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ev := c.detector.Partial(text, at)
	switch ev {
	case turndetector.EventEnded:
		utterText := c.detector.Unsent()
		c.detector.MarkSent()
		if strings.TrimSpace(utterText) == "" {
			return ev, ""
		}
		c.phase = CallThinking
		return ev, utterText
	case turndetector.EventBargeIn:
		c.interrupted = true
		c.resumeAt = at.Add(callResumeDelay)
		c.resumeFrom = c.spokenIn
	}
	return ev, ""
}

// applyEvent 处理 Tick 得出的事件，动作都在锁外做。
func (c *Call) applyEvent(ev turndetector.Event, at time.Time) turndetector.Event {
	switch ev {
	case turndetector.EventEnded:
		c.mu.Lock()
		text := c.detector.Unsent()
		c.detector.MarkSent()
		ok := strings.TrimSpace(text) != ""
		if ok {
			c.phase = CallThinking
		}
		c.mu.Unlock()
		if ok {
			c.deliver(text)
		}
	case turndetector.EventBargeIn:
		c.mu.Lock()
		c.interrupted = true
		c.resumeAt = at.Add(callResumeDelay)
		c.resumeFrom = c.spokenIn
		c.mu.Unlock()
		c.stopSpeaking()
	default:
		// 其余事件（含附和）不影响播报。
		c.checkResume(at)
	}
	return ev
}

// checkResume 在观察窗口过去、用户没再说话时把播报接回去。
func (c *Call) checkResume(at time.Time) {
	c.mu.Lock()
	resume := c.running && c.interrupted && at.After(c.resumeAt)
	from := c.resumeFrom
	sp := c.speaker
	var rest []string
	if resume && sp != nil && c.current != nil && from < len(c.current.sentences) {
		rest = append(rest, c.current.sentences[from:]...)
	}
	if resume {
		c.interrupted = false
	}
	c.mu.Unlock()
	if len(rest) == 0 {
		return
	}
	logx.Verbosef("voice", "call resume speech from sentence %d", from)
	c.mu.Lock()
	c.detector.SetSpeaking(true)
	c.mu.Unlock()
	c.setPhase(CallSpeaking)
	sp.Speak(rest)
}

// deliver 触发一轮对话，把它的输出接进播报。
//
// 它在自己的 goroutine 里跑：一轮对话可能持续几分钟，判停与听写不能被它
// 堵住——上一轮还在跑时用户说完下一句，就该立刻开下一轮。
func (c *Call) deliver(text string) {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.turnSeq++
	id := c.turnSeq
	c.turnCancels[id] = cancel
	seq := c.seq
	onUtterance := c.opts.OnUtterance
	c.mu.Unlock()

	logx.Noticef("voice", "call turn start id=%d bytes=%d", id, len([]byte(text)))
	run := func() {
		defer c.guard("回合")()
		if onUtterance != nil {
			onUtterance(text)
		}
		if c.talk != nil {
			u := &utterance{}
			err := c.talk(ctx, text, func(full string) {
				c.PushSpeech(u, full)
			})
			if err != nil && !errors.Is(err, context.Canceled) {
				logx.Warnf("voice", "call turn id=%d failed: %v", id, logx.SafeError(err))
				c.report(err)
			}
		}
		c.finishTurn(id, seq)
	}
	go run()
}

// finishTurn 清掉一轮请求的登记；没有在途回合时回到「在听」。
func (c *Call) finishTurn(id, seq uint64) {
	c.mu.Lock()
	cancel := c.turnCancels[id]
	delete(c.turnCancels, id)
	back := c.seq == seq && c.running && len(c.turnCancels) == 0
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if back {
		c.SayDone()
	}
}

// stopSpeaking 停掉播报但让回合继续：用户抢话时模型的回答可以继续生成，
// 只是不再朗读。
func (c *Call) stopSpeaking() {
	if c.speaker != nil {
		c.speaker.Stop()
	}
	c.setPhase(CallListening)
}

// listenLoop 持续跑听写，把中间结果喂进判停器。
func (c *Call) listenLoop(ctx context.Context, seq uint64) {
	defer c.guard("听写")()
	err := c.listener.Listen(ctx, func(text string) {
		c.mu.Lock()
		stale := !c.running || c.seq != seq
		c.mu.Unlock()
		if stale {
			return
		}
		now := time.Now()
		ev, utterText := c.feedPartial(text, now)
		if c.opts.OnPartial != nil && strings.TrimSpace(text) != "" {
			c.opts.OnPartial(text)
		}
		if utterText != "" {
			c.deliver(utterText)
		}
		if ev == turndetector.EventBargeIn {
			c.stopSpeaking()
		}
	})
	if err != nil && !errors.Is(err, context.Canceled) && ctx.Err() == nil {
		logx.Warnf("voice", "call listen: %v", logx.SafeError(err))
		c.report(err)
	}
}

// tickLoop 每 callTickInterval 推进一次判停与假打断恢复。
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
		if !c.running || c.seq != seq {
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
		c.Tick(now)
	}
}

// setPhase 通知相位变化；相同相位不重复通知。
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

// report 把错误交给回调；没有回调时只记日志。
func (c *Call) report(err error) {
	if err == nil {
		return
	}
	if c.opts.OnError != nil {
		c.opts.OnError(err)
	}
}

// guard 兜住通话循环里的 panic：这两条 goroutine 不属于任何回合，崩了会
// 直接带走进程。
func (c *Call) guard(what string) func() {
	return func() {
		if r := recover(); r != nil {
			logx.Panicf("voice", "call "+what, r)
			c.report(errors.New("通话中途出错：" + what))
		}
	}
}

// 判停阈值（毫秒）的可选区间。下限 400ms 已经比默认值灵敏很多，再低正常
// 换气就会被当成说完；上限 1500ms 与 turndetector 的 HoldLong 同一量级，
// 再高用户说完一句话要等两秒才有反应。
const (
	CallGapMin = 400
	CallGapMax = 1500
)

// clampCallGap 把判停阈值夹进可选区间；零值（没有保存过）取默认。
func clampCallGap(ms int) int {
	if ms <= 0 {
		return int(turndetector.DefaultOptions().HoldShort / time.Millisecond)
	}
	return min(max(ms, CallGapMin), CallGapMax)
}

// SpeakerRef 返回通话当前用的播报器，供挂断时关闭它。
func (c *Call) SpeakerRef() *speaker.Speaker {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.speaker
}
