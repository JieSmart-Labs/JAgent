// Package sherpac 是 JAgent 的常驻本地语音推理原生模块（Rust-only MyGo Native
// Module，macOS / Windows / Linux 全平台共用一套 Rust 实现，Go 侧保持 CGO_ENABLED=0）。
//
// 它不在编译期链接 sherpa-onnx 或 onnxruntime，而是在运行时按路径动态加载已校验
// 安装在 ~/.jagent/voice/engine/<ver>/lib/ 的 libsherpa-onnx-c-api，加载时强校验
// SherpaOnnxGetVersionStr 防止 ABI 错位；常驻内存复用 Silero VAD、SenseVoice ASR
// 与 Kokoro-82M TTS 实例，消除子进程冷启动与临时 WAV 文件开销。
package sherpac

import (
	"context"
	"io"
	"iter"

	"github.com/egoist/mygo/native"
)

// ErrVersionMismatch 表示已安装的 libsherpa-onnx-c-api 版本与当前 FFI 结构体布局不匹配。
var ErrVersionMismatch = native.NewError("version_mismatch")

// ErrLoadFailed 表示动态库加载或符号解析失败。
var ErrLoadFailed = native.NewError("load_failed")

// ErrModelFailed 表示 ONNX 模型创建或推理失败。
var ErrModelFailed = native.NewError("model_failed")

// RuntimeConfig 指向已安装的 libsherpa-onnx-c-api 动态库及其期望版本。
type RuntimeConfig struct {
	// LibPath 是 libsherpa-onnx-c-api.{dylib,dll,so} 的绝对路径。
	LibPath string
	// ExpectedVer 是期望的版本前缀（如 "2.0.4"），不匹配则拒绝加载。
	ExpectedVer string
	// Threads 是默认推理线程数，<=0 时按 CPU 核数折半取至少 1。
	Threads int
}

// VADConfig 描述 Silero VAD 参数。
type VADConfig struct {
	ModelPath     string
	Threshold     float32
	MinSilenceSec float32
	MinSpeechSec  float32
	WindowSize    int
	SampleRate    int
}

// ASRConfig 描述常驻 SenseVoice 离线识别参数。
type ASRConfig struct {
	ModelPath  string
	TokensPath string
	Language   string
	UseITN     bool
}

// TTSConfig 描述常驻 Kokoro-82M 离线 TTS 参数（v2.0+ 不再使用已废弃的 espeak-ng data_dir）。
type TTSConfig struct {
	ModelPath       string
	VoicesPath      string
	TokensPath      string
	Lexicon         string
	RuleFsts        string
	Lang            string
	LengthScale     float32
	MaxNumSentences int
	SilenceScale    float32
}

// Loader 负责按需加载动态库并构造常驻引擎。
//
//mygo:native
type Loader interface {
	// Load 动态加载 libsherpa-onnx-c-api 并校验版本。
	Load(cfg RuntimeConfig) (Engine, error)
}

// Engine 持有已加载的动态库句柄，并可按需构造 VAD / ASR / TTS 实例。
// 关闭 Engine 会释放底层动态库句柄（Windows 下卸载语音包前必须先关闭）。
type Engine interface {
	io.Closer
	Version() string
	NewVAD(cfg VADConfig) (VAD, error)
	NewASR(cfg ASRConfig) (ASR, error)
	NewTTS(cfg TTSConfig) (TTS, error)
}

// VAD 是常驻 Silero 语音活动检测器。
type VAD interface {
	io.Closer
	// Feed 送入 16kHz mono int16 小端 PCM 帧，返回当前是否处于人声活跃态。
	// 当人声段结束（active 由 true 转 false）时内部自动 Clear 完成队列，防止内存累积。
	Feed(pcm16 []byte) (bool, error)
	// Reset 清空内部状态与完成队列。
	Reset() error
}

// ASR 是常驻 SenseVoice 识别器。
type ASR interface {
	io.Closer
	// Decode 对一段 16kHz mono int16 小端 PCM 做一次常驻内存解码。
	Decode(ctx context.Context, pcm16 []byte) (string, error)
}

// TTS 是常驻 Kokoro-82M 合成器。
type TTS interface {
	io.Closer
	SampleRate() int
	NumSpeakers() int
	// Synthesize 调用 SherpaOnnxOfflineTtsGenerateWithConfig 合成文本并按批流式产出
	// 小端 16-bit 单声道 PCM 字节切片。迭代中途 break 或 ctx 取消时，C 回调返回 0
	// 中止后续批次，且原生侧保证安全释放生成音频句柄与防跨界 panic。
	Synthesize(ctx context.Context, text string, speakerID int, speed float32) iter.Seq2[[]byte, error]
}
