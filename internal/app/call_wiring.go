package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"jagent/internal/logx"
	"jagent/internal/prompt"
	"jagent/internal/sherpac"
	"jagent/internal/voice/sherpa"
	"jagent/internal/voice/speech"
	"jagent/internal/voice/turn"
	"jagent/internal/voiceio"
)

// 语音通话后端模式偏好值。
const (
	CallBackendAuto   = "auto"
	CallBackendLocal  = "local"
	CallBackendSystem = "system"
)

// normalizeCallBackend 把持久化值归一化为 auto / local / system，非法值回落 auto。
func normalizeCallBackend(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case CallBackendLocal:
		return CallBackendLocal
	case CallBackendSystem:
		return CallBackendSystem
	default:
		return CallBackendAuto
	}
}

// 可由测试替换的底层原生模块构造钩子。
var (
	newVoiceIOEngine = voiceio.NewEngine
	newSherpaLoader  = sherpac.NewLoader
	callSayAvailable = speech.SayAvailable
	inspectSherpa    = sherpa.Inspect
)

// callResources 持有一次通话打开的原生会话与常驻模型，挂断时集中释放。
type callResources struct {
	audio   voiceio.Session
	engine  sherpac.Engine
	vad     sherpac.VAD
	asr     sherpac.ASR
	tts     sherpac.TTS
	queue   *speech.Queue
	backend string
}

func (r *callResources) Close() {
	if r == nil {
		return
	}
	if r.queue != nil {
		_ = r.queue.Close()
		r.queue = nil
	}
	if r.audio != nil {
		_ = r.audio.Close()
		r.audio = nil
	}
	if r.vad != nil {
		_ = r.vad.Close()
		r.vad = nil
	}
	if r.asr != nil {
		_ = r.asr.Close()
		r.asr = nil
	}
	if r.tts != nil {
		_ = r.tts.Close()
		r.tts = nil
	}
	if r.engine != nil {
		_ = r.engine.Close()
		r.engine = nil
	}
}

// callPlan 是 StartVoiceCall 同步预检得出的启动方案。
type callPlan struct {
	backend     string // "local" | "system"
	useKokoro   bool
	useSay      bool
	initialNote string
}

func (a *App) resolveCallPlan() (callPlan, string) {
	mode := normalizeCallBackend(a.VoiceCallBackend)
	st := inspectSherpa()
	hasLocalASR := st.CallASRReady()
	hasLocalTTS := st.CallTTSReady()
	hasSysASR := a.Voice != nil
	hasSay := callSayAvailable()

	switch mode {
	case CallBackendLocal:
		if !hasLocalASR {
			return callPlan{}, "本地全双工语音包尚未安装，请先在设置 → 通话里下载本地语音包。"
		}
		p := callPlan{backend: CallBackendLocal, useKokoro: hasLocalTTS, useSay: !hasLocalTTS && hasSay}
		if !p.useKokoro && !p.useSay {
			p.initialNote = "未安装本地音色模型，当前通话只能听不能说；可在设置 → 通话下载语音包。"
		}
		return p, ""
	case CallBackendSystem:
		if !hasSysASR {
			return callPlan{}, "当前平台没有可用的系统语音识别，请改用本地离线模式并下载本地语音包。"
		}
		p := callPlan{backend: CallBackendSystem, useSay: hasSay}
		if !hasSay {
			p.initialNote = "当前平台没有可用的系统语音合成，通话只能听不能说。"
		} else {
			p.initialNote = "系统识别模式无硬件回声消除，建议戴耳机或改用本地离线模式。"
		}
		return p, ""
	default: // auto
		if hasLocalASR {
			p := callPlan{backend: CallBackendLocal, useKokoro: hasLocalTTS, useSay: !hasLocalTTS && hasSay}
			if !p.useKokoro && !p.useSay {
				p.initialNote = "未安装本地音色模型，当前通话只能听不能说；可在设置 → 通话下载语音包。"
			}
			return p, ""
		}
		if hasSysASR {
			p := callPlan{backend: CallBackendSystem, useSay: hasSay}
			if !hasSay {
				p.initialNote = "当前平台没有可用的语音合成，通话只能听不能说。"
			} else {
				p.initialNote = "系统识别模式无硬件回声消除，建议戴耳机或下载本地语音包以开启全双工。"
			}
			return p, ""
		}
		return callPlan{}, "当前平台没有可用的语音识别。请在设置 → 通话下载本地全双工语音包。"
	}
}

// StartVoiceCall 异步开启语音通话：先做快速前置检查并进入 CallStarting 态，随后在后台
// 协程申请麦克风权限、打开 voiceio 音频通道并加载本地模型，绝不阻塞 UI 主线程。
func (a *App) StartVoiceCall() {
	if a.CallActive() {
		return
	}
	plan, reject := a.resolveCallPlan()
	if reject != "" {
		a.CallNote = ""
		a.voiceNote = reject
		logx.Warnf("voice", "call rejected: %s", reject)
		return
	}

	a.callStartSeq++
	startSeq := a.callStartSeq
	ctx, cancel := context.WithCancel(context.Background())
	a.callStartCancel = cancel
	a.CallPhase = CallStarting
	a.CallPartial = ""
	a.CallNote = plan.initialNote
	a.CallAECActive = false
	a.voiceNote = ""

	// 在主线程快照全部偏好，避免后台协程直读 UI 字段引发数据竞争。
	snap := callStartSnapshot{
		plan:       plan,
		device:     a.VoiceDevice,
		locale:     a.VoiceLocale,
		language:   a.sherpaLanguage(),
		gapMs:      clampCallGap(a.VoiceCallGap),
		sysVoice:   a.VoiceCallVoice,
		localVoice: a.VoiceCallLocalVoice,
		sysRec:     a.Voice,
		hasWindow:  a.Win != nil,
	}

	if !snap.hasWindow {
		// 无窗口测试直接同步初始化，保证测试确定性且不漏 goroutine。
		a.finishStartVoiceCall(ctx, startSeq, snap)
		return
	}
	go func() {
		defer a.Guard("voice", "启动语音通话")()
		a.finishStartVoiceCall(ctx, startSeq, snap)
	}()
}

type callStartSnapshot struct {
	plan       callPlan
	device     string
	locale     string
	language   string
	gapMs      int
	sysVoice   string
	localVoice string
	sysRec     VoiceRecognizer
	hasWindow  bool
}

func (a *App) finishStartVoiceCall(ctx context.Context, startSeq uint64, snap callStartSnapshot) {
	call, res, aecActive, note, err := a.buildCallSession(ctx, snap)
	if err != nil {
		res.Close()
		if ctx.Err() != nil {
			return
		}
		a.onMain(func() {
			if a.callStartSeq != startSeq {
				return
			}
			a.callStartCancel = nil
			a.CallPhase = CallIdle
			a.CallNote = ""
			a.voiceNote = err.Error()
			logx.Warnf("voice", "call start failed: %v", logx.SafeError(err))
		})
		return
	}

	var started bool
	a.onMainSync(func() {
		if a.callStartSeq != startSeq || ctx.Err() != nil {
			return
		}
		a.callStartCancel = nil
		a.Call = call
		a.callRes = res
		a.CallAECActive = aecActive
		a.CallNote = note
		a.CallPartial = ""
		if err := call.Start(); err != nil {
			a.Call = nil
			a.callRes = nil
			a.CallPhase = CallIdle
			a.CallNote = ""
			a.voiceNote = err.Error()
			return
		}
		a.CallPhase = CallListening
		started = true
		logx.Noticef("voice", "call opened backend=%s aec=%v tts=%v",
			snap.plan.backend, aecActive, res.queue != nil)
	})
	if !started {
		call.Stop()
		res.Close()
	}
}

func (a *App) buildCallSession(ctx context.Context, snap callStartSnapshot) (*Call, *callResources, bool, string, error) {
	res := &callResources{backend: snap.plan.backend}
	note := snap.plan.initialNote
	aecActive := false

	// 1. 先构造原子队列指针，便于把 voiceio 物理播放事件无竞态接入 speech.Queue。
	var qRef atomic.Pointer[speech.Queue]
	playbackHandler := func(ev voiceio.PlaybackEvent) {
		q := qRef.Load()
		if q == nil {
			return
		}
		q.HandlePlaybackEvent(speech.PlaybackEvent{
			Generation:  ev.Generation,
			UtteranceID: ev.UtteranceID,
			SentenceIdx: ev.SentenceIdx,
			Kind:        ev.Kind,
		})
	}

	var input CallInput
	var synth speech.Synthesizer

	if snap.plan.backend == CallBackendLocal {
		// 本地全双工模式：统一 voiceio 双工音频 + 常驻 sherpac 推理引擎。
		vioEng, err := newVoiceIOEngine()
		if err != nil {
			return nil, res, false, "", fmt.Errorf("音频引擎不可用：%w", err)
		}
		needPlay := snap.plan.useKokoro || snap.plan.useSay
		sess, err := vioEng.Open(ctx, voiceio.StreamOptions{
			InputDeviceID:  snap.device,
			EnableCapture:  true,
			EnablePlayback: needPlay,
			CaptureRate:    16000,
			FrameSamples:   512,
			EnableAEC:      needPlay,
		}, playbackHandler)
		if err != nil {
			return nil, res, false, "", errors.New(voiceIOError(err))
		}
		res.audio = sess
		caps := sess.Capabilities()
		aecActive = caps.AECActive
		if caps.DegradeNote != "" {
			note = caps.DegradeNote
		}

		loader, err := newSherpaLoader()
		if err != nil {
			return nil, res, false, "", fmt.Errorf("本地语音引擎不可用：%w", err)
		}
		eng, err := loader.Load(sherpac.RuntimeConfig{
			LibPath:     sherpa.LibraryPath(),
			ExpectedVer: strings.TrimPrefix(sherpa.Version, "v"),
		})
		if err != nil {
			if errors.Is(err, sherpac.ErrVersionMismatch) {
				return nil, res, false, "", errors.New("本地语音引擎版本不匹配，请在设置 → 通话重新下载语音包。")
			}
			return nil, res, false, "", fmt.Errorf("加载本地语音引擎失败：%w", err)
		}
		res.engine = eng

		vad, err := eng.NewVAD(sherpac.VADConfig{
			ModelPath:     sherpa.VADModelPath(),
			Threshold:     0.5,
			MinSilenceSec: 0.25,
			MinSpeechSec:  0.15,
			WindowSize:    512,
			SampleRate:    16000,
		})
		if err != nil {
			return nil, res, false, "", fmt.Errorf("初始化人声检测模型失败：%w", err)
		}
		res.vad = vad

		asrModel, err := eng.NewASR(sherpac.ASRConfig{
			ModelPath:  filepath.Join(sherpa.ModelDir(), "model.int8.onnx"),
			TokensPath: filepath.Join(sherpa.ModelDir(), "tokens.txt"),
			Language:   snap.language,
			UseITN:     true,
		})
		if err != nil {
			return nil, res, false, "", fmt.Errorf("初始化本地识别模型失败：%w", err)
		}
		res.asr = asrModel

		if snap.plan.useKokoro {
			ttsModel, err := eng.NewTTS(buildKokoroTTSConfig(sherpa.TTSModelDir()))
			if err != nil {
				logx.Warnf("voice", "init kokoro tts failed, trying fallback: %v", logx.SafeError(err))
				note = "本地音色模型加载失败，已尝试降级系统播报。"
			} else {
				res.tts = ttsModel
				synth = &sherpaTTSSynthesizer{
					tts:       ttsModel,
					speakerID: kokoroSpeakerID(snap.localVoice),
					speed:     1.0,
				}
			}
		}
		if synth == nil && snap.plan.useSay {
			if s, err := speech.NewSaySynthesizer(snap.sysVoice); err == nil {
				synth = s
			}
		}
		input = &localCallInput{session: sess, vad: vad, asr: asrModel}
	} else {
		// system 降级模式：internal/asr 独占录音，voiceio 以纯播放模式（EnableCapture=false）
		// 播报，彻底规避双 AVAudioEngine 争抢麦克风，诚实标注 AECActive=false。
		input = &systemCallInput{
			rec:    snap.sysRec,
			device: snap.device,
			locale: snap.locale,
		}
		aecActive = false
		if snap.plan.useSay {
			if s, err := speech.NewSaySynthesizer(snap.sysVoice); err == nil {
				if vioEng, err := newVoiceIOEngine(); err == nil {
					if sess, err := vioEng.Open(ctx, voiceio.StreamOptions{
						EnableCapture:  false,
						EnablePlayback: true,
						EnableAEC:      false,
					}, playbackHandler); err == nil {
						res.audio = sess
						synth = s
					} else {
						logx.Warnf("voice", "voiceio playback open failed: %v", logx.SafeError(err))
					}
				}
			}
		}
	}

	opts := CallOptions{
		Turn: turn.Options{
			HoldShort:            time.Duration(snap.gapMs) * time.Millisecond,
			HoldLong:             1500 * time.Millisecond,
			MaxUtterance:         30 * time.Second,
			InterruptMinDuration: 250 * time.Millisecond,
			InterruptMinRunes:    2,
			NoAECMinDuration:     450 * time.Millisecond,
			NoAECMinRunes:        3,
			ResumeDelay:          1500 * time.Millisecond,
		},
		AECActive: aecActive,
		OnPhase: func(p CallPhase) {
			a.onMain(func() {
				a.CallPhase = p
				if p == CallListening {
					a.CallPartial = ""
				}
			})
		},
		OnPartial: func(text string) {
			a.onMain(func() { a.CallPartial = text })
		},
		OnError: func(err error) {
			a.onMain(func() { a.CallNote = err.Error() })
		},
	}

	call := NewCall(opts, input, a.runCallTalk, nil)
	if synth != nil && res.audio != nil {
		q := speech.NewQueue(synth, voiceIOSink{session: res.audio}, call.SpeechCallbacks())
		qRef.Store(q)
		res.queue = q
		call.SetQueue(q)
	}
	return call, res, aecActive, note, nil
}

func voiceIOError(err error) string {
	switch {
	case errors.Is(err, voiceio.ErrNotStandalone):
		return "语音通话需要在独立的应用里运行。请从访达双击 JAgent 启动，而不是在终端里启动。"
	case errors.Is(err, voiceio.ErrPermission):
		return "麦克风权限被拒绝，请在系统设置里允许 JAgent 访问麦克风。"
	case errors.Is(err, voiceio.ErrNoDevice):
		return "找不到可用的麦克风或扬声器。"
	default:
		return "打开音频通话失败：" + err.Error()
	}
}

// StopVoiceCall 挂断通话（含取消异步启动过程）并释放全部原生资源与动态库句柄。
func (a *App) StopVoiceCall() {
	a.callStartSeq++
	if a.callStartCancel != nil {
		a.callStartCancel()
		a.callStartCancel = nil
	}
	// 先关闭播报队列并等待送播协程彻底退出，再停止 Call，避免旧播报回调与 Stop 并发写状态。
	if a.callRes != nil && a.callRes.queue != nil {
		_ = a.callRes.queue.Close()
		a.callRes.queue = nil
	}
	if a.Call != nil {
		a.Call.Stop()
		a.Call = nil
	}
	if a.callRes != nil {
		a.callRes.Close()
		a.callRes = nil
	}
	a.CallPhase = CallIdle
	a.CallPartial = ""
	a.CallNote = ""
	a.CallAECActive = false
	logx.Noticef("voice", "call closed")
}

// CallActive 报告通话是否正在启动或进行中。
func (a *App) CallActive() bool {
	return a.CallPhase == CallStarting || (a.Call != nil && a.Call.Active())
}

// callChatTools 是仅下发给语音闲聊通道的两个轻量专用工具（不进全局工具注册表）。
var callChatTools = []ToolSpec{
	{
		Name:        "dispatch_work",
		Description: "Dispatch a concrete task that needs reading/editing files, running commands, searching code, or exploring the workspace to a background worker subagent. Immediately return to the user in short spoken language confirming work has started.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task": map[string]any{
					"type":        "string",
					"description": "Self-contained task prompt for the background worker subagent.",
				},
			},
			"required": []string{"task"},
		},
	},
	{
		Name:        "stop_work",
		Description: "Stop all currently running background work, tools, and subagents without hanging up the voice call.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
}

// runCallTalk 是通话的闲聊通道：单点主线程原子写入 ChatUser 与构建协议对齐短历史，
// 支持轻量调用 dispatch_work / stop_work 派发独立子代理而不污染主会话。
func (a *App) runCallTalk(ctx context.Context, text string, emit func(full string)) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	var turnCtx turnContext
	var ok bool
	var history []ChatMessage
	var replyMsg *ChatMessage

	// 单点原子操作：写 ChatUser → 取对齐历史（末尾恰好只含这 1 条 ChatUser）→ 写占位 ChatAssistant。
	a.onMainSync(func() {
		turnCtx, ok = a.callTurn()
		if !ok {
			return
		}
		if a.Chat == nil {
			a.Chat = NewConversation()
		}
		userMsg := a.Chat.AddSourced(ChatUser, text, ChatDone, "call")
		a.persistMessage(userMsg)
		history = a.callHistoryRecent(12)
		replyMsg = a.Chat.AddSourced(ChatAssistant, "", ChatStreaming, "call")
		a.persistMessage(replyMsg)
	})
	if !ok {
		err := errors.New("没有可用的模型提供商，请先在设置 → 模型里添加。")
		a.onMain(func() { a.CallNote = err.Error() })
		return err
	}

	var reply strings.Builder
	localHistory := append([]ChatMessage(nil), history...)

	// 最多 2 轮：第 1 轮可能调用 dispatch_work/stop_work，第 2 轮简短口语确认。
	const maxCallRounds = 2
	var lastErr error
	callCacheKey := ""
	if turnCtx.conversationID != "" {
		callCacheKey = turnCtx.conversationID + ":call"
	}
	for round := 0; round < maxCallRounds; round++ {
		req := StreamRequest{
			Provider:   turnCtx.provider,
			Model:      turnCtx.model,
			Level:      0,
			NoThinking: true,
			System:     turnCtx.system,
			History:    localHistory,
			Tools:      callChatTools,
			CacheKey:   callCacheKey,
		}
		var calls []*ToolCall
		var roundText strings.Builder
		assistantRound := ChatMessage{Role: ChatAssistant, Status: ChatDone}
		err := a.Stream(ctx, req, func(ev StreamEvent) {
			switch ev.Kind {
			case StreamText:
				roundText.WriteString(ev.Text)
				reply.WriteString(ev.Text)
				a.onMain(func() {
					if replyMsg == nil {
						return
					}
					replyMsg.Text += ev.Text
					if part := replyMsg.LastPart(0, PartText); part != nil {
						part.Text += ev.Text
					} else {
						replyMsg.AppendPart(ChatPart{Kind: PartText, Round: 0, Text: ev.Text})
					}
					a.persistMessage(replyMsg)
				})
				emit(reply.String())
				return
			case StreamThinking:
				if part := assistantRound.LastPart(0, PartThinking); part != nil {
					part.Text += ev.Text
				} else {
					assistantRound.AppendPart(ChatPart{Kind: PartThinking, Round: 0, Text: ev.Text})
				}
				return
			case StreamSignature:
				for i := len(assistantRound.Parts) - 1; i >= 0; i-- {
					if assistantRound.Parts[i].Kind == PartThinking {
						assistantRound.Parts[i].Signature = ev.Text
						break
					}
				}
				return
			case StreamRedacted:
				assistantRound.AppendPart(ChatPart{Kind: PartThinking, Round: 0, Redacted: true, Text: ev.Text})
				return
			case StreamRawItem:
				assistantRound.AppendPart(ChatPart{Kind: PartRaw, Round: 0, Raw: append(json.RawMessage(nil), ev.Raw...)})
				return
			}
			calls = assembleToolCalls(calls, ev)
		})
		if err != nil {
			lastErr = err
			break
		}
		if len(calls) == 0 {
			break
		}
		// 仅把工具调用与结果留在局部 localHistory 完成二轮口语确认，绝不污染 a.Chat。
		assistantRound.Text = roundText.String()
		if roundText.Len() > 0 {
			assistantRound.AppendPart(ChatPart{Kind: PartText, Round: 0, Text: roundText.String()})
		}
		for _, tc := range calls {
			if strings.TrimSpace(tc.Arguments) == "" {
				tc.Arguments = "{}"
			}
			tc.Result = a.execCallTool(tc)
			tc.Status = ToolDone
			assistantRound.AppendPart(ChatPart{Kind: PartTool, Round: 0, Tool: tc})
		}
		localHistory = append(localHistory, assistantRound)
	}

	a.onMain(func() {
		if replyMsg == nil {
			return
		}
		if lastErr != nil && !errors.Is(lastErr, context.Canceled) && strings.TrimSpace(reply.String()) == "" {
			replyMsg.Status = ChatFailed
			replyMsg.Error = lastErr.Error()
		} else if strings.TrimSpace(reply.String()) == "" {
			replyMsg.Status = ChatFailed
			replyMsg.Error = "模型没有返回内容"
		} else {
			replyMsg.Status = ChatDone
		}
		a.persistMessage(replyMsg)
	})
	return lastErr
}

// execCallTool 执行通话闲聊通道的轻量专用工具（dispatch_work / stop_work）。
func (a *App) execCallTool(tc *ToolCall) string {
	switch tc.Name {
	case "dispatch_work":
		var args struct {
			Task string `json:"task"`
		}
		if err := json.Unmarshal([]byte(tc.Arguments), &args); err != nil || strings.TrimSpace(args.Task) == "" {
			return "派发失败：缺少 task 任务描述。"
		}
		var out string
		a.onMainSync(func() {
			out = a.spawnCallWorkSubagent(args.Task)
		})
		return out
	case "stop_work":
		a.onMainSync(func() {
			a.StopAllWork()
		})
		logx.Noticef("voice", "call tool stop_work executed")
		return "已停止全部后台工作，通话保持连接。"
	default:
		return "未知通话工具：" + tc.Name
	}
}

// spawnCallWorkSubagent 通过既有 App.SpawnSubagent 委派独立工作子代理，不触碰
// a.Chat / a.Busy / a.ChatEpoch，规避双通道并发修改会话引发的协议历史错乱。
func (a *App) spawnCallWorkSubagent(task string) string {
	def, ok := a.callWorkAgentDef()
	if !ok {
		return "没有可用的后台工作子代理定义。"
	}
	const callReportNote = "\n\n[语音汇报格式要求] 你完成后结论会直接经语音合成朗读给用户：请用 2～4 句自然口语概括核心结果，不要使用 Markdown、列表、代码块、文件路径或长串标识符。"
	convID, title, _, err := a.SpawnSubagent(def, "", strings.TrimSpace(task)+callReportNote)
	if err != nil {
		logx.Warnf("voice", "call dispatch_work failed: %v", logx.SafeError(err))
		return "启动后台工作失败：" + err.Error()
	}
	// 日志严守红线：只记任务字节数与子代理 ID，绝不记录 task 正文。
	logx.Noticef("voice", "call dispatch_work subagent=%s task_bytes=%d", convID, len([]byte(task)))
	return fmt.Sprintf("已派发到后台工作通道（任务：%s，id=%s）。完成后会自动汇报并朗读结论。", title, convID)
}

func (a *App) callWorkAgentDef() (Agent, bool) {
	for _, ag := range a.Agents {
		if ag.Name == "general" {
			return ag, true
		}
	}
	if len(a.Agents) > 0 {
		return a.Agents[0], true
	}
	return Agent{Name: "general", Type: "general", Description: "通用后台工作子代理"}, true
}

// callTurn 捕获闲聊通道的模型与系统提示（优先用通话专用模型）。
func (a *App) callTurn() (turnContext, bool) {
	provider, model, ok := a.selectedModel()
	if !ok {
		return turnContext{}, false
	}
	if a.VoiceCallProvider != "" && a.VoiceCallModel != "" {
		if p, m, ok := a.modelByIDs(a.VoiceCallProvider, a.VoiceCallModel); ok {
			provider, model = p, m
		}
	}
	system := prompt.BuildCall(a.WorkspaceRoot, a.PlanMode)
	convID := ""
	if a.Chat != nil {
		convID = a.Chat.ID
	}
	return turnContext{
		provider:       provider,
		model:          model,
		level:          a.Level,
		permission:     a.Permission,
		planMode:       a.PlanMode,
		system:         system,
		tools:          callChatTools,
		conversationID: convID,
	}, true
}

const callPromptSuffix = "\n\n## 当前是语音通话\n" +
	"你说的话会被朗读出来。用短句、口语化的说法，不要用列表、表格、代码块或 Markdown 标记；" +
	"不要念文件路径与长串标识符。用户可能在你说话时插话，把话压缩到最要紧的部分。" +
	"纯问答或闲聊直接快速回答；需要读写文件、查代码、跑命令或做耗时操作时，立即调用 dispatch_work 工具" +
	"把任务派给后台工作通道，并用一句话口语告知用户已开始处理；用户要求停止后台任务时调用 stop_work。"

// callHistoryRecent 构建给闲聊通道的协议安全短历史（必须在主线程调用）：
// 过滤未完成的 ChatStreaming 消息、保留尾部最多 keep 条、确保首条为 ChatUser、
// 并合并相邻同角色文本（严格兼容 Anthropic 交替约束）。
func (a *App) callHistoryRecent(keep int) []ChatMessage {
	raw := a.RequestHistory(nil)
	filtered := make([]ChatMessage, 0, len(raw))
	for _, m := range raw {
		if m.Status == ChatStreaming {
			continue
		}
		// 仅保留纯文本上下文，避免把主会话的工具半成品带进闲聊通道。
		txt := strings.TrimSpace(m.Text)
		if txt == "" {
			continue
		}
		filtered = append(filtered, ChatMessage{Role: m.Role, Text: txt, Status: ChatDone})
	}
	if keep > 0 && len(filtered) > keep {
		filtered = filtered[len(filtered)-keep:]
	}
	// 丢弃开头的 assistant 消息，确保首条必为 user。
	for len(filtered) > 0 && filtered[0].Role != ChatUser {
		filtered = filtered[1:]
	}
	// 合并相邻同角色消息（如子代理汇报后紧接用户语音消息），防止 Anthropic HTTP 400。
	merged := make([]ChatMessage, 0, len(filtered))
	for _, m := range filtered {
		if len(merged) > 0 && merged[len(merged)-1].Role == m.Role {
			merged[len(merged)-1].Text += "\n\n" + m.Text
			continue
		}
		merged = append(merged, m)
	}
	return merged
}

// NewWorkSpeech 为工作回合或子代理新建一段后台朗读进度对象。
func (a *App) NewWorkSpeech() *speech.Utterance {
	if a.Call == nil || !a.VoiceCallSpeakWork {
		return nil
	}
	return a.Call.NewWorkUtterance()
}

// SpeakWork 把工作通道或子代理的正文按完整句排进播报队列（用户说话时自动礼让）。
func (a *App) SpeakWork(u *speech.Utterance, text string) {
	if a.Call == nil || !a.VoiceCallSpeakWork || u == nil {
		return
	}
	a.Call.PushWorkSpeech(u, text)
}

// FinishSpeakWork 冲出工作通道或子代理本轮末尾未收尾的尾巴。
func (a *App) FinishSpeakWork(u *speech.Utterance) {
	if a.Call == nil || !a.VoiceCallSpeakWork || u == nil {
		return
	}
	a.Call.FinishWorkSpeech(u)
}

// speakCallNotice 经后台通道播报一句简短系统提醒（如子代理等待工具审批）。
func (a *App) speakCallNotice(notice string) {
	if a.Call == nil || !a.VoiceCallSpeakWork {
		return
	}
	u := a.Call.NewWorkUtterance()
	if u == nil {
		return
	}
	a.Call.PushWorkSpeech(u, notice)
	a.Call.FinishWorkSpeech(u)
}

// StopAllWork 停掉全部在跑工具调用与子代理，不断语音通话本身。
func (a *App) StopAllWork() {
	keys := make([]string, 0, len(a.ToolCancels))
	for key := range a.ToolCancels {
		keys = append(keys, key)
	}
	for _, key := range keys {
		a.StopToolCall(key)
	}
	a.stopAllSubagents()
	logx.Noticef("voice", "call stop work: tools=%d", len(keys))
}
