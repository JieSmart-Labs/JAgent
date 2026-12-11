# internal/plugins

插件的发现与清单校验。本包只处理**声明式组件**（技能、子代理、MCP 服务器）；可执行组件（`main` + `runtime`）在前期只做清单校验，不启动进程。

## 职责边界

- 读 `plugin.json`、校验清单、把诊断分类成 `ok` / `invalid` / `incompatible`。
- 扫描插件目录，同名先到先得（工作区胜过用户目录）。
- 把清单里的组件路径交给调用方；本包不读 `SKILL.md`、不解析子代理定义、不连接 MCP。
- 不 import `internal/app`、任何 `internal/ui` 包，也不 import `internal/mcp`。

`internal/app/plugins.go` 是唯一调用点：它把本包的结果并进 `App.Skills`、`App.Agents` 与 MCP 服务器列表。

## 目录结构

```
~/.jagent/plugins/<name>/            # 用户级
<workspace>/.jagent/plugins/<name>/  # 工作区级（优先级更高）
  plugin.json
  skills/<skill>/SKILL.md
  agents/<agent>.md
  main.js | ./bin/<binary>           # 可选，前期不运行
```

发现顺序由 `Roots(workspace, home)` 给出：工作区在前，用户目录在后。`Discover` 遍历时只认目录，隐藏目录与非目录跳过；同名插件后到者被跳过并记一条 `Verbosef`。

## 清单校验

`ParseManifest(dirName, dir, data)` 返回 `(Manifest, State, []Diagnostic)`。校验规则：

| 字段 | 规则 |
|---|---|
| `name` | 必填，匹配 `^[a-z0-9][a-z0-9._-]{0,63}$`，且必须等于目录名 |
| `version` | 缺省 `0.0.0` |
| `skills` / `agents` / `main` | 必须是插件根内的相对路径；绝对路径与 `..` 越界都判非法，并把该字段清空（保证调用方不会读到目录外） |
| `runtime` | 只接受 `node` / `exec`；`main` 与 `runtime` 必须同时给出 |
| `grants` | 只接受 `sessions.read` / `sessions.write` / `notifications` |
| `engines.jagent` | 只支持 `^x.y.z`（同主版本且不低于）与精确 `x.y.z`；不符时状态是 `incompatible`，组件不加载 |

诊断的 `Field` 是清单里的字段路径（如 `mcpServers.demo.command`），`Problem` 是中文原因。调用方只按 `State` 决定是否使用组件，不使用 `Manifest` 里可能残留的字段。

## 组件并入

- `Skills(list)` / `Agents(list)` 返回插件声明且存在于目录里的路径，由调用方追加到自带目录**末尾**，因此同名技能与子代理由工作区、用户目录先到先得，插件最弱。
- `MergeMCP(configured, list)` 返回配置在前、插件在后的合并列表；同名时配置胜出，插件那条被跳过并返回一条诊断。**合并结果不写回 `config.json`**——配置是持久化契约，卸载插件后不该留孤儿条目。
- `ComponentCount` 供 `/plugins` 与设置页统计；`NameForPath` 给某个技能或子代理路径反查所属插件。

## 测试

`go test ./internal/plugins`。表驱动覆盖清单分类（合法最小、完整、各类非法、版本不兼容）、发现顺序与重名、MCP 合并且配置胜出、组件目录统计。所有涉及目录的测试用 `t.TempDir()`，不读写真实 `~/.jagent`。

## 后续阶段（未实现）

插件进程（JSON-RPC over stdio）、`tools/list` / `tools/call`、7 个 hook 事件、`grants` 校验与授权弹框、会话通道与系统通知都在前期其他阶段，见 `docs/specs/plugin-platform/`。
