# JAgent

MyGo 原生 UI 桌面应用，毛玻璃风格的 Agent 工作区：系统视窗按钮融入左侧玻璃导航栏，模型与推理强度、权限模式、附件与拖放、上下文用量、计划模式、Markdown 实时格式化，以及 `/`、`$`/`¥`、`@` 补全；设置弹框分选项与内容两栏，可切换亮暗外观，可配置 OpenAI Chat、OpenAI Responses 与 Claude Messages 提供商，拉取模型列表并逐个测试。对话页把用户消息画成玫瑰气泡、模型回复以 Markdown 流式铺开，思考单独折叠，会话存进本地 SQLite。模型现在可以调用文件、搜索、命令、网页与 MCP 工具，工作区内直接读写、越界与联网按权限三档审批；支持 `~/.jagent`/`~/.agents` 与项目 `.agents/skills` 的技能、`AGENTS.md` 项目说明，以及可执行的斜杠命令。侧栏是可展开的树：对话列出不归属项目的会话，项目列出显式项目及其会话；项目行可新建会话、右键删除项目，会话行在任务进行中显示转圈，悬停可归档，右键可重命名、创建分支或删除，归档会话在设置里恢复。界面还包括项目页、右侧文件树与内嵌终端，右上角可开关右侧栏与终端。图标采用 Kubai line 线稿，悬停时按原版 `fx` 逐帧播放。

## 环境

- Go 1.27+
- macOS 13+ / Windows 10+ / Linux（GTK 3）
- 原生 UI：不需要 Bun、Node、WebView

## 命令

| 操作 | 命令 |
|---|---|
| 开发（热重启） | `go tool mygo dev` |
| 完整检查 | `test -z "$(gofmt -l .)" && go tool mygo vet . && CGO_ENABLED=0 go test ./...` |
| 测试 | `CGO_ENABLED=0 go test ./...` |
| 视觉截图 | `CGO_ENABLED=0 go test -tags visual -run TestVisual .` |
| 打包 | `go tool mygo build` |

`go tool mygo vet .` 内部执行 `go vet ./...` 并对所有包做原生 UI 生命周期检查，所以分包后仍然覆盖 `internal/`。

产物：`.mygo/`（开发）、`build/`（打包），均已在 `.gitignore`。

## 结构

根目录是 `package main`：应用状态、agent 循环与全部 `ui.View` 视图。可独立测试的逻辑放在 `internal/`，依赖方向单向（视图与 agent → 领域包 → 基础设施包）。

| 路径 | 内容 |
|---|---|
| `main.go` | `app` 状态、窗口、页面骨架与启动顺序 |
| `agent.go` | 智能体循环：流式一轮、工具审批与执行、结果回传 |
| `chat.go` | 会话视图、消息气泡、思考折叠、发送/编辑/停止 |
| `composer.go` | 输入卡、编辑器、发送状态、编辑徽标 |
| `completion.go` | `/`、`$`、`@` 触发与补全浮层 |
| `menus.go` | 权限、模型、推理强度、加号下拉 |
| `attachments.go` | 附件挑选、拖放、缩略图与附件行 |
| `context.go` | 上下文圆环与用量卡片 |
| `settings.go` | 两栏设置弹框、外观、工作区 |
| `settings_models.go` | 提供商/模型编辑、拉取模型与连通性测试 |
| `settings_archived.go` | 设置里的归档会话：恢复与删除 |
| `mcp_settings.go` | 设置里的 MCP 服务器列表与编辑器 |
| `sidebar.go` | 左侧导航栏、新对话、对话/项目分区标题、收起/展开 |
| `sidebar_tree.go` | 侧栏会话树：会话行、项目行、归档与右键操作 |
| `sidebar_dialogs.go` | 重命名会话与删除确认对话框 |
| `projects.go` | 项目页：显式项目及其会话 |
| `explorer.go` | 右侧文件树：懒加载、实时监听、换根 |
| `terminal_panel.go` | 终端面板：懒创建、重启、关闭 |
| `topbar.go` | 右上角终端与右侧栏开关 |
| `tool_ui.go` | 工具卡片、审批按钮与详情 |
| `slider.go` | 推理强度滑杆的绘制与动画 |
| `commands.go` | 斜杠命令解析与本地执行、`/compact` |
| `skills.go` | 技能页与 app 侧技能方法 |
| `prompt.go` | 系统提示的 app 包装 |
| `provider.go` | 提供商配置的 app 状态与模型拼装 |
| `chat_api.go` | 流式协议的 app 别名与包装 |
| `chat_store.go` | 会话库的 app 别名与包装 |
| `tools.go` | 工具目录、审批与分发 |
| `tools_fs.go` / `tools_shell.go` / `tools_web.go` | 工具执行器的 app 包装 |
| `usage_alias.go` | 用量类型的短名 |
| `data.go` | 示例模型/权限/命令与工作区文件索引 |
| `scene.go` / `frost.go` / `selection.go` / `theme.go` / `typography.go` | 背景、毛玻璃、选中与字号 |
| `icons*.go` | Kubai line 图标与逐帧动效 |
| `internal/chat` | 会话、消息、片段、工具调用、用量模型 |
| `internal/config` | 提供商/MCP/偏好配置的读写 |
| `internal/store` | SQLite 会话库 |
| `internal/llm` | 三协议流式、SSE、历史编码、模型列表与测试 |
| `internal/mcp` | MCP 管理器、stdio 与 Streamable HTTP 传输 |
| `internal/skills` | 技能与 AGENTS.md 的发现和解析 |
| `internal/tools` | 文件、命令与网页执行器 |
| `internal/tool` | 工具类型、风险分类与审批策略 |
| `internal/prompt` | 系统提示构建 |
| `internal/logx` | 1-10 分级日志、脱敏与轮转 |
| `internal/sse` / `textutil` / `execenv` / `version` | SSE 解析、截断、进程环境、版本号 |
| `*_test.go` | 根目录视图/集成测试；可迁移的协议测试在各 `internal` 包内 |

分包边界遵循 Go 官方「根目录命令 + `internal` 支撑包」布局：视图方法是 `*app` 接收者，Go 不允许跨包定义方法，因此 UI 与 agent 留在根目录；`internal` 各包不 import `ui`。
## 对话

- 用户消息是右侧玫瑰色气泡，气泡下常驻「复制」「编辑」；模型回复不用气泡，以 Markdown 直接铺在页面上。
- 回复流式显示：OpenAI Chat、OpenAI Responses 与 Claude Messages 三套 SSE 协议；停止按钮会取消在途请求。
- 思考单独成块，弱化颜色与字号，位于回复上方；最新一条默认展开，之前的自动折叠，可点开查看。
- 工具调用以可折叠卡片显示在回复里：动词 + 参数摘要 + 状态，展开看完整参数与结果；需要批准时卡片暂停，给出「允许一次 / 总是允许 / 拒绝」。
- 斜杠命令的本地输出带「命令」小标题，保留在对话里但不进入模型历史。
- 「编辑」把消息放回输入框；再次发送会替换该条并删除它之后的全部问答（包括已生成的回复），按新内容重新请求。
- 会话保存在 `~/.jagent/conversations.db`（SQLite，目录 `0700`、文件 `0600`），表为 `conversations`、`messages` 与 `projects`。启动恢复最近一次未归档的会话，`新对话` 开一条新的：当前文件夹是某个项目根目录时归入该项目，否则进侧栏的「对话」列表。消息流式期间每个增量实时落盘，结束时写最终状态。应用退出时仍在流式的回复记为 `stopped`。
- 未配置提供商时仍可进入对话，助手位置会显示「没有可用的模型提供商」；存储打不开时对话在内存里继续，页顶显示存储错误。
- 真实冒烟：`go test -tags live -run TestLiveExchange -v` 校验流式与落盘；`go test -tags live -run TestLiveToolCall -v` 让模型真实调用一次 `read_file`，校验工具循环与第二轮请求。两者都读取 `~/.jagent/config.json` 的第一个提供商与模型。终端冒烟：`go test -tags live -run TestTerminalRunsInWorkspace -v`，需要本机 libghostty-vt。

## 智能体

### 工具与审批

内置工具：`read_file`、`write_file`、`edit_file`、`list_dir`、`glob`、`grep`、`bash`、`fetch`、`skill`。工作区是应用启动目录；文件路径可写相对或绝对路径。工具结果统一截断到 32KB，失败作为结果回给模型，让它自行调整。

权限三档真正生效：

| 模式 | 行为 |
|---|---|
| 请求批准 | 工作区内读写直接执行；访问工作区外、执行命令、使用互联网和调用 MCP 时询问 |
| 替我审批 | 工作区内读写、普通命令自动执行；工作区外写入、风险命令（`rm`、`sudo`、`git push` 等）和标记为破坏性的 MCP 工具询问 |
| 完全访问权限 | 工具不受限制地运行 |

计划模式只把只读工具交给模型，执行层也会拦住写入与命令。审批卡片是对话内联的，等待时流暂停；「总是允许」只持续到应用退出，按工具、命令首词、域名或单个 MCP 工具记录。

### MCP

设置 → MCP 管理服务器：`stdio` 填命令、参数（每行一个）与环境变量；`HTTP` 填 URL 与 Headers（`Name: Value` 每行一个）。编辑器底部可从 JSON 识别：粘贴单个服务器对象、`mcpServers` 包装或名称映射，自动判断 `stdio`（`command`/`args`/`env`）与 `http`（`url`/`headers`），多个服务器会追加到列表；输入框的占位提示展示两种最小格式。缺少 `command` 或 `url` 的服务器显示「未配置」，不会发起连接。客户端按 MCP **2025-11-25** 协议工作：JSON-RPC 2.0、`initialize` 版本协商、`Mcp-Session-Id`、后续请求带 `MCP-Protocol-Version`、`tools/list` 分页、`tools/call`、`notifications/tools/list_changed`；stdio 按行收发，HTTP 支持 JSON 与 SSE 响应，并用 GET 流接收服务端消息、断线后带 `Last-Event-ID` 重连。会话过期（404）时自动重新 `initialize` 并重试一次。

工具名暴露为 `mcp__<服务器>__<工具>`；`annotations.readOnlyHint` 决定计划模式是否可见，`destructiveHint` 决定「替我审批」是否询问。MCP 服务器由用户在本机安装并运行，拥有与应用相同的权限。

### 技能与 AGENTS.md

技能从这些目录发现，按名称去重、项目优先：`<工作区>/.agents/skills/*/SKILL.md`、`~/.jagent/skills/*/SKILL.md`、`~/.agents/skills/*/SKILL.md`。用户级同名时 `~/.jagent` 优先于 `~/.agents`。`SKILL.md` 用 `---` frontmatter 的 `name` / `description`（支持 `>-` 折叠块），正文按需加载。

系统提示列出技能名与描述；模型匹配时调用 `skill` 工具加载正文。输入框里的 `$技能名` 是本轮显式点名，正文会直接进系统提示。`AGENTS.md` 加载用户级的 `~/.jagent/AGENTS.md`（没有时用 `~/.agents/AGENTS.md`）与工作区的 `AGENTS.md`，每份截断到 32KB，作为项目说明注入。

工作区默认是应用启动目录；从 Finder 打开打包版时可以到 设置 → 工作区 选择项目目录。切换后工具目录、技能、AGENTS.md、`@` 文件索引与 MCP 的 roots 一起更新，选择会记在 `settings.json`。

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
| `/reload` | 重新扫描技能、AGENTS.md 并重连 MCP |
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

- [Kubai Icons](https://github.com/kubai087/kubai-icons) 的 line 模式：图标路径与 `fx` 动效数据内嵌在 `icons.go`、`icons_motion_gen.go`，MIT 许可，原文见 `licenses/kubai-icons.txt`。

## 文档

- [架构](docs/architecture.md)
- [开发](docs/development.md)
- [设计](docs/design.md)
