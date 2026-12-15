---
name: create-plugin
description: 创建、校验与打包 JAgent 插件（.jat），涵盖声明式组件、Node/Exec 插件进程、设置项、三处界面入口与大模型列表 API
---

# 创建 JAgent 插件

当用户希望新建、修改、校验或打包一个 JAgent 插件时，遵循本指南。如果插件创建器的工具进程已获信任并运行，优先调用其结构化工具（`plugin__plugin-creator__scaffold_plugin`、`plugin__plugin-creator__validate_plugin`、`plugin__plugin-creator__pack_jat`、`plugin__plugin-creator__get_host_models`）；若未运行，可直接按以下规范读写文件并使用 `/plugins pack` 或 `go run ./cmd/jat pack` 打包。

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
- `name`（必填）、`version`（如 `"1.0.0"`）、`description`、`engines.jagent`（支持 `^x.y.z` 或精确 `x.y.z`）。
- `skills` / `agents` / `main`：必须是插件根目录内的相对路径，不允许绝对路径或 `..` 越界。
- `runtime`：`"node"` 或 `"exec"`，必须与 `main` 同时出现。
- `mcpServers`：可选的 MCP 服务器定义（仅在进程内合并，不写回 `config.json`）。
- `grants`：仅允许 `"sessions.read"`、`"sessions.write"`、`"notifications"`。
- `hooks`：仅允许 `SessionStart`、`UserPromptSubmit`、`PreToolUse`、`PermissionRequest`、`PostToolUse`、`PostToolUseFailure`、`Stop`。
- `settings`：插件自有设置项数组，支持 5 种类型：
  - `string` / `bool` / `int`（支持 `min`/`max`） / `path` / `model`（`""` 表示跟随 JAgent 默认模型，非空为 `"<providerId>/<modelId>"`）。
- `settingsUI`：控制插件设置入口与展示位置：
  - `title`：入口显示名（缺省插件名）。
  - `icon`：图标名（如 `puzzle`、`sparkles`、`settings`、`blocks`、`terminal`、`lightbulb`、`brain`、`folder`、`feather`）。
  - `entries`：可选 `["settings", "sidebar", "topRight"]` 的任意子集，分别在设置页左栏、主窗口左侧导航栏、右上角图标区增加入口。
  - `inline`：布尔值，决定是否在「设置 → 插件」的插件卡片内显示可展开的「设置」按钮（未写时按是否有 `settings` 自动决定）。
- `mention`：控制插件是否允许在聊天输入框中通过 `@` 唤出补全列表并被点名使用（默认关闭）：
  - 简写：`"mention": true`（或 `false`）；
  - 对象：`{"enabled": true, "name": "别名（可选）", "description": "说明（可选）", "icon": "图标（可选）", "prompt": "被点名时注入给模型的说明（可选）"}`。

## 2. 插件进程协议（JSON-RPC 2.0 over stdio）

每行一条 JSON：
- **宿主 → 插件**：
  - `lifecycle/activate`：`{ workspace, root, version, settings?, settingsFile? }`
  - `lifecycle/deactivate`：`{}`
  - `tools/list` → 返回 `{ tools: [{ name, description, readOnly?, inputSchema }] }`
  - `tools/call`：`{ name, arguments }` → 返回 `{ content: [{ type: "text", text }], isError? }`
  - `hook/run`：`{ event, payload, deadlineMs }` → 返回 `{ decision: "allow|ask|deny", text?, continue? }`
- **插件 → 宿主**：
  - `models/list`：读取 JAgent 当前配置的全部大模型与默认模型（不含 API Key）。
  - `models/get`：`{ ref?: "" | "default" | "<providerId>/<modelId>" }`，解析指定模型或跟随默认模型。
  - `sessions/list`、`sessions/read`、`sessions/send`、`sessions/update`、`notifications/show`（需声明对应 `grants` 并经用户授权）。

## 3. 标准创建流程

1. 明确需求：插件名、是纯声明式（技能/子代理）还是带可执行工具/Hook、是否需要 `settings`（含模型选择）与 `settingsUI` 入口位置。
2. 调用 `scaffold_plugin` 生成初始目录，或按规范手动创建。
3. 实现具体工具、技能或子代理逻辑；如需使用大模型配置，务必通过 `models/list` / `models/get` API，严禁直接读取 `~/.jagent/config.json`。
4. 调用 `validate_plugin` 确认零错误、无意外未知字段警告。
5. 调用 `pack_jat`（或 `/plugins pack <name>`）打包为 `.jat` 插件包；用户可直接双击 `.jat`、拖入 JAgent 窗口或在「设置 → 插件」点「安装插件」跨设备安装运行。
