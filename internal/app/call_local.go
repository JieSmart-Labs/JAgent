package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"jagent/internal/asr"
	"jagent/internal/logx"
	"jagent/internal/sherpac"
	"jagent/internal/voice/sherpa"
	"jagent/internal/voice/speech"
	"jagent/internal/voiceio"

	"github.com/egoist/mygo/native"
)

const (
	// localWindowInterval 是本地 SenseVoice 模拟流式的滑窗解码周期。
	localWindowInterval = 400 * time.Millisecond
	// localMaxSegBytes 限制单段音频缓冲上限为 30 秒（16kHz * 2B * 30s）。
	localMaxSegBytes = 16000 * 2 * 30
	// localMinDecodeBytes 至少累积 200ms 语音才跑一次滑窗识别。
	localMinDecodeBytes = 16000 * 2 / 5
)

// localCallInput 把 voiceio 零拷贝采集帧 + sherpac Silero VAD + 常驻 SenseVoice ASR
// 串成非堆积滑窗模拟流式听写源。
type localCallInput struct {
	session voiceio.Session
	vad     sherpac.VAD
	asr     sherpac.ASR
}

type decodeJob struct {
	segID uint64
	pcm   []byte
	final bool
}

func (l *localCallInput) Run(ctx context.Context, emit func(CallInputEvent)) error {
	if l.session == nil || l.vad == nil || l.asr == nil {
		return errors.New("本地语音通话引擎未就绪")
	}
	// ctx 取消时主动 Close session，立刻唤醒阻塞中的 ReadCapture（无 ctx、无线程风暴、零 UAF）。
	stopWatch := context.AfterFunc(ctx, func() {
		_ = l.session.Close()
	})
	defer stopWatch()

	// 非堆积单槽 partial 通道 + 有界 final 通道：解码慢时只丢弃过期中间快照，绝不堆积延迟，
	// 但段末 final 保证送达。
	// 派生独立 runCtx 给解码协程：若 ReadCapture/VAD 提前出错返回，defer 先取消 runCtx
	// 再 Wait，绝不因外层 ctx 未取消而死锁。
	runCtx, runCancel := context.WithCancel(ctx)
	partialCh := make(chan decodeJob, 1)
	finalCh := make(chan decodeJob, 4)
	var workerWG sync.WaitGroup
	workerWG.Add(1)
	go func() {
		defer workerWG.Done()
		for {
			select {
			case <-runCtx.Done():
				return
			case job := <-finalCh:
				l.runDecode(runCtx, job, emit)
			default:
				select {
				case <-runCtx.Done():
					return
				case job := <-finalCh:
					l.runDecode(runCtx, job, emit)
				case job := <-partialCh:
					l.runDecode(runCtx, job, emit)
				}
			}
		}
	}()
	defer workerWG.Wait()
	defer runCancel()

	buf := native.NewBuffer(512 * 2)
	var segBuf []byte
	var segID uint64 = 1
	speechActive := false
	lastDecodeAt := time.Time{}

	for ctx.Err() == nil {
		n, err := l.session.ReadCapture(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, voiceio.ErrClosed) || errors.Is(err, native.ErrClosed) {
				return ctx.Err()
			}
			return err
		}
		if n <= 0 {
			continue
		}
		frame := append([]byte(nil), buf.Bytes()[:n]...)
		active, err := l.vad.Feed(frame)
		if err != nil {
			return err
		}
		now := time.Now()
		if active != speechActive {
			speechActive = active
			emit(CallInputEvent{Kind: InputVAD, Active: active, At: now})
			if !active {
				// 人声段结束：发段末精确解码并立即切到新 segID，彻底隔离上下文。
				if len(segBuf) >= localMinDecodeBytes {
					snap := append([]byte(nil), segBuf...)
					select {
					case finalCh <- decodeJob{segID: segID, pcm: snap, final: true}:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				segBuf = segBuf[:0]
				segID++
				lastDecodeAt = time.Time{}
				continue
			}
		}
		if !active {
			continue
		}
		if len(segBuf)+len(frame) <= localMaxSegBytes {
			segBuf = append(segBuf, frame...)
		}
		if len(segBuf) >= localMinDecodeBytes && (lastDecodeAt.IsZero() || now.Sub(lastDecodeAt) >= localWindowInterval) {
			lastDecodeAt = now
			snap := append([]byte(nil), segBuf...)
			// 单槽覆盖：若上一轮滑窗还在算，丢弃旧快照换入最新音频。
			select {
			case <-partialCh:
			default:
			}
			select {
			case partialCh <- decodeJob{segID: segID, pcm: snap, final: false}:
			default:
			}
		}
	}
	return ctx.Err()
}

func (l *localCallInput) runDecode(ctx context.Context, job decodeJob, emit func(CallInputEvent)) {
	if ctx.Err() != nil || len(job.pcm) == 0 {
		return
	}
	start := time.Now()
	text, err := l.asr.Decode(ctx, job.pcm)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			logx.Warnf("voice", "local asr decode seg=%d: %v", job.segID, logx.SafeError(err))
		}
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	logx.Debugf("voice", "local asr seg=%d final=%v runes=%d elapsed=%v",
		job.segID, job.final, len([]rune(text)), time.Since(start).Round(time.Millisecond))
	kind := InputPartial
	if job.final {
		kind = InputFinal
	}
	emit(CallInputEvent{
		Kind:  kind,
		SegID: job.segID,
		Text:  text,
		At:    time.Now(),
	})
}

// sherpaTTSSynthesizer 把常驻 sherpac.TTS 适配为 speech.Synthesizer。
type sherpaTTSSynthesizer struct {
	tts       sherpac.TTS
	speakerID int
	speed     float32
}

func (s *sherpaTTSSynthesizer) Synthesize(ctx context.Context, text string, onChunk func(sampleRate int, pcm16 []byte) bool) error {
	if s.tts == nil {
		return speech.ErrUnsupported
	}
	rate := s.tts.SampleRate()
	if rate <= 0 {
		rate = 24000
	}
	speed := s.speed
	if speed <= 0 {
		speed = 1.0
	}
	for pcm, err := range s.tts.Synthesize(ctx, text, s.speakerID, speed) {
		if err != nil {
			if ctx.Err() != nil {
				return context.Canceled
			}
			return err
		}
		if ctx.Err() != nil {
			return context.Canceled
		}
		if len(pcm) > 0 && !onChunk(rate, pcm) {
			// 中止迭代让 Rust sync_channel Receiver 销毁，C 回调收到 Err 返回 0 停下后续批次。
			return context.Canceled
		}
	}
	return nil
}

// voiceIOSink 把 voiceio.Session 适配为 speech.AudioSink。
type voiceIOSink struct {
	session voiceio.Session
}

func (s voiceIOSink) EnqueuePCM(gen, uid uint64, idx, rate int, pcm []byte, final bool) error {
	if s.session == nil {
		return speech.ErrUnsupported
	}
	return s.session.EnqueuePCM(gen, uid, idx, rate, pcm, final)
}

func (s voiceIOSink) FlushPlayback() (uint64, error) {
	if s.session == nil {
		return 0, nil
	}
	return s.session.FlushPlayback()
}

// systemCallInput 把既有系统语音识别（Apple Speech / WinRT）适配为降级 CallInput。
// 每次一轮发言结束时主动调用 rec.Stop() 切开新段并递增 segID，彻底避免 120s 累积文本
// 回改标点导致的 TrimPrefix 漂移问题（根除 B7）。
type systemCallInput struct {
	rec    VoiceRecognizer
	device string
	locale string

	mu       sync.Mutex
	segID    uint64
	resetReq bool
}

func (l *systemCallInput) ResetSegment() {
	l.mu.Lock()
	l.resetReq = true
	l.mu.Unlock()
	if l.rec != nil {
		_ = l.rec.Stop()
	}
}

func (l *systemCallInput) Run(ctx context.Context, emit func(CallInputEvent)) error {
	if l.rec == nil {
		return errors.New("当前平台没有可用的系统语音识别")
	}
	opts := asr.Options{
		DeviceID:         l.device,
		Locale:           l.locale,
		EchoCancellation: false, // system 降级模式不与播放共享 VPIO，避免双引擎冲突
	}
	for ctx.Err() == nil {
		l.mu.Lock()
		l.segID++
		seg := l.segID
		l.resetReq = false
		l.mu.Unlock()

		started := time.Now()
		_, err := l.rec.Transcribe(ctx, opts, func(text string) {
			l.mu.Lock()
			drop := l.resetReq
			l.mu.Unlock()
			if drop {
				return
			}
			logx.Debugf("voice", "system call partial seg=%d runes=%d", seg, len([]rune(text)))
			emit(CallInputEvent{
				Kind:  InputPartial,
				SegID: seg,
				Text:  text,
				At:    time.Now(),
			})
		})
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return ctx.Err()
		}
		if err != nil && !errors.Is(err, asr.ErrNoSpeech) {
			return errors.New(voiceASRError("语音通话", err))
		}
		if time.Since(started) < 100*time.Millisecond {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return ctx.Err()
}

// buildKokoroTTSConfig 根据已下载的 Kokoro 多语模型目录组装配置，仅传入实际存在的文件。
func buildKokoroTTSConfig(dir string) sherpac.TTSConfig {
	var lexicons []string
	for _, name := range []string{"lexicon-us-en.txt", "lexicon-zh.txt"} {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			lexicons = append(lexicons, p)
		}
	}
	var fsts []string
	for _, name := range []string{"phone-zh.fst", "date-zh.fst", "number-zh.fst"} {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			fsts = append(fsts, p)
		}
	}
	return sherpac.TTSConfig{
		ModelPath:       filepath.Join(dir, "model.int8.onnx"),
		VoicesPath:      filepath.Join(dir, "voices.bin"),
		TokensPath:      filepath.Join(dir, "tokens.txt"),
		Lexicon:         strings.Join(lexicons, ","),
		RuleFsts:        strings.Join(fsts, ","),
		LengthScale:     1.0,
		MaxNumSentences: 1,
		SilenceScale:    0.2,
	}
}

// kokoroSpeakerID 把持久化的音色代号解析成 Kokoro speaker_id，未命中时回退默认中文女声。
func kokoroSpeakerID(code string) int {
	voices := sherpa.KokoroVoices()
	for _, v := range voices {
		if v.Code == code {
			return v.ID
		}
	}
	if len(voices) > 0 {
		return voices[0].ID
	}
	return 45
}
