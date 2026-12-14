// Package asr 用平台的系统语音能力在本机把说话转成文字：录音与识别都在
// 原生侧完成，音频不离开这台机器，也不经过网络。
//
// 接口按「可换引擎」设计：macOS 用 Apple Speech，Windows 用 WinRT 的
// SpeechRecognizer；将来接 whisper.cpp 或 MLX 模型时只换实现，调用方不动。
// 没有实现的平台上 NewRecognizer 返回 errors.ErrUnsupported。
package asr

import (
	"context"

	"github.com/egoist/mygo/native"
)

// ErrPermission 表示麦克风或语音识别权限被拒绝。
var ErrPermission = native.NewError("permission")

// ErrNoDevice 表示找不到可用的输入设备。
var ErrNoDevice = native.NewError("no_device")

// ErrLocale 表示引擎没有这个语言的语音资产，需要用户先安装。
var ErrLocale = native.NewError("locale")

// ErrNoSpeech 表示录音里没有可识别的语音，结果为空是正常情况，调用方据此
// 给出「没有听清」之类的提示。
var ErrNoSpeech = native.NewError("no_speech")

// ErrNotStandalone 表示这个进程不是独立的 app：它被终端或 IDE 之类启动，
// macOS 把隐私权限的责任方算在启动它的应用头上，于是按「缺少用途说明」
// 直接结束进程。macOS 上从命令行运行 app 包里的可执行文件就会这样，
// 换成从访达或 `open` 启动即可。
var ErrNotStandalone = native.NewError("not_standalone")

// Engine 命名正在使用的识别引擎，显示在设置里。
type Engine string

// 各平台的引擎。
const (
	EngineApple Engine = "apple"
	EngineWinRT Engine = "winrt"
)

// EngineName 是引擎的显示名。
func EngineName(e Engine) string {
	switch e {
	case EngineApple:
		return "Apple 语音识别"
	case EngineWinRT:
		return "Windows 语音识别"
	default:
		return "系统语音识别"
	}
}

// Device 是一个可用的录音设备。
type Device struct {
	// ID 是设备在平台里的稳定标识，交给 Options.DeviceID 使用。
	ID string
	// Name 是显示给用户的名称。
	Name string
}

// Options 描述一次识别请求。
type Options struct {
	// DeviceID 为空时使用系统默认输入设备。
	DeviceID string
	// Locale 是 BCP 47 语言标记，如 zh-CN；为空时跟随系统语言。
	Locale string
	// Hints 是给识别器的上下文词，例如项目里的专有名词；可为空。
	Hints []string
	// EchoCancellation 打开系统回声消除。语音通话时开：模型正从扬声器
	// 说话，麦克风会把它的声音也收进来，不开会把自己的播报当成用户在抢话。
	// 作为一次性听写使用时关着，少一层音频处理。
	//
	// 打开失败（设备不支持、子系统不给）不报错也不中断识别，只是没有消除
	// 效果；语音通话在那种情况下让步于打断的时长与字数门槛。
	EchoCancellation bool
}

// Result 是一次识别的结果。
type Result struct {
	// Text 是识别出的文本；没有语音时为空串。
	Text string
	// Locale 是实际使用的语言。
	Locale string
	// Engine 是产出这段文本的引擎。
	Engine Engine
	// DurationMs 是这次录音的长度，毫秒。
	DurationMs int64
}

// Status 描述引擎与语言资产是否就绪，设置页据此给出提示。
type Status struct {
	// Engine 是当前平台的引擎。
	Engine Engine
	// Locale 是检查过的语言。
	Locale string
	// Ready 表示可以直接识别，不需要用户安装语言资产。
	Ready bool
	// Remote 表示这个语言只能联网识别，音频会离开本机。调用方据此在选中
	// 语言时征得同意；sherpa 这种离线引擎始终为假。
	Remote bool
	// Message 是一句给人看的说明，Ready 为假时说明缺什么、去哪里装。
	Message string
}

// Recognizer 用系统能力录音并识别。
//
//mygo:native
type Recognizer interface {
	// Devices 列出可用的录音设备，第一项通常是系统默认输入。
	Devices() ([]Device, error)
	// Status 报告 locale 的语音资产是否就绪。
	Status(ctx context.Context, locale string) (Status, error)
	// Transcribe 开始录音并识别，直到 Stop 被调用、引擎自行结束或到达
	// 最长录音时间。
	//
	// 返回已经识别出的文本；没有语音时 Text 为空、错误为 ErrNoSpeech。
	// ctx 只用于放弃这次调用（例如应用退出），它不是停止录音的方法：
	// 取消 ctx 会丢弃已识别的结果，所以停止请用 Stop。
	//
	// onPartial 在识别过程中反复收到「到目前为止」的全文（不是增量），为
	// nil 时不回调。语音通话靠它判断用户说完没有：只看最终结果的话，判停
	// 无从谈起。引擎不支持中间结果时，onPartial 只在最后被调用一次。
	Transcribe(ctx context.Context, opts Options, onPartial func(text string)) (Result, error)
	// Stop 让正在进行的 Transcribe 结束录音并返回已识别的文本。没有识别
	// 在进行时是空操作。它可以在任何 goroutine 上调用。
	Stop() error
}
