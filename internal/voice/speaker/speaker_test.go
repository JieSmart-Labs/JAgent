package speaker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeSpeaker 构造一个合成与播放都被替换掉的播报器，用来测队列行为而不碰
// 真实音频设备。
func fakeSpeaker(t *testing.T) (*Speaker, *recorder) {
	t.Helper()
	rec := &recorder{}
	s := New(Options{
		OnSentence: func(batch, i int, text string) {
			rec.mu.Lock()
			rec.played = append(rec.played, text)
			rec.mu.Unlock()
		},
	})
	s.synth = func(_ context.Context, text string) (string, error) {
		rec.mu.Lock()
		rec.synth = append(rec.synth, text)
		rec.mu.Unlock()
		f, err := os.CreateTemp(t.TempDir(), "fake-*.wav")
		if err != nil {
			return "", err
		}
		f.WriteString("RIFF....WAVE")
		f.Close()
		return f.Name(), nil
	}
	s.play = func(string) (func(), func() error, error) {
		done := make(chan struct{})
		stop := func() {
			select {
			case <-done:
			default:
				close(done)
			}
		}
		// 模拟「播放很快结束」：等 finish 被调用。fake 里没有真实音频，
		// 因此 stop 就等同于播完。
		go func() {
			time.Sleep(time.Millisecond)
			stop()
		}()
		return stop, func() error {
			<-done
			return nil
		}, nil
	}
	return s, rec
}

type recorder struct {
	mu     sync.Mutex
	played []string
	synth  []string
}

func (r *recorder) playedList() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.played...)
}

func (r *recorder) waitPlayed(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(r.playedList()) >= n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("played %d sentences, want %d", len(r.playedList()), n)
}

func TestSpeakPlaysAllSentences(t *testing.T) {
	s, rec := fakeSpeaker(t)
	defer s.Close()
	s.Speak([]string{"第一句。", "第二句。", "第三句。"})
	rec.waitPlayed(t, 3)
	got := rec.playedList()
	want := []string{"第一句。", "第二句。", "第三句。"}
	if len(got) != len(want) {
		t.Fatalf("played %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("played[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestSpeakSkipsEmpty(t *testing.T) {
	s, rec := fakeSpeaker(t)
	defer s.Close()
	s.Speak([]string{"  ", "", "只有这句。"})
	rec.waitPlayed(t, 1)
	if got := rec.playedList(); len(got) != 1 || got[0] != "只有这句。" {
		t.Fatalf("played %q", got)
	}
}

func TestSpeakNothingOnEmptyInput(t *testing.T) {
	s, rec := fakeSpeaker(t)
	defer s.Close()
	s.Speak(nil)
	s.Speak([]string{"   "})
	time.Sleep(50 * time.Millisecond)
	if got := rec.playedList(); len(got) != 0 {
		t.Fatalf("played %q, want nothing", got)
	}
	if s.Speaking() {
		t.Fatal("must not be speaking")
	}
}

func TestStopClearsQueue(t *testing.T) {
	s, _ := fakeSpeaker(t)
	defer s.Close()
	// 播放阻塞住，Stop 应当让循环退出且清空队列。
	block := make(chan struct{})
	var once sync.Once
	s.synth = func(context.Context, string) (string, error) {
		f, err := os.CreateTemp(t.TempDir(), "fake-*.wav")
		if err != nil {
			return "", err
		}
		f.Close()
		return f.Name(), nil
	}
	s.play = func(string) (func(), func() error, error) {
		return func() { once.Do(func() { close(block) }) }, func() error {
			<-block
			return nil
		}, nil
	}
	s.Speak([]string{"第一句。", "第二句。", "第三句。"})
	// 等第一句开始播放，再打断。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && s.Queued() >= 3 {
		time.Sleep(5 * time.Millisecond)
	}
	s.Stop()
	if s.Speaking() {
		t.Fatal("must not be speaking after Stop")
	}
	if left := s.Queued(); left != 0 {
		t.Fatalf("queue left %d items after Stop", left)
	}
}

func TestOnDoneFires(t *testing.T) {
	done := make(chan struct{}, 1)
	s := New(Options{OnDone: func(int, bool) { done <- struct{}{} }})
	defer s.Close()
	s.synth = func(context.Context, string) (string, error) {
		f, err := os.CreateTemp(t.TempDir(), "fake-*.wav")
		if err != nil {
			return "", err
		}
		f.Close()
		return f.Name(), nil
	}
	s.play = func(string) (func(), func() error, error) {
		return func() {}, func() error { return nil }, nil
	}
	s.Speak([]string{"一句。"})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("OnDone did not fire")
	}
}

func TestSynthFailureSkipsSentence(t *testing.T) {
	s, rec := fakeSpeaker(t)
	defer s.Close()
	calls := 0
	s.synth = func(_ context.Context, text string) (string, error) {
		calls++
		if text == "这一句会失败。" {
			return "", errors.New("合成失败")
		}
		rec.mu.Lock()
		rec.synth = append(rec.synth, text)
		rec.mu.Unlock()
		f, err := os.CreateTemp(t.TempDir(), "fake-*.wav")
		if err != nil {
			return "", err
		}
		f.Close()
		return f.Name(), nil
	}
	s.Speak([]string{"这一句会失败。", "这一句正常。"})
	rec.waitPlayed(t, 1)
	if got := rec.playedList(); len(got) != 1 || got[0] != "这一句正常。" {
		t.Fatalf("played %q, want only the good sentence", got)
	}
}

func TestAvailableOnDarwin(t *testing.T) {
	// 只是确认它不 panic、能回答；具体值取决于本机装没装 say。
	_ = Available()
}

func TestCloseIsIdempotent(t *testing.T) {
	s, _ := fakeSpeaker(t)
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	// 关闭后 Speak 是空操作。
	s.Speak([]string{"不该播。"})
	time.Sleep(30 * time.Millisecond)
	if s.Speaking() {
		t.Fatal("must not speak after Close")
	}
}

func TestTempFilesRemoved(t *testing.T) {
	dir := t.TempDir()
	s := New(Options{})
	defer s.Close()
	s.synth = func(context.Context, string) (string, error) {
		f, err := os.CreateTemp(dir, "fake-*.wav")
		if err != nil {
			return "", err
		}
		f.Close()
		return f.Name(), nil
	}
	s.play = func(string) (func(), func() error, error) {
		return func() {}, func() error { return nil }, nil
	}
	s.Speak([]string{"一。", "二。"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		entries, _ := os.ReadDir(dir)
		if len(entries) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	t.Fatalf("temp files left: %v (dir %s)", names, filepath.Base(dir))
}
