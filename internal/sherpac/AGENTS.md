# 原生模块 sherpac

`sherpac` 是 Rust-only 的 MyGo native module（仅有 `rust/`，macOS / Windows / Linux 全平台共用一套 Rust 实现，Go 侧保持 `CGO_ENABLED=0`）。

## 契约与生成

- `sherpac.go` 是 Go 契约，`//mygo:native` 标记入口。
- 以下文件由 `go tool mygo native check internal/sherpac` 生成，**不要手改**：
  - `sherpac_native.go`
  - `rust/src/mygo.rs`
- 手写文件：`rust/Cargo.toml`、`rust/src/ffi.rs`、`rust/src/lib.rs`。

## 安全与 ABI 约束

- 编译期不静态链接 `sherpa-onnx` 或 `onnxruntime`，运行时用 `libloading` 加载 `~/.jagent/voice/engine/<Version>/lib/libsherpa-onnx-c-api.*`（Windows 使用 `LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_DEFAULT_DIRS` 确保解析同目录 `onnxruntime.dll`）。
- `Load()` 强校验 `SherpaOnnxGetVersionStr()` 必须匹配 `ExpectedVer`；升级 `internal/voice/sherpa.Version` 时必须对照新版 `c-api.h` 复核 `rust/src/ffi.rs` 的全部 `#[repr(C)]` 结构体。
- `TTS.Synthesize` 经 `iter.Seq2` + `sync_channel` + `std::panic::catch_unwind` 衔接 C 回调，绝不在 `extern "C"` 内调用 Go 回调；每次 `SherpaOnnxOfflineTtsGenerateWithConfig` 结束必须调用 `SherpaOnnxDestroyOfflineTtsGeneratedAudio`。
- 所有 C 句柄均以 `Arc<Mutex<Option<RawPtr>>>` 保护，推理全程持锁、`Close()` 持锁销毁，杜绝并发 UAF。
- `VAD.Feed` 在人声段由活跃转静音时自动调 `SherpaOnnxVoiceActivityDetectorClear`，防止完成队列持续积压内存。

## 检查命令

```sh
go tool mygo native check internal/sherpac
CGO_ENABLED=0 go test -race ./internal/sherpac
```
