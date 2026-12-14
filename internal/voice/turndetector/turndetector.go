// Package turndetector 判断用户这句话说完没有，供语音通话决定何时把话交给
// 模型、何时该停掉播报。
//
// 它只吃「识别器的中间结果 + 时间戳」，不碰音频，也不碰网络：识别器本来
// 就在做流式听写，中间结果到达本身就是「确实有人说了话」的证据，比按音量
// 做门限稳定，而且各平台同一套逻辑。
//
// 判断分两层，与业界主流做法同构（LiveKit 的 turn detector、Pipecat 的
// Smart Turn 都是这个结构）：
//
//  1. 声学层：中间结果到达即进入「在说」；静音到达阈值即进入候选「说完」。
//  2. 语义/韵律层：候选「说完」时看这句的尾巴——句末标点、完整句式、未完
//     词、已说时长，决定立刻收尾还是再等一个长窗口。
//
// 必须说明的是：第二层在这里是「按文本尾巴的廉价近似」，不是 LiveKit /
// Smart Turn 那种训练过的小模型（前者吃原始音频与对话上下文，后者是 8M
// 参数的 transformer 直接判定说完概率）。它能挡住最常见的口语停顿——以
// 「和」「然后」「那个」结尾的句子——但识别不了只能靠语调判断的情况。真
// 要做准需要接一个 onnx 小模型，届时替换 Tail 的打分即可，调用方不用改。
package turndetector

import (
	"strings"
	"time"
	"unicode"
)

// Event 是判停器给出的一次结论。
type Event int

const (
	// EventNone 表示这一拍没有新结论，调用方继续等。
	EventNone Event = iota
	// EventOnset 表示检测到用户开始说话（本轮第一次有中间结果）。
	EventOnset
	// EventHesitating 表示用户在说话中途停下，但看起来没说完；播报不必等。
	EventHesitating
	// EventEnded 表示这句话说完了，可以把 Text 交给模型。
	EventEnded
	// EventBargeInterim 表示播报中检测到一点人声，但还不够格打断（附和、
	// 咳嗽、噪声）。调用方只记一笔，不掐播报。
	EventBargeInterim
	// EventBargeIn 表示播报中用户明确抢话，应当立刻停掉播报。
	EventBargeIn
)

// String 是事件的可读名，日志与测试用。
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
	default:
		return "none"
	}
}

// Options 是判停参数。零值不是可用配置，用 DefaultOptions 起步再改。
type Options struct {
	// HoldShort 是「看起来说完了」之后要等的静音时长，也即设置里判停灵敏度
	// 滑杆对应的值。拖向「更灵敏」时它变小，代价是口语停顿更容易被当成说完。
	HoldShort time.Duration
	// HoldLong 是「看起来没说完」之后要等的静音时长。必须明显大于
	// HoldShort，否则以「和」结尾的句子会被立刻切断。
	HoldLong time.Duration
	// MaxUtterance 是单段最长时长，到点强制收尾：用户可能一直在说，或者
	// 识别器一直不给句末，不能让模型无限等。
	MaxUtterance time.Duration
	// InterruptMinDuration 是播报中打断所需的最短人声时长，用来滤掉「嗯」
	// 「对」这类附和（对应 LiveKit 的 min_duration）。
	InterruptMinDuration time.Duration
	// InterruptMinRunes 是播报中打断所需的最少字数（对应 LiveKit 的
	// min_words）。
	InterruptMinRunes int
}

// DefaultOptions 返回一组经过取舍的默认值。
//
// HoldShort 取 700ms：更低会把正常换气当成说完，更高用户会感到迟滞。
// HoldLong 取 1.5s：LiveKit 接了 turn detector 之后能把上限压到 2.5s，我们
// 这层是文本近似，留出余量。InterruptMinDuration 250ms、InterruptMinRunes 2
// 对应业界滤附和的量级。
func DefaultOptions() Options {
	return Options{
		HoldShort:            700 * time.Millisecond,
		HoldLong:             1500 * time.Millisecond,
		MaxUtterance:         30 * time.Second,
		InterruptMinDuration: 250 * time.Millisecond,
		InterruptMinRunes:    2,
	}
}

// Detector 是判停状态机。
//
// 它不是并发安全的：识别回调、定时推进与播报状态变更都应当在同一条通话
// 循环上调用。零值不可用，用 New 构造。
type Detector struct {
	opts Options

	// text 是当前这一轮最新的中间结果全文；listening 表示用户这一轮在说。
	text      string
	listening bool
	// utteranceStart 是本轮第一次出现中间结果的时间，lastPartial 是最近
	// 一次中间结果的时间。两者分别用于最长时长与静音计时。
	utteranceStart time.Time
	lastPartial    time.Time
	// lastSent 是本轮已经交给模型的那部分文本，避免同一次发言重复提交。
	lastSent string
	// ended 表示本轮已给出 EventEnded，下一条中间结果算新一轮的第一句。
	ended bool
	// hesitated 表示本次停顿已经报过 EventHesitating，同一次停顿只报一次。
	hesitated bool

	// 播报中抢话的计数：bargeStart 是这轮人声开始的时间，bargeText 是这段
	// 时间里到达的文本，interrupted 表示已经确认抢话并只报一次。
	speaking    bool
	bargeStart  time.Time
	bargeText   string
	interrupted bool
}

// New 构造一个判停器。
func New(opts Options) *Detector { return &Detector{opts: opts} }

// Options 返回构造时的参数，供调用方读回阈值。
func (d *Detector) Options() Options { return d.opts }

// Speaking 报告当前是否处于播报中。
func (d *Detector) Speaking() bool { return d.speaking }

// SetSpeaking 告诉判停器模型是否正在播报。播报期间到达的中间结果走抢话
// 判定，不进入普通判停；播报结束清空抢话计数。
func (d *Detector) SetSpeaking(speaking bool) {
	if d.speaking == speaking {
		return
	}
	d.speaking = speaking
	d.bargeStart = time.Time{}
	d.bargeText = ""
	d.interrupted = false
}

// Listening 报告用户这一轮是否已经开始说话且还没收尾。
func (d *Detector) Listening() bool { return d.listening && !d.ended }

// Partial 喂入一条识别器的中间结果。text 是「到目前为止」的全文而不是增量；
// at 是这条结果到达的时间。返回这一拍得出的结论。
func (d *Detector) Partial(text string, at time.Time) Event {
	text = strings.TrimSpace(text)
	if text == "" {
		return EventNone
	}
	if d.speaking {
		return d.bargePartial(text, at)
	}
	first := !d.listening || d.ended
	if d.ended {
		d.startUtterance()
	}
	if first {
		d.listening = true
		d.utteranceStart = at
	}
	d.text = text
	d.lastPartial = at
	if first {
		return EventOnset
	}
	return EventNone
}

// bargePartial 处理播报中的中间结果。够格时立刻返回 EventBargeIn，且只
// 报一次；之后的人声继续累积，供调用方取走当作新一轮请求的内容。
func (d *Detector) bargePartial(text string, at time.Time) Event {
	if d.interrupted {
		d.bargeText = text
		return EventNone
	}
	if d.bargeStart.IsZero() {
		d.bargeStart = at
	}
	d.bargeText = text
	if d.bargeEnough(at) {
		d.interrupted = true
		return EventBargeIn
	}
	return EventBargeInterim
}

// bargeEnough 报告这轮人声是否已经够格打断：时长或字数任一达标。
//
// 取「或」是因为两种失手方向都烦人——只按时长，慢慢说出的两个字要等
// 250ms 才掐；只按字数，一口气说出的短促「等一下」会漏。两个门槛都设得
// 很低，让附和（一个字、极短）仍然被挡住。
func (d *Detector) bargeEnough(at time.Time) bool {
	held := at.Sub(d.bargeStart)
	return held >= d.opts.InterruptMinDuration || runeCount(d.bargeText) >= d.opts.InterruptMinRunes
}

// Tick 推进时间。通话循环按固定间隔（例如 100ms）调用它。
//
// 播报中：人声已达到打断门槛时补发 EventBargeIn（识别器可能整段不说话，
// 只靠中间结果会漏掉）。未播报：安静到 HoldShort 就先判一次，看起来说完
// 立刻 EventEnded，看起来没说完给 EventHesitating 并等 HoldLong；到了
// MaxUtterance 强制 EventEnded。
func (d *Detector) Tick(at time.Time) Event {
	if d.speaking {
		return d.bargeTick(at)
	}
	if !d.Listening() {
		return EventNone
	}
	if at.Sub(d.utteranceStart) >= d.opts.MaxUtterance {
		d.ended = true
		return EventEnded
	}
	silence := at.Sub(d.lastPartial)
	if silence < d.opts.HoldShort {
		return EventNone
	}
	// 长窗口已经到了，无论像不像说完都得交给模型，否则用户永远等不到回复。
	if silence >= d.opts.HoldLong {
		d.ended = true
		return EventEnded
	}
	if isCompleteTail(d.Text()) {
		d.ended = true
		return EventEnded
	}
	// 看起来没说完：给一次 Hesitating，让界面显示「好像还在说」，然后继续
	// 等长窗口。同一次停顿只报一次。
	if !d.hesitated {
		d.hesitated = true
		return EventHesitating
	}
	return EventNone
}

// bargeTick 在播报中按时间补判抢话。
func (d *Detector) bargeTick(at time.Time) Event {
	if d.interrupted || d.bargeStart.IsZero() {
		return EventNone
	}
	if d.bargeEnough(at) {
		d.interrupted = true
		return EventBargeIn
	}
	return EventNone
}

// Text 返回当前这一轮已识别到的全文。
func (d *Detector) Text() string { return strings.TrimSpace(d.text) }

// Unsent 返回本轮还没交给模型的部分。判停给出 EventEnded 后，调用方用它
// 作为这一轮的用户输入。
func (d *Detector) Unsent() string {
	full := d.Text()
	if d.lastSent == "" {
		return full
	}
	return strings.TrimSpace(strings.TrimPrefix(full, d.lastSent))
}

// MarkSent 记下本轮已提交给模型的文本，同一次发言的后续中间结果不会被
// 重复提交。
func (d *Detector) MarkSent() { d.lastSent = d.Text() }

// BargeText 返回抢话期间累积的文本，供调用方当作新一轮请求的内容。
func (d *Detector) BargeText() string {
	text := strings.TrimSpace(d.bargeText)
	if text == "" {
		// 抢话期间识别器可能还没吐出中间结果：退回当前这轮的用户文本。
		return d.Text()
	}
	return text
}

// AfterBarge 在抢话确认后把抢话内容转成新一轮的开头：播报停止、用户继续
// 说的话接在这段后面，不丢前两个字。
func (d *Detector) AfterBarge(at time.Time) {
	text := d.BargeText()
	d.speaking = false
	d.bargeStart = time.Time{}
	d.bargeText = ""
	d.interrupted = false
	d.ended = false
	d.listening = true
	d.text = text
	d.utteranceStart = at
	d.lastPartial = at
}

// Reset 丢弃当前这一轮的一切状态，用于挂断或切换会话。
func (d *Detector) Reset() {
	d.text = ""
	d.listening = false
	d.utteranceStart = time.Time{}
	d.lastPartial = time.Time{}
	d.lastSent = ""
	d.ended = false
	d.hesitated = false
	d.speaking = false
	d.bargeStart = time.Time{}
	d.bargeText = ""
	d.interrupted = false
}

// startUtterance 在上一轮收尾后清空本轮的文本与计时，准备下一句。
func (d *Detector) startUtterance() {
	d.text = ""
	d.listening = false
	d.utteranceStart = time.Time{}
	d.lastPartial = time.Time{}
	d.ended = false
	d.hesitated = false
}

// completeTailWords 是「话没说完」的常见尾巴。中文口语里换气常停在这些
// 词后面，英文同理。命中的一律按未完成处理，等长窗口。
var completeTailWords = []string{
	"和", "跟", "与", "或", "还有", "以及",
	"然后", "接着", "之后", "所以", "但是", "可是", "因为", "如果", "虽然",
	"那个", "这个", "就是", "比如", "例如",
	"的", "地", "得", "把", "被", "在", "对", "向", "给", "让",
}

// completeTailLatin 是英文里同样的未完词。
var completeTailLatin = []string{
	"and", "or", "but", "so", "because", "if", "then", "the", "a", "an",
	"to", "of", "in", "on", "at", "for", "with", "that", "which",
}

// isCompleteTail 报告一段文本看起来是不是一个说完了的句子。
//
// 判据按可信度从高到低：句末标点 > 长度足够且不以未完词结尾。空文本、
// 纯标点、以未完词结尾都算没说完。
func isCompleteTail(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	runes := []rune(text)
	last := runes[len(runes)-1]
	switch last {
	case '。', '！', '？', '；', '…', '\n':
		return true
	case '.', '!', '?':
		// 拉丁标点后面没有别的字符才算句末（识别器给的是全文，末尾就是
		// 最后说的那句）。
		return true
	}
	// 没有句末标点：以未完词结尾一律算没说完。
	lower := strings.ToLower(strings.TrimRightFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r)
	}))
	for _, w := range completeTailWords {
		if strings.HasSuffix(lower, w) {
			return false
		}
	}
	for _, w := range completeTailLatin {
		if lower == w || strings.HasSuffix(lower, " "+w) {
			return false
		}
	}
	// 没有标点也没未完词：字数够就当说完了（识别器常常不加标点）。
	return runeCount(text) >= 4
}

// runeCount 数一段文本的有效字数：忽略空白，中文一字算一个，ASCII 连续
// 字母数字算一个词。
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
