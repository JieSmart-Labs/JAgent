# 原生模块 voiceio

`voiceio` 是 MyGo 的 native module：负责语音通话的统一全双工音频采集、播放与声学回声消除（AEC）。

## 契约与生成

- `voiceio.go` 是 Go 契约，`//mygo:native` 标记入口。
- 以下文件由 `go tool mygo native check internal/voiceio` 生成，**不要手改**：
  - `voiceio_native.go`
  - `swift/Sources/Voiceio/Voiceio.mygo.swift`
  - `rust/src/mygo.rs`
- 手写文件：`swift/Sources/Voiceio/Voiceio.swift`、`swift/Package.swift`、`swift/Info.plist`、`rust/Cargo.toml`、`rust/src/lib.rs`。

## 关键线程与权限约束

- `Engine.Open` 带 `ctx`，必须在后台协程调用，避免 Swift 侧向主线程请求麦克风授权时与 UI 线程死锁。
- `Session.ReadCapture(buf *native.Buffer)` **故意不带 `ctx`**：高频 32ms 音频帧必须在调用方独立 Go 协程同步零拷贝拉取（既不经过 UI 主线程 `notes.queue`，也不在 Rust 侧每帧 `std::thread::spawn`，且 `KeepAlive` 全程保活零 UAF）；由 `Session.Close()` 唤醒返回 `ErrClosed`。
- `mygo.json` 的 `macos.infoPlist` 统一声明 `NSMicrophoneUsageDescription`，仲裁本模块与 `internal/asr` 的 `Info.plist` 同名键。

## 平台矩阵与检查命令

- macOS：Swift + 单一 `AVAudioEngine`（双工模式开 `VoiceProcessingIO` 硬件 AEC；`system` 降级模式用 `EnableCapture=false` 纯播放，不与 `internal/asr` 抢麦克风）。
- Windows / Linux：Rust + `cpal` + 纯 Rust WebRTC `aec3`（10ms 帧对齐 Render/Capture）。
- 检查命令（在仓库/工作树根目录执行）：

```sh
go tool mygo native check internal/voiceio
CGO_ENABLED=0 go test ./internal/voiceio
```
