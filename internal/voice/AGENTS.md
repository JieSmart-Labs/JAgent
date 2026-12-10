# 语音支撑包 voice

`internal/voice` 是语音输入的适配层，只被 `internal/app` 引用。

- `recorder/`：用外部 ffmpeg 采集麦克风，写成 WAV。
- `sherpa/`：下载、安装并运行外挂的 sherpa-onnx 引擎与模型。

## recorder

- ffmpeg 是外部依赖，不随应用分发。查找统一用 `execenv.LookFFmpeg`：它会补上 GUI 应用缺失的 PATH；调用处不要自己拼安装路径，也不要重复 `exec.LookPath`。
- `Session.Stop` 收尾并交回 WAV，由调用方删除；`Session.Discard` 强杀进程组并删文件。两者语义不能混，停止录音必须走 `Stop`。
- Unix 上 `Stop` 先发 `os.Interrupt` 让 ffmpeg 写完 WAV 头，2 秒超时再杀进程组。
- Windows 没有可用的 `Interrupt`，必然走 2 秒超时强杀，WAV 头可能不完整；这是平台事实，排查时不要按 Unix 的行为推断。

## sherpa

- 引擎与模型装在 `~/.jagent/voice`：下载约 211MB（macOS arm64），安装后约 392MB。
- `Mirror` 只替换下载 URL 的前缀，文件名保持不变；为空时直连 GitHub。
- 录音由父进程的 ffmpeg 完成，`sherpa-onnx-offline` 子进程只接收 WAV 路径做离线识别，不碰麦克风。
- 下载先落临时文件、校验、解压到暂存目录，成功后原子改名；失败或取消必须清掉暂存目录，不留半个安装。
- 每个平台资产必须固定 SHA256；`verify` 在期望值为空时会静默跳过，因此 `TestManifest` 断言全部资产的校验和是 64 位十六进制。升级引擎或模型时，必须先下载新资产实测 SHA256 再改清单。
- 用户主动卸载与“重新下载”都要走确认框（`ConfirmSherpa` / `ConfirmSherpaRedownload`）；不要从设置页直接调用 `RemoveSherpa`。
- `Install` 遇到已安装的步骤会跳过，所以“重新下载”必须先删除再安装；删除前由确认框说明体量与后果。

## 测试

- 涉及 `os.UserHomeDir` 的路径（`Root`、`Inspect`）在测试里用 `t.Setenv("HOME", t.TempDir())` 隔离，不要读写真实 `~/.jagent/voice`。
- 下载与解压测试用 `httptest` 与构造的 tar.bz2，不访问外网。
