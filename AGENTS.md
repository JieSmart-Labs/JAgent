# JAgent 项目规则

## 技术栈

- Go 1.27+（`go.mod` 固定 1.27.4），MyGo v0.11.1，原生 UI（`github.com/egoist/mygo/ui`）
- 毛玻璃：`github.com/egoist/mygo/plugins/glass`
- 图标：`github.com/JieSmart/mygo-kubai-icons` 的 line 模式（1.2 描边，见 `kit.IconStroke`）；`kit.AppIcon` 是唯一绘制入口，`kit/icons.go` 用 `IconXxx = line.Xxx()` 一行映射到上游 id，悬停动效由库自己播
- SQLite：MyGo 自带 `plugins/sqlite`（无 cgo）
- 原生模块：`internal/asr`（系统听写）、`internal/voiceio`（统一双工音频与 AEC）、`internal/sherpac`（Rust-only 常驻本地 VAD/ASR/TTS 动态库桥）均为 MyGo native module，细则见各自包级 `AGENTS.md`
- 外挂语音引擎与语音支撑：`internal/voice` 管录音、外挂引擎与模型资产的下载校验、判停与异步流式播报，细则见 `internal/voice/AGENTS.md`
- 插件平台：`internal/plugins` 管插件发现、清单校验、插件子进程与宿主通道，另含插件自有设置、内置插件释放与 `.jat` 打包/安装；细则见 `internal/plugins/AGENTS.md`
- 无 Web 前端：不引入 HTML/JS/Vite/Bun，窗口内容用 `ui.View`

## 目录结构

根目录只有 `main.go`（调用 `root.Run()`）。应用状态与逻辑在 `internal/app`，界面按功能拆成 `internal/ui/` 下的包。依赖单向向下，包之间不得成环。

```
main.go                     启动入口
internal/
  app/      App 状态、agent 循环、工具、命令、MCP 编排、插件编排、持久化、配置
  asr/      原生系统语音识别模块（MyGo native；细则见 asr/AGENTS.md）
  voiceio/  原生统一全双工音频与 AEC 模块（MyGo native；细则见 voiceio/AGENTS.md）
  sherpac/  原生常驻本地语音推理桥（Rust-only MyGo native；细则见 sherpac/AGENTS.md）
  im/       消息通道：统一类型、Telegram/微信/飞书/QQ 适配器、通道运行时（细则见 im/AGENTS.md）
  plugins/  插件平台：清单校验、插件子进程、工具与 hook 通道、授权与通知（细则见 plugins/AGENTS.md）
  voice/    语音支撑包：recorder 用 ffmpeg 录音，sherpa 管外挂引擎与模型资产的下载校验，
            speech 管流式分句清洗与异步并发预合成播报，turn 管声学+语义判停（细则见 voice/AGENTS.md）
  ui/
    kit/        字号/圆角 token、主题、毛玻璃、图标与动效、场景、通用控件
    chat/       对话列表、消息渲染、工具卡
    composer/   输入卡、补全、附件、上下文环、弹出菜单、强度滑杆
    settings/   设置对话框：外观、工作区、技能、插件、模型、语音、MCP、通话、消息通道、归档
    sidebar/    侧栏：聊天/项目选项卡、会话与项目列表、重命名/删除对话框
    subagent/   子代理会话页（只读过程）
    explorer/   右侧文件树
    terminal/   终端面板（底部与右栏共用）
    rail/       右侧导轨与视图选择
    call/       语音通话浮层（只读通话状态）
    root/       根布局、玻璃洞、拖动带、顶栏、弹层组合、Run()
  agents/ appearance/ chat/ config/ store/ llm/ mcp/ skills/ tools/ tool/ prompt/ logx/
  sse/ textutil/ execenv/ version/
```

`tools/vscode-kubai-icons` 是给 `kit/icons.go` 看图标预览的 VS Code 扩展，随仓库维护。`cmd/liquidglass-demo` 是液态玻璃材质演示的正式入口（`go run ./cmd/liquidglass-demo`）：纯 UI 与模拟数据，visual 用例归 `//go:build visual`，默认测试不写文件。旧的 `tools/liquidglass-demo` 已删除——它的参数早已定进 kit token 与 `docs/design.md`，内容被 `cmd/` 这版完全覆盖。`cmd/jat` 是 `.jat` 插件包的命令行工具（`pack` / `inspect` / `install`），与 app 内图形入口共用 `internal/plugins` 的同一套实现。

依赖方向：`main → root`；`root → {app, ui/*}`；`ui/* → {app, ui/kit, logx, textutil}`，`kit → appearance`（不 import `app`），`composer` 另可 import `tools`，`settings` 另可 import `im` 的展示类型，`rail` 可单向 import `explorer`/`terminal`/`subagent`，`subagent` 可 import `chat`，`root` 是唯一 import `call` 的包；`app → 逻辑包`（含 `plugins`、`voiceio`、`sherpac`、`voice/recorder`、`voice/sherpa`、`voice/speech`、`voice/turn`），`app` 不 import 任何 `ui` 包。逻辑包不 import `ui`；`app` 可持有 `ui.Handle`、`ui.ScrollState` 等状态类型。

`asr`、`voiceio`、`sherpac`、`voice/*`、`plugins` 是 app 调用的适配层：非测试代码只允许 `internal/app`（`asr`/`voiceio`/`sherpac` 另允许各自 `cmd/*smoke`，`plugins` 另允许 `cmd/jat`）引用，UI 不得直接 import（`plugins` 只在 `internal/ui/root/dialogs_test.go` 里被测试引用其展示类型）。各自的平台差异、生成文件与命令细则见包级 `AGENTS.md`。

`im` 同理：`internal/app` 用它的 `Manager` 与 `Adapter`，设置页只 import 它的 `Platform`/`Status` 等展示类型，UI 不得直接驱动通道。设置页的「消息通道」分区在 `internal/ui/settings/im.go`，由 `app.ReloadIM` 触发重建。

`ui/call` 是唯一只读的浮层：只读 `App` 的通话状态与 `CurrentActivity()` 汇总，挂断与停止工作都调 `App` 的导出方法。它排在内容列之后、弹层之前。

**视图签名**：视图是普通函数 `func View(a *app.App, c *ui.Context)`（Go 无法跨包定义方法）。跨域动作走 `app.App` 的导出方法，通用控件放 `kit`，`root` 是唯一组合全部功能包的地方。

## 命令

- 开发：`go tool mygo dev`
- 完整检查：`test -z "$(gofmt -l .)" && go tool mygo vet . && CGO_ENABLED=0 go test ./...`
- `go tool mygo vet .` 内部执行 `go vet ./...` 并对所有包做原生 UI 生命周期检查；不要传 `./...` 作为参数（CLI 只接受一个目录）。
- 打包：`go tool mygo build`
- 视觉截图：`CGO_ENABLED=0 go test -tags visual -run TestVisual ./internal/app/`（默认 `go test ./...` 不跑截图）
- 涉及原生模块或语音的改动，先按对应包级 `AGENTS.md` 跑完专项检查，再跑上面的完整检查
- 真实冒烟（消耗额度）：`go test -tags live -run TestLiveExchange -v ./internal/app/`、`TestLiveToolCall`、`TestTerminalRunsInWorkspace`。

## 并行会话与工作树

多个会话可能同时在同一个仓库上干活。会话之间没有主次，只有工作树之分：一个会话一个工作树，一份工作树只归一个会话。合并靠分支，不靠共享目录。

- 开并行会话先建工作树：`git worktree add .worktrees/<会话名> -b <会话名> <基线分支>`。`.worktrees/` 已在 `.gitignore`。基线取合并目标分支的最新提交，不要从另一个会话的分支拉出来。
- 不在别人的工作树里写文件、跑生成器或切分支。跨会话读代码用 `git show <分支>:<路径>`，不要 checkout 对方的分支。
- 不改共享的 git 引用：不 `stash` 别人的改动、不 `reset --hard`、不 `checkout -- .`、不用 `branch -D` / `branch -f` / `update-ref` 动别人的分支。自己的分支怎么折腾都行。
- 动手前先看对方动过什么：`git log --oneline <基线>..<对方分支> -- <路径>`、`git diff <基线> <对方分支> -- <路径>`。两边都要改同一文件时，写前重读磁盘当前内容，只改自己负责的片段，不整段重写。
- 机械性大范围改动单独占一个会话、单独先合：`gofmt -w .`、跨包重命名、`go mod tidy`、重跑生成器。生成文件（`*_native.go` 与 `icons/*_gen.go`）只能由来源工具生成，两个会话同时改必然冲突，必须串行。

## 改动意图档案

每个工作树在 `docs/worktrees/<分支名>.md` 留一份档案（分支名的 `/` 换成 `-`）。**档案只在本地，不入库**：`docs/worktrees/` 已进 `.gitignore`，本地仓库里没有模板文件时按下面的条目写。

- 按改动单元记，不按工具调用记：一个单元 = 一个目标的连续修改。单元关闭时补一条，写清出发点、改了什么、结果、验证四项。
- 计划外顺带产生的改动单列进「额外改动」，当场记，不许攒到收尾。每条必须标「合并时可舍弃：是/否」及舍弃后果。
- 不允许存在档案之外的改动：提交前用 `git diff --stat` 与 `git status` 对一遍档案，漏记的补上。生成文件变化、格式化、依赖文件变动都算额外改动，不许隐式发生。
- 档案不随提交入库，commit 正文也不引用档案路径（对外历史里查不到它）。合并后档案留在本地备查。
- 「与其他工作树的交叠」一栏必须看过别的工作树再填，写「无」就要真的查过。

## 合并

- 合并只往合并目标分支（默认 `master`）做，并且只在检出该分支的那个工作树里做。不要为了合并 checkout 别人的分支。
- 合并动作先经用户同意，与「不自动 commit / push」一致。
- 合并前跑完整检查（`test -z "$(gofmt -l .)" && go tool mygo vet . && CGO_ENABLED=0 go test ./...`），不通过不合。
- 只用快进或普通 `git merge`。禁止 `git merge -s ours`、`-X ours`、`-X theirs`、`git checkout --ours/--theirs` 整侧取用、`git rebase -X`、任何 `--force`：这些会让一边的代码无提示消失，是本规则要防的唯一事故。
- 出现冲突就停：列出冲突文件，读两边本地 `docs/worktrees/*.md` 的「改动单元」与「额外改动」对齐出发点，再决定怎么写。不留 `<<<<<<<` 提交。
- 冲突源于双方的「额外改动」且两边都标了可舍弃时，取合并基线版本（`git show :1:<路径>`）作为第三选择，两边都不要——这不算整侧取用，但仍要在报告里说明取了基线。
- 解冲突的唯一合法做法是读懂两边意图、写出同时满足两者的代码。两边对同一处逻辑给了互斥结论、做不到同时满足时，停下报告「A 要什么、B 要什么、卡在哪」，不要二选一蒙过去。
- 合并后收尾：`git worktree remove .worktrees/<会话名>`、删该会话分支、`git worktree prune`；确认目标工作树 `git status` 干净、`git log` 上每个会话的改动都在，并把本地档案的「状态」改成「已合并（<合并提交>）」。

## 代码约定

- 视图每帧重建；状态放 `internal/app.App`，视图函数不缓存 `ui.Element`、`ui.Context` 或部件。
- 有状态控件用稳定的 `c.Key`；跨帧句柄用 `ui.Handle` 并存为 `App` 字段。
- 慢任务离开 UI 线程，结果经 `Window.Update` 回主线程；跨线程读状态用 `RunOnMain` 做屏障。
- 玻璃读取同窗口内先绘制的内容；绝对定位元素绘制在普通流内容之上，覆盖层（玻璃卡片）必须同样定位，并最后创建。
- `RadialGradient` 光斑设 `Radius = 边长/2`，否则方块边界出现接缝。
- 带 `Code generated ... DO NOT EDIT` 的文件不手改，按来源工具重新生成。
- 后台任务：会话/回合级的请求必须绑定 `ChatEpoch` 或会话 ID，在切会话、新回合与退出时取消；外部下载与子进程必须可取消并在 `Shutdown` 收尾；一次性查询可不绑会话，但退出时不得阻塞。结果一律经 `onMain` 回主线程。任务清单见 `internal/app/AGENTS.md`。
- 配置是持久化契约：`config.Preferences` 里需要区分“未设置”的字段用指针；新增字段必须同时改 `ReadSettings` 默认值、`LoadSettings` 归一化与 `savePreferences` 写出三处；`app` 侧字段用值类型。偏好读写只经 `internal/app/settings.go`。
- 视图测试用 `ui.NewTester`，不启动窗口。
- 不自动 commit / push。

## 设计与文档一致性

`docs/design.md` 是这个应用的视觉契约：尺寸、圆角、字号、材质浓度、动效参数、层级顺序都写在里面。**`docs/` 整个目录只留在本地维护者的工作副本里，不进仓库**（已在 `.gitignore`），对外文档只有 `README.md`；这些规则仍然适用于本地改动。新增组件、新增页面、改任何视觉参数时按下列顺序做，不要凭感觉另起一套。

- 动手前先读两处：`docs/design.md` 里对应章节（侧栏 / 对话 / 输入卡 / 终端 / 设置 / 右上角与右侧栏 / 图层 / 字体 / 图标 / 约束），以及 `internal/ui/kit/` 里已有的同类实现。新东西要么扩展已有组件，要么按它的写法新建，不要重新发明。
- 数值一律取自已有 token：字号用 `typography.go` 的角色常量，圆角用 `radius.go`（含 `RadiusPill`），阴影用 `shadow.go` 的全局预设，悬停用 `HoverFilm`/`HoverFilmTint`，面板用 `FrostSurface`/`FrostPanel`/`FrostDialog`。调用点不写裸数字；确实需要新值时，先进 kit 的 token 文件并加注释说明用途，再在调用点引用。
- 状态材质语义固定：选中项 = 磨砂胶囊（带内外高光与投影）；未选中悬停 = 无描边无高光的浅灰薄膜；两者同形状。不要给悬停再画一套光泽，也不要给选中项只铺纯色底。
- 改视觉参数即改文档：同一工作树单元里同步更新本地的 `docs/design.md`（必要时连同 `docs/architecture.md`），这些文件不入库但要保持与代码一致。文档落后于代码视为未完成。
- 文档与代码冲突时以代码为现状真相，但必须在本轮改掉文档，不许留着下次再说；分不清哪边是意图时停下来问用户，不要自己拍板改语义。
- 复用优先于新建：能在 `kit` 里补一个参数解决的，不新写组件；能在现有页面加一段解决的，不新开页面。新组件必须在注释里写清它和哪个既有组件同族、差异在哪。

## 日志

- 使用 `internal/logx`，等级 1-10：1-2 逐帧/逐 token，3-4 流程细节，5-6 关键业务动作，7-8 降级/可恢复异常，9-10 致命。
- 等级 ≥5 的关键路径必须有日志：对话发送/结束/停止、工具审批与执行、MCP 连接/重连/调用、命令分发、工作区切换、SQLite 打开/恢复/失败、panic。
- 默认阈值 5；`JAGENT_LOG_LEVEL=1..10` 调整。MCP stderr 默认不记录，`JAGENT_LOG_MCP_STDERR=1` 打开。
- 红线：不记录 API Key、Authorization、消息正文、思考正文、文件内容、命令输出、剪贴板、音频与转写文本。URL 用 `logx.SafeURL`，错误用 `logx.SafeError`，路径用 `logx.SafePath`。
- 设备标识（如 `device=%q`）允许记录：它用于定位输入设备，不指认用户身份；偏好里保存设备 ID 属于功能状态，不受红线限制。
- 文件 `PathLogs/jagent.log`，0600，20MB × 3 轮转；标准库 `log` 桥接为 4 级 / mygo。

## 注释

- 代码注释统一中文散文风格，按 Go Doc Comments 规范：导出标识符必须有注释，第一句以符号名开头；包注释只放一个文件；说明返回值、副作用、并发安全与零值。
- 面向模型的工具描述、prompt 文案保留原有语言，不当作代码注释翻译。
- 删除过时注释（例如把占位值描述成真实功能）；关键约束要写清：UI 线程、跨帧句柄、协议配对、审批 key、截断上限、缓存键。

## 测试

- 视图测试用 `ui.NewTester`；`newTester(t)` 在 `internal/app` 的外部测试包，把 home 与工作区指向临时目录，并通过 `root.View` 渲染完整界面。
- `t.TempDir()` 隔离配置、设置、数据库；不要读写真实 `~/.jagent`。
- MCP 协议测试在 `internal/mcp`：stdio 用测试二进制自执行（`TestMCPHelperProcess`），HTTP 用 `httptest`。
- 平台相关测试加 `runtime.GOOS` 跳过（文件权限、`pwd`、`/tmp`）。
- 视觉测试用 `//go:build visual` 隔离；它们只生成截图，不做像素断言。
- 覆盖率门槛：`internal/app` 行覆盖率 85%；`internal/asr` 的 Swift/Rust 原生实现不计入 Go 覆盖率，但 Go 契约层（引擎选择、错误映射、平台降级）必须有测试。visual 与 live 测试不计入门槛。
- 直接读 `os.UserHomeDir` 的包，测试必须 `t.Setenv("HOME", t.TempDir())`，不能只靠 `App.HomeDir` 隔离。
- 新增功能时：状态与逻辑放 `internal/app`，视图放 `internal/ui/<域>`，通用件放 `kit`；不要新建根目录 Go 文件。

## 参考

- 原生模块细则：`internal/asr/AGENTS.md`
- 语音支撑包细则：`internal/voice/AGENTS.md`
- 消息通道细则：`internal/im/AGENTS.md`
- 插件细则：`internal/plugins/AGENTS.md`
- 后台任务登记表：`internal/app/AGENTS.md`
- 本地文档（不入库）：`docs/architecture.md`、`docs/design.md`、`docs/development.md`、`docs/specs/`、`docs/worktrees/`
- MyGo 文档快照：`.agents/skills/mygo/references/`
- 生命周期与维护规则：`.agents/skills/mygo-maintenance/SKILL.md`
- Go 模块布局：https://go.dev/doc/modules/layout
- Go Doc Comments：https://go.dev/doc/comment
