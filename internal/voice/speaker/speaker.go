// Package speaker 把文字读出来：用系统语音合成生成音频，再交给 MyGo 的
// audio 包播放。
//
// 它服务语音通话的「说」这一半：模型流式产出正文，调用方按句喂进来，这里
// 排队逐句朗读，句与句之间不留空档（下一句的合成在当前句播放时就已经开始）。
// 打断只停播报，不碰生成——对话回合继续跑，这与「停掉整个请求」是两件事。
//
// 合成用系统自带的 say（macOS）。它不随应用分发，不需要额外依赖，中文音色
// 随系统语言包提供。其他平台返回 ErrUnsupported，由调用方转成一句可读的
// 说明，而不是静默降级成「没有声音」。
package speaker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"jagent/internal/execenv"
	"jagent/internal/logx"

	"github.com/egoist/mygo/audio"
)

// ErrUnsupported 表示当前平台没有可用的语音合成。
var ErrUnsupported = errors.New("当前平台不支持语音播报")

// ErrNoVoice 表示系统里找不到语音合成程序。
var ErrNoVoice = errors.New("找不到系统语音合成程序")

// Options 是播报参数。
type Options struct {
	// Voice 是合成音色名，例如 macOS 的 Tingting；为空时用系统默认音色。
	Voice string
	// OnSentence 在每一句开始播放时调用。batch 是 Speak 返回的批次号，
	// index 是该句在这一批里的序号（从 0 起）。调用方据此精确知道「这批
	// 播到第几句」，打断时用它定位续播起点。
	OnSentence func(batch, index int, text string)
	// OnDone 在一批句子全部播完或被打断后调用，参数是这一批的批次号与
	// 「是否整批播完」。调用方用它把通话状态从「说话中」改回「在听」。
	OnDone func(batch int, complete bool)
	// OnError 在合成或播放失败时调用。错误不含正文。
	OnError func(error)
}

// Speaker 是播报队列。它由一条后台 goroutine 驱动，Speak 与 Stop 可以在
// 任意 goroutine 上调用，队列操作通过互斥锁串行。
type Speaker struct {
	opts Options

	mu    sync.Mutex
	queue []item
	batch int
	// lastBatch 是最近一句播出的批次号；lastComplete 表示这一轮是整批播完
	// 而不是被打断。两者都只在播报 goroutine 与 OnDone 之间用。
	lastBatch    int
	lastComplete bool
	closed       bool
	stopCh       chan struct{}
	running      bool

	// synth 与 play 是合成与播放两步，测试替换为假实现。
	synth func(ctx context.Context, text string) (string, error)
	play  func(path string) (stop func(), wait func() error, err error)
}

// item 是队列里的一句，带批次号与本批内的序号。
type item struct {
	text  string
	batch int
	index int
}

// Available 报告当前平台能否播报。
func Available() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	_, err := exec.LookPath("say")
	return err == nil
}

// New 构造一个播报器。它不检查合成程序是否存在：真正开始播报时才需要，
// 这样在没有语音合成工具的机器上通话的其他部分仍然可用。
func New(opts Options) *Speaker {
	s := &Speaker{opts: opts}
	if runtime.GOOS == "darwin" {
		s.synth = synthSay(opts.Voice)
	}
	s.play = playWAV
	return s
}

// Speak 把句子排进播报队列，非阻塞，返回这一批的批次号。句子为空时返回 0
// 且不排任何内容。
//
// 队列在后台按顺序播完；中途来的新句子接在队尾，不会插到正在播的那句
// 前面。需要打断时调用 Stop。
func (s *Speaker) Speak(sentences []string) int {
	var clean []string
	for _, line := range sentences {
		if strings.TrimSpace(line) != "" {
			clean = append(clean, strings.TrimSpace(line))
		}
	}
	if len(clean) == 0 {
		return 0
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0
	}
	s.batch++
	batch := s.batch
	for i, text := range clean {
		s.queue = append(s.queue, item{text: text, batch: batch, index: i})
	}
	start := !s.running
	if start {
		s.running = true
		s.stopCh = make(chan struct{})
	}
	stopCh := s.stopCh
	s.mu.Unlock()

	if start {
		go s.run(stopCh)
	}
	return batch
}

// Stop 立刻停掉正在播的那一句并清空队列。它不阻塞：播放中的那句被
// audio.Player.Stop 掐断，播报 goroutine 在下一拍退出。
func (s *Speaker) Stop() {
	s.mu.Lock()
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
	s.queue = nil
	s.running = false
	s.lastComplete = false
	s.mu.Unlock()
}

// Speaking 报告是否正在播报，或队列里还有句子没播完。
func (s *Speaker) Speaking() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Close 停掉播报并释放资源。关闭后 Speak 是空操作。
func (s *Speaker) Close() error {
	s.Stop()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

// ready 是已经合成好、等待播放的一句。
type ready struct {
	path string
	item item
	ok   bool
}

// run 是播报循环：每句先合成再播放，播当前句时预先合成下一句。
func (s *Speaker) run(stopCh chan struct{}) {
	defer func() {
		if r := recover(); r != nil {
			logx.Panicf("voice", "播报循环", r)
		}
		s.mu.Lock()
		if s.stopCh == stopCh {
			s.running = false
			s.stopCh = nil
		}
		last := s.lastBatch
		complete := last != 0 && s.lastComplete
		s.mu.Unlock()
		if s.opts.OnDone != nil {
			s.opts.OnDone(last, complete)
		}
	}()

	var next ready
	for {
		select {
		case <-stopCh:
			cleanup(next)
			return
		default:
		}

		cur := next
		next = ready{}
		if !cur.ok {
			// 还没有预取到句子：取一句合成，合成失败就跳过。
			it, ok := s.shift()
			if !ok {
				s.markComplete()
				return
			}
			path := s.synthesize(stopCh, it.text)
			if path == "" {
				continue
			}
			cur = ready{path: path, item: it, ok: true}
		}

		// 播放当前句之前先取走并合成下一句，句间因此没有等待合成的空档。
		// 预合成失败只丢掉那一句，不影响当前句。
		if it, ok := s.shift(); ok {
			if path := s.synthesize(stopCh, it.text); path != "" {
				next = ready{path: path, item: it, ok: true}
			}
		}

		s.mu.Lock()
		s.lastBatch = cur.item.batch
		s.mu.Unlock()
		if s.opts.OnSentence != nil {
			s.opts.OnSentence(cur.item.batch, cur.item.index, cur.item.text)
		}
		stop, wait, err := s.play(cur.path)
		if err != nil {
			s.report(err)
			cleanup(cur)
			continue
		}
		// 播放与打断赛跑：打断时先停播再等它收尾，避免两句话叠在一起。
		played := make(chan error, 1)
		go func() { played <- wait() }()
		select {
		case <-stopCh:
			stop()
			<-played
			cleanup(cur)
			cleanup(next)
			return
		case err := <-played:
			cleanup(cur)
			if err != nil {
				s.report(err)
			}
		}
	}
}

// shift 取队首一句。
func (s *Speaker) shift() (item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return item{}, false
	}
	it := s.queue[0]
	s.queue = s.queue[1:]
	return it, true
}

// markComplete 记下这一轮是整批播完而不是被打断，让 OnDone 能区分两者。
func (s *Speaker) markComplete() {
	s.mu.Lock()
	s.lastComplete = true
	s.mu.Unlock()
}

// synthesize 合成一句到临时 WAV。被取消或失败时返回空串。
func (s *Speaker) synthesize(stopCh chan struct{}, text string) string {
	if s.synth == nil {
		s.report(ErrUnsupported)
		return ""
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-stopCh:
			cancel()
		case <-ctx.Done():
		}
	}()
	path, err := s.synth(ctx, text)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.report(err)
		}
		return ""
	}
	return path
}

// report 把错误交给回调；没有回调时只记日志，不吞掉。
func (s *Speaker) report(err error) {
	if err == nil {
		return
	}
	logx.Warnf("voice", "播报：%v", logx.SafeError(err))
	if s.opts.OnError != nil {
		s.opts.OnError(err)
	}
}

// synthSay 返回一个用 macOS say 合成 WAV 的函数。文本从标准输入喂进去，
// 避免命令行长度与转义问题。
func synthSay(voice string) func(ctx context.Context, text string) (string, error) {
	bin, err := exec.LookPath("say")
	if err != nil {
		return func(context.Context, string) (string, error) { return "", ErrNoVoice }
	}
	voice = strings.TrimSpace(voice)
	return func(ctx context.Context, text string) (string, error) {
		f, err := os.CreateTemp("", "jagent-say-*.wav")
		if err != nil {
			return "", err
		}
		path := f.Name()
		f.Close()
		args := []string{"-o", path, "--file-format=WAVE", "--data-format=LEI16@22050"}
		if voice != "" {
			args = append([]string{"-v", voice}, args...)
		}
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env = execenv.EnvironWithPath()
		execenv.ConfigureProcess(cmd)
		cmd.Cancel = func() error { return execenv.KillProcessGroup(cmd) }
		cmd.Stdin = strings.NewReader(text)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			os.Remove(path)
			if ctx.Err() != nil {
				return "", context.Canceled
			}
			if msg := strings.TrimSpace(stderr.String()); msg != "" {
				return "", fmt.Errorf("语音合成失败：%s", msg)
			}
			return "", fmt.Errorf("语音合成失败：%w", err)
		}
		info, err := os.Stat(path)
		if err != nil || info.Size() <= 44 {
			os.Remove(path)
			return "", errors.New("语音合成没有产出音频")
		}
		return path, nil
	}
}

// playWAV 用 MyGo 的 audio 包播放一个 WAV 文件，返回停止函数与等待完成的
// 函数。等待函数在播放结束或被停止后返回。
func playWAV(path string) (stop func(), wait func() error, err error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, nil, err
	}
	player, err := audio.OpenStream(f)
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	done := make(chan struct{}, 1)
	var once sync.Once
	finish := func() { once.Do(func() { close(done) }) }
	player.OnEnd(finish)
	player.Play()
	stopFn := func() {
		player.Stop()
		finish()
	}
	waitFn := func() error {
		// 播完或被停都走 finish；再加一个兜底超时，防止音频设备缺失时
		// OnEnd 永远不触发。
		select {
		case <-done:
		case <-time.After(2 * time.Minute):
			logx.Warnf("voice", "播报等待超时，强制收尾")
		}
		player.Close()
		f.Close()
		return nil
	}
	return stopFn, waitFn, nil
}

// cleanup 删掉合成出来的临时文件。
func cleanup(r ready) {
	if r.path != "" {
		os.Remove(r.path)
	}
}

// SetSynthForTest 替换合成实现，仅供测试用。
func (s *Speaker) SetSynthForTest(fn func(ctx context.Context, text string) (string, error)) {
	s.mu.Lock()
	s.synth = fn
	s.mu.Unlock()
}

// SetPlayForTest 替换播放实现，仅供测试用。
func (s *Speaker) SetPlayForTest(fn func(path string) (stop func(), wait func() error, err error)) {
	s.mu.Lock()
	s.play = fn
	s.mu.Unlock()
}

// Queued 返回队列里还没开始播的句子数，供测试与调试观察。
func (s *Speaker) Queued() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}
