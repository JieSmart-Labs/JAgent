<div align="center">

<img src="resources/icon.png" width="96" alt="JAgent Logo" />

<h1>JAgent</h1>

<p><strong>原生 GPU 绘制的跨平台 AI Agent 桌面工作区</strong></p>

<p>纯 Go + MyGo 构建 · 无 Electron、无 WebView、零前端运行时</p>

<p>
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27+" />
  <img src="https://img.shields.io/badge/UI-MyGo_Native_GPU-7B61FF?style=flat-square" alt="MyGo Native GPU UI" />
  <img src="https://img.shields.io/badge/Platform-macOS_%7C_Windows_%7C_Linux-4A5568?style=flat-square" alt="macOS | Windows | Linux" />
  <img src="https://img.shields.io/badge/MCP-2025--11--25-A63D66?style=flat-square" alt="MCP 2025-11-25" />
</p>

<p>
  <a href="#核心特性">核心特性</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#功能一览">功能一览</a> ·
  <a href="#扩展生态">扩展生态</a> ·
  <a href="#配置与存储">配置与存储</a> ·
  <a href="#本地开发">本地开发</a>
</p>

</div>

---

**JAgent** 是一款用 Go 编写的原生桌面 AI Agent 应用。它把多协议流式对话、代码与文件工作区、工具审批与异步子代理、MCP 与 `.jat` 插件平台、本地离线全双工语音通话以及多端 IM 消息通道整合进一个轻量、流畅的毛玻璃桌面客户端中。

## 核心特性

| 维度 | 亮点 |
|---|---|
| **原生毛玻璃界面** | 基于 [MyGo](https://github.com/egoist/mygo) GPU 直接绘制，三焦点弥散渐变配亮暗双主题、高分屏自动缩放（手动可选 100 / 110 / 120 / 130 / 150%）、可拖拽并双击复位的毛玻璃分栏布局，以及 [Kubai Icons](https://github.com/kubai087/kubai-icons) 逐帧悬停动效。 |
| **高效对话与工作区** | 支持 OpenAI Chat / OpenAI Responses / Claude Messages 三套 SSE 协议，本地 SQLite 实时持久化；支持 `/` `$` `@` `#` 四类补全、`⌘V` 粘贴图片、下一句预测、右侧多标签文件预览（源码选区加对话 / Markdown / 图片 / Diff）与内置终端。 |
| **可控的 Agent 与子代理** | 内置 14 个工具与「请求批准 / 替我审批 / 完全访问权限」三档审批策略，支持只读计划模式；后台最多 4 个异步子代理并行执行，主对话就地审批、右栏实时追踪过程。 |
| **完整的扩展生态** | 原生支持 `SKILL.md`、`AGENTS.md`、MCP `2025-11-25`（stdio / Streamable HTTP）与 `.jat` 插件包分发，内置 `plugin-creator` 插件帮助快速创建、校验并打包自定义插件。 |
| **离线全双工语音通话** | 支持系统听写与 `sherpa-onnx` 离线听写；全双工语音通话内置硬件 / WebRTC 回声消除与常驻本地推理（Silero VAD + SenseVoice + Kokoro-82M），自然抢话打断，边聊边在后台派发子代理干活。 |
| **随时随地的消息通道** | 原生接入 **Telegram、微信、飞书、QQ**，在手机上直接与本地 Agent 对话；按聊天维度独立持久化会话，通道回合默认只读运行，兼顾便利与安全。 |

---

## 快速开始

### 1. 环境准备

- **Go 1.27+**（`go.mod` 固定 `1.27.4`，MyGo CLI 通过 `go tool mygo` 自动管理，无需额外安装）
- **操作系统**：macOS 13+ / Windows 10+ / Linux（GTK 3）
- **按需可选**：
  - **Node.js**：仅在运行 `runtime: "node"` 插件（含内置 `plugin-creator`）或 `npx` MCP 服务器时需要
  - **ffmpeg**：仅在使用 `sherpa-onnx` 进行一次性离线听写录音时需要

### 2. 运行与打包

```bash
git clone https://github.com/JieSmart-Labs/JAgent.git
cd JAgent

# 开发模式（热重启）
go tool mygo dev

# 构建桌面安装包（产物输出至 build/）
go tool mygo build
```

### 3. 配置模型

启动应用后，点击左下角 **设置 → 模型** 添加任意模型提供商，填入 Base URL（留空使用协议默认地址）与 API Key，点击「获取模型列表」勾选模型并「测试」连通性即可开始使用。

> [!TIP]
> 尚未配置提供商时，界面仍提供示例模型可供预览体验。

---

## 功能一览

### 桌面工作区与对话

- **聊天与项目隔离**：侧栏顶部在「聊天 / 项目」间切换并支持实时搜索；不归属项目的散聊自动分配独立沙箱工作区，避免误改本地代码仓库。
- **富交互输入卡**：支持 Markdown 实时格式化、下一条消息预测（按 `→` 采纳）、附件拖放、`⌘V` 粘贴图片、上下文用量与提示缓存命中率监控。
- **四类快捷补全**：
  - `/` — 执行本地斜杠命令（`/model`、`/thinking`、`/plan`、`/compact`、`/agent` 等）
  - `$` / `¥` — 显式点名加载技能正文
  - `@` — 依次补全支持点名的插件、子代理与工作区文件
  - `#` — 引用历史会话，由模型按需读取上下文
- **清晰的工作过程呈现**：思考与工具调用按段折叠；输入卡上方按需展示 **待办进度 / 文件变更 / 活跃工作** 三颗状态胶囊；编辑历史消息可带回图片并截断重发。
- **多标签右侧栏与终端**：同时打开多个文件、独立 shell 终端与只读子代理标签页；源码视图支持悬停行号 `+` 或选中代码片段一键「添加到对话」，路径栏可直接调用系统默认应用打开文件。

### 智能体、工具与子代理

内置 **14 个工具**：`read_file`、`write_file`、`edit_file`、`list_dir`、`glob`、`grep`、`bash`、`fetch`、`skill`、`task`、`agent`、`todo_write`、`session`、`session_list`。

| 权限模式 | 自动放行 | 需要审批 |
|---|---|---|
| **请求批准** | 工作区内读写 | 访问工作区外、执行命令、访问网络、调用 MCP / 插件工具 |
| **替我审批** | 工作区内读写、读取工作区外、访问网络、普通命令、非破坏性 MCP | 写入工作区外、高风险命令（如 `rm`、`sudo`、`git push` 等）、破坏性 MCP、全部插件工具 |
| **完全访问权限** | 全部工具不受限制运行 | 无 |

- **计划模式（`/plan`）**：本轮仅向模型暴露只读工具并在执行层拦截写入与命令，发送后自动复位。
- **异步子代理**：内置只读调研 `explore` 与全功能 `general` 两个子代理（可在 `.agents/agents/*.md` 自定义扩展）。通过模型调用 `task` 或输入框 `@explore` / `/agent` 启动，后台并行运行、结论自动回灌主对话；子代理触发的审批请求直接呈现在主对话中，过程可在右侧栏实时查看或随时中止。

### 语音输入与离线全双工通话

- **语音输入**：输入卡麦克风按钮支持短点锁定持续录音、长按松开即停；支持系统原生听写（macOS Apple Speech / Windows WinRT）与外挂 `sherpa-onnx` 离线多语识别。
- **全双工语音通话**：从输入卡「＋」菜单进入，支持持续聆听、双层智能判停、流式预合成播报与自然抢话打断（误打断自动从断点续播）。
  - **跨平台本地离线引擎**（推荐）：在 **设置 → 通话** 一键下载语音包即可启用硬件 / WebRTC 回声消除（AEC）与常驻本地模型（Silero VAD + SenseVoice + Kokoro-82M 多语 TTS），支持 macOS、Windows 与 Linux。
  - **边聊边干活**：通话采用低延迟闲聊通道，遇到查代码、改文件或跑命令时自动派发后台子代理执行，并在句间播报进度与结果；挂断后通话记录保留在对话中，可无缝继续文字追问。

### 多端消息通道

在 **设置 → 消息通道** 启用以下平台，即可在手机端随时与 JAgent 对话：

| 平台 | 接入方式 | 说明 |
|---|---|---|
| **Telegram** | Bot Token | `getUpdates` 长轮询 |
| **微信** | 本地二维码扫码登录 | `iLink` 长轮询，真机全链路验证 |
| **飞书** | AppID / Secret 或扫码创建应用 | 官方 SDK WebSocket 长连接 |
| **QQ** | AppID / ClientSecret | 官方 API v2 WebSocket 网关，支持群 `@` 与单聊 |

每个聊天会话独立持久化；消息通道回合固定以**只读安全模式**运行（禁止写盘、执行命令及调用 MCP / 插件工具），支持自动分片发送长回复。

---

## 扩展生态

- **技能与 `AGENTS.md`**：自动发现 `<工作区>/.agents/skills/*/SKILL.md`、`~/.jagent/skills/`、`~/.agents/skills/`（工作区优先），以及用户级与项目级 `AGENTS.md`。
- **MCP（`2025-11-25`）**：支持 `stdio` 与 `Streamable HTTP`（含 SSE、断线续连与会话自动重建）。在 **设置 → MCP** 提供「格式化 / JSON」双视图实时同步编辑，工具以 `mcp__<服务器>__<工具>` 暴露。
- **插件平台与 `.jat` 分发**：
  - 通过目录或 `.jat` 压缩包扩展技能、子代理、MCP、自定义工具、7 类 Hook、自有设置页与 `@` 点名入口。
  - 随应用内置 **`plugin-creator`** 官方插件，可在对话中直接脚手架生成、校验并打包 `.jat`。
  - 支持在 **设置 → 插件** 管理安装、打包、配置、启停与卸载，也支持**拖放 `.jat` 到窗口**、双击系统关联文件、`/plugins install` 与独立 CLI `go run ./cmd/jat` 安装。
  - **安全信任模型**：包含可执行代码或 `mcpServers` 的插件在首次加载前须经用户确认（按作用域与版本隔离记录）；拒绝后仅保留技能与子代理，代码与插件 MCP 均不运行。

<details>
<summary>查看示例插件清单（<code>plugin.json</code>）与 <code>cmd/jat</code> 用法</summary>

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
  "grants": ["sessions.read"],
  "mention": true
}
```

```bash
# 打包、检查与安装 .jat 插件包
go run ./cmd/jat pack ./my-plugin
go run ./cmd/jat inspect ./my-plugin.jat
go run ./cmd/jat install ./my-plugin.jat
```

更完整的清单规范、Hook 协议与宿主通道说明见 [internal/plugins/AGENTS.md](internal/plugins/AGENTS.md)。

</details>

---

## 配置与存储

| 数据项 | 存储路径 | 说明 |
|---|---|---|
| 模型 / MCP / IM 配置 | `~/.jagent/config.json` | 明文存储 API Key 等凭据（`0600`） |
| 应用偏好设置 | macOS: `~/Library/Application Support/JAgent/settings.json`<br>Linux: `~/.config/JAgent/settings.json`<br>Windows: `%AppData%\JAgent\settings.json` | 主题、缩放、工作区、语音偏好（含 `voice_mirror` 镜像）、插件信任与授权 |
| 会话数据库 | `~/.jagent/conversations.db` | 本地 SQLite，流式实时落盘 |
| 聊天独立沙箱 | `~/.jagent/workspaces/` | 不归属项目的散聊工作目录 |
| 插件与离线语音 | `~/.jagent/plugins/`、`~/.jagent/voice/` | 用户插件、插件配置与 `sherpa-onnx` 模型资产 |
| 运行日志 | macOS: `~/Library/Logs/JAgent/jagent.log`<br>Linux / Windows: `<用户数据目录>/logs/jagent.log` | 自动脱敏，不含密钥、对话正文与音频内容 |

<details>
<summary>查看 <code>~/.jagent/config.json</code> 配置示例</summary>

`protocol` 支持三个准确取值：`openai-chat`、`openai-responses`、`anthropic-messages`（对应界面上的 Claude Messages）。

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
    },
    {
      "name": "Anthropic",
      "id": "anthropic",
      "protocol": "anthropic-messages",
      "base_url": "https://api.anthropic.com/v1",
      "api_key": "sk-ant-…",
      "models": [
        {
          "name": "Claude Opus 4.5",
          "id": "claude-opus-4-5",
          "context": 200000,
          "output": 32000,
          "efforts": ["简单", "中度", "深度"]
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
  ],
  "im_channels": []
}
```

</details>

<details>
<summary>查看全部内置斜杠命令</summary>

| 命令 | 作用 |
|---|---|
| `/clear` | 开始新对话 |
| `/compact` | 摘要此前对话并落盘，压缩后续请求上下文 |
| `/model [名称]` | 切换模型（无参数打开模型菜单） |
| `/thinking [档位 / 序号]` | 切换推理强度（无参数打开菜单） |
| `/plan` | 切换只读计划模式 |
| `/tools` | 列出本轮可用的内置、MCP 与插件工具 |
| `/mcp` | 查看 MCP 服务器连接状态与工具数 |
| `/skills` | 查看技能、子代理与已加载的 `AGENTS.md` |
| `/plugins [子命令]` | 列出插件与诊断；支持 `reload`、`install <路径.jat>`、`pack <插件名>` |
| `/agent [<名字> <任务>]` | 列出子代理或直接委派任务 |
| `/reload` | 重扫插件、技能、子代理与 `AGENTS.md`，重连 MCP 并重建插件进程 |
| `/help` | 查看命令清单与输入提示 |

</details>

<details>
<summary>查看日志分级与运行时环境变量</summary>

日志分级为 `1`–`10`（默认阈值 `5`），单文件 20MB 轮转保留 3 份，默认屏蔽 API Key、对话正文、文件内容、命令输出与音频转写。

- `JAGENT_LOG_LEVEL=1..10`：调整日志记录级别（`1–2` 逐帧/逐 token、`3–4` 流程细节、`5–6` 关键动作、`7–8` 降级重试、`9–10` 致命异常）。
- `JAGENT_LOG_MCP_STDERR=1`：开启记录 MCP 与插件子进程的 stderr 输出。

</details>

---

## 本地开发

```bash
# 完整静态检查与单元测试（格式 + mygo 生命周期 vet + 纯 Go 测试）
test -z "$(gofmt -l .)" && go tool mygo vet . && CGO_ENABLED=0 go test ./...

# 仅跑单元测试
CGO_ENABLED=0 go test ./...
```

<details>
<summary>查看项目目录结构与进阶测试命令</summary>

代码遵循严格的单向分层依赖：`main → ui/root → ui/* → app → 领域与平台适配包`。

| 路径 | 职责 |
|---|---|
| `main.go` / `mygo.json` | 桌面入口（调用 `root.Run()`）与打包 / 权限 / `.jat` 关联配置 |
| `cmd/jat` | `.jat` 插件包命令行工具（`pack` / `inspect` / `install`） |
| `cmd/liquidglass-demo` | 液态玻璃 vs 磨砂材质 UI 演示程序 |
| `internal/app` | 应用状态、Agent 循环、工具/命令/MCP/插件/语音/IM 编排与视图测试 |
| `internal/ui/*` | 原生 UI 分包（`kit`、`root`、`chat`、`composer`、`sidebar`、`rail`、`explorer`、`terminal`、`subagent`、`settings`、`call`） |
| `internal/{asr,voiceio,sherpac}` | MyGo 原生模块：系统听写、全双工音频与 AEC、Rust 常驻本地语音推理桥 |
| `internal/voice/{recorder,sherpa,speech,turn}` | 录音、离线资产校验下载、流式预合成播报与双层判停状态机 |
| `internal/{im,plugins,mcp,skills,agents}` | 消息通道、插件平台、MCP、技能与子代理定义 |
| `internal/{chat,config,store,llm,tools,tool,prompt,logx,sse,textutil,execenv,version}` | 领域模型、多协议 LLM、SQLite 存储、工具执行与基础设施 |
| `tools/vscode-kubai-icons` | 随仓维护的 VS Code 图标预览扩展 |

```bash
# 原生模块检查（修改原生代码时按包执行）
go tool mygo native check internal/asr
go tool mygo native check internal/voiceio
go tool mygo native check internal/sherpac

# 视觉截图测试（输出至 /tmp/*.png）
CGO_ENABLED=0 go test -tags visual -run TestVisual ./internal/app/

# 真实接口冒烟（读取 ~/.jagent/config.json，消耗模型额度）
go test -tags live -run TestLiveExchange -v ./internal/app/
go test -tags live -run TestLiveToolCall -v ./internal/app/
go test -tags live -run TestLiveImageExchange -v ./internal/app/
```

更细粒度的协作边界与子系统规则见 [AGENTS.md](AGENTS.md) 及各包级 `internal/*/AGENTS.md`。

</details>

---

## 致谢

- [egoist/mygo](https://github.com/egoist/mygo) — 原生跨平台 GPU UI 框架与原生模块工具链
- [mygo-kubai-icons](https://github.com/JieSmart/mygo-kubai-icons) / [Kubai Icons](https://github.com/kubai087/kubai-icons) — 线稿图标与悬停动效（MIT，见 [licenses/kubai-icons.txt](licenses/kubai-icons.txt)）
- [k2-fsa/sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx) — 本地离线语音识别、VAD 与多语 TTS 推理引擎
