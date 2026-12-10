# 原生模块 asr

`asr` 是 MyGo 的 native module：Go 接口由 Swift / Rust 实现，负责系统语音识别。
改之前先读 `.agents/skills/mygo/references/native-modules.md`。

## 契约与生成

- `asr.go` 是契约：声明接口、类型与错误（`native.NewError`），`//mygo:native` 标记入口。要改行为先改这里。
- 以下文件由工具生成，**不要手改**：
  - `asr_native.go`
  - `swift/Sources/Asr/Asr.mygo.swift`
  - `rust/src/mygo.rs`
- 手写文件：`swift/Sources/Asr/Asr.swift`、`swift/Package.swift`、`swift/Info.plist`、`rust/src/lib.rs`、`rust/src/winrt.rs`、`rust/Cargo.toml`。
- 改接口后跑 `go tool mygo dev` 或 `native check` 会重新生成；生成文件里带 `DO NOT EDIT` 头。

## 命令

在仓库根目录执行，必须显式带模块目录：

```sh
go tool mygo native check internal/asr
go tool mygo native call internal/asr Recognizer.Status '{"locale":"zh-CN"}'
```

裸跑 `go tool mygo native check`（不带目录）会在根包找模块，报
`package main has no entry point`，这是目录参数缺失，不是模块坏了。

## 平台矩阵

- macOS：Swift + Apple Speech（`swift/Package.swift` 只声明 macOS 13）。
- Windows：Rust + WinRT `SpeechRecognizer`（`rust/src/lib.rs` 的 `#[cfg(windows)]`）。
- iOS / Android / Linux：没有实现，`NewRecognizer` 返回 `errors.ErrUnsupported`；`Package.swift` 没有 `.iOS`，仓库里也没有 kotlin/zig 实现。
- Windows 的 Rust 改动无法在 macOS 上编译或验证：必须在 Windows 上跑 `native check` 或真机，macOS 只能验证 Go 契约层。

## 权限

- 用途说明串写在本模块的 `swift/Info.plist`；`go tool mygo dev/build` 打包时会合并进 app。
- `mygo.json` 的 `macos.infoPlist` 只用于覆盖或改写措辞；新增权限先改模块 `Info.plist`，不要在 app 层重复声明。
- 录音必须在独立 `.app` 里跑：终端或 `go run` 启动会被 macOS 当成本进程缺用途说明而终止，Go 侧报 `ErrNotStandalone`。

## 联网识别

- `Status.Remote` 是唯一可信来源：`supportsOnDeviceRecognition` 为假时为真。
- 调用方负责在用户选中该语言时征得同意；不要在设置页常驻“会联网”“会上传”之类的提示。
- 不可解析文案来判断是否需要联网。

## 冒烟与产物

- `cmd/asrsmoke` 是不开窗口的冒烟入口；它验证识别链路，不替代真机验收。
- `swift/.build/`、`rust/target/` 由各目录自己的 `.gitignore` 忽略，不要手加或手删。
