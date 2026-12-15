# app 包：后台任务与跨帧状态

`internal/app` 持有全部业务状态与后台任务。这里只登记根 `AGENTS.md` 没有展开的机制。

## 后台任务登记表

新增后台任务必须同时补：取消字段、取消点、退出收尾，并登记到本表。

| 任务 | 作用域 | 取消字段 | 取消点 |
|---|---|---|---|
| 对话回合 | 会话 + 回合 | `StreamCancel`、`ChatEpoch` | 停止、切会话、退出 |
| 下一条消息预测 | 会话 + 回合 | `suggestionCancel`、`suggestionSeq`、`suggestionEpoch` | `clearSuggestion`（切会话、新回合、退出） |
| 系统语音识别 | 当前草稿 | `voiceCancel`、`voiceSeq` | `stopVoice`（停止）、`discardVoice`（新建对话、切会话）、`Shutdown` |
| 语音通话 | 会话 + 通话 | `callStartCancel`、`Call.Stop`、`callRes.Close`（含 `voiceio`/`sherpac`/`speech.Queue`） | `StopVoiceCall`（挂断）、切会话、`RemoveSherpa`、`Shutdown` |
| sherpa 下载安装 | 应用全局 | `sherpaCancel`、`callBundleCancel` | `CancelSherpaInstall`、`CancelCallBundleInstall`、`Shutdown` |
| 子代理 | 会话 | `stopAllSubagents` | 退出（`closeChat`） |
| 文件树监听 | 工作区 | `stopExplorerWatch` | 换工作区、退出 |
| 插件工具表采集 | 应用全局 | `pluginToolsGen`（代数） | 无显式取消：每次刷新自增代数，旧结果回主线程时发现代数已变就丢弃；采集本身按 5 秒超时放弃 |
| 消息通道轮询 | 应用全局 | `IM.Close()` | `CloseIM`（重载、`Shutdown`） |
| 消息通道回合 | 通道 + 聊天 | `imTurnCancels[会话]` | `cancelIMTurns`（`Shutdown`） |

## 规则

- 结果写回前先校验来源：`ChatEpoch`、`suggestionSeq`、`voiceSeq`、`pluginToolsGen` 任一不匹配就丢弃。序号在发起任务时取，切会话或丢弃时自增。
- 插件工具表采集（`refreshPluginTools`）把 `tools/list` 的等待放到后台协程：它会阻塞在子进程应答上，放主线程会让界面冻结。采集前在主线程取一份 `PluginProcs` 快照，结果经 `onMain` 回主线程由 `applyPluginTools` 写注册表（注册表只在主线程改）。
- 每个后台入口都要 `defer a.Guard(...)`。
- `Shutdown` 是唯一退出收尾点：新增取消字段必须在这里逐项调用，不能只在某个 UI 动作里取消。取消后旧结果不得再写会话、草稿或提示，只允许清理任务自身的状态字段。
- 语音识别结果只属于发起它的草稿：换草稿（新建对话、切会话）必须 `discardVoice`，不能把文字插入新草稿。

## 每帧缓存

- 视图每帧会调用的会话级扫描（如 `CurrentActivity`）必须用签名缓存，签名只读视图线程状态；不要在每帧解析工具参数或差异。
- 缓存键变化要覆盖：会话指针、工作区、消息与片段数量、工具状态与参数长度、子代理数量与状态。

