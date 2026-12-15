# internal/plugins

插件的发现、清单校验与**插件进程**。声明式组件（技能、子代理、MCP 服务器）走清单；可执行组件（`main` + `runtime`）由本包的进程层启动，通过换行分隔的 JSON-RPC 2.0 over stdio 交换消息。

## 职责边界

- 读 `plugin.json`、校验清单、把诊断分类成 `ok` / `invalid` / `incompatible`。
- 扫描插件目录，同名先到先得（工作区胜过用户目录）。
- 把清单里的组件路径交给调用方；本包不读 `SKILL.md`、不解析子代理定义、不连接 MCP。
- 起停插件进程、收发 JSON-RPC、把 `tools/list` / `tools/call` 转成 `[]tool.Spec` 与 `tool.Result`。
- 不 import `internal/app`、任何 `internal/ui` 包，也不 import `internal/mcp`。实际依赖只有 `internal/config`（MCP 服务器结构）、`internal/version`（`engines.jagent` 比对）、`internal/tool`（工具类型）、`internal/execenv`（进程组与环境）、`internal/logx`。

`internal/app` 是唯一调用点：声明式部分并进 `App.Skills`、`App.Agents` 与 MCP 服务器列表，进程部分交给 `internal/app/plugin_runtime.go` 的编排；本包不自己做工具名加前缀与注册表登记。UI 侧只有一个测试（`internal/ui/root/dialogs_test.go`）引用本包的展示类型。

## 目录结构

```
~/.jagent/plugins/<name>/            # 用户级
<workspace>/.jagent/plugins/<name>/  # 工作区级（优先级更高）
  plugin.json
  skills/<skill>/SKILL.md
  agents/<agent>.md
  main.js | ./bin/<binary>           # 可选；runtime 为 node 或 exec 时由进程层启动
```

发现顺序由 `Roots(workspace, home)` 给出：工作区在前，用户目录在后。`Discover(workspace, roots, disabled)` 遍历时只认目录，隐藏目录与非目录跳过；同名插件后到者被跳过并记一条 `Verbosef`。`disabled` 是用户停用的插件名集合（nil 表示没有停用），命中的插件照样进结果并带 `Disabled=true`——设置页要能列出它、让用户重新启用，但它的组件与进程都不加载。判断插件是否可用统一走 `Plugin.Usable()`（清单正常且未停用）；`OK(list)` 也按它过滤。

## 清单校验

`ParseManifest(dirName, dir, data)` 返回 `(Manifest, State, []Diagnostic)`。校验规则：

| 字段 | 规则 |
|---|---|
| `name` | 必填，匹配 `^[a-z0-9][a-z0-9._-]{0,63}$`，且必须等于目录名 |
| `version` | 缺省 `0.0.0` |
| `skills` / `agents` / `main` | 必须是插件根内的相对路径；绝对路径与 `..` 越界都判非法，并把该字段清空（保证调用方不会读到目录外） |
| `runtime` | 只接受 `node` / `exec`；`main` 与 `runtime` 必须同时给出 |
| `grants` | 只接受 `sessions.read` / `sessions.write` / `notifications` |
| `hooks` | 只接受 7 个事件名（见「Hook 通道」）；未知事件判非法，重复项去重保留首次顺序 |
| `settings` | 插件声明的自有设置项，类型支持 `string` / `bool` / `int` / `path` / `model`（`model` 空串表示跟随 JAgent 默认模型，非空为 `提供商ID/模型ID`） |
| `settingsUI` | 可选：`title`（缺省插件名）、`icon`（`kit.PluginIcon` 白名单名，缺省 `puzzle`）、`entries`（`settings` / `sidebar` / `topRight` 任意子集，未知项判非法）、`inline`（是否在「设置 → 插件」项内展示可展开设置，未写时按是否有 `settings` 自动决定） |
| `mention` | 可选：控制插件是否允许在输入框中通过 `@` 唤出补全列表并被点名使用（默认关闭）。支持布尔值 `true`/`false` 或对象 `{enabled?, name?, description?, icon?, prompt?}`；被 `@` 点名时自动并入插件自身技能并把 `prompt` 与插件工具名注入系统提示 |
| `engines.jagent` | 只支持 `^x.y.z`（同主版本且不低于）与精确 `x.y.z`；不符时状态是 `incompatible`，组件不加载 |

诊断的 `Field` 是清单里的字段路径（如 `mcpServers.demo.command`），`Problem` 是中文原因。调用方只按 `State` 决定是否使用组件，不使用 `Manifest` 里可能残留的字段。

诊断分两类：默认是错误（阻止加载，`State` 为 `invalid`）；`Warning` 为真的是警告（不阻止加载，`State` 仍可能为 `ok`）。目前唯一产生警告的是顶层未知字段——把 `hooks` 写成 `hook`、`grants` 写成 `grant` 时插件会静默失效，`unknownTopLevelFields` 会指出来并用 `closeFieldName` 提示只差一个编辑距离的已知字段名。新增清单字段时必须同步 `knownTopLevelFields`，否则它会变成一条警告。

清单校验只看**进程行为相关**的字段（`version`/`main`/`runtime`/`grants`/`hooks`/`mcpServers`）来做「要不要重建进程」的判断，精确口径在 `internal/app/plugin_runtime.go` 的 `pluginManifestFingerprint`。

## 组件并入

- `Skills(list)` / `Agents(list)` 返回插件声明且存在于目录里的路径，由调用方追加到自带目录**末尾**，因此同名技能与子代理由工作区、用户目录先到先得，插件最弱。
- `MergeMCP(configured, list)` 返回配置在前、插件在后的合并列表；同名时配置胜出，插件那条被跳过并返回一条诊断。**合并结果不写回 `config.json`**——配置是持久化契约，卸载插件后不该留孤儿条目。
- **本包不做信任判断**。MCP 服务器与代码组件共用同一个信任闸门（`Plugin.HasExecutable()`），过滤在 `internal/app`：`mergedMCPServers`、`PluginServers`、`PluginServerSource` 都走 `trustedPlugins()`，未信任插件的服务器不并入。插件只要写 `mcpServers` 就能让宿主按清单起子进程，把这个当纯声明会绕过整条确认链。
- `ComponentCount` 供 `/plugins` 与设置页统计；`NameForPath` 给某个技能或子代理路径反查所属插件。

## 插件进程

三个文件分工：`transport.go` 只管协议，`proc.go` 管起停与崩溃预算，`tools.go` 把工具通道接上。

| 文件 | 内容 |
|---|---|
| `transport.go` | `Transport`：请求/响应、通知、插件→宿主的请求；待答表按 id 索引；ctx 取消发 `notifications/cancelled` 并立刻返回 |
| `proc.go` | `Process`：`Start`/`Stop`/`Close`、`ProcState`、激活 10 秒与关闭 3 秒时限、5 分钟 3 次崩溃预算 |
| `tools.go` | `Tools`：`List`（`tools/list` → `[]tool.Spec`）、`Call`（`tools/call` → `tool.Result`）、`OnToolsChanged`；`List` 对缺失的 `inputSchema` 补空对象 schema（与 MCP 同规则，否则请求体出现 `"parameters": null`） |
| `toolname.go` | `PluginToolName` / `SplitPluginToolName`：拼出与拆回 `plugin__<插件>__<工具>`，清洗非法字符并压到 64 字符内 |

约定：

- 协议为 JSON-RPC 2.0、换行分隔；`requestHandler` / `notifyHandler` 都可以为 nil，nil 时未知请求回 `-32601`。
- 写一侧加锁；`Close` 不抢写锁，直接关闭写端，让卡住的写入立刻出错。
- 进程组与环境统一用 `internal/execenv`：`ConfigureProcess`、`KillProcessGroup`、`EnvironWithPath`。
- stderr 默认丢弃，`JAGENT_LOG_MCP_STDERR=1` 才写 debug 日志（与 MCP 共用开关，不新造）。
- 进程状态是 `ProcState`（`inactive` / `starting` / `running` / `failed` / `stopped`），与清单层面的 `State` 是两回事，不要混用。
- 崩溃：非 `Stop`/`Close` 期间退出记 `failed`；5 分钟内累计 3 次（含自动重启失败）转 `stopped` 并停止自动重启，`Start` 手动重试可恢复并清空预算。
- 后台读取、stderr、进程回收、监视循环与工具变更回调都有 panic 守卫（`logx.Panicf`），读取循环崩掉时等待中的请求立刻失败。
- 工具名保持插件原名；`plugin__<插件>__` 前缀由 app 层用 `PluginToolName` 拼，本包的 `Tools` 不拼。
- `ProcessOptions` 的 `ActivateTimeout`/`DeactivateTimeout`/`RestartDelay` 只给测试用，生产调用点传零值；`commandLine` 不导出，只有同包测试能设置，因此绕不过 `main`/`runtime` 校验。

## 宿主侧编排在 app

本包只管进程与协议，**不起进程、不做信任判断**。编排在 `internal/app/plugin_runtime.go` 与 `internal/app/plugin_trust.go`：

- 启动顺序：声明式组件 → MCP → 插件进程；`Boot` 末尾与窗口就绪后各调一次 `StartPlugins`（幂等）。
- 只对清单正常、有 `main`+`runtime`、且「插件名@版本」在信任列表里的插件起进程；其余降级为仅声明式组件。
- 工具加 `plugin__` 前缀后整批 `ReplaceSource(SourcePlugin)` 进注册表，总数上限 64，超出按名字排序截断并 warn。
- 插件向宿主的请求经 `Process.OnRequest` 路由到 app；未接线的通道返回中文错误，不返回空结果。
- 关闭：`Shutdown` 里 `StopPlugins` 逐个 `Close`（deactivate 3s → 强杀），不阻塞退出。

## Hook 通道

`hooks.go` 是宿主与插件之间的第四个通道（前三个是生命周期、工具、插件→宿主请求）。插件在清单里声明要拦截的事件，宿主在对应时机发 `hook/run`。

7 个事件名固定为 `SessionStart`、`UserPromptSubmit`、`PreToolUse`、`PermissionRequest`、`PostToolUse`、`PostToolUseFailure`、`Stop`，导出为 `HookEvent` 常量与 `HookEvents` 切片（顺序即展示顺序），判定用 `ValidHookEvent`。

协议：宿主发 `hook/run`，params 为 `{"event":"<事件名>","payload":<原样载荷>,"deadlineMs":<剩余毫秒>}`；插件返回 `{"decision":"allow|ask|deny","text":"...","continue":true|false}`。`HookOutcome` 收敛后只有三个字段：`Decision`（空串与未知值都按 allow）、`Text`（改写文本，PostToolUse 两个事件用）、`Continue`（Stop 要求继续）。

约定：

- `NewHooks(proc)` 与 `NewTools` 一样在 `Start` 之前创建；`Run` 在进程未运行或连接为空时返回中文错误，不 panic。
- 本包只发请求与解析答复。单次 5 秒超时、整链 5 秒总预算（两者取小，防止主线程上的 `Send` 被多插件串行拖死）、串行顺序、`allow < ask < deny` 的收紧规则、Stop 最多 3 次继续全部在 `internal/app/hooks.go`，不要搬进来——那是宿主的策略，不是协议。
- 决策只能是收紧：插件返回比当前更松的值时 app 忽略并 warn。Payload 裁剪到 8KB 与凭据隐藏也在 app 侧，本包不碰载荷内容。

## 授权与通知通道

`sessions/*` 与 `notifications/show` 能不能用，由 `grants.go` 与 `notify.go` 两层共同决定；本包只做判定，不读会话、不弹窗、不调系统通知，真正执行留给 app 层。

授权是两层，顺序不能换：

1. **声明层**：清单 `grants` 里没有这个名字，宿主永远不开放。清单是外部数据，解析时保留了原样，比对前先 `TrimSpace`；不在 `GrantList` 白名单里的自称通道同样按未声明拒绝。声明层不通过时 `Authorize` 返回**拒绝**而不是空结果，插件改清单后必须重新走一遍信任。
2. **批准层**：声明了也要用户同意。运行时批准状态按「插件名 + grant」记在 `Grants` 里，`Set(plugin, grant, false)` 等于撤销，`RevokeAll` 清掉一个插件的全部记录（禁用、卸载、改名时调用）。

`Authorize(m, grant)` 通过返回 nil，否则返回 `*GrantDenial`（`Plugin` / `Grant` / `Declared` 三个字段）。`Code()` 只有两个值：`grant_not_declared`（含未知通道）与 `grant_not_approved`；`Error()` 是中文原因。调用方按码分支，不匹配文案。

通知通道限流（`NotifyLimiter`）按插件各自计数：`NotifyPerMinute` 1 条/分钟、`NotifyPerDay` 20 条/24 小时。窗口是滚动 24 小时而不是自然日，避免零点前后各刷一轮绕开限制。`Allow(plugin, now)` 只在放行时记录时间戳，判定时顺手清掉 24 小时前的记录，表不会无限增长；先判日上限再判分钟上限，让额度用完时的原因更准确。`FormatNotification` 给标题加「`<插件>` · 」前缀，标题为空时用正文第一个非空行兜底，仍为空则退回「通知」。

## app 侧接线

`internal/app/plugin_auth.go` 与 `plugin_channels.go` 把本包的两层判定接到真实通道上：

- **批准持久化**：`settings.json` 的 `plugin_grants` / `plugin_grant_declined`，键为 `插件名@grant`（`config.PluginGrantKey`）。`ReadSettings` 去空串与重复，`LoadSettings` 再按 `GrantList` 白名单清洗，`savePreferences` 写出；`App.pluginGrants` 是延迟构造的运行时 `*plugins.Grants`，首次判定时用批准记录灌入。
- **询问顺序**：未声明 → 直接回 `grant_not_declared`，不弹框；声明未批准且没拒绝过 → 弹一次授权框；批准 → `Set(true)` 并写偏好；拒绝 → `Set(false)`、写拒绝列表并落盘。拒绝记录存在时不再询问，通道保持关闭。超时（20 秒，短于 Transport 的 30 秒应答窗口）或没有窗口按「这次没批准」处理，不写拒绝列表，下次仍会问。
- **拒绝码怎么到插件**：`Process.OnRequest` 的适配层只把 `error.Error()` 写进 JSON-RPC `error.message`，没有 data 字段，因此拒绝码以方括号前缀拼在文案开头，例如 `[grant_not_approved] 插件 demo 的 sessions.read 通道已被你拒绝…`。插件按前缀取值，不匹配后面的中文。
- **审计**：每次批准或撤销写一条 `logx.Noticef`，只有插件名与 grant，不含会话标题、消息正文或通知正文。授权框文案在 `app.PluginGrantMessage` / `PluginGrantTitle`，按 spec 第 9 节写清「grant 只控制宿主通道，不改变插件进程已有的文件与网络权限」。
- **来源标注**：`sessions/send` 写入的消息 `Source = "plugin:<插件名>"`；`internal/ui/chat` 对它按用户气泡渲染，并在气泡上方加一行「来自插件 <名>」。正文以 `[进行中]` / `[完成]` / `[失败]` 开头时改渲染成一行状态卡（图标 + 状态 + 可点链接），不出复制与编辑按钮。`internal/chat/RequestHistory` 按 `plugin:` 来源跳过，插件消息不进模型上下文。
- **两阶段进度**：`sessions/send` 的返回值带 `messageId`；`sessions/update`（同样用 `sessions.write`）按它原地改写正文。`pluginSessionsUpdate` 校验 `Source == "plugin:<插件名>"`，别的插件或用户的消息一律拒绝（码 `not_owner`）。改写必须同时清空 `Parts`（`applyPluginText`）：`ConversationByID` 会用 `Parts` 重建 `Text`，只改 `Text` 会被下次读库覆盖回去。
- **大模型列表 API**：`models/list` 与 `models/get` 提供 JAgent 当前配置的大模型元数据与默认模型（不含任何 API Key 或凭据），插件通过 JSON-RPC 读取，不需要也不能直接解析 `~/.jagent/config.json`。`models/get` 的 `ref` 为空或 `"default"` 时跟随当前默认模型，指定引用不存在时自动回退默认并标 `fallback: true`。
- **`.jat` 打包与安装**：`package.go` 提供 `Pack` / `InspectPackage` / `InstallPackage`，强制 `.jat` 后缀（ZIP 格式，保留 POSIX 可执行权限位，拒绝路径穿越与符号链接，先解包到临时目录校验清单再原子替换）；app 侧在 `internal/app/plugin_package.go` 提供图形安装/打包对话框、窗口拖放 `.jat` 安装、操作系统级 `.jat` 文件关联（`mygo.json` 的 `fileAssociations` + `OnOpenFile` / `OnSecondInstance` 单实例冷热启动队列）、插件目录直放 `.jat` 扫描询问确认框（同意安装后源 `.jat` 移至废纸篓，拒绝后同会话不再重复追问），以及 `/plugins install`、`/plugins pack` 命令，另在 `cmd/jat` 提供独立打包/检视/安装命令行工具。
- **内置插件（`ScopeBuiltin`）**：`builtin.go` 通过 `//go:embed all:builtin` 随应用自带官方内置插件（当前为 `plugin-creator`，包含 `plugin.json`、`main.js` 四个 Node 工具、`skills/create-plugin/SKILL.md` 与 `agents/plugin-builder.md`）。`Boot()` 调 `EnsureBuiltinPlugins` 同步释放到 `~/.jagent/builtin-plugins`（按 SHA-256 戳记增量跳过），`DiscoverWithBuiltin` 按「工作区 > 用户 > 内置」优先级扫描；内置插件支持停用、展开设置与打包导出，不可卸载。

## 测试

`go test ./internal/plugins`。表驱动覆盖清单分类（合法最小、完整、各类非法、版本不兼容）、发现顺序与重名、MCP 合并且配置胜出、组件目录统计、授权两层判定与通知限流。

- 传输层用 `net.Pipe` 内存管道（`newStreamTransport`）测往返、取消、EOF、乱序响应与 panic 守卫，不起进程。
- 进程层用测试二进制自执行做插件：`os.Args[0]` + `-test.run=TestPluginHelperProcess`，用 `JAGENT_PLUGIN_HELPER` 选择 echo / silent / die / flaky / stubborn / hook / hook-echo / hook-silent 模式，包内 `commandLine` 字段注入。hook 模式按 `JAGENT_PLUGIN_HOOK_DECISION` / `_TEXT` / `_CONTINUE` 决定答复，`hook-echo` 把 params 原样放进 `text` 供载荷断言，`hook-silent` 不应答。不走 `node`、不联网。
- 工具名构造与拆分是纯函数，用表驱动测清洗、超长与往返。
- 授权与通知测试全部传显式 `now`（`baseTime`），不 Sleep、不读真实时钟。
- 所有测试 `t.Setenv("HOME", t.TempDir())`，插件目录与日志都落在 `t.TempDir()`。覆盖率门槛 80%（当前 87%+）。
- app 层的端到端链路（起真实 `exec` 子进程、工具注册与调用、hook 应答、宿主通道）在 `internal/app/plugin_e2e_test.go`、`internal/app/hooks_test.go` 与 `internal/app/plugin_auth_test.go`，用 `-test.run=TestAppPluginHelperProcess` 做替身。hook 应答按插件名读 `JAGENT_APP_PLUGIN_HOOK_*_<名字大写>` 环境变量；替身的 `JAGENT_APP_PLUGIN_HELPER` 还支持 `sessions` 与 `notify` 模式，激活后主动发通道请求，结果写进 `JAGENT_APP_PLUGIN_RESULT` 指定的文件；默认模式行为不变。

## app 侧接线的测试

`internal/app/plugin_auth_test.go` 覆盖未声明拒绝、拒绝后不复问、批准后可读写会话、正文 8KB 截断、来源标注、通知限流、弹框文案与持久化往返；`plugin_channels_ui_test.go` 断言 `plugin:` 来源的消息渲染出「来自插件」。授权答复用注入的 `PluginGrantApprover`，通知用注入的 `PluginNotifier`，都不碰真实系统。

插件平台前期的 A–E 阶段都已完成：声明式组件、工具注册表、插件进程、hook 接缝、宿主通道与通道授权。剩余收口（错误码文案、覆盖率、文档统一）见 `docs/specs/plugin-platform/`。本包的 `toolname.go` 供 app 层构造插件工具名，`grants.go` 与 `notify.go` 的判定由 `internal/app/plugin_auth.go` 与 `plugin_channels.go` 调用。
