---
name: create-plugin
description: 创建、校验与打包 JAgent 插件（.jat），涵盖声明式组件、Node/Exec 插件进程、设置项、三处界面入口与大模型列表 API
---

# 创建 JAgent 插件

当用户希望新建、修改、校验或打包一个 JAgent 插件时，遵循本指南。优先调用插件创建器的结构化工具（`plugin__plugin-creator__scaffold_plugin`、`plugin__plugin-creator__validate_plugin`、`plugin__plugin-creator__pack_jat`、`plugin__plugin-creator__get_host_models`）；若因环境未安装 Node.js 或插件已停用而无法运行，可直接按以下规范读写文件，并使用应用内的 `/plugins pack <name>` 命令或「设置 → 插件 → 打包」按钮导出 `.jat`（源码开发环境也可使用 `cmd/jat`）。

## 1. 目录与清单规范（`plugin.json`）

插件目录名必须与 `plugin.json` 中的 `name` 完全一致（匹配 `^[a-z0-9][a-z0-9._-]{0,63}$`）：

```text
<plugin-name>/
  plugin.json
  skills/<skill-name>/SKILL.md    # 可选：声明式技能
  agents/<agent-name>.md          # 可选：声明式子代理
  main.js | bin/<binary>          # 可选：可执行进程（需同时写 main 与 runtime）
```

完整 `plugin.json` 字段速查：
- `name`（必填）、`version`（如 `"1.0.0"`，缺省 `"0.0.0"`，不含路径分隔符或 `..`）、`description`。
- `engines.jagent`：仅支持严格三段版本号 `^x.y.z`（同主版本且不低于）或精确 `x.y.z`（不接受前导 `v` 或预发布后缀）。
- `skills` / `agents` / `main`：必须是插件根目录内的相对路径，不允许绝对路径、`..` 越界或指向目录外的符号链接。
- `runtime`：`"node"` 或 `"exec"`，必须与 `main` 同时出现。
- `mcpServers`：可选的 MCP 服务器定义（仅在进程内合并，不写回 `config.json`，与代码组件共用信任闸门）。
- `grants`：仅允许 `"sessions.read"`、`"sessions.write"`、`"notifications"`。
- `hooks`：仅允许 `SessionStart`、`UserPromptSubmit`、`PreToolUse`、`PermissionRequest`、`PostToolUse`、`PostToolUseFailure`、`Stop`。
- `settings`：插件自有设置项数组；`key` 匹配 `^[A-Za-z][A-Za-z0-9._-]{0,63}$` 且不可重复；`default` 必须与 `type` 匹配。支持 5 种类型：
  - `string` / `bool` / `int`（支持 `min`/`max`，需满足 `min <= max` 且默认值落在区间内） / `path` / `model`（`""` 表示跟随 JAgent 默认模型，非空为 `"<providerId>/<modelId>"`）。
  - 设置值持久化在 `~/.jagent/plugin-settings/<插件名>.json`，修改后宿主会自动重启插件进程使其生效。
- `settingsUI`：控制插件设置入口与展示位置：
  - `title`：入口显示名（缺省插件名）。
  - `icon`：图标名，支持 `puzzle`、`sparkles`、`settings`、`blocks`、`terminal`、`folder`、`file`、`file-text`、`file-image`、`lightbulb`、`brain`、`feather`、`mic`、`phone`、`message-square-dot`、`list-check`、`sun`、`shield-half`、`archive`、`pencil`、`clock-fading`、`audio-waveform`、`paperclip`、`send`、`hand`（未知名称回落 `puzzle`）。
  - `entries`：可选 `["settings", "sidebar", "topRight"]` 的任意子集，分别在设置页左栏、主窗口左侧导航栏、右上角图标区增加入口。
  - `inline`：布尔值，决定是否在「设置 → 插件」的插件卡片内显示可展开的「设置」按钮（未写时按是否有 `settings` 自动决定）。
- `mention`：控制插件是否允许在聊天输入框中通过 `@` 唤出补全列表并被点名使用（默认关闭）：
  - 简写：`"mention": true`（或 `false`）；
  - 对象：`{"enabled": true, "name": "别名（可选）", "description": "说明（可选）", "icon": "图标（可选）", "prompt": "被点名时注入给模型的说明（可选）"}`。

## 2. 插件进程协议（JSON-RPC 2.0 over stdio）

每行一条 JSON；**对无 `id` 的通知不得回复响应**；退出前应先等待 stdout 刷新完毕再退出：

- **宿主 → 插件**：
  - `lifecycle/activate`：`{ name, version, root, workspace, settings?, settingsFile? }`（10 秒激活上限）。
  - `lifecycle/deactivate`：`{}`（3 秒关闭上限，之后强杀）。
  - `tools/list` → 返回 `{ tools: [{ name, description, inputSchema, readOnly?, mutating?, network?, destructive? }] }`。注意：未标 `readOnly: true` 的工具默认按 `mutating: true` 处理，在计划模式下会被过滤。
  - `tools/call`：`{ name, arguments }` → 返回 `{ content: [{ type: "text", text }], isError? }`。
  - `hook/run`：`{ event, payload, deadlineMs }` → 返回 `{ decision: "allow|ask|deny", text?, continue? }`（单次与整链总预算 5 秒；决策只能收紧 `allow < ask < deny`；载荷上限 8KB；`Stop` 最多继续 3 次）。
  - `notifications/cancelled`（通知，无 `id`）：`{ requestId, reason }`，宿主取消在途请求时发送，插件不得回复。
- **插件 → 宿主**：
  - `notifications/tools/list_changed`（通知，无 `id`）：通知宿主重新拉取 `tools/list`。
  - `models/list`：读取 JAgent 当前配置的全部大模型与默认模型（不含 API Key），返回 `{ default, models }`。
  - `models/get`：`{ ref?: "" | "default" | "<providerId>/<modelId>" }`，解析指定模型或跟随默认模型。
  - 需 `grants` 并经用户授权的通道（拒绝时错误消息带 `[code] 中文说明` 前缀，如 `[grant_not_declared]`、`[grant_not_approved]`、`[not_owner]`）：
    - `sessions/list`（`sessions.read`）→ `{ sessions: [{ id, title, updatedAt, archived }] }`
    - `sessions/read`（`sessions.read`）：`{ id, limit? }` → `{ id, title, updatedAt, messages, metrics? }`（正文单条截断 8KB，最多 200 条）
    - `sessions/send`（`sessions.write`）：`{ id, text }` → `{ id, messageId, delivered }`
    - `sessions/update`（`sessions.write`）：`{ id, messageId, text }` → `{ id, messageId, updated }`（仅允许更新本插件自己写入的消息）
    - `notifications/show`（`notifications`）：`{ title?, body? }` → `{ shown, id }`（限流 1 条/分钟、20 条/24 小时）

## 3. 标准创建流程

1. 明确需求：插件名、是纯声明式（技能/子代理）还是带可执行工具/Hook、是否需要 `settings`（含模型选择）、`settingsUI` 入口位置与 `@mention`。
2. 如需参考用户当前配置的大模型或插件创建器的「辅助模型」设置，先调用 `get_host_models`（不传 `ref` 会同时返回 `configuredSettingModel` 与模型列表）。
3. 调用 `scaffold_plugin` 生成初始目录，或按规范手动创建。
4. 实现具体工具、技能或子代理逻辑；如需使用大模型配置，务必通过 `models/list` / `models/get` API，严禁直接读取 `~/.jagent/config.json`。
5. 调用 `validate_plugin` 确认零错误、无意外未知字段警告。
6. 调用 `pack_jat`（或 `/plugins pack <name>`）打包为 `.jat` 插件包（体量上限：2000 文件、单文件 50 MiB、总大小 100 MiB，不含符号链接）；用户可直接双击 `.jat`、拖入 JAgent 窗口或在「设置 → 插件」点「安装插件」跨设备安装运行。
