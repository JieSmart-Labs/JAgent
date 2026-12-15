package turn

import (
	"testing"
	"time"
)

func atMs(ms int) time.Time {
	return time.Unix(1700000000, 0).Add(time.Duration(ms) * time.Millisecond)
}

func TestCompleteSentenceEndsAtHoldShort(t *testing.T) {
	d := New(DefaultOptions())
	if dec := d.OnPartial(1, "帮我查一下配置。", atMs(0)); dec.Event != EventOnset {
		t.Fatalf("onset = %v", dec.Event)
	}
	if dec := d.Tick(atMs(600)); dec.Event != EventNone {
		t.Fatalf("before hold short = %v", dec.Event)
	}
	dec := d.Tick(atMs(750))
	if dec.Event != EventEnded || dec.Text != "帮我查一下配置。" {
		t.Fatalf("ended = %+v", dec)
	}
}

func TestHesitationAndMultiSegmentJoin(t *testing.T) {
	// 跨 segID 换气续说，验证既不会提前切断，也不会用 TrimPrefix 丢字或重复。
	d := New(DefaultOptions())
	d.OnPartial(1, "我想先看文件然后", atMs(0))
	d.OnFinal(1, "我想先看文件然后", atMs(100))
	if dec := d.Tick(atMs(850)); dec.Event != EventHesitating {
		t.Fatalf("want hesitating, got %v", dec.Event)
	}
	// 用户换气继续说，新 segID=2 到达。
	d.OnPartial(2, "再改一下测试。", atMs(1100))
	dec := d.Tick(atMs(1900))
	if dec.Event != EventEnded || dec.Text != "我想先看文件然后再改一下测试。" {
		t.Fatalf("multi-seg ended = %+v", dec)
	}
}

func TestCrossSegmentNoTrimPrefixDrift(t *testing.T) {
	// 回归 B7：第一句结束后，第二句就算改标点或只有一两个字，绝不混入第一句。
	d := New(DefaultOptions())
	d.OnFinal(1, "第一句话很长而且说完了。", atMs(0))
	dec := d.Tick(atMs(800))
	if dec.Event != EventEnded || dec.Text != "第一句话很长而且说完了。" {
		t.Fatalf("first = %+v", dec)
	}
	// 第二句只有一个字「嗯」：不会因为历史总字数 >= 4 被误判说完。
	d.OnPartial(2, "嗯", atMs(1200))
	if dec := d.Tick(atMs(2000)); dec.Event != EventHesitating {
		t.Fatalf("single rune second turn = %v, want hesitating", dec.Event)
	}
	dec = d.Tick(atMs(2800))
	if dec.Event != EventEnded || dec.Text != "嗯" {
		t.Fatalf("second = %+v, want only 嗯", dec)
	}
}

func TestTrueBargeInCancelsResumeAndKeepsFirstWords(t *testing.T) {
	// 回归 B2：抢话自动原子转正保留前几个字；用户继续说立刻取消假打断续播，
	// 1.5s 后绝不会误发 EventResumeSpeech，说完后完整交付整句。
	d := New(DefaultOptions())
	d.SetPlayback(true, true)

	// 附和一字不打断
	if dec := d.OnPartial(10, "嗯", atMs(100)); dec.Event != EventBargeInterim {
		t.Fatalf("filler = %v, want barge_interim", dec.Event)
	}
	// 说出两个字达到门槛，立刻打断并原子转正
	if dec := d.OnPartial(10, "等一下", atMs(200)); dec.Event != EventBargeIn {
		t.Fatalf("barge = %v, want barge_in", dec.Event)
	}
	if d.Speaking() || !d.Listening() || !d.ResumePending() {
		t.Fatalf("state after barge: speaking=%v listening=%v resume=%v", d.Speaking(), d.Listening(), d.ResumePending())
	}

	// 用户继续说话：字数增长触发 EventCancelResume
	if dec := d.OnPartial(10, "等一下帮我查一下", atMs(600)); dec.Event != EventCancelResume {
		t.Fatalf("continue = %v, want cancel_resume", dec.Event)
	}
	if d.ResumePending() {
		t.Fatal("resumePending must be false after cancel")
	}

	// 超过 1.5s 观察窗：不会发出 EventResumeSpeech
	d.OnPartial(10, "等一下帮我查一下这个文件。", atMs(1800))
	dec := d.Tick(atMs(2600))
	if dec.Event != EventEnded || dec.Text != "等一下帮我查一下这个文件。" {
		t.Fatalf("delivered = %+v", dec)
	}
}

func TestFalseInterruptionResumesAfterWindow(t *testing.T) {
	// 回归 B2 假打断：短促插话（未达完整句）后立即安静满 1.5s，触发 EventResumeSpeech。
	d := New(DefaultOptions())
	d.SetPlayback(true, true)
	if dec := d.OnPartial(5, "等等", atMs(100)); dec.Event != EventBargeIn {
		t.Fatalf("barge = %v", dec.Event)
	}
	// 1.5s 内无后续人声与新字
	dec := d.Tick(atMs(1700))
	if dec.Event != EventResumeSpeech {
		t.Fatalf("want resume_speech, got %v", dec.Event)
	}
	if d.Listening() || d.ResumePending() {
		t.Fatalf("after resume must clear utterance: listening=%v resume=%v", d.Listening(), d.ResumePending())
	}
}

func TestNoAECUsesStrictBargeThreshold(t *testing.T) {
	// 无 AEC（降级模式）时，短促两字或纯短声不误打断，必须同时满足时长与字数门槛。
	d := New(DefaultOptions())
	d.SetPlayback(true, false)

	if dec := d.OnPartial(1, "你好", atMs(100)); dec.Event != EventBargeInterim {
		t.Fatalf("no-aec 2 runes = %v, want interim", dec.Event)
	}
	if dec := d.OnPartial(1, "你好啊", atMs(300)); dec.Event != EventBargeInterim {
		t.Fatalf("no-aec 200ms 3 runes = %v, want interim", dec.Event)
	}
	if dec := d.OnPartial(1, "你好啊", atMs(600)); dec.Event != EventBargeIn {
		t.Fatalf("no-aec 500ms 3 runes = %v, want barge_in", dec.Event)
	}
}

func TestVADPreventsPrematureEndAndTriggersMaxUtterance(t *testing.T) {
	opts := DefaultOptions()
	opts.MaxUtterance = 5 * time.Second
	d := New(opts)

	d.OnVAD(true, atMs(0))
	d.OnPartial(1, "这是一句已经超过四个字的话。", atMs(100))
	// 声学 VAD 仍活跃时不判停
	if dec := d.Tick(atMs(2000)); dec.Event != EventNone {
		t.Fatalf("vad active must hold end, got %v", dec.Event)
	}
	// 到达 MaxUtterance 强制收尾
	dec := d.Tick(atMs(5200))
	if dec.Event != EventEnded || dec.Text != "这是一句已经超过四个字的话。" {
		t.Fatalf("max utterance = %+v", dec)
	}
}

func TestNormalizeResetAndScorerEdgeCases(t *testing.T) {
	// 零值与倒挂 HoldLong 归一化
	d := New(Options{HoldShort: 900 * time.Millisecond, HoldLong: 300 * time.Millisecond})
	if d.Options().HoldLong <= d.Options().HoldShort {
		t.Fatalf("hold long not normalized: %+v", d.Options())
	}
	// Event.String 覆盖全部事件
	for _, ev := range []Event{EventNone, EventOnset, EventHesitating, EventEnded, EventBargeInterim, EventBargeIn, EventCancelResume, EventResumeSpeech} {
		if ev.String() == "" {
			t.Fatalf("empty string for %d", ev)
		}
	}
	// 英文未完词与英文跨段拼空格
	d.OnPartial(1, "hello", atMs(0))
	d.OnFinal(1, "hello", atMs(50))
	d.OnPartial(2, "world and", atMs(100))
	if got := d.CurrentText(); got != "hello world and" {
		t.Fatalf("ascii join = %q", got)
	}
	if dec := d.Tick(atMs(1100)); dec.Event != EventHesitating {
		t.Fatalf("english unfinished tail = %v, want hesitating", dec.Event)
	}
	// VAD 持续人声在播报中按时长打断、随后持续 VAD 取消假打断续播
	d.Reset()
	d.SetPlayback(true, true)
	if dec := d.OnVAD(true, atMs(0)); dec.Event != EventBargeInterim {
		t.Fatalf("vad onset = %v", dec.Event)
	}
	if dec := d.Tick(atMs(300)); dec.Event != EventBargeIn {
		t.Fatalf("vad duration barge = %v", dec.Event)
	}
	if dec := d.Tick(atMs(600)); dec.Event != EventCancelResume {
		t.Fatalf("continued vad must cancel resume, got %v", dec.Event)
	}
	// VAD 停止后播放中清零未达门槛的抢话
	d.Reset()
	d.SetPlayback(true, true)
	d.OnVAD(true, atMs(0))
	d.OnVAD(false, atMs(50))
	if dec := d.Tick(atMs(500)); dec.Event != EventNone {
		t.Fatalf("short noise after vad off must not barge: %v", dec.Event)
	}
	// segID==0 单段兼容路径与 Reset
	d.Reset()
	d.OnPartial(0, "单段识别完整句。", atMs(0))
	if dec := d.Tick(atMs(1000)); dec.Event != EventEnded || dec.Text != "单段识别完整句。" {
		t.Fatalf("seg0 = %+v", dec)
	}
}
