---
name: create-plugin
description: 引导需求并创建、校验、调试与打包 JAgent 插件（.jat），完整涵盖纯技能、子代理、MCP、Node/Exec 进程、7 个 Hook、宿主通道、进度状态卡、设置项与界面入口
---

# 创建 JAgent 插件完整指南

当用户希望新建、改造、校验、调试或打包一个 JAgent 插件时，遵循本指南。优先调用插件创建器的结构化工具（`plugin__plugin-creator__scaffold_plugin`、`plugin__plugin-creator__validate_plugin`、`plugin__plugin-creator__pack_jat`、`plugin__plugin-creator__get_host_models`）；若环境未安装 Node.js 或插件已停用导致工具不可用，按本指南直接读写文件，并通过 `/plugins pack <name>` 或「设置 → 插件 → 打包」导出 `.jat`（源码开发环境亦可使用 `cmd/jat`）。

---

## 1. 动手前：需求访谈与方案确认（最重要）

**不要在需求模糊时直接套默认 `node` 模板开写。**

- 若用户已经说清目标、形态、交互与交付方式：简短复述一次 5 行方案摘要即可动手。
- 若用户只给了宽泛想法（例如“帮我写个日报插件”“做个代码审查插件”“想拦截危险命令”）：**先用一轮精简、友好的提问把关键决策对齐**，每个问题给出你的**推荐默认值**，让用户只需回复“按推荐来”或挑着改几项即可开始。

围绕以下 **6 个维度**按需澄清（用户已明确的不重复问）：

1. **核心目标与产出形式**：解决什么问题？结果是直接聊天回复、读写工作区文件、在对话流插进度状态卡（带可点链接）、还是发桌面通知？
2. **插件形态（尽量选最轻的）**：
   - 仅领域规范/步骤指导 → **纯 Skill**（免写代码、免信任确认）
   - 需要独立上下文的专职角色 → **Subagent 子代理**
   - 已有现成 MCP 服务 → **声明式 `mcpServers`**
   - 需要自定义工具、外部 API、本地逻辑或事件拦截 → **Node.js 进程** 或 **Exec 编译型进程**
3. **触发与唤起方式**：
   - 用户在输入框输入 `@插件名` 主动唤出（`mention` + 别名/提示词）？
   - 对话中由模型按需自动调工具或 `$技能`？
   - 在发消息、调工具、审批或回合结束时自动触发 `hooks`？
4. **界面与配置（长什么样）**：
   - 需要哪些配置项（文本 `string` / 开关 `bool` / 整数 `int` / 路径 `path` / 模型选择 `model`）？
   - 设置入口放在哪：默认「设置 → 插件」卡片内展开（`inline`），还是额外挂到设置左栏（`settings`）、主窗口左侧导航（`sidebar`）、右上角图标区（`topRight`）？显示什么名称与图标？
5. **宿主能力与权限边界**：
   - 是否需要读会话列表/历史（`sessions.read`）、往对话写消息或进度状态卡（`sessions.write`）、发桌面通知（`notifications`）？
   - 是否需要读取 JAgent 的大模型列表与默认模型（`models/list` / `models/get`，无需额外 `grants`）？
6. **交付与安装位置**：
   - 仅当前项目生效（`<workspace>/.jagent/plugins/<name>`）、个人全局生效（`~/.jagent/plugins/<name>`），还是先在工作区/指定目录生成源码并打成跨设备分发的 `.jat` 包？

确认后，先给出简明方案（插件名、形态、包含组件、所需 `grants`/`hooks`、设置与入口、产物路径），再调用工具落地。

---

## 2. 五大插件方向与选型决策

| 方向 | 必需清单字段 | 是否需信任弹窗 | 适用场景 | 能力边界 |
| :--- | :--- | :---: | :--- | :--- |
| **纯技能（Skill）** | `skills` | 否 | 领域知识、Prompt 工作流、规范约束、固定输出模板 | 零运行依赖，最易分发；可配合 `mention: true` 通过 `@插件名` 直接注入技能正文 |
| **子代理（Agent）** | `agents` | 否 | 需要独立上下文/角色隔离的调研或执行任务（只读审查、专职构建） | 通过 `@子代理名` 或 `task` 工具调用；不可嵌套再调 `task` |
| **MCP 集成** | `mcpServers` | 是 | 封装现有 stdio / Streamable HTTP MCP 服务器并附带使用技能 | 仅进程内合并，不写回 `config.json`；与用户已有配置同名时用户配置胜出 |
| **Node.js 进程** | `main` + `runtime: "node"` | 是 | 自定义工具、Hook 拦截、读写会话、进度状态卡、系统通知、轻量本地脚本 | 零编译、跨平台开发最快；依赖用户机器 PATH 中存在 `node` |
| **可执行进程（Exec）** | `main` + `runtime: "exec"` | 是 | Go/Rust/Python/Shell 编译产物或独立二进制，避免依赖 Node.js | 需注意跨 OS/架构二进制兼容与 POSIX 可执行位（`.jat` 会保留） |

> 组合使用很常见：例如「`Node` 工具进程 + `skills` 使用指南 + `mention` 快捷唤出」，或「`mcpServers` + `skills` 操作规范」。

---

## 3. 目录结构与 `plugin.json` 全量规范

插件目录名必须与 `plugin.json` 中的 `name` 完全一致（匹配 `^[a-z0-9][a-z0-9._-]{0,63}$`）：

```text
<plugin-name>/
  plugin.json                     # 必填：插件清单
  skills/<skill-name>/SKILL.md    # 可选：声明式技能（可多个）
  agents/<agent-name>.md          # 可选：声明式子代理（可多个）
  main.js | bin/<binary>          # 可选：可执行入口（需同时声明 main 与 runtime）
```

### 顶层字段速查（不要写未知顶层字段，否则宿主会产生警告）
- `name`（必填）：插件唯一标识，须等于目录名。
- `version`：版本号字符串（缺省 `"0.0.0"`，不得含 `/`、`\` 或 `..`）。
- `description`：简短中文或英文说明。
- `engines.jagent`：兼容版本约束，**仅支持**严格三段 `^x.y.z`（同主版本且不低于）或精确 `x.y.z`（不接受 `>=`、前导 `v` 或预发布后缀）。
- `skills` / `agents` / `main`：插件根目录内的相对路径；禁止绝对路径、`..` 越界或指向目录外的符号链接。
- `runtime`：`"node"` 或 `"exec"`，必须与 `main` 同时出现。
- `mcpServers`：可选 MCP 服务器映射（结构见第 4 节）。
- `grants`：仅允许 `"sessions.read"`、`"sessions.write"`、`"notifications"`。
- `hooks`：仅允许 7 个事件名（见第 6 节），重复项自动去重。
- `settings`：插件自有设置项数组；`key` 匹配 `^[A-Za-z][A-Za-z0-9._-]{0,63}$` 且不可重复；`default` 必须与 `type` 严格匹配：
  - `string`（单行文本）、`bool`（开关）、`int`（整数，支持 `min`/`max`，需 `min <= max` 且默认值落在区间内）、`path`（路径文本）、`model`（模型选择：`""` 表示跟随 JAgent 默认模型，非空为 `"<providerId>/<modelId>"`）。
  - 持久化位置：`~/.jagent/plugin-settings/<插件名>.json`（`0600`）；用户在设置页修改后，宿主会自动重启该插件进程使其在 `lifecycle/activate` 拿到新值。
- `settingsUI`：控制设置入口展示位置：
  - `title`：入口标题（缺省插件名）。
  - `icon`：白名单图标名，共 25 个：`puzzle`、`sparkles`、`settings`、`blocks`、`terminal`、`folder`、`file`、`file-text`、`file-image`、`lightbulb`、`brain`、`feather`、`mic`、`phone`、`message-square-dot`、`list-check`、`sun`、`shield-half`、`archive`、`pencil`、`clock-fading`、`audio-waveform`、`paperclip`、`send`、`hand`（未知名称回落 `puzzle`）。
  - `entries`：`["settings", "sidebar", "topRight"]` 的任意子集（分别对应设置页左栏、主窗口左侧导航栏、右上角图标区）。
  - `inline`：布尔值，控制「设置 → 插件」卡片内是否显示可展开设置（缺省时有 `settings` 则为 `true`）。
- `mention`：是否允许在输入框通过 `@` 唤出补全并点名使用（默认关闭）：
  - 布尔简写：`"mention": true` / `false`；
  - 对象形态：`{"enabled": true, "name": "别名（须匹配 name 规则）", "description": "说明", "icon": "图标名", "prompt": "被点名时注入给模型的指令"}`。
  - 被 `@` 点名时，宿主会自动把该插件自带的技能全文、声明的 `prompt` 以及已注册的工具名一并注入本轮系统提示。

---

## 4. 声明式组件详解（Skills / Agents / MCP）

### 4.1 技能（`skills/<skill-name>/SKILL.md`）
```markdown
---
name: my-skill
description: "一句话说明何时触发此技能与它能做什么"
---

# 技能标题

正文上限 64 KB（超出会被截断）。
```
- 触发方式：用户输入 `$my-skill`、模型调用 `skill` 工具、或通过 `@插件名` 点名所属插件自动注入。
- 优先级：工作区 `.agents/skills` > 用户 `~/.jagent/skills` / `~/.agents/skills` > 插件技能（同名先到先得）。

### 4.2 子代理（`agents/<agent-name>.md`）
```markdown
---
name: my-reviewer
description: "只读审查变更并输出风险清单"
type: explore
tools: read_file, glob, grep
model: openai/gpt-4o
---

你是专门负责代码审查的子代理……（正文上限 64 KB）
```
- `type`：`explore`（固定只读四件套 `read_file`/`list_dir`/`glob`/`grep`）或 `general`（默认，除 `task` 外全部已注册工具，含 MCP 与插件工具）。
- `tools`（可选）：自定义工具白名单，支持逗号、顿号、空格、制表符或 `|` 分隔；留空按 `type` 取默认集合；`task` 永不下发给子代理。
- `model`（可选）：`"provider/model"` 或 `"provider:model"`；留空跟随子代理默认模型设置。
- 触发方式：输入框行首 `@my-reviewer 任务描述`，或主代理经 `task` 工具委派。

### 4.3 MCP 服务器（`plugin.json` 的 `mcpServers`）
```json
"mcpServers": {
  "my-stdio": {
    "transport": "stdio",
    "command": "npx",
    "args": ["-y", "@example/mcp-server"],
    "env": { "LOG_LEVEL": "error" },
    "enabled": true
  },
  "my-http": {
    "transport": "http",
    "url": "https://example.com/mcp",
    "headers": { "X-Client": "jagent" }
  }
}
```
- `type` 可作为 `transport` 别名；`enabled` 缺省 `true`。
- 仅在进程内合并，**不会写回 `~/.jagent/config.json`**；同名时用户自己的配置胜出；与代码组件共用信任确认闸门。

---

## 5. 插件进程协议（JSON-RPC 2.0 over stdio）

每行一条 JSON（换行分隔）；**`stdout` 专用于协议帧，严禁 `console.log` 或普通打印**（调试日志一律写 `stderr`）。
- **通知规则**：无 `id` 的消息（如 `notifications/cancelled`）绝不回复响应。
- **优雅退出**：收到 `lifecycle/deactivate` 后必须等 `stdout` 写回 `{ ok: true }` 回调完成再退出进程。

### 宿主 → 插件
- `lifecycle/activate`（10s 超时）：params 为 `{ name, version, root, workspace, settings?, settingsFile? }`。注意：`workspace` 为空串表示用户当前未打开工作区，不得把 `root`（插件目录）误当成用户工作区。
- `lifecycle/deactivate`（3s 超时后强杀）：params 为 `{}`。
- `tools/list`：返回 `{ tools: [{ name, description, inputSchema, readOnly?, mutating?, network?, destructive? }] }`。
  - **计划模式规则**：未设 `readOnly: true` 的工具默认按 `mutating: true` 处理，在计划模式下会被过滤；只读查询工具务必显式标 `readOnly: true`。
  - **命名与上限**：宿主对外注册为 `plugin__<插件名>__<工具名>`（非法字符转 `_`、总长截断至 64 字符）；全局插件工具总数上限 64 个，超出按字典序截断。
- `tools/call`：params 为 `{ name, arguments }`，返回 `{ content: [{ type: "text", text }], isError? }`。务必校验 `name`，未知工具返回 `isError: true`。
- `hook/run`：见第 6 节。
- `notifications/cancelled`（通知，无 `id`）：`{ requestId, reason }`，宿主取消调用时下发。

### 插件 → 宿主
- `notifications/tools/list_changed`（通知，无 `id`）：通知宿主重新拉取 `tools/list`。
- `models/list`、`models/get`、`sessions/*`、`notifications/show`：见第 7 节。

---

## 6. 七大 Hook 事件载荷与返回语义

宿主向声明了对应 `hooks` 的运行中插件串行发送 `hook/run`，params 为 `{ event, payload, deadlineMs }`，插件返回 `{ decision?: "allow"|"ask"|"deny", text?: string, continue?: boolean }`：

| 事件名 | 触发时机 | 实际 `payload` 字段 | 生效返回值与约束 |
| :--- | :--- | :--- | :--- |
| `SessionStart` | 回合开始前 | `{ workspace, conversation }` | 仅观察；`deny` 被忽略 |
| `UserPromptSubmit` | 用户提交消息前 | `{ prompt, workspace }` | `deny` 阻断发送并显示 `text` 原因，保留用户草稿 |
| `PreToolUse` | 工具审批判定前 | `{ tool, arguments, workspace }` | 只能收紧（`allow < ask < deny`）；`ask` 强制审批；`deny` 拒调并把 `text` 反馈模型 |
| `PermissionRequest` | 即将弹审批框前 | `{ tool, arguments, workspace }` | 仅 `deny` 生效（代用户拒绝并以 `text` 说明） |
| `PostToolUse` | 工具成功返回后 | `{ tool, arguments, workspace, result }` | 不可阻断；非空 `text` 改写工具输出（上限 32KB） |
| `PostToolUseFailure` | 工具失败返回后 | `{ tool, arguments, workspace, error }` | 不可阻断；非空 `text` 改写错误文本（上限 32KB） |
| `Stop` | 回合无待调工具将结束时 | `{ workspace, conversation }` | `continue: true` 触发再跑一轮（每回合最多 3 次） |

**安全与预算硬约束**：
- 单次与整条 Hook 链共享 **5 秒**总预算，超时/报错按 `allow` 放行，防止卡死界面。
- `payload` 内长字符串自动截断至 **8KB**；`arguments` 中的敏感键（`authorization`/`api_key`/`token`/`secret`/`password` 等）及文本里的 `Authorization:`、`sk-...` 会被宿主自动替换为 `（已隐藏）`。
- 主对话与子代理的工具调用均会触发 `PreToolUse` / `PermissionRequest` / `PostToolUse` / `PostToolUseFailure`，输入框提交（含 `@子代理`）均会触发 `UserPromptSubmit`。

---

## 7. 宿主通道、大模型 API 与进度状态卡

### 7.1 大模型只读 API（无需 `grants`，不含任何 API Key）
- `models/list` → `{ default: ModelEntry | null, models: ModelEntry[] }`
  - `ModelEntry` 含 `{ ref, providerId, providerName, modelId, name, protocol, context?, output?, efforts?, isDefault }`。
- `models/get`：`{ ref?: "" | "default" | "<providerId>/<modelId>" }` → `{ followDefault, fallback?, model }`。
- **红线**：严禁插件直接读取 `~/.jagent/config.json`。

### 7.2 需 `grants` 声明且经用户批准的通道
未声明返回 `[grant_not_declared]`，用户拒绝返回 `[grant_not_approved]`，插件应按开头 `[code]` 分支而不要匹配中文文案：

- `sessions/list`（需 `sessions.read`）→ `{ sessions: [{ id, title, updatedAt, archived }] }`
- `sessions/read`（需 `sessions.read`）：`{ id, limit? }`（默认 50，上限 200）→ `{ id, title, updatedAt, messages: [{ role, text, createdAt, truncated? }], metrics? }`
  - 正文单条截断 8KB（不含思考、工具原文与图片）；仅当前前台会话附带 `metrics`（`contextPercent`、`inputTokens`、`outputTokens`、`cacheHitPercent`、`rounds`、`toolCalls`、`sessionInput`、`sessionOutput`）。
- `sessions/send`（需 `sessions.write`）：`{ id, text }` → `{ id, messageId, delivered }`
  - 写入消息带 `Source = "plugin:<插件名>"`，界面标注「来自插件 `<名>`」，且**自动跳过模型请求历史**（不污染上下文）。
- `sessions/update`（需 `sessions.write`）：`{ id, messageId, text }` → `{ id, messageId, updated }`
  - 仅允许更新本插件自己写入的消息，试图改他人消息返回 `[not_owner]`。
- `notifications/show`（需 `notifications`）：`{ title?, body? }` → `{ shown, id }`
  - 标题自动加「`<插件>` · 」前缀；限流 **1 条/分钟、20 条/滚动 24 小时**。

### 7.3 聊天流「两阶段进度状态卡」约定
插件做耗时任务时，先 `sessions/send` 写入以 `[进行中]` 开头的短文本并保存 `messageId`，完成后用 `sessions/update` 原地改写为 `[完成]` 或 `[失败]`：
- `[进行中] 正在生成日报…` → 渲染为带旋转加载指示的瘦状态卡；
- `[完成] 日报已生成：https://example.com/report/123` → 渲染为勾选状态卡，正文里的 `http(s)` 链接自动可点击；
- `[失败] 远端接口超时，请稍后重试` → 渲染为红色警示状态卡。

---

## 8. 典型插件场景配方

- **A. 领域规范 / 提示词工作流型**：纯 `skills/<name>/SKILL.md` + `mention: true`（可选 `agents/<name>.md`）→ 零代码、免信任、立即可用。
- **B. 异步任务 + 状态卡 + 通知型**：`node` 进程 + `grants: ["sessions.write", "notifications"]` + `settings`（含 `model` 与配置项）→ 工具/Hook 触发后先发 `[进行中]` 状态卡，后台完成后 `sessions/update` 为 `[完成]` 并按需发系统通知。
- **C. 安全护栏 / 审计拦截型**：`node` 进程 + `hooks: ["UserPromptSubmit", "PreToolUse", "PostToolUse"]` → 在 `PreToolUse` 针对高危参数返回 `ask`/`deny`，在 `PostToolUse` 脱敏或标注输出。
- **D. 外部工具 / MCP 封装型**：`mcpServers` + `skills` 使用指南 + `mention: true` → 让用户一键导入 MCP 服务并附带最佳实践。

---

## 9. 完整构建、校验、调试与交付流程

1. **需求对齐**：按第 1 节确认 6 个维度，必要时调用 `get_host_models`（不传 `ref` 可同时拿到 `configuredSettingModel` 与宿主可用模型列表）。
2. **生成脚手架**：调用 `scaffold_plugin`（按需传 `mode`、`includeSkill`、`includeAgent`、`grants`、`hooks`、`entries`、`mention`、`targetDir`）。
3. **实现核心逻辑**：编写技能、子代理、MCP 配置或进程代码；确保所有调试输出走 `stderr`，工具正确标注 `readOnly`，网络/文件调用带超时与友好中文报错。
4. **严格校验**：调用 `validate_plugin`，确认 `errors` 为空、无意外 `warnings`。
5. **打包分发**：调用 `pack_jat`（或应用内 `/plugins pack <name>`），生成 `.jat`（上限：2000 文件、单文件 50 MiB、总大小 100 MiB、禁止符号链接）。
6. **安装与调试排障**：
   - 本地联调目录：`<workspace>/.jagent/plugins/<name>`（项目级，优先级最高）或 `~/.jagent/plugins/<name>`（用户级）；修改后在聊天框运行 `/plugins reload` 即可热重载。
   - 跨设备安装：双击 `.jat`、拖入 JAgent 窗口、或「设置 → 插件 → 安装插件」。
   - 排障定位：启动环境变量需同时设 `JAGENT_LOG_LEVEL=2` 与 `JAGENT_LOG_MCP_STDERR=1` 才能在日志中看到插件 `stderr`（日志位于系统 `PathLogs/jagent.log`，macOS 为 `~/Library/Logs/JAgent/jagent.log`，Linux 为 `~/.local/state/jagent/logs/jagent.log` 或对应 XDG 日志目录）；若进程 5 分钟内连续崩溃 3 次会熔断为 `stopped`，修复后运行 `/plugins reload` 恢复。
   - 交付时向用户清楚说明：产出路径、安装方式、以及首次启用会涉及哪些信任确认与 `grants` 通道授权。
