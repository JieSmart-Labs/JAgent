package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"jagent/internal/asr"
	"jagent/internal/logx"
	"jagent/internal/voice/speaker"
	"jagent/internal/voice/turndetector"
)

// callSpeakerAvailable 报告当前平台能否语音合成；测试用它覆盖以验证「只能听
// 不能回答」的降级路径。
var callSpeakerAvailable = speaker.Available

// appListener 把系统语音识别的中间结果接成通话的听写器。
//
// 识别是阻塞调用：它一直录到 Stop、识别器单段收尾或出错。通话挂断时 ctx
// 被取消，识别器拿到取消后丢弃结果收尾；单段正常结束或未听清且通话仍开着
// 时，循环重新起一次识别，避免听写协程静默退出。
type appListener struct {
	rec    VoiceRecognizer
	device string
	locale string
}

// Listen 持续起识别并把中间结果交给 onPartial，直到 ctx 结束或识别器报错。
func (l appListener) Listen(ctx context.Context, onPartial func(text string)) error {
	if l.rec == nil {
		return errors.New("当前平台没有可用的语音识别")
	}
	opts := asr.Options{
		DeviceID: l.device,
		Locale:   l.locale,
		// 通话必须开回声消除：扬声器在放模型的回答，不收掉就会把自己的
		// 话当成用户在抢话。
		EchoCancellation: true,
	}
	for ctx.Err() == nil {
		started := time.Now()
		_, err := l.rec.Transcribe(ctx, opts, func(text string) {
			// 中间结果是判停的唯一输入，也是排查「拨通但听不到」的第一手证据：
			// 没有这一行说明音频根本没进识别器，而不是判停或播报的问题。
			logx.Debugf("voice", "call partial runes=%d", len([]rune(text)))
			onPartial(text)
		})
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return ctx.Err()
		}
		// 没有听清或识别器自行分段收尾都不是通话层面的错误：用户可能只是没
		// 说话或一句话自然结束，继续下一轮听写。
		if err != nil && !errors.Is(err, asr.ErrNoSpeech) {
			return errors.New(voiceASRError("语音通话", err))
		}
		// 若底层瞬间返回（例如异常空转），稍等片刻再重试，避免吃满 CPU。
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

// StartVoiceCall 开始语音通话。它不要求先有 provider：没有配置模型时
// 通话会以一条可读提示说明，而不是静默失败。
//
// 无法打开通话（选了离线引擎 sherpa、平台没有系统识别或启动失败）时，通话
// 浮层不会出现，原因写进输入卡的语音提示（voiceNote）并记日志，避免点下
// 「语音通话」后毫无反馈。
func (a *App) StartVoiceCall() {
	if a.Call != nil && a.Call.Active() {
		return
	}
	if a.VoiceEngine == EngineSherpa {
		a.CallNote = ""
		a.voiceNote = "语音通话需要流式识别，sherpa 只能整段离线识别。请在设置 → 语音里改用系统识别。"
		logx.Warnf("voice", "call rejected: engine=sherpa")
		return
	}
	if a.Voice == nil {
		a.CallNote = ""
		a.voiceNote = "当前平台没有可用的语音识别，无法开始通话。"
		logx.Warnf("voice", "call rejected: no recognizer")
		return
	}
	callNote := ""
	hasSpeaker := callSpeakerAvailable()
	if !hasSpeaker {
		callNote = "当前平台没有可用的语音合成，通话只能听不能回答。"
	}

	opts := CallOptions{
		Detector: turndetector.Options{
			HoldShort:            time.Duration(clampCallGap(a.VoiceCallGap)) * time.Millisecond,
			HoldLong:             1500 * time.Millisecond,
			MaxUtterance:         30 * time.Second,
			InterruptMinDuration: 250 * time.Millisecond,
			InterruptMinRunes:    2,
		},
		Voice: a.VoiceCallVoice,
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
		OnUtterance: func(text string) {
			// 用户说的话落进会话历史，挂断后还能回看与追问。
			a.onMain(func() { a.appendCallMessage(ChatUser, text) })
		},
		OnError: func(err error) {
			a.onMain(func() { a.CallNote = err.Error() })
		},
	}

	// 识别器引用、设备与语言在主线程取快照再交给后台监听协程，避免与设置页竞争。
	lis := appListener{
		rec:    a.Voice,
		device: a.VoiceDevice,
		locale: a.VoiceLocale,
	}
	call := NewCall(opts, lis, a.runCallTalk, nil)
	var sp *speaker.Speaker
	if hasSpeaker {
		// 播报器要用通话自己的回调建：它回报的「播到第几句」正是打断续播的
		// 依据。没有语音合成的平台不构造播报器，保持只听不说。
		spOpts := call.SpeakerOptions()
		spOpts.Voice = a.VoiceCallVoice
		sp = speaker.New(spOpts)
		call.SetSpeaker(sp)
	}

	a.Call = call
	a.CallNote = callNote
	a.voiceNote = ""
	if err := call.Start(); err != nil {
		a.Call = nil
		if sp != nil {
			_ = sp.Close()
		}
		a.CallNote = ""
		a.voiceNote = err.Error()
		logx.Warnf("voice", "call start: %v", logx.SafeError(err))
		return
	}
	a.CallPhase = CallListening
	a.CallPartial = ""
	logx.Noticef("voice", "call opened speaker=%v", hasSpeaker)
}

// StopVoiceCall 挂断通话并释放播报器。
func (a *App) StopVoiceCall() {
	if a.Call == nil {
		return
	}
	a.Call.Stop()
	if sp := a.Call.SpeakerRef(); sp != nil {
		_ = sp.Close()
	}
	a.Call = nil
	a.CallPhase = CallIdle
	a.CallPartial = ""
	a.CallNote = ""
	logx.Noticef("voice", "call closed")
}

// CallActive 报告通话是否开着。
func (a *App) CallActive() bool { return a.Call != nil && a.Call.Active() }

// appendCallMessage 往当前会话追加一条通话消息。角色是用户或助手，来源标
// 成 call，界面据此画一个「语音」小标记；历史构建不跳过它（只有 plugin: 前缀
// 才跳过），所以挂断后可以继续追问。
func (a *App) appendCallMessage(role ChatRole, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if a.Chat == nil {
		a.Chat = NewConversation()
	}
	msg := a.Chat.AddSourced(role, text, ChatDone, "call")
	a.persistMessage(msg)
}

// runCallTalk 是通话的闲聊通道：一个短回合，只带最近几条历史与一句「后台
// 正在做什么」，逐句回调给播报。
//
// 它与工作回合并行：工作回合跑工具时这一条照样能答。工作回合的正文不经过
// 这里，由 SpeakWork 单独排进播报。
func (a *App) runCallTalk(ctx context.Context, text string, emit func(sentence string)) error {
	var turn turnContext
	var ok bool
	a.onMainSync(func() {
		turn, ok = a.callTurn()
	})
	if !ok {
		err := errors.New("没有可用的模型提供商，请先在设置 → 模型里添加。")
		a.onMain(func() { a.CallNote = err.Error() })
		return err
	}
	req := StreamRequest{
		Provider: turn.provider,
		Model:    turn.model,
		Level:    turn.level,
		System:   turn.system,
		History:  a.callHistoryOnMain(text),
		// 闲聊通道不带工具：它要的是快。要干活时模型明确让用户说一句，
		// 那句话会走工作通道。
		Tools:    nil,
		CacheKey: turn.conversationID,
	}
	var reply strings.Builder
	var replyMsg *ChatMessage
	a.onMain(func() {
		replyMsg = a.Chat.AddSourced(ChatAssistant, "", ChatStreaming, "call")
		a.persistMessage(replyMsg)
	})
	err := a.Stream(ctx, req, func(ev StreamEvent) {
		if ev.Kind != StreamText {
			return
		}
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
		// 每个增量都可能补全一句，把「到目前为止」的全文交给通话，它按句
		// 切开只播新增的句子。
		emit(reply.String())
	})
	a.onMain(func() {
		if replyMsg == nil {
			return
		}
		replyMsg.Status = ChatDone
		if strings.TrimSpace(reply.String()) == "" {
			replyMsg.Status = ChatFailed
			replyMsg.Error = "模型没有返回内容"
		}
		a.persistMessage(replyMsg)
	})
	return err
}

// callTurn 捕获闲聊通道的模型与系统提示。它优先用通话专用模型，没配就跟随
// 当前模型；系统提示在正常工作区的提示上加一句通话场景说明。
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
	system := a.systemPromptWith(a.Permission, a.PlanMode, nil, nil) + callPromptSuffix
	return turnContext{
		provider:       provider,
		model:          model,
		level:          a.Level,
		permission:     a.Permission,
		planMode:       a.PlanMode,
		system:         system,
		tools:          nil,
		conversationID: a.Chat.ID,
	}, true
}

// callPromptSuffix 是通话场景的补充说明，接在正常系统提示之后。
const callPromptSuffix = "\n\n## 当前是语音通话\n" +
	"你说的话会被朗读出来。用短句、口语化的说法，不要用列表、表格、代码块或 Markdown 标记；" +
	"不要念文件路径与长串标识符。用户可能在你说话时插话，没说完的话会被打断——被打断不算结束，" +
	"把话压缩到最要紧的部分。需要实际做事（读文件、跑命令、查资料）时明确说明你要做什么，" +
	"工作会由另一条通道进行，用户可以继续和你说话。"

// callHistoryOnMain 构造闲聊通道的请求历史：最近几条，加上这一句用户的话。
func (a *App) callHistoryOnMain(text string) []ChatMessage {
	var history []ChatMessage
	a.onMainSync(func() {
		history = a.RequestHistory(nil)
	})
	// 只留最近的若干条：通话要的是快，全部历史会把首字延迟拖长。
	const keep = 12
	if len(history) > keep {
		history = history[len(history)-keep:]
	}
	// 通话里模型自己的回复与用户的话都已在历史里（Source=call 不跳过），
	// 这一句还没写进去，按用户消息追加。
	history = append(history, ChatMessage{Role: ChatUser, Text: text})
	return history
}

// SpeakWork 把工作回合某一轮的正文按句排进播报。通话没开或设置里关了
// 「朗读后台任务」时是空操作。
//
// u 是这一轮的播报进度对象，由调用方每轮新建：一轮是一个独立的回答段落，
// 进度与打断断点都只在这一轮内部有意义。跨轮复用会让第二轮的较短文本被
// 当成「没有新增」整段跳过。
//
// 它在工作回合的流式回调里被调用（网络 goroutine），因此不碰界面状态；
// 通话的播报器自带队列与锁。
func (a *App) SpeakWork(u *utterance, text string) {
	if a.Call == nil || !a.VoiceCallSpeakWork {
		return
	}
	a.Call.PushSpeech(u, text)
}

// StopAllWork 停掉这次通话里正在跑的后台工作：全部工具调用、全部子代理与
// 当前这一轮对话请求。它不动通话本身——挂断是另一颗按钮，用户可能只想让
// 那些长跑的东西停下、继续聊。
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
