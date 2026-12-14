package turndetector

import (
	"testing"
	"time"
)

func t0() time.Time { return time.Unix(0, 0) }

func ms(n int) time.Duration { return time.Duration(n) * time.Millisecond }

// at 返回基准时间加 n 毫秒，测试里用来构造时间戳序列。
func at(n int) time.Time { return t0().Add(ms(n)) }

func newTestDetector() *Detector { return New(DefaultOptions()) }

func TestPartialFirstGivesOnset(t *testing.T) {
	d := newTestDetector()
	if got := d.Partial("你好", at(0)); got != EventOnset {
		t.Fatalf("first partial = %v, want onset", got)
	}
	if got := d.Partial("你好，我想问", at(100)); got != EventNone {
		t.Fatalf("second partial = %v, want none", got)
	}
	if !d.Listening() {
		t.Fatal("detector should be listening")
	}
}

func TestTickWaitsForHoldShort(t *testing.T) {
	d := newTestDetector()
	d.Partial("帮我看看这个文件。", at(0))
	if got := d.Tick(at(300)); got != EventNone {
		t.Fatalf("300ms = %v, want none", got)
	}
	if got := d.Tick(at(750)); got != EventEnded {
		t.Fatalf("750ms with sentence-final punctuation = %v, want ended", got)
	}
	if d.Listening() {
		t.Fatal("after ended the detector must not still be listening")
	}
}

func TestHesitationOnUnfinishedTail(t *testing.T) {
	d := newTestDetector()
	d.Partial("我想先看文件然后", at(0))
	if got := d.Tick(at(800)); got != EventHesitating {
		t.Fatalf("800ms on unfinished tail = %v, want hesitating", got)
	}
	if got := d.Tick(at(900)); got != EventNone {
		t.Fatalf("second tick in the same pause = %v, want none (reported once)", got)
	}
}

func TestHesitationResumesWhenUserKeepsTalking(t *testing.T) {
	// 这是「口语停顿」的核心用例：停一下又接着说，不能被当成说完。
	d := newTestDetector()
	d.Partial("我想先看文件然后", at(0))
	if got := d.Tick(at(800)); got != EventHesitating {
		t.Fatalf("got %v, want hesitating", got)
	}
	// 用户在 1.0s 接着说，早于 HoldLong。
	if got := d.Partial("我想先看文件然后再改配置。", at(1000)); got != EventNone {
		t.Fatalf("resumed partial = %v, want none", got)
	}
	// 说完之后再等 HoldShort 才收尾，不是沿用第一次停顿的计时。
	if got := d.Tick(at(1500)); got != EventNone {
		t.Fatalf("1500ms (only 500ms after resume) = %v, want none", got)
	}
	if got := d.Tick(at(1800)); got != EventEnded {
		t.Fatalf("1800ms = %v, want ended", got)
	}
	if want := "我想先看文件然后再改配置。"; d.Text() != want {
		t.Fatalf("text = %q, want %q", d.Text(), want)
	}
}

func TestHoldLongForcesEndOnUnfinishedTail(t *testing.T) {
	d := newTestDetector()
	d.Partial("我想先看文件然后", at(0))
	d.Tick(at(800)) // hesitating
	if got := d.Tick(at(1600)); got != EventEnded {
		t.Fatalf("past holdLong = %v, want ended", got)
	}
}

func TestMaxUtteranceForcesEnd(t *testing.T) {
	d := newTestDetector()
	d.Partial("这一段一直在说", at(0))
	// 每 100ms 一条中间结果，用户像是一直在讲。
	for i := 100; i <= 30500; i += 100 {
		d.Partial("这一段一直在说，还没停", at(i))
	}
	if got := d.Tick(at(30600)); got != EventEnded {
		t.Fatalf("past max utterance = %v, want ended", got)
	}
}

func TestNoPartialNoEnd(t *testing.T) {
	// 从没听到过东西时，安静不能触发收尾。
	d := newTestDetector()
	if got := d.Tick(at(5000)); got != EventNone {
		t.Fatalf("silence without speech = %v, want none", got)
	}
	if d.Listening() {
		t.Fatal("must not be listening")
	}
}

func TestBargeInRequiresEnough(t *testing.T) {
	d := newTestDetector()
	d.SetSpeaking(true)
	// 单个「嗯」不该打断。
	if got := d.Partial("嗯", at(0)); got != EventBargeInterim {
		t.Fatalf("single filler = %v, want barge_interim", got)
	}
	// 一个字但持续时间够长也不该打断（还是附和的量级）。
	if got := d.Tick(at(100)); got != EventNone {
		t.Fatalf("short filler tick = %v, want none", got)
	}
}

func TestBargeInOnRealSpeech(t *testing.T) {
	d := newTestDetector()
	d.SetSpeaking(true)
	if got := d.Partial("等一下我在问", at(0)); got != EventBargeIn {
		t.Fatalf("real interruption = %v, want barge_in", got)
	}
	// 只报一次。
	if got := d.Partial("等一下我在问别的问题", at(200)); got != EventNone {
		t.Fatalf("repeat = %v, want none", got)
	}
	if want := "等一下我在问别的问题"; d.BargeText() != want {
		t.Fatalf("barge text = %q, want %q", d.BargeText(), want)
	}
}

func TestBargeTickCatchesSlowSpeech(t *testing.T) {
	// 识别器迟迟不给中间结果，但人声时间已经够长：靠 Tick 补判。
	d := newTestDetector()
	d.SetSpeaking(true)
	d.Partial("好", at(0)) // 一个字，不够
	if got := d.Tick(at(300)); got != EventBargeIn {
		t.Fatalf("tick past min duration = %v, want barge_in", got)
	}
}

func TestBargeInDisabledWhileNotSpeaking(t *testing.T) {
	d := newTestDetector()
	// 没在播报时，同样的文本走普通判停，不产生打断事件。
	if got := d.Partial("等一下我在问", at(0)); got != EventOnset {
		t.Fatalf("got %v, want onset", got)
	}
}

func TestAfterBargeKeepsText(t *testing.T) {
	d := newTestDetector()
	d.SetSpeaking(true)
	d.Partial("等一下", at(0))
	d.Partial("等一下，我想问别的", at(300))
	d.AfterBarge(at(400))
	if d.Speaking() {
		t.Fatal("must not be speaking after barge")
	}
	if !d.Listening() {
		t.Fatal("must be listening after barge")
	}
	if want := "等一下，我想问别的"; d.Text() != want {
		t.Fatalf("text = %q, want %q", d.Text(), want)
	}
	// 继续说下去能正常收尾。
	d.Partial("等一下，我想问别的问题。", at(600))
	if got := d.Tick(at(1400)); got != EventEnded {
		t.Fatalf("after barge end = %v, want ended", got)
	}
}

func TestUnsentAndMarkSent(t *testing.T) {
	d := newTestDetector()
	d.Partial("先说第一句。", at(0))
	if want := "先说第一句。"; d.Unsent() != want {
		t.Fatalf("unsent = %q, want %q", d.Unsent(), want)
	}
	d.MarkSent()
	d.Partial("先说第一句。再说第二句。", at(1000))
	if want := "再说第二句。"; d.Unsent() != want {
		t.Fatalf("unsent after mark = %q, want %q", d.Unsent(), want)
	}
}

func TestEndedStartsNewUtterance(t *testing.T) {
	d := newTestDetector()
	d.Partial("第一句。", at(0))
	d.Tick(at(800))
	if got := d.Partial("第二句。", at(2000)); got != EventOnset {
		t.Fatalf("next utterance = %v, want onset", got)
	}
	if want := "第二句。"; d.Text() != want {
		t.Fatalf("text = %q, want %q", d.Text(), want)
	}
}

func TestResetClearsEverything(t *testing.T) {
	d := newTestDetector()
	d.Partial("有些内容", at(0))
	d.SetSpeaking(true)
	d.Reset()
	if d.Listening() || d.Speaking() || d.Text() != "" {
		t.Fatal("reset must clear state")
	}
	if got := d.Tick(at(900)); got != EventNone {
		t.Fatalf("after reset = %v, want none", got)
	}
}

func TestCompleteTailTable(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{"好了。", true},
		// 没有标点的两个短字不足以判定说完：误判「说完」会把半句话交给
		// 模型，代价比多等一个长窗口大。
		{"好了", false},
		{"我想先看看文件然后", false},
		{"这个和", false},
		{"I want to check the", false},
		{"Please read the file.", true},
		{"嗯", false},
		{"", false},
	}
	for _, c := range cases {
		if got := isCompleteTail(c.text); got != c.want {
			t.Errorf("isCompleteTail(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestRuneCount(t *testing.T) {
	cases := map[string]int{
		"嗯":              1,
		"你好":             2,
		"hello world":    2,
		"等一下我在问":         6,
		"  spaced  out ": 2,
	}
	for in, want := range cases {
		if got := runeCount(in); got != want {
			t.Errorf("runeCount(%q) = %d, want %d", in, got, want)
		}
	}
}
