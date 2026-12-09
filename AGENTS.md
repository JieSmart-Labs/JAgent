# JAgent 项目规则

## 技术栈

- Go 1.27+（`go.mod` 固定 1.27.4），MyGo v0.11.1，原生 UI（`github.com/egoist/mygo/ui`）
- 毛玻璃：`github.com/egoist/mygo/plugins/glass`
- 图标：Kubai Icons 的 line 模式（1.2 描边）；`internal/ui/kit/icons_motion.go` 按上游 `fx` 逐帧播放悬停动效，数据在 `icons_motion_gen.go`
- SQLite：MyGo 自带 `plugins/sqlite`（无 cgo）
- 无 Web 前端：不引入 HTML/JS/Vite/Bun，窗口内容用 `ui.View`

## 目录结构

根目录只有 `main.go`（调用 `root.Run()`）。应用状态与逻辑在 `internal/app`，界面按功能拆成 `internal/ui/` 下的包。依赖单向向下，包之间不得成环。

```
main.go                     启动入口
internal/
  app/      App 状态、agent 循环、工具、命令、MCP 编排、持久化、配置
  ui/
    kit/        字号/圆角 token、主题、毛玻璃、图标与动效、场景、通用控件
    chat/       对话列表、消息渲染、工具卡
    composer/   输入卡、补全、附件、上下文环、弹出菜单、强度滑杆
    settings/   设置对话框：外观、模型、MCP、归档
    sidebar/    侧栏、会话树、项目树、项目页、重命名/删除对话框
    skills/     技能页
    subagent/   子代理会话页（只读过程）
    explorer/   右侧文件树
    terminal/   终端面板（底部与右栏共用）
    rail/       右侧导轨与视图选择
    root/       根布局、玻璃洞、拖动带、顶栏、弹层组合、Run()
  agents/     子代理定义发现（内置 explore/general + 项目与用户目录）
  chat/ config/ store/ llm/ mcp/ skills/ tools/ tool/ prompt/ logx/
  sse/ textutil/ execenv/ version/
```

依赖方向：`main → root`；`root → {app, ui/*}`；`ui/* → {app, ui/kit, logx, textutil}`，`rail` 可单向 import `explorer`/`terminal`，`subagent` 可 import `chat`；`app → 逻辑包`，`app` 不 import 任何 `ui` 包。逻辑包不 import `ui`；`app` 可持有 `ui.Handle`、`ui.ScrollState` 等状态类型。

**视图签名**：视图是普通函数 `func View(a *app.App, c *ui.Context)`（Go 无法跨包定义方法）。跨域动作走 `app.App` 的导出方法，通用控件放 `kit`，`root` 是唯一组合全部功能包的地方。

## 命令

- 开发：`go tool mygo dev`
- 完整检查：`test -z "$(gofmt -l .)" && go tool mygo vet . && CGO_ENABLED=0 go test ./...`
- `go tool mygo vet .` 内部执行 `go vet ./...` 并对所有包做原生 UI 生命周期检查；不要传 `./...` 作为参数（CLI 只接受一个目录）。
- 打包：`go tool mygo build`
- 视觉截图：`CGO_ENABLED=0 go test -tags visual -run TestVisual ./internal/app/`（默认 `go test ./...` 不跑截图）
- 真实冒烟（消耗额度）：`go test -tags live -run TestLiveExchange -v ./internal/app/`、`TestLiveToolCall`、`TestTerminalRunsInWorkspace`。

## 代码约定

- 视图每帧重建；状态放 `internal/app.App`，视图函数不缓存 `ui.Element`、`ui.Context` 或部件。
- 有状态控件用稳定的 `c.Key`；跨帧句柄用 `ui.Handle` 并存为 `App` 字段。
- 慢任务离开 UI 线程，结果经 `Window.Update` 回主线程；跨线程读状态用 `RunOnMain` 做屏障。
- 玻璃读取同窗口内先绘制的内容；绝对定位元素绘制在普通流内容之上，覆盖层（玻璃卡片）必须同样定位，并最后创建。
- `RadialGradient` 光斑设 `Radius = 边长/2`，否则方块边界出现接缝。
- 视图测试用 `ui.NewTester`，不启动窗口。
- 不自动 commit / push。

## 日志

- 使用 `internal/logx`，等级 1-10：1-2 逐帧/逐 token，3-4 流程细节，5-6 关键业务动作，7-8 降级/可恢复异常，9-10 致命。
- 等级 ≥5 的关键路径必须有日志：对话发送/结束/停止、工具审批与执行、MCP 连接/重连/调用、命令分发、工作区切换、SQLite 打开/恢复/失败、panic。
- 默认阈值 5；`JAGENT_LOG_LEVEL=1..10` 调整。MCP stderr 默认不记录，`JAGENT_LOG_MCP_STDERR=1` 打开。
- 红线：不记录 API Key、Authorization、消息正文、思考正文、文件内容、命令输出、剪贴板。URL 用 `logx.SafeURL`，错误用 `logx.SafeError`，路径用 `logx.SafePath`。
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
- 新增功能时：状态与逻辑放 `internal/app`，视图放 `internal/ui/<域>`，通用件放 `kit`；不要新建根目录 Go 文件。

## 参考

- MyGo 文档快照：`.agents/skills/mygo/references/`
- 生命周期与维护规则：`.agents/skills/mygo-maintenance/SKILL.md`
- Go 模块布局：https://go.dev/doc/modules/layout
- Go Doc Comments：https://go.dev/doc/comment
