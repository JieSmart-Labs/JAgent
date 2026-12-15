# 语音支撑包 voice

`internal/voice` 是语音的适配层，只被 `internal/app` 引用。四个子包各管一件互不重叠的事：

- `recorder/`：用外部 ffmpeg 采集麦克风写成 WAV（仅服务一次性离线听写）。
- `sherpa/`：下载、SHA-256 校验并安装外挂 sherpa-onnx 引擎、SenseVoice ASR、Silero VAD 与 Kokoro-82M 多语 TTS 资产。
- `speech/`：语音通话的流式分句清洗、句子级异步并发预合成队列与物理播报进度闭合（含 macOS `say` 降级合成器）。
- `turn/`：声学 VAD + 独立 `segID` 文本 + 语义尾巴的双层判停与打断状态机。

`turn` 不 import 任何 `jagent/internal` 包；`recorder`、`sherpa` 只依赖 `execenv`；`speech` 依赖 `textutil`、`execenv` 与 `logx`。四个包之间不互相 import，编排全在 `internal/app`（`voice.go`、`call_engine.go`、`call_local.go`、`call_wiring.go`、`voice_call_settings.go`）。

## recorder

- ffmpeg 是外部依赖，不随应用分发。查找统一用 `execenv.LookFFmpeg`。
- `Session.Stop` 收尾并交回 WAV；`Session.Discard` 强杀进程组并删文件。

## sherpa

- 引擎与模型装在 `~/.jagent/voice`：包含引擎共享库（含 TTS 与 C API）、SenseVoice ASR、Silero VAD（裸 `.onnx` 文件）与 Kokoro-82M 多语 TTS。
- `Asset.Archive` 区分 `.tar.bz2` 压缩包与裸 `.onnx` 文件；每个目录落盘 `.manifest-sha256` 校验标记，升级引擎包（如 Windows 从旧 `-no-tts` 升级）自动覆盖。
- 每个平台资产必须固定 64 位小写 SHA-256，`TestManifest` 强制校验。

## speech

- 通过 `Synthesizer` 与 `AudioSink` 窄接口与 `sherpac` / `voiceio` 解耦，全路径可在无硬件环境下做 `-race` 测试。
- `PushUtterance` 只将 `textutil.SplitStreaming` 的完整句经 `CleanForSpeech` 清洗后入队；流结束后由 `FinishUtterance` 冲出尾巴。
- 每段 `Utterance` 具备 `Active` / `Paused` / `Muted` 三态；`Interrupt()` 瞬间暂停旧回答入队防漏播，`Resume()` 从精确全局断点续播，`DiscardPaused()` 永久静音。
- 空闲判定严格依赖锁内按 `generation` 归零的 `queuedSentences == finishedSentences` 单调计数，杜绝在途合成误判空闲与提前退出播报态。
- `SaySynthesizer` 为 macOS 降级合成器，解析 RIFF/WAVE `data` 块输出 PCM 喂入统一 `AudioSink`。

## turn

- 按独立 `segID` 隔离识别段，不使用累积全文 `TrimPrefix`，彻底消除长识别回改漂移。
- 播报中确认抢话时原子转正为听写段并开启 1.5s 假打断观察窗；用户在窗内继续说话立即发 `EventCancelResume`。
- `aecActive == false` 时自动启用严格抢话门槛（时长与字数双达标），防外放回声误打断。
- `EndOfTurnScorer` 预留本地 ONNX Smart Turn 替换插槽，默认实现为 `RuleTailScorer`。

## 测试

- 涉及 `os.UserHomeDir` 的路径在测试里必须用 `t.Setenv("HOME", t.TempDir())` 隔离。
- 下载与校验测试使用 `httptest`，不访问外网。
