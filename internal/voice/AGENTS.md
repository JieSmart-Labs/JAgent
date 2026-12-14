# 语音支撑包 voice

`internal/voice` 是语音的适配层，只被 `internal/app` 引用。四个子包各管一件互不重叠的事：

- `recorder/`：用外部 ffmpeg 采集麦克风，写成 WAV。
- `sherpa/`：下载、安装并运行外挂的 sherpa-onnx 引擎与模型。
- `speaker/`：用系统语音合成把文字读出来，交给 MyGo 的 audio 包播放。
- `turndetector/`：只看识别器的中间结果与时间戳，判断用户这句话说完没有。

`turndetector` 不 import 任何 `jagent/internal` 包，只吃文本与时间；`recorder`、`sherpa` 只依赖 `execenv`；`speaker` 依赖 `execenv` 与 `logx`。四个包之间不互相 import，编排全在 `internal/app`（`voice.go`、`voice_call.go`、`voice_call_wiring.go`）。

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

## speaker

- 合成用系统 `say`（macOS），不需要额外依赖；非 darwin 或找不到 `say` 时返回 `ErrUnsupported` / `ErrNoVoice`。`internal/app/voice_call_wiring.go` 在开通话前先用 `Available()` 判平台，不可用时通话入口直接说明「只能听不能说」；运行中真出错则经 `OnError` 报给调用方，不要静默降级成“没有声音”。
- `Available()` 判断当前平台能否播报；`New` 不检查合成程序是否存在——真正开始播报时才需要，这样没有语音合成工具的机器上通话其他部分仍可用。
- `Speak` 非阻塞、返回批次号，句子排队逐句播；播当前句时预合成下一句，句间不留等待合成的空档。
- 本包不做分句：`Speak` 只收已经切好的句子数组，分句由调用方用 `textutil.SplitSentences` 完成（`internal/app/voice_call.go`）。要改分句规则改 `textutil`，不要在这里接入切分逻辑。
- `Stop` 只停播报并清空队列，不碰生成——打断与“停掉整个请求”是两件事。`Close` 在 `Stop` 之后标记关闭，关闭后 `Speak` 是空操作。
- 批次号与批内序号经 `OnSentence` / `OnDone` 回报；调用方据此定位“这批播到第几句”，截断续播从这里起。
- 播报循环有 panic 守卫（`logx.Panicf`），收尾时必定调一次 `OnDone`。

## turndetector

- 它只吃“识别器中间结果 + 时间戳”，不碰音频、不碰网络；中间结果到达即“有人在说”的证据，比按音量做门限稳，且各平台同一套逻辑。
- 判断分两层：声学层（中间结果到达 / 静音到阈值）与语义韵律层（句末标点、完整句式、未完词、已说时长）。第二层是按文本尾巴的廉价近似，不是训练过的小模型；调参时不要按 LiveKit / Smart Turn 的精度预期。
- 默认 `HoldShort` 700ms、`HoldLong` 1500ms、`MaxUtterance` 30s，用 `DefaultOptions()` 取。`HoldLong` 必须明显大于 `HoldShort`，否则以「和」结尾的句子会被立刻切断。
- 事件只有 `EventNone` / `EventOnset` / `EventHesitating` / `EventEnded` / `EventBargeInterim` / `EventBargeIn` 六种；`EventBargeInterim` 只记一笔不掐播报，`EventBargeIn` 才应当停掉播报。
- 零值 `Detector` 不可用：调用方必须用 `DefaultOptions()` 或显式填 `Options` 再 `New`。

## 测试

- 涉及 `os.UserHomeDir` 的路径（`Root`、`Inspect`）在测试里用 `t.Setenv("HOME", t.TempDir())` 隔离，不要读写真实 `~/.jagent/voice`。
- 下载与解压测试用 `httptest` 与构造的 tar.bz2，不访问外网。
