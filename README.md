# JAgent

MyGo 原生 UI 桌面应用，毛玻璃风格的 Agent 工作区：系统视窗按钮融入左侧玻璃导航栏，背景是粉/青/紫三团焦点互相渗透的弥散渐变，界面按屏幕分辨率自动缩放（8 档，含手动滑杆）。输入卡上可调模型与推理强度、权限模式，并支持附件与拖放、语音输入、上下文用量、计划模式、Markdown 实时格式化，以及 `/`、`$`/`¥`、`@` 补全；设置弹框分选项与内容两栏，可切换亮暗外观，可配置 OpenAI Chat、OpenAI Responses 与 Claude Messages 提供商，拉取模型列表并逐个测试。对话页把用户消息画成玫瑰气泡、模型回复以 Markdown 流式铺开，思考单独折叠，会话存进本地 SQLite。模型可以调用文件、搜索、命令、网页与 MCP 工具，工作区内直接读写、越界与联网按权限三档审批；支持 `~/.jagent`/`~/.agents` 与项目 `.agents/skills` 的技能、`AGENTS.md` 项目说明，以及可执行的斜杠命令。语音支持边说边转写，也能进入全双工语音通话：持续听、自动判停、念出回复与后台进度。消息通道可把 Telegram、微信、飞书、QQ 接成对话入口。侧栏顶部在「聊天 / 项目」选项卡之间切换：聊天列出不归属项目的会话，项目列出项目文件夹及其会话；项目行可新建会话、右键删除项目，会话行在任务进行中显示转圈，悬停可归档，右键可重命名、创建分支或删除，归档会话与技能列表都在设置里。输入卡上方按待办、文件变更、活跃工作排三颗状态胶囊。界面还包括可开多个标签的右侧栏：文件标签是左树右内容，点文件即可只读查看高亮源码、图片与 Markdown 预览，路径栏右端按系统默认应用画图标、点开可选应用或其他方式打开，终端标签各自一个独立 shell，右上角可开关右侧栏与终端。图标采用 Kubai line 线稿，悬停时按原版 `fx` 逐帧播放。

## 环境

- Go 1.27+
- macOS 13+ / Windows 10+ / Linux（GTK 3）
- 原生 UI：不需要 Bun、Node、WebView

## 外观与缩放

- 设计尺寸 1360×780 定在 1080P 上；更宽的屏按逻辑宽度等比放大整窗（`c.SetZoom`），布局数值一律不变。
- 自动档位：逻辑宽 1920 取 1.00，2560 取 1.35，3840 取 2.00，5K 封顶 2.50；也可在 设置 → 外观 →「界面缩放」用滑杆手动选 100%–250%。
- 底色是弥散渐变：实色铺底加三团大半径焦点互相渗透（亮色粉/青/紫，暗色深玫/暗紫/深青），没有轴向与色带。
- 亮暗主题与选中态统一走品牌玫瑰强调色；选中项是带内外高光的磨砂胶囊，悬停是无描边无高光的浅灰薄膜。
- 可点行带无障碍语义；动效自动尊重系统「减少动态」。

## 命令

| 操作 | 命令 |
|---|---|
| 开发（热重启） | `go tool mygo dev` |
| 完整检查 | `test -z "$(gofmt -l .)" && go tool mygo vet . && CGO_ENABLED=0 go test ./...` |
| 测试 | `CGO_ENABLED=0 go test ./...` |
| 视觉截图 | `CGO_ENABLED=0 go test -tags visual -run TestVisual ./internal/app/` |
| 打包 | `go tool mygo build` |

`go tool mygo vet .` 内部执行 `go vet ./...` 并对所有包做原生 UI 生命周期检查，所以分包后仍然覆盖 `internal/`。

产物：`.mygo/`（开发）、`build/`（打包），均已在 `.gitignore`。

## 结构

根目录只有 `main.go`。应用状态与逻辑在 `internal/app`，界面按功能拆成 `internal/ui/` 下的包，依赖单向向下（`main → root → ui/* → app → 领域包`）。

| 路径 | 内容 |
|---|---|
| `main.go` | 启动入口，调用 `root.Run()` |
| `internal/app` | `App` 状态、agent 循环、工具、命令、MCP 编排、会话持久化、配置 |
| `internal/asr` | 原生语音识别模块：Apple Speech / WinRT 的 Go 契约与平台实现 |
| `internal/voice` | 语音支撑包：ffmpeg 录音、sherpa-onnx 的下载安装与运行、判停与播报 |
| `internal/im` | 消息通道：统一类型与适配器接口、Telegram/微信/飞书/QQ 适配器、通道运行时与游标 |
| `internal/ui/kit` | 字号/圆角 token、主题、毛玻璃、图标与逐帧动效、场景、通用控件 |
| `internal/ui/chat` | 对话列表、消息气泡、思考折叠、工具卡片 |
| `internal/ui/composer` | 输入卡、补全、附件、语音按钮、上下文环、弹出菜单、强度滑杆 |
| `internal/ui/call` | 语音通话浮层：说话环、状态行、识别中文字、后台任务列表、挂断 |
| `internal/ui/settings` | 两栏设置弹框：外观、工作区、技能、插件、模型、语音、MCP、通话、消息通道、归档 |
| `internal/ui/sidebar` | 左侧导航栏：聊天/项目选项卡、会话与项目列表、重命名/删除对话框 |
| `internal/ui/subagent` | 子代理会话页（只读过程，无输入卡） |
| `internal/ui/explorer` | 右侧文件树：懒加载、实时监听、换根、点文件打开查看、右键文件操作 |
| `internal/ui/terminal` | 终端面板（底部与右栏共用） |
| `internal/ui/rail` | 右侧导轨：多标签栏、文件左树右内容、视图选择页 |
| `internal/ui/root` | 根布局、玻璃洞、拖动带、顶栏、弹层组合与 `Run()` |
| `internal/chat` | 会话、消息、片段、工具调用、用量模型 |
| `internal/agents` | 子代理定义发现：内置 explore/general 与项目、用户目录的 `*.md` |
| `internal/appearance` | 亮暗外观枚举 |
| `internal/config` | 提供商/MCP/偏好配置的读写 |
| `internal/store` | SQLite 会话库 |
| `internal/llm` | 三协议流式、SSE、历史编码、模型列表与测试 |
| `internal/mcp` | MCP 管理器、stdio 与 Streamable HTTP 传输 |
| `internal/plugins` | 插件发现与清单校验、子进程协议（JSON-RPC over stdio）、工具与 hook 通道、授权与通知判定 |
| `internal/skills` | 技能与 AGENTS.md 的发现和解析 |
| `internal/tools` | 文件、命令与网页执行器 |
| `internal/tool` | 工具类型、风险分类与审批策略 |
| `internal/prompt` | 系统提示构建 |
| `internal/logx` | 1-10 分级日志、脱敏与轮转 |
| `internal/sse` / `textutil` / `execenv` / `version` | SSE 解析、截断、进程环境、版本号 |
| `internal/app/*_test.go` | 视图/集成测试（外部测试包，经 `root.View` 渲染完整界面） |

分包边界：视图是普通函数 `func View(a *app.App, c *ui.Context)`——Go 不允许跨包定义方法，所以 `App` 的状态与逻辑集中在 `internal/app`；跨域动作走 `App` 的导出方法，通用件放 `kit`，`root` 是唯一组合全部功能包的地方。逻辑包不 import `ui`，`app` 也不 import 任何 `ui` 包。
## 对话

- 用户消息是右侧玫瑰色气泡，气泡下常驻「复制」「编辑」；模型回复不用气泡，以 Markdown 直接铺在页面上。
- 回复流式显示：OpenAI Chat、OpenAI Responses 与 Claude Messages 三套 SSE 协议；停止按钮会取消在途请求。
- 工作过程按段折叠：正文夹在工具之间时会形成多段摘要行（「已执行 N 个命令，已委派 N 个子代理」），正文始终在卡片之间。
- 思考默认折叠，折叠态滚动显示最新一句推理，点开看全文。
- 输入卡上方有居中状态胶囊，以图标加数字累计本会话的命令、子代理与改动文件；出现后不再消失，切会话才归零。点开可逐项查看，运行中的可单独停止。
- 工具调用以可折叠卡片显示在回复里：动词 + 参数摘要 + 状态，展开看完整参数与结果；需要批准时卡片暂停，给出「允许一次 / 总是允许 / 拒绝」。
- 斜杠命令的本地输出带「命令」小标题，保留在对话里但不进入模型历史。
- 「编辑」把消息放回输入框；再次发送会替换该条并删除它之后的全部问答（包括已生成的回复），按新内容重新请求。
- 会话保存在 `~/.jagent/conversations.db`（SQLite，目录 `0700`、文件 `0600`），表为 `conversations`、`messages` 与 `projects`。启动总是开一条新会话，项目与工作区沿用上次退出时所在的位置（退出时写入 `settings.json`，没有保存位置的老库退回最后一条主会话）；侧栏顶部在「聊天 / 项目」之间切换：聊天下开一条不属于任何项目的会话，项目下在最后一次会话所在的项目里开会话；技能列表移进了设置。消息流式期间每个增量实时落盘，结束时写最终状态。应用退出时仍在流式的回复记为 `stopped`。
- 未配置提供商时仍可进入对话，助手位置会显示「没有可用的模型提供商」；存储打不开时对话在内存里继续，页顶显示存储错误。
- 真实冒烟：`go test -tags live -run TestLiveExchange -v ./internal/app/` 校验流式与落盘；`go test -tags live -run TestLiveToolCall -v ./internal/app/` 让模型真实调用一次 `read_file`，校验工具循环与第二轮请求。两者都读取 `~/.jagent/config.json` 的第一个提供商与模型。终端冒烟：`go test -tags live -run TestTerminalRunsInWorkspace -v ./internal/app/`，需要本机 libghostty-vt。

## 语音

- 输入卡右侧的麦克风按钮：点一下开始、再点一下停止；按住说话时松开即停，短点则锁定为持续录音。
- 系统引擎：macOS 用 Apple Speech，Windows 用 WinRT，在设备上识别；其他平台没有引擎，按钮显示为不可用。
- 部分语言只能联网识别。选中这类语言时应用先弹确认框，同意后音频会发送给 Apple；本机支持的语言不上传。
- 外挂 sherpa-onnx：设置 → 语音切换后需先下载引擎与中文模型，合计约 211MB（macOS arm64），安装后约 392MB，存放在 `~/.jagent/voice`；录音依赖本机安装的 `ffmpeg`。首次下载、重新下载与卸载都会先弹确认框说明体积与来源；下载直连 GitHub Release，也可在 `~/.jagent/settings.json` 的 `voice_mirror` 填镜像前缀中转。
- 转写文字只插入当前草稿；切会话或新建对话会停止录音并丢弃结果。音频与转写文本不写日志。
- macOS 的语音识别与麦克风用途说明在 `internal/asr/swift/Info.plist`；录音必须在打包后的 `.app` 里验证，终端直接运行会被系统终止。

### 语音通话

输入卡加号菜单里的「语音通话」进入全双工通话：持续听、自动判停、说回你，工作回合在后台继续跑并把进度念出来。

- **听**：复用 `internal/asr` 的识别，转写多一个中间结果回调，识别过程中反复给出「到目前为止」的全文；同时打开系统回声消除，避免把自己的播报当成抢话。
- **判**：`internal/voice/turndetector` 两层判断。声学层以中间结果到达为「有人在说」的证据；语义层看句尾（句末标点、完整句式、未完词、已说时长）。默认短窗口 700ms、长窗口 1500ms、单段上限 30s：短窗口到了且看起来说完就收尾，没说完先给一次犹豫再等长窗口。
- **说**：`internal/voice/speaker` 用系统 `say` 合成、`mygo/audio` 播放，播当前句时预合成下一句，句间不留空档。
- **打断**：附和过滤（短于 250ms 且不足 2 字不打断）、假打断恢复（1.5s 内没人声把播报从断点接回）、按已播句数截断续播。打断只停播报，不取消回合。
- **双通道**：说的话走一条不带工具的短回合（只带最近 12 条历史，延迟优先），工作通道仍是原来的完整回合，正文增量排进同一个播报器；后台结论到达时若正在说话，等一句间隙再念。
- **并行与收尾**：上一轮还在跑时你说下一句照样开新一轮；挂断取消全部在途回合。用户每段话与模型的语音回复都写进历史（`Source` 为 `call`），挂断后可以继续追问。
- 设置 → 通话：音色、判停灵敏度（400–1500ms）、通话模型、是否朗读后台任务。

## 消息通道

设置 → 消息通道可以把 Telegram、微信、飞书、QQ 接成对话入口：在手机上发消息给机器人，等同在应用里发一条消息。

| 平台 | 接入方式 | 状态 |
|---|---|---|
| Telegram | 填 bot token，长轮询 `getUpdates` | 已实现 |
| 微信 | 扫码登录得 token，`ilink` 长轮询 | 已实现，真机全链路验证 |
| 飞书 | 填 appId/secret 或扫码，长连接 WebSocket | 已实现 |
| QQ | 填 appId/clientSecret，WebSocket 网关 | 已实现 |

- 通道在 `internal/im`，统一成一套适配器接口：长轮询维护游标、错误不泄 token、按 rune 切分超长回复。
- 群聊、图片、语音、文件都按纯文本处理，非文本消息变成「[非文本消息]」占位。
- 每个通道可单独开关，连接状态显示在设置里；扫码得到的 token 会过期，过期后状态变「连接失败」，需重新登录。

## 智能体

### 工具与审批

内置工具：`read_file`、`write_file`、`edit_file`、`list_dir`、`glob`、`grep`、`bash`、`fetch`、`skill`、`task`、`agent`、`todo_write`。工作区是应用启动目录；文件路径可写相对或绝对路径。工具结果统一截断到 32KB，失败作为结果回给模型，让它自行调整。

权限三档真正生效：

| 模式 | 行为 |
|---|---|
| 请求批准 | 工作区内读写直接执行；访问工作区外、执行命令、使用互联网和调用 MCP 时询问 |
| 替我审批 | 工作区内读写、普通命令自动执行；工作区外写入、风险命令（`rm`、`sudo`、`git push` 等）和标记为破坏性的 MCP 工具询问 |
| 完全访问权限 | 工具不受限制地运行 |

计划模式只把只读工具交给模型，执行层也会拦住写入与命令。审批卡片是对话内联的，等待时流暂停；「总是允许」只持续到应用退出，按工具、命令首词、域名或单个 MCP 工具记录。

### 子代理

`task` 把一段独立任务交给子代理，**立即返回**：主回合照常继续或结束，子代理在自己的会话里跑完，结论作为一条「子代理汇报」回到主对话并自动触发新一轮，主模型据此决定下一步。子代理看不到主对话，所以 `prompt` 必须自带全部信息。

两个内置子代理，也可以用定义文件覆盖或新增：

| 名字 | 工具 | 适用 |
|---|---|---|
| `explore` | 只读四件（`read_file`、`list_dir`、`glob`、`grep`） | 搜索、调研、核对实现 |
| `general` | 除 `task` 外的全部内置工具 | 独立的实现与修复 |

定义目录与技能同构，按名称去重、项目优先：`<工作区>/.agents/agents/*.md`、`~/.jagent/agents/*.md`、`~/.agents/agents/*.md`。文件是单个 `.md`，frontmatter 支持 `name`、`description`、`type`（`explore`/`general`）、`tools`（逗号分隔的白名单）、`model`（`provider/model`），正文追加进该子代理的系统提示。

两种启动方式：模型自己调 `task`；或在输入框写 `@explore 找出所有调用点`、`/agent explore 找出所有调用点`。`@` 列表里子代理排在文件前面，输入路径分隔符后只列文件，因此 `@internal/app/x.go` 照旧是文件引用。

主对话里的 `task` 卡片显示子代理名、任务标题、实时步骤与状态；运行中可以「查看过程」或「停止」，重启后回落到持久化结果。子代理需要批准的操作（命令、联网、越界写入）会把按钮直接放在主对话这张卡片上，状态胶囊与卡片同时显示「等待批准」。子代理属于发起它的那条会话：入口是输入卡上方的状态胶囊与主对话里的 `task` 卡片，侧栏不再单列。子代理页是只读的——用户不能直接给子代理发消息；让子代理调整方向由主模型用 `agent` 工具转达（`action=status` 读进度，`action=send` 在下一次请求前进历史）。

子代理默认跟随当前模型；设置 → 模型里可以单独指定，定义文件里的 `model` 优先级更高。同时在跑最多 4 个，单个 15 分钟超时，子代理不能再嵌套子代理。

### MCP

设置 → MCP 管理服务器：`stdio` 填命令、参数（每行一个）与环境变量；`HTTP` 填 URL 与 Headers（`Name: Value` 每行一个）。编辑器底部可从 JSON 识别：粘贴单个服务器对象、`mcpServers` 包装或名称映射，自动判断 `stdio`（`command`/`args`/`env`）与 `http`（`url`/`headers`），多个服务器会追加到列表；输入框的占位提示展示两种最小格式。缺少 `command` 或 `url` 的服务器显示「未配置」，不会发起连接。客户端按 MCP **2025-11-25** 协议工作：JSON-RPC 2.0、`initialize` 版本协商、`Mcp-Session-Id`、后续请求带 `MCP-Protocol-Version`、`tools/list` 分页、`tools/call`、`notifications/tools/list_changed`；stdio 按行收发，HTTP 支持 JSON 与 SSE 响应，并用 GET 流接收服务端消息、断线后带 `Last-Event-ID` 重连。会话过期（404）时自动重新 `initialize` 并重试一次。

工具名暴露为 `mcp__<服务器>__<工具>`；`annotations.readOnlyHint` 决定计划模式是否可见，`destructiveHint` 决定「替我审批」是否询问。MCP 服务器由用户在本机安装并运行，拥有与应用相同的权限。

### 技能与 AGENTS.md

技能从这些目录发现，按名称去重、项目优先：`<工作区>/.agents/skills/*/SKILL.md`、`~/.jagent/skills/*/SKILL.md`、`~/.agents/skills/*/SKILL.md`。用户级同名时 `~/.jagent` 优先于 `~/.agents`。`SKILL.md` 用 `---` frontmatter 的 `name` / `description`（支持 `>-` 折叠块），正文按需加载。

系统提示列出技能名与描述；模型匹配时调用 `skill` 工具加载正文。输入框里的 `$技能名` 是本轮显式点名，正文会直接进系统提示。`AGENTS.md` 加载用户级的 `~/.jagent/AGENTS.md`（没有时用 `~/.agents/AGENTS.md`）与工作区的 `AGENTS.md`，每份截断到 32KB，作为项目说明注入。

工作区默认是应用启动目录；从 Finder 打开打包版时可以到 设置 → 工作区 选择项目目录。切换后工具目录、技能、AGENTS.md、`@` 文件索引与 MCP 的 roots 一起更新，选择会记在 `settings.json`。

### 插件

放一个目录就能给应用加技能、子代理、MCP 服务器、工具与拦截规则，不用改源码。目录放在 `<工作区>/.jagent/plugins/<name>/` 或 `~/.jagent/plugins/<name>/`，同名时工作区版本胜出；`plugin.json` 的 `name` 必须等于目录名。

```json
{
  "name": "demo-hook",
  "version": "1.0.0",
  "skills": "skills",
  "agents": "agents",
  "mcpServers": { "demo": { "command": "npx", "args": ["-y", "demo-mcp"] } },
  "main": "./main.js",
  "runtime": "node",
  "hooks": ["PreToolUse"],
  "grants": ["sessions.read"]
}
```

- **声明式组件**（技能、子代理、MCP 服务器）只读清单，直接并进现有发现流程。插件带来的 MCP 服务器只在内存里连接，**不写进** `~/.jagent/config.json`；与配置同名时配置胜出。
- **可执行组件**（`main` + `runtime`，`node` 或 `exec`）是可选的。首次加载会弹一次信任确认：插件进程以你的账号权限运行，能读写你能读写的任何文件、能访问网络，宿主不做沙箱。拒绝后插件降级为仅声明式组件——技能、子代理、MCP 照常可用，代码不运行。确认态按「插件名@版本」记住，升级版本后重新询问。
- **工具**：插件进程通过 `tools/list` / `tools/call` 提供工具，宿主以 `plugin__<插件>__<工具>` 暴露给模型，总量上限 64。插件工具默认需要审批。
- **hook**：清单 `hooks` 声明要拦截的事件，可选 `SessionStart`、`UserPromptSubmit`、`PreToolUse`、`PermissionRequest`、`PostToolUse`、`PostToolUseFailure`、`Stop`。插件回 `allow` / `ask` / `deny`，宿主只接受收紧（`allow < ask < deny`）；`PostToolUse` 可以改写结果文本，`Stop` 可以要求再跑一轮（最多 3 次）。单次超时 5 秒、整链 5 秒总预算，超时按放行处理，不拖住回合。载荷只放工具名、参数、工作区与会话标识，长文本裁到 8KB，凭据字段先抹掉。
- **宿主通道**：`sessions/list` / `read` / `send` / `update` 与 `notifications/show` 要在 `grants` 里声明，并在首次使用时由你批准。`sessions/send` 返回 `messageId`，`sessions/update` 用它原地改写本插件自己写入的那条消息（只允许改自己的），够做「进行中 → 完成」两阶段进度；`sessions/read` 对当前会话附带上下文占用、轮数、工具数等指标。插件消息不进模型上下文。授权框默认「不允许」；批准写在 `settings.json`，拒绝后通道保持关闭且不再询问。授予会话权限等于允许插件读写你所有会话。

`/plugins` 列出插件、状态与诊断，`/plugins reload` 重扫并重载；设置 → 插件分区是同一份内容的只读视图。插件清单的字段规则、子进程协议与诊断字段见 `internal/plugins/AGENTS.md`。

### 命令

| 命令 | 作用 |
|---|---|
| `/clear` | 开始新对话 |
| `/compact` | 让模型摘要此前对话，后续请求只带摘要与最近消息 |
| `/model [名称]` | 切换模型，无参数打开模型菜单 |
| `/thinking [档位]` | 切换推理强度 |
| `/plan` | 切换计划模式 |
| `/tools` | 列出本轮可用的内置与 MCP 工具 |
| `/mcp` | 查看 MCP 服务器状态与工具数 |
| `/skills` | 查看技能与已加载的 AGENTS.md |
| `/plugins` | 列出插件、状态与诊断；`/plugins reload` 重扫并重载 |
| `/agent` | 列出子代理；`/agent <名字> <任务>` 把任务交给它 |
| `/reload` | 重新扫描技能、AGENTS.md、子代理定义并重连 MCP |
| `/help` | 查看命令与输入提示 |

命令都在本地执行，不发给模型；未知的 `/xxx` 仍按普通消息发送。

## 日志

启动后写入 `PathLogs/jagent.log`（macOS 为 `~/Library/Logs/JAgent/jagent.log`，Linux/Windows 在用户数据目录的 `logs/`），同时输出到 stderr；文件权限 `0600`，单文件 20MB、保留 3 份。

等级为 1-10 的整数，越高越重要：

| 等级 | 内容 |
|---|---|
| 1-2 | 逐帧、逐 token、轮次 pacing |
| 3-4 | 流程细节、计数、截断 |
| 5-6 | 关键业务动作与状态迁移（发送、工具审批、MCP 连接、命令分发） |
| 7-8 | 降级、可恢复异常、重试 |
| 9-10 | 子系统不可用、panic、无法继续启动 |

默认只写 5 级及以上；`JAGENT_LOG_LEVEL=1..10` 可调整阈值。MCP 子进程 stderr 默认不记录，`JAGENT_LOG_MCP_STDERR=1` 才打开。

日志不记录 API Key、Authorization、消息正文、思考内容、文件内容、命令输出或剪贴板内容；URL 会去掉用户信息并对 `key`/`token`/`signature` 等查询参数打码，错误文本会截断并清理控制字符。
## 模型提供商

设置 → 模型 里添加提供商：名称、ID、协议、Base URL（留空用协议默认地址）与 API Key。协议支持 OpenAI Chat Completions、OpenAI Responses 与 Claude Messages。每个模型可填名称、模型 ID、上下文窗口、最大输出与思考强度；「获取模型列表」从提供商的 `/models` 拉取后勾选添加，「测试」发一条最小请求验证连通性。

编辑先落在草稿里，点「保存」才写回配置；返回、切换提供商或关闭设置时如果有未保存的输入，会先问「保存 / 不保存 / 取消」。窗口足够宽时模型分区用双栏（左列提供商、右侧详情），窄窗口回退为逐层进入的单栏。删除提供商、模型、MCP 服务器以及会话、项目与归档会话都会先弹确认框。

配置保存在 `~/.jagent/config.json`，密钥按需求以明文写入，文件权限 `0600`：

```json
{
  "providers": [
    {
      "name": "OpenAI",
      "id": "openai",
      "protocol": "openai-chat",
      "base_url": "https://api.openai.com/v1",
      "api_key": "sk-…",
      "models": [
        {
          "name": "GPT-5.2",
          "id": "gpt-5.2",
          "context": 400000,
          "output": 128000,
          "efforts": ["低", "中", "高", "极高"]
        }
      ]
    }
  ],
  "mcp_servers": [
    {
      "name": "everything",
      "enabled": true,
      "transport": "stdio",
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-everything"]
    },
    {
      "name": "remote",
      "enabled": false,
      "transport": "http",
      "url": "https://example.com/mcp",
      "headers": { "Authorization": "Bearer …" }
    }
  ]
}
```

未配置任何提供商时，输入框仍显示内置示例模型用于预览；发送会在对话里提示先添加提供商和模型。`mcp_servers` 可以手改，也可以在设置 → MCP 里编辑；环境变量与 Headers 同样按明文保存，文件权限 `0600`。

## 第三方

- [mygo-kubai-icons](https://github.com/JieSmart/mygo-kubai-icons) 的 line 模式：本项目全部图标、几何与悬停动效来自该模块，美术资源源自 [Kubai Icons](https://github.com/kubai087/kubai-icons)，均为 MIT 许可，原文见 `licenses/kubai-icons.txt`。
- `.agents/skills/` 下的 MyGo 文档快照来自 [egoist/mygo](https://github.com/egoist/mygo) 的 `docs/`，`refresh.sh` 可重新拉取。

## 文档

功能与用法以上文各章节为准，`README.md` 是唯一的对外文档。架构、设计、开发与规格说明留在维护者的本地工作副本里，不随仓库分发；`AGENTS.md` 与各包的 `internal/*/AGENTS.md` 保留，写明构建命令、目录边界与合并规则。
