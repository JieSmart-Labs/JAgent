// Package voiceio 是 JAgent 的统一全双工音频原生模块：在同一个音频引擎内
// 同步完成麦克风采集、扬声器播放与声学回声消除（AEC），供语音通话使用。
//
// macOS 由 Swift 基于单一 AVAudioEngine（VoiceProcessingIO + AVAudioPlayerNode）
// 实现硬件级 AEC；Windows 与 Linux 由 Rust 基于 cpal + 纯 Rust WebRTC AEC3
// 实现软件级 AEC。高频采集经 ReadCapture(*native.Buffer) 在独立 Go 协程同步
// 零拷贝拉取，不经过 UI 主线程通知队列，也不每帧创建新 OS 线程。
package voiceio

import (
	"context"
	"io"

	"github.com/egoist/mygo/native"
)

// ErrNotStandalone 表示进程不是独立 .app（如在 macOS 终端直接运行），系统会因
// 责任方缺少麦克风用途说明而终止进程。
var ErrNotStandalone = native.NewError("not_standalone")

// ErrPermission 表示麦克风权限被用户拒绝。
var ErrPermission = native.NewError("permission")

// ErrNoDevice 表示找不到可用的音频输入或输出设备。
var ErrNoDevice = native.NewError("no_device")

// ErrClosed 表示音频会话已关闭，用于唤醒阻塞中的 ReadCapture。
var ErrClosed = native.NewError("closed")

// StreamOptions 控制一条音频会话的工作模式。
type StreamOptions struct {
	// InputDeviceID 为空时使用系统默认输入设备。
	InputDeviceID string
	// EnableCapture 控制是否打开麦克风采集。本地全双工模式为 true；
	// system 降级模式（由 internal/asr 独占录音）必须为 false，避免双 VPIO 冲突。
	EnableCapture bool
	// EnablePlayback 控制是否打开扬声器播放。
	EnablePlayback bool
	// CaptureRate 是采集输出采样率，默认 16000（对齐 Silero VAD 与 SenseVoice）。
	CaptureRate int
	// FrameSamples 是单次 ReadCapture 期望读取的样本数，默认 512（16kHz 下 32ms）。
	FrameSamples int
	// EnableAEC 请求启用硬件或软件回声消除（仅在采集与播放同时开启时生效）。
	EnableAEC bool
}

// Capabilities 报告音频会话打开后的真实硬件状态。
type Capabilities struct {
	// AECActive 表示回声消除是否真正生效。
	AECActive bool
	// SampleRate 是采集侧实际输出的采样率（固定 16000）。
	SampleRate int
	// DegradeNote 在 AEC 降级关闭时给出面向用户/日志的简短原因，正常为空。
	DegradeNote string
}

// PlaybackEvent 汇报扬声器真实物理播放进度（每句仅触发 started 与 finished，频次极低）。
type PlaybackEvent struct {
	// Generation 是所属播放代数，每次 FlushPlayback 递增，调用方据此过滤过期事件。
	Generation uint64
	// UtteranceID 是所属回答标识。
	UtteranceID uint64
	// SentenceIdx 是该句在回答内的全局下标（0..N-1）。
	SentenceIdx int
	// Kind 为 "started"、"finished" 或 "flushed"。
	Kind string
}

// Engine 负责打开全双工或纯播放音频会话。
//
//mygo:native
type Engine interface {
	// Open 异步打开音频会话（macOS 上含主线程麦克风授权，支持 ctx 取消，绝不阻塞 UI 线程）。
	Open(ctx context.Context, opts StreamOptions, onPlayback func(ev PlaybackEvent)) (Session, error)
}

// Session 是一条已打开的音频会话。
type Session interface {
	io.Closer
	// Capabilities 返回当前会话的真实硬件能力与降级状态。
	Capabilities() Capabilities
	// ReadCapture 阻塞等待并零拷贝写入一帧经过 AEC 的 16kHz mono int16 小端 PCM 到 buf，
	// 返回写入字节数。故意不带 ctx：在独立 Go 采集协程线程上同步执行（不经过 UI 主线程、
	// 不每帧起新 OS 线程、KeepAlive 全程保活无 UAF）；Close() 会立刻唤醒并返回 ErrClosed。
	ReadCapture(buf *native.Buffer) (int, error)
	// EnqueuePCM 把一段小端 16-bit 单声道 PCM 排入与采集同源的播放通道，原生侧按需重采样。
	// finalChunk 为 true 表示该句最后一片，真实播完后回报 PlaybackEvent{Kind: "finished"}。
	EnqueuePCM(generation, utteranceID uint64, sentenceIdx, sampleRate int, pcm16 []byte, finalChunk bool) error
	// FlushPlayback 立即切断正在播放的音频并清空待播队列（<20ms），返回新的 generation。
	FlushPlayback() (uint64, error)
}
