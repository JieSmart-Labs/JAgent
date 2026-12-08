# JAgent 项目规则

## 技术栈

- Go 1.27+（`go.mod` 固定 1.27.4），MyGo v0.11.1，原生 UI（`github.com/egoist/mygo/ui`）
- 毛玻璃：`github.com/egoist/mygo/plugins/glass`
- 图标：Kubai Icons 的 line 模式（1.2 描边）；`icons_motion.go` 按上游 `fx` 逐帧播放悬停动效，数据在 `icons_motion_gen.go`
- SQLite：MyGo 自带 `plugins/sqlite`（无 cgo）
- 无 Web 前端：不引入 HTML/JS/Vite/Bun，窗口内容用 `ui.View`

## 目录结构

根目录保持 `package main`：入口、`app` 状态、agent 循环与全部 `ui.View` 视图。可独立测试的逻辑在 `internal/`，依赖单向向下。

```
main.go / agent.go / chat.go / composer.go / ...   视图、app 状态、agent
internal/
  chat/     会话、消息、片段、工具调用、用量模型
  config/   提供商、模型、MCP、偏好配置
  store/    SQLite 会话库
  llm/      三协议流式、SSE、历史编码、模型列表与测试
  mcp/      MCP 管理器与 stdio / Streamable HTTP 传输
  skills/   技能与 AGENTS.md 的发现解析
  tools/    文件、命令、网页执行器
  tool/     工具类型、风险分类、审批策略
  prompt/   系统提示构建
  logx/     1-10 分级日志、脱敏、轮转
  sse/ textutil/ execenv/ version/   共用小工具
```

依赖方向：`main → {chat, store, config, llm, mcp, skills, tools, prompt, logx}`；`llm → {chat, config, tool, sse}`；`mcp → {config, tool, sse, execenv, textutil, version}`；`tools → {tool, execenv, textutil, version}`；`skills → {logx, textutil}`；所有包 → `logx`。`internal` 各包不 import `ui`，也不 import 根目录。

**为什么 UI 与 agent 不拆包**：MyGo v0.11.1 的 view 每帧重建，所有视图是 `func (a *app) xxxView(c *ui.Context)` 方法；Go 不允许跨包定义方法。agent 依赖 `a.stream/onMain/chatEpoch/persistMessage` 等 UI 线程状态机，抽 Host 接口会引入宽接口与并发风险，因此留在根目录。

## 命令

- 开发：`go tool mygo dev`
- 完整检查：`test -z "$(gofmt -l .)" && go tool mygo vet . && CGO_ENABLED=0 go test ./...`
- `go tool mygo vet .` 内部执行 `go vet ./...` 并对所有包做原生 UI 生命周期检查；不要传 `./...` 作为参数（CLI 只接受一个目录）。
- 打包：`go tool mygo build`
- 视觉截图：`CGO_ENABLED=0 go test -tags visual -run TestVisual .`（默认 `go test ./...` 不跑截图）
- 真实冒烟（消耗额度）：`go test -tags live -run TestLiveExchange -v`、`TestLiveToolCall`、`TestTerminalRunsInWorkspace`。

## 代码约定

- `view` 每帧重建；状态放 `app`，不缓存 `ui.Element`、`ui.Context` 或部件。
- 有状态控件用稳定的 `c.Key`；跨帧句柄用 `ui.Handle` 并存为应用字段。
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

- 视图测试用 `ui.NewTester`；`newTester(t)` 已把 home 与工作区指向临时目录并固定文件索引。
- `t.TempDir()` 隔离配置、设置、数据库；不要读写真实 `~/.jagent`。
- MCP 协议测试在 `internal/mcp`：stdio 用测试二进制自执行（`TestMCPHelperProcess`），HTTP 用 `httptest`。
- 平台相关测试加 `runtime.GOOS` 跳过（文件权限、`pwd`、`/tmp`）。
- 视觉测试用 `//go:build visual` 隔离；它们只生成截图，不做像素断言。
- 新增包时把可独立测试的逻辑放 `internal/`，根目录只留视图与 app 包装。

## 参考

- MyGo 文档快照：`.agents/skills/mygo/references/`
- 生命周期与维护规则：`.agents/skills/mygo-maintenance/SKILL.md`
- Go 模块布局：https://go.dev/doc/modules/layout
- Go Doc Comments：https://go.dev/doc/comment
