# JAgent

MyGo 原生 UI 桌面应用，毛玻璃风格的 Agent 工作区：系统视窗按钮融入左侧玻璃导航栏，模型与推理强度、权限模式、附件与拖放、上下文用量、计划模式、Markdown 实时格式化，以及 `/`、`$`/`¥`、`@` 补全；设置弹框分选项与内容两栏，可切换亮暗外观，可配置 OpenAI Chat、OpenAI Responses 与 Claude Messages 提供商，拉取模型列表并逐个测试。对话页把用户消息画成玫瑰气泡、模型回复以 Markdown 流式铺开，思考单独折叠，会话存进本地 SQLite。模型现在可以调用文件、搜索、命令、网页与 MCP 工具，工作区内直接读写、越界与联网按权限三档审批；支持 `~/.jagent`/`~/.agents` 与项目 `.agents/skills` 的技能、`AGENTS.md` 项目说明，以及可执行的斜杠命令。图标采用 Kubai line 线稿，悬停时按原版 `fx` 逐帧播放。

![窗口](docs/assets/window.png)

## 环境

- Go 1.27+
- macOS 12+ / Windows 10+ / Linux（GTK 3）
- 原生 UI：不需要 Bun、Node、WebView

## 命令

| 操作 | 命令 |
|---|---|
| 开发（热重启） | `go tool mygo dev` |
| 测试 | `go test ./...` |
| 静态检查 | `go tool mygo vet .` |
| 打包 | `go tool mygo build` |

产物：`.mygo/`（开发）、`build/`（打包），均已在 `.gitignore`。

## 结构

| 路径 | 内容 |
|---|---|
| `main.go` | 状态、页面骨架、窗口 |
| `sidebar.go` | 左侧导航栏、侧栏收起/展开、新对话、设置入口 |
| `chat.go` | 会话状态、消息列表、用户气泡与操作、思考折叠、发送/编辑/停止 |
| `chat_store.go` | SQLite 会话库：建表、读写、截断、恢复最近会话 |
| `chat_api.go` | OpenAI Chat/Responses 与 Claude Messages 的流式回复、思考解析、工具调用事件与历史编码 |
| `agent.go` | 智能体循环：流式一轮 → 执行工具 → 把结果回传，直到模型不再调用 |
| `tools.go` | 工具注册表、风险分类与审批策略 |
| `tools_fs.go` | 读取、写入、编辑、列目录、glob、grep |
| `tools_shell.go` | 命令执行：超时、输出上限、进程组结束 |
| `tools_web.go` | 网页抓取与 HTML 转文本（跟随系统代理） |
| `tool_ui.go` | 对话内的工具卡片与审批按钮 |
| `commands.go` | 斜杠命令解析与本地执行、`/compact` 摘要 |
| `skills.go` | 技能发现与 SKILL.md 解析、AGENTS.md 加载、技能页 |
| `prompt.go` | 系统提示：环境、权限、AGENTS.md、技能 |
| `mcp.go` | MCP 2025-11-25 客户端：管理、工具合并、状态 |
| `mcp_stdio.go` | MCP stdio 传输（子进程 + 行分隔 JSON-RPC） |
| `mcp_http.go` | MCP Streamable HTTP 传输（POST、SSE、会话、断线续读） |
| `mcp_settings.go` | 设置里的 MCP 服务器列表与编辑器 |
| `logging.go` | 日志文件与 stderr 输出 |
| `composer.go` | 输入卡、编辑器、发送状态、编辑徽标 |
| `attachments.go` | 附件挑选、拖放、缩略图与附件行 |
| `context.go` | 上下文圆环与用量卡片 |
| `completion.go` | `/`、`$`、`@` 触发与补全浮层 |
| `menus.go` | 权限、模型、加号下拉 |
| `settings.go` | 两栏设置弹框、亮暗外观与偏好持久化 |
| `settings_models.go` | 模型提供商列表、提供商/模型编辑、拉取模型选择与连通性测试界面 |
| `provider.go` | 提供商配置结构、`~/.jagent/config.json` 读写、模型拼装与格式化 |
| `provider_api.go` | OpenAI Chat/Responses 与 Claude Messages 的模型列表和测试请求 |
| `data.go` | 模型/权限示例、命令表与工作区文件扫描 |
| `icons.go` | Kubai line 图标 |
| `icons_motion.go` | line 动画引擎：姿态、效果、逐帧 SVG |
| `icons_motion_gen.go` | 从上游生成的图层与 `fx` 数据 |
| `scene.go` | 亮暗两套背景场景：底色、色场、巨盘与三颗玻璃球 |
| `frost.go` | 毛玻璃材质：模糊 + 乳白膜 + 亮边 |
| `selection.go` | 选中行的毛玻璃 |
| `typography.go` | 字号阶梯：15.5 正文、1.125 比例、按角色取用 |
| `main_test.go` | 无窗口视图测试 |
| `composer_test.go` | 输入、发送、补全与菜单测试 |
| `chat_test.go` | 流式发送、思考折叠、复制、编辑替换与无提供商错误 |
| `chat_store_test.go` | SQLite 追加、恢复、截断与中断回复收尾 |
| `chat_api_test.go` | 三协议 SSE 解析、工具事件、历史编码与思考预算 |
| `agent_test.go` | 工具循环、审批拒绝、总是允许、计划模式拦截、工具卡片 |
| `tools_test.go` | 文件/搜索/命令/网页工具、风险分类与 glob |
| `commands_test.go` | 命令解析、`/help`、`/model`、`/thinking`、`/compact` |
| `skills_test.go` | frontmatter、技能发现、`$` 点名与系统提示 |
| `mcp_test.go` | stdio 假服务器、Streamable HTTP、会话过期重连、设置页 |
| `chat_live_test.go` | 可选的真实提供商冒烟，`-tags live` 才编译 |
| `logging_test.go` | 日志文件写入与 0600 权限 |
| `sidebar_test.go` | 侧栏导航、收起/展开与新对话测试 |
| `settings_test.go` | 设置弹框与偏好读写测试 |
| `provider_test.go` | 配置读写、模型列表解析、合并与提供商界面测试 |
| `icons_test.go` | 每个图标都接入悬停动效的覆盖测试 |
| `mygo.json` | 应用名、identifier、版本 |
| `resources/icon.png` | 应用图标 |
| `licenses/kubai-icons.txt` | Kubai 图标 MIT 许可证 |
| `docs/` | 架构、开发、设计文档 |

## 对话

- 用户消息是右侧玫瑰色气泡，气泡下常驻「复制」「编辑」；模型回复不用气泡，以 Markdown 直接铺在页面上。
- 回复流式显示：OpenAI Chat、OpenAI Responses 与 Claude Messages 三套 SSE 协议；停止按钮会取消在途请求。
- 思考单独成块，弱化颜色与字号，位于回复上方；最新一条默认展开，之前的自动折叠，可点开查看。
- 工具调用以可折叠卡片显示在回复里：动词 + 参数摘要 + 状态，展开看完整参数与结果；需要批准时卡片暂停，给出「允许一次 / 总是允许 / 拒绝」。
- 斜杠命令的本地输出带「命令」小标题，保留在对话里但不进入模型历史。
- 「编辑」把消息放回输入框；再次发送会替换该条并删除它之后的全部问答（包括已生成的回复），按新内容重新请求。
- 会话保存在 `~/.jagent/conversations.db`（SQLite，目录 `0700`、文件 `0600`），表为 `conversations` 与 `messages`。启动恢复最近一次会话，`新对话` 开一条新的；消息流式期间每个增量实时落盘，结束时写最终状态。应用退出时仍在流式的回复记为 `stopped`。
- 未配置提供商时仍可进入对话，助手位置会显示「没有可用的模型提供商」；存储打不开时对话在内存里继续，页顶显示存储错误。
- 真实冒烟：`go test -tags live -run TestLiveExchange -v` 校验流式与落盘；`go test -tags live -run TestLiveToolCall -v` 让模型真实调用一次 `read_file`，校验工具循环与第二轮请求。两者都读取 `~/.jagent/config.json` 的第一个提供商与模型。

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

设置 → MCP 管理服务器：`stdio` 填命令、参数（每行一个）与环境变量；`HTTP` 填 URL 与 Headers（`Name: Value` 每行一个）。客户端按 MCP **2025-11-25** 协议工作：JSON-RPC 2.0、`initialize` 版本协商、`Mcp-Session-Id`、后续请求带 `MCP-Protocol-Version`、`tools/list` 分页、`tools/call`、`notifications/tools/list_changed`；stdio 按行收发，HTTP 支持 JSON 与 SSE 响应，并用 GET 流接收服务端消息、断线后带 `Last-Event-ID` 重连。会话过期（404）时自动重新 `initialize` 并重试一次。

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

启动时写入 `PathLogs/jagent.log`（macOS 为 `~/Library/Logs/JAgent/jagent.log`，Linux/Windows 在用户数据目录的 `logs/`），同时输出到 stderr；文件权限 `0600`。记录启动/退出、设置与提供商配置的加载保存、模型列表与测试请求（方法、路径、状态、耗时）、对话发送、流式结束、停止、编辑、新对话、工具调用（名称、状态、耗时、结果字节）、MCP 连接与报错、技能加载，以及 SQLite 打开与读写错误。不记录 API Key、消息正文、思考内容、文件内容、命令输出或剪贴板内容。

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
