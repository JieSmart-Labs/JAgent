# JAgent 项目规则

## 技术栈

- Go 1.27+，MyGo v0.11.1，原生 UI（`github.com/egoist/mygo/ui`）
- 液态玻璃：`github.com/egoist/mygo/plugins/glass`
- 图标：Kubai Icons 的 line 模式（上游 `icons-line` 导出，1.2 描边）；`icons_motion.go` 按上游 `fx` 逐帧播放悬停动效，数据在 `icons_motion_gen.go`
- 无 Web 前端：不引入 HTML/JS/Vite/Bun，窗口内容用 `ui.View`

## 命令

- 开发：`go tool mygo dev`
- 检查：`gofmt -l . && go tool mygo vet . && CGO_ENABLED=0 go test ./...`
- 打包：`go tool mygo build`

## 代码约定

- `view` 每帧重建；状态放 `app`，不缓存 `ui.Element`、`ui.Context` 或部件。
- 有状态控件用稳定的 `c.Key`；跨帧句柄用 `ui.Handle` 并存为应用字段。
- 慢任务离开 UI 线程，结果经 `Window.Update` 回主线程。
- 玻璃读取同窗口内先绘制的内容；绝对定位元素绘制在普通流内容之上，覆盖层（玻璃卡片）必须同样绝对定位，并最后创建。
- `RadialGradient` 光斑设 `Radius = 边长/2`，否则方块边界出现接缝。
- 视图测试用 `ui.NewTester`，不启动窗口。
- 不自动 commit / push。

## 参考

- MyGo 文档快照：`.agents/skills/mygo/references/`
- 生命周期与维护规则：`.agents/skills/mygo-maintenance/SKILL.md`
