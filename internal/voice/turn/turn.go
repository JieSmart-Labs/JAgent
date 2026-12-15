// Package turn 实现语音通话的双层判停与打断状态机。
//
// 它不依赖任何其他内部包，只接收结构化事件（声学 VAD 开关、按 segID 隔离
// 的识别文本、物理播放状态与时间戳），产出明确的动作决策。每段语音用独立
// segID 标识，彻底消除了累积全文 TrimPrefix 漂移问题；播报中确认抢话时在
// 同一拍原子转正为听写段并开启假打断观察窗，用户继续说话立刻取消续播。
package turn

import (
	"strings"
	"time"
	"unicode"
)

// Event 是判停器给出的一次状态结论。
type Event int

const (
	// EventNone 表示当前无状态动作，调用方继续等待。
	EventNone Event = iota
	// EventOnset 表示检测到本轮用户开始说话。
	EventOnset
	// EventHesitating 表示用户短暂停顿，但尾巴不像完整句，继续等待长窗口。
	EventHesitating
	// EventEnded 表示本轮用户已说完，Decision.Text 携带待交付的干净文本。
	EventEnded
	// EventBargeInterim 表示播报中收到轻微人声，未达打断门槛（附和/噪声）。
	EventBargeInterim
	// EventBargeIn 表示播报中确认抢话，调用方应立刻停播并暂停当前回答入队。
	EventBargeIn
	// EventCancelResume 表示抢话后用户在观察窗内继续说话，确认是真抢话，
	// 调用方应彻底放弃旧回答续播。
	EventCancelResume
	// EventResumeSpeech 表示假打断观察窗到期且用户未继续说话，调用方应从断点
	// 恢复旧回答播报。
	EventResumeSpeech
)

// String 返回事件的可读名，供日志与测试使用。
func (e Event) String() string {
	switch e {
	case EventOnset:
		return "onset"
	case EventHesitating:
		return "hesitating"
	case EventEnded:
		return "ended"
	case EventBargeInterim:
		return "barge_interim"
	case EventBargeIn:
		return "barge_in"
	case EventCancelResume:
		return "cancel_resume"
	case EventResumeSpeech:
		return "resume_speech"
	default:
		return "none"
	}
}

// Decision 是判停器单步推进的结果。只有 EventEnded 时 Text 非空。
type Decision struct {
	Event Event
	Text  string
}

// EndOfTurnScorer 判断一段文本在语义或韵律上是否像已经说完。
// 默认使用 RuleTailScorer，将来可直接替换为本地 ONNX Smart Turn 模型。
type EndOfTurnScorer interface {
	Complete(text string) bool
}

// Options 是判停器参数。零值字段由 DefaultOptions 兜底。
type Options struct {
	// HoldShort 是「看起来说完」后的静音等待时长（对应设置页灵敏度滑杆）。
	HoldShort time.Duration
	// HoldLong 是「看起来没说完」后的最大静音等待时长。
	HoldLong time.Duration
	// MaxUtterance 是单轮发言最长时长，到点强制收尾。
	MaxUtterance time.Duration
	// InterruptMinDuration 是有 AEC 时打断所需的最短人声时长。
	InterruptMinDuration time.Duration
	// InterruptMinRunes 是有 AEC 时打断所需的最少有效字数。
	InterruptMinRunes int
	// NoAECMinDuration 是无 AEC 时为防止外放回声误打断采用的严格时长门槛。
	NoAECMinDuration time.Duration
	// NoAECMinRunes 是无 AEC 时为防止外放回声误打断采用的严格字数门槛。
	NoAECMinRunes int
	// ResumeDelay 是假打断观察窗口；窗口内无后续人声则恢复播报。
	ResumeDelay time.Duration
	// ContinueVADGrace 是抢话确认后持续检测到声学人声多久即判定为真抢话并取消续播。
	ContinueVADGrace time.Duration
	// Scorer 是语义完整度打分器，为空时使用 RuleTailScorer。
	Scorer EndOfTurnScorer
}

// DefaultOptions 返回经过调校的默认参数。
func DefaultOptions() Options {
	return Options{
		HoldShort:            700 * time.Millisecond,
		HoldLong:             1500 * time.Millisecond,
		MaxUtterance:         30 * time.Second,
		InterruptMinDuration: 250 * time.Millisecond,
		InterruptMinRunes:    2,
		NoAECMinDuration:     450 * time.Millisecond,
		NoAECMinRunes:        3,
		ResumeDelay:          1500 * time.Millisecond,
		ContinueVADGrace:     250 * time.Millisecond,
		Scorer:               RuleTailScorer{},
	}
}

// normalize 用默认值补齐零值字段，确保 HoldLong 大于 HoldShort。
func normalize(o Options) Options {
	def := DefaultOptions()
	if o.HoldShort <= 0 {
		o.HoldShort = def.HoldShort
	}
	if o.HoldLong <= 0 {
		o.HoldLong = def.HoldLong
	}
	if o.HoldLong < o.HoldShort {
		o.HoldLong = o.HoldShort + 400*time.Millisecond
	}
	if o.MaxUtterance <= 0 {
		o.MaxUtterance = def.MaxUtterance
	}
	if o.InterruptMinDuration <= 0 {
		o.InterruptMinDuration = def.InterruptMinDuration
	}
	if o.InterruptMinRunes <= 0 {
		o.InterruptMinRunes = def.InterruptMinRunes
	}
	if o.NoAECMinDuration <= 0 {
		o.NoAECMinDuration = def.NoAECMinDuration
	}
	if o.NoAECMinRunes <= 0 {
		o.NoAECMinRunes = def.NoAECMinRunes
	}
	if o.ResumeDelay <= 0 {
		o.ResumeDelay = def.ResumeDelay
	}
	if o.ContinueVADGrace <= 0 {
		o.ContinueVADGrace = def.ContinueVADGrace
	}
	if o.Scorer == nil {
		o.Scorer = def.Scorer
	}
	return o
}

// Detector 是双层声学+语义判停状态机。它本身非并发安全，由调用方（Call）在
// 互斥锁保护下串行驱动。
type Detector struct {
	opts Options

	// 物理播放态与 AEC 状态（由 voiceio / speech 驱动）。
	speaking  bool
	aecActive bool

	// 声学 VAD 实时状态。
	vadActive bool
	vadOnAt   time.Time

	// 当前听写轮次状态：按 segID 隔离，避免 TrimPrefix 漂移。
	listening      bool
	committed      []string
	curSegID       uint64
	curText        string
	finalizedSegID uint64
	utteranceStart time.Time
	lastActivity   time.Time
	hesitated      bool

	// 播报期间抢话累积。
	bargeStart time.Time
	bargeSegID uint64
	bargeText  string

	// 假打断观察窗。
	resumePending      bool
	resumeAt           time.Time
	bargeConfirmedAt   time.Time
	bargeBaselineRunes int
}

// New 构造一个判停器。
func New(opts Options) *Detector {
	return &Detector{
		opts:      normalize(opts),
		aecActive: true,
	}
}

// Options 返回归一化后的配置副本。
func (d *Detector) Options() Options { return d.opts }

// Speaking 报告当前是否处于物理播报中。
func (d *Detector) Speaking() bool { return d.speaking }

// Listening 报告用户当前是否处于一轮尚未收尾的发言中。
func (d *Detector) Listening() bool { return d.listening }

// ResumePending 报告是否正处在假打断观察窗口内。
func (d *Detector) ResumePending() bool { return d.resumePending }

// SetPlayback 更新物理播报态与 AEC 状态。退出播报态时清空未达门槛的抢话计数。
func (d *Detector) SetPlayback(speaking, aecActive bool) {
	d.aecActive = aecActive
	if d.speaking == speaking {
		return
	}
	d.speaking = speaking
	if !speaking {
		d.bargeStart = time.Time{}
		d.bargeSegID = 0
		d.bargeText = ""
	}
}

// OnVAD 送入声学 VAD 实时状态变化。
func (d *Detector) OnVAD(active bool, at time.Time) Decision {
	if active && !d.vadActive {
		d.vadOnAt = at
	}
	d.vadActive = active
	if !active {
		if d.speaking {
			// 播报中人声中断，若还没达到打断门槛且无文本则清零起始计时。
			if strings.TrimSpace(d.bargeText) == "" {
				d.bargeStart = time.Time{}
			}
		}
		return Decision{}
	}

	if d.speaking {
		if d.bargeStart.IsZero() {
			d.bargeStart = at
		}
		if d.bargeEnough(at) {
			return d.confirmBargeIn(at)
		}
		return Decision{Event: EventBargeInterim}
	}

	// 非播报态检测到持续声学人声：更新活跃时间，避免用户还在发声但识别尚未出字时误判停。
	if d.listening {
		d.lastActivity = at
		d.hesitated = false
	}
	if d.resumePending && !d.bargeConfirmedAt.IsZero() && at.Sub(d.bargeConfirmedAt) >= d.opts.ContinueVADGrace {
		d.resumePending = false
		return Decision{Event: EventCancelResume}
	}
	return Decision{}
}

// OnPartial 送入指定 segID 的识别中间结果。每个 segID 独立覆盖，不依赖前缀匹配。
func (d *Detector) OnPartial(segID uint64, text string, at time.Time) Decision {
	text = strings.TrimSpace(text)
	if text == "" {
		return Decision{}
	}
	if d.speaking {
		return d.handleBargeText(segID, text, at)
	}
	return d.ingestSpeech(segID, text, false, at)
}

// OnFinal 送入指定 segID 的段末精确结果。
func (d *Detector) OnFinal(segID uint64, text string, at time.Time) Decision {
	text = strings.TrimSpace(text)
	if text == "" {
		return Decision{}
	}
	if d.speaking {
		return d.handleBargeText(segID, text, at)
	}
	return d.ingestSpeech(segID, text, true, at)
}

// Tick 按固定节拍推进计时判停、抢话时长补判与假打断观察窗。
func (d *Detector) Tick(at time.Time) Decision {
	if d.speaking {
		if !d.bargeStart.IsZero() && d.bargeEnough(at) {
			return d.confirmBargeIn(at)
		}
		return Decision{}
	}

	// 观察窗内若声学人声在抢话确认后依然持续超过宽限期，确认是真抢话并取消续播。
	if d.resumePending && d.vadActive && !d.bargeConfirmedAt.IsZero() && at.Sub(d.bargeConfirmedAt) >= d.opts.ContinueVADGrace {
		d.resumePending = false
		return Decision{Event: EventCancelResume}
	}

	// 若假打断观察窗已到期、用户当前已静音，且本轮文本未超出抢话基线，则判定为假打断，
	// 清除这小段附和碎片并恢复旧回答续播。
	if d.resumePending && !at.Before(d.resumeAt) && !d.vadActive {
		full := d.currentText()
		if runeCount(full) <= d.bargeBaselineRunes && !d.opts.Scorer.Complete(full) {
			d.resumePending = false
			d.clearUtterance()
			return Decision{Event: EventResumeSpeech}
		}
		// 否则用户确实说出了一句完整的话，取消续播并走下方正常判停交付。
		d.resumePending = false
	}

	if !d.listening {
		return Decision{}
	}
	// 用户正在声学发声中且未达单段上限时不判停。
	if at.Sub(d.utteranceStart) >= d.opts.MaxUtterance {
		return d.finishUtterance()
	}
	if d.vadActive {
		return Decision{}
	}

	full := d.currentText()
	if full == "" {
		return Decision{}
	}
	silence := at.Sub(d.lastActivity)
	if silence < d.opts.HoldShort {
		return Decision{}
	}
	// 长窗口到达强制收尾，防止用户等不到回答。
	if silence >= d.opts.HoldLong {
		return d.finishUtterance()
	}
	if d.opts.Scorer.Complete(full) {
		return d.finishUtterance()
	}
	if !d.hesitated {
		d.hesitated = true
		return Decision{Event: EventHesitating}
	}
	return Decision{}
}

// Reset 清空所有会话内状态，用于挂断或新通话启动。
func (d *Detector) Reset() {
	d.speaking = false
	d.vadActive = false
	d.vadOnAt = time.Time{}
	d.clearUtterance()
	d.bargeStart = time.Time{}
	d.bargeSegID = 0
	d.bargeText = ""
	d.resumePending = false
	d.resumeAt = time.Time{}
	d.bargeConfirmedAt = time.Time{}
	d.bargeBaselineRunes = 0
}

// CurrentText 返回本轮已累积的可见识别文本，供浮层实时字幕展示。
func (d *Detector) CurrentText() string {
	if d.speaking {
		return strings.TrimSpace(d.bargeText)
	}
	return d.currentText()
}

// handleBargeText 处理播报期间到达的识别文本，达门槛时原子转正。
func (d *Detector) handleBargeText(segID uint64, text string, at time.Time) Decision {
	if d.bargeStart.IsZero() {
		d.bargeStart = at
	}
	d.bargeSegID = segID
	d.bargeText = text
	if d.bargeEnough(at) {
		return d.confirmBargeIn(at)
	}
	return Decision{Event: EventBargeInterim}
}

// bargeEnough 按当前 AEC 状态判定抢话是否达到门槛。
// 有 AEC 时时长或字数任一达标即打断；无 AEC 时为防止外放回声自激，要求时长与字数同时达标。
func (d *Detector) bargeEnough(at time.Time) bool {
	held := at.Sub(d.bargeStart)
	runes := runeCount(d.bargeText)
	if !d.aecActive {
		return held >= d.opts.NoAECMinDuration && runes >= d.opts.NoAECMinRunes
	}
	return held >= d.opts.InterruptMinDuration || runes >= d.opts.InterruptMinRunes
}

// confirmBargeIn 在同一拍内原子完成抢话确认：退出播报态、把抢话段直接转正为当前
// 听写段（不丢失前几个字），并开启假打断观察窗。
func (d *Detector) confirmBargeIn(at time.Time) Decision {
	start := d.bargeStart
	if start.IsZero() {
		start = at
	}
	segID := d.bargeSegID
	text := strings.TrimSpace(d.bargeText)

	d.speaking = false
	d.bargeStart = time.Time{}
	d.bargeSegID = 0
	d.bargeText = ""

	d.clearUtterance()
	d.listening = true
	d.curSegID = segID
	d.curText = text
	d.utteranceStart = start
	d.lastActivity = at

	d.resumePending = true
	d.resumeAt = at.Add(d.opts.ResumeDelay)
	d.bargeConfirmedAt = at
	d.bargeBaselineRunes = runeCount(text)
	return Decision{Event: EventBargeIn}
}

// ingestSpeech 在听写态合并指定 segID 的文本。
func (d *Detector) ingestSpeech(segID uint64, text string, final bool, at time.Time) Decision {
	first := !d.listening
	if first {
		d.listening = true
		d.utteranceStart = at
	}
	d.lastActivity = at
	d.hesitated = false

	if segID == 0 {
		// 兼容不区分 segID 的单段来源：直接覆盖当前段。
		d.curText = text
	} else if d.curSegID == 0 || d.curSegID == segID {
		d.curSegID = segID
		d.curText = text
		if final && d.finalizedSegID != segID {
			d.committed = append(d.committed, text)
			d.curText = ""
			d.curSegID = 0
			d.finalizedSegID = segID
		}
	} else {
		// 新 segID 到来（同一轮中换气续说）：把前一段暂存内容归入 committed。
		if prev := strings.TrimSpace(d.curText); prev != "" && d.finalizedSegID != d.curSegID {
			d.committed = append(d.committed, prev)
			d.finalizedSegID = d.curSegID
		}
		d.curSegID = segID
		d.curText = text
		if final {
			d.committed = append(d.committed, text)
			d.curText = ""
			d.curSegID = 0
			d.finalizedSegID = segID
		}
	}

	// 假打断观察窗期间用户字数明显增长，确认是真抢话，立刻取消续播。
	if d.resumePending && runeCount(d.currentText()) > d.bargeBaselineRunes {
		d.resumePending = false
		return Decision{Event: EventCancelResume}
	}
	if first {
		return Decision{Event: EventOnset}
	}
	return Decision{}
}

// finishUtterance 结算本轮发言并重置听写缓冲。
func (d *Detector) finishUtterance() Decision {
	text := d.currentText()
	d.resumePending = false
	d.clearUtterance()
	if text == "" {
		return Decision{}
	}
	return Decision{Event: EventEnded, Text: text}
}

func (d *Detector) clearUtterance() {
	d.listening = false
	d.committed = nil
	d.curSegID = 0
	d.curText = ""
	d.finalizedSegID = 0
	d.utteranceStart = time.Time{}
	d.lastActivity = time.Time{}
	d.hesitated = false
}

func (d *Detector) currentText() string {
	if len(d.committed) == 0 {
		return strings.TrimSpace(d.curText)
	}
	parts := make([]string, 0, len(d.committed)+1)
	parts = append(parts, d.committed...)
	if cur := strings.TrimSpace(d.curText); cur != "" {
		parts = append(parts, cur)
	}
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			prev := parts[i-1]
			if endsASCII(prev) && startsASCII(p) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(p)
	}
	return strings.TrimSpace(b.String())
}

// RuleTailScorer 是基于句末标点与未完词表的轻量语义完整度打分器。
type RuleTailScorer struct{}

// Complete 报告一段文本在末尾特征上是否像说完。
func (RuleTailScorer) Complete(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	runes := []rune(text)
	last := runes[len(runes)-1]
	switch last {
	case '。', '！', '？', '；', '…', '\n', '.', '!', '?':
		return true
	}
	lower := strings.ToLower(strings.TrimRightFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r)
	}))
	for _, w := range unfinishedTailWords {
		if strings.HasSuffix(lower, w) {
			return false
		}
	}
	for _, w := range unfinishedTailLatin {
		if lower == w || strings.HasSuffix(lower, " "+w) {
			return false
		}
	}
	return runeCount(text) >= 4
}

var unfinishedTailWords = []string{
	"和", "跟", "与", "或", "还有", "以及",
	"然后", "接着", "之后", "所以", "但是", "可是", "因为", "如果", "虽然",
	"那个", "这个", "就是", "比如", "例如",
	"的", "地", "得", "把", "被", "在", "对", "向", "给", "让",
}

var unfinishedTailLatin = []string{
	"and", "or", "but", "so", "because", "if", "then", "the", "a", "an",
	"to", "of", "in", "on", "at", "for", "with", "that", "which",
}

// runeCount 数有效字数：中文逐字计，连续 ASCII 字母数字算一词，空白不计。
func runeCount(s string) int {
	n := 0
	inWord := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			inWord = false
		case r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if !inWord {
				n++
				inWord = true
			}
		default:
			inWord = false
			n++
		}
	}
	return n
}

func endsASCII(s string) bool {
	if s == "" {
		return false
	}
	r := []rune(s)
	return r[len(r)-1] < 0x80
}

func startsASCII(s string) bool {
	if s == "" {
		return false
	}
	return []rune(s)[0] < 0x80
}
