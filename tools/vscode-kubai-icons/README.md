# Kubai Icons Preview

在 Go 源码里直接看到 `github.com/JieSmart/mygo-kubai-icons` 的 **line** 图标，不用再去翻图标库或网站。

打开 `internal/ui/kit/icons.go` 时，每个 `IconXxx = line.Xxx()` 行的行号后面、代码前面会出现对应图标：

```go
var (
	🟦 IconPlus             = line.Plus()
	🟦 IconChevronDown      = line.ChevronDown()
	🟦 IconSend             = line.Send()
)
```

- **点击图标**：在光标处弹出 VS Code 原生悬停浮窗，显示 160px 大图。
- **状态栏 / 编辑器标题栏 / 命令面板**：打开 QuickPick 浮层图标列表，按名字搜索，回车把光标跳到对应行并弹出大图。
- 浮窗底部可以点「复制 line.Xxx()」。

整个预览只用 VS Code 原生 UI（装饰 + 悬停 + QuickPick），**不会打开新标签页，也没有 webview 面板，包里也不预生成图标资源**。

## 实时读取，不用重新生成

第一次在文件里看到 `line.Xxx()` 时，扩展会在离当前文件最近的 `go.mod` 目录里执行：

```sh
go list -m -f '{{.Dir}}' github.com/JieSmart/mygo-kubai-icons
```

拿到 `go.mod` 当前实际使用的模块目录（能正确处理 `replace`、`go.work` 和版本升级），然后：

1. 读取该模块的 `line/icons_gen.go`；
2. 遇到当前文件里的 `line.Xxx()` 时，按需解码对应函数的 base64 + raw deflate 几何数据；
3. 生成两份 SVG（16px 行内、160px 浮窗大图），缓存在扩展的 global storage。

所以：

- 往 `icons.go` 里新增任何**当前模块版本里已有**的 `line.Xxx()` 行，**保存后就会自动出现**，不用生成资源，也不用重装扩展。
- 升级 `go.mod` 里的 `mygo-kubai-icons` 后，先 `go mod download`；扩展检测到 `go.mod` 变化会重新解析，或者执行命令 `Kubai Icons: 重新读取图标库`。
- 缓存目录按模块目录哈希隔离，切换图标库版本不会串图。

需要 Go 在 `PATH` 中，并且模块已经在本地模块缓存里。找不到时会提示先运行 `go mod download`。

## 运行

### 方式一：扩展开发宿主（推荐改扩展时用）

1. 用 VS Code 打开本目录 `tools/vscode-kubai-icons`。
2. 按 `F5`（Run Extension）。会新开一个扩展开发宿主窗口，并自动打开仓库根目录。
3. 在新窗口里打开 `internal/ui/kit/icons.go`。

### 方式二：打包成 VSIX 安装

```sh
cd tools/vscode-kubai-icons
npx -y @vscode/vsce package
code --install-extension kubai-icons-preview-0.2.0.vsix --force
```

## 配置

| 配置 | 默认 | 说明 |
| --- | --- | --- |
| `kubaiIcons.enabled` | `true` | 是否显示行内图标 |
| `kubaiIcons.showUsages` | `false` | 除定义行外，也在任意 `line.Xxx()` 调用行显示 |
| `kubaiIcons.clickToPreview` | `true` | 点击行首图标弹出悬停浮窗 |

> VS Code 的装饰 API 没有「点击装饰」事件。扩展监听鼠标点击后光标是否落在第 0 列的空选区——行内图标正好插在第 0 列之前，所以点图标会得到这个光标位置——然后执行内置命令 `editor.action.showHover` 在光标处弹出浮窗。若觉得误触，把 `clickToPreview` 关掉，仍可用 QuickPick 或「查看光标所在行的图标」命令弹出浮窗。

行内装饰会在文档每次变更后自动刷新（120ms 防抖），状态栏的图标数量也会一起更新。

## 开发与测试

```sh
cd tools/vscode-kubai-icons
npm run check
```

- `test/scan.test.mjs`：扫描 `icons.go`、注释/字符串/原始字符串/块注释边界。
- `test/kubai.test.mjs`：真实读取 Go 模块缓存，解码 `Plus`、`CircleCheck`、`ClockFading` 等图标，验证 SVG 生成与缓存目录隔离。

## 文件

- `extension.js`：装饰、点击触发浮窗、QuickPick、状态栏、go.mod 变更监听
- `lib/scan.js`：Go 行扫描
- `lib/kubai.js`：定位模块、解码 `icons_gen.go`、生成 SVG、缓存
- `LICENSE-kubai-icons.txt`：图标库的 MIT 许可

## 许可

- 扩展代码：MIT（见 `LICENSE`）。
- 图标来自 [Kubai Icons](https://icons.kubai.design/)，由 Kubai087 与 Kubai Icons 贡献者以 MIT 许可授权；完整许可见 `LICENSE-kubai-icons.txt`。
