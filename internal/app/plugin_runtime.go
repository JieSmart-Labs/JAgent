package app

import (
	"context"
	"encoding/json"
	"sort"

	"jagent/internal/config"
	"jagent/internal/logx"
	"jagent/internal/plugins"
	"jagent/internal/tool"
)

// 插件进程编排：为每个声明了 main + runtime 且被用户信任的插件起一个子进程，
// 把它的工具以 plugin__<插件>__<工具> 注册进工具注册表，并在插件报告工具表
// 变化时重建。声明式组件（技能、子代理、MCP）仍由 plugins.go 负责，两者共用
// 同一个发现结果。
//
// 并发：进程表只在主线程改（LoadPlugins、Shutdown、reload）；工具通道的回调
// 来自插件进程的读取协程，只做「请求重建」而不直接改注册表，重建落在
// onMain 上，与视图线程同一序。

// pluginToolLimit 是插件工具进注册表的上限。超出后按名字排序截断，避免插件
// 挤占模型上下文。
const pluginToolLimit = 64

// pluginRuntime 是一个插件进程及其工具通道与 hook 通道。
type pluginRuntime struct {
	plugin plugins.Plugin
	proc   *plugins.Process
	tools  *plugins.Tools
	hooks  *plugins.Hooks
}

// PluginProcState 返回插件进程的状态；没有进程（纯声明式插件或未信任）时
// 返回空串。界面与 /plugins 据此区分「声明式正常」与「进程在跑」。
func (a *App) PluginProcState(name string) string {
	rt := a.pluginProc(name)
	if rt == nil {
		return ""
	}
	return string(rt.proc.State())
}

// pluginProc 按插件名查进程，没有时返回 nil。
func (a *App) pluginProc(name string) *pluginRuntime {
	for _, rt := range a.PluginProcs {
		if rt.plugin.Name == name {
			return rt
		}
	}
	return nil
}

// PluginToolCount 返回当前登记进注册表的插件工具数量，供 /plugins 展示。
func (a *App) PluginToolCount() int {
	a.pluginToolsMu.Lock()
	defer a.pluginToolsMu.Unlock()
	return a.pluginToolCount
}

// reconcilePluginProcs 让进程表与当前发现结果对齐：清单不再可用或已从目录
// 消失的插件关掉进程，新增的已信任插件起进程，崩溃到 stopped 的重新尝试。
// 调用点在 /plugins reload：重扫之后、技能与 MCP 都刷新完之后。
func (a *App) reconcilePluginProcs() {
	current := make(map[string]*plugins.Plugin, len(a.Plugins))
	for i := range a.Plugins {
		current[a.Plugins[i].Name] = &a.Plugins[i]
	}
	kept := make([]*pluginRuntime, 0, len(a.PluginProcs))
	for _, rt := range a.PluginProcs {
		p, ok := current[rt.plugin.Name]
		// 插件消失、变成非法清单、或去掉了 main/runtime 时，进程没有继续存在
		// 的理由：关掉，工具随之从注册表撤下。
		if !ok || p.State != plugins.StateOK || p.Manifest.Main == "" || p.Manifest.Runtime == "" {
			if err := rt.proc.Close(); err != nil {
				logx.Warnf("plugin", "%s close: %s", rt.plugin.Name, logx.SafeError(err))
			}
			logx.Infof("plugin", "%s removed from discovery, process closed", rt.plugin.Name)
			continue
		}
		kept = append(kept, rt)
	}
	a.PluginProcs = kept
	a.refreshPluginHookMask()
	a.StartPlugins()
	a.RestartStoppedPlugins()
	a.syncPluginTools()
}

// StartPlugins 为当前发现结果里可执行的插件起进程。顺序在 StartMCP 之后：
// 声明式组件（技能、子代理、MCP）先就位，插件进程随后，这样插件在激活时
// 看到的宿主状态已经是完整的。
//
// 只处理清单状态正常、声明了 main + runtime、且用户已信任的插件；其余插件
// 降级为仅声明式组件。重复调用安全：已在跑的插件跳过。
func (a *App) StartPlugins() {
	trusted := a.pluginTrustSet()
	var started int
	for _, p := range a.Plugins {
		if p.State != plugins.StateOK || p.Manifest.Main == "" || p.Manifest.Runtime == "" {
			continue
		}
		if !trusted[config.PluginTrustKey(p.Name, p.Manifest.Version)] {
			logx.Verbosef("plugin", "%s has code but is not trusted; declarative components only", p.Name)
			continue
		}
		if a.pluginProc(p.Name) != nil {
			continue
		}
		a.startPlugin(p)
		started++
	}
	if started > 0 {
		logx.Noticef("plugin", "started %d plugin processes", started)
	}
	// 进程起来后立刻同步一次工具表，让首个回合就能看到插件工具。
	a.syncPluginTools()
}

// startPlugin 起一个插件进程并挂上工具通道。启动失败只记日志：一个坏插件
// 不能拦住应用启动，它的状态停在 failed，/plugins 里能看到。
func (a *App) startPlugin(p plugins.Plugin) {
	proc := plugins.NewProcess(p, plugins.ProcessOptions{Workspace: a.WorkspaceRoot})
	chs := plugins.NewTools(proc)
	rt := &pluginRuntime{plugin: p, proc: proc, tools: chs, hooks: plugins.NewHooks(proc)}
	chs.OnToolsChanged(func() { a.onPluginToolsChanged(p.Name) })
	// 插件向宿主发的请求（会话通道、通知）在这里路由；未授权的通道由处理器
	// 自己拒绝。处理器只在主线程之外被调用，因此只读 captured 状态。
	proc.OnRequest(a.pluginRequestHandler(p))
	a.PluginProcs = append(a.PluginProcs, rt)
	a.refreshPluginHookMask()
	go func() {
		defer a.Guard("plugin", "启动 "+p.Name)()
		ctx, cancel := context.WithTimeout(context.Background(), plugins.ActivateTimeout+plugins.DeactivateTimeout)
		defer cancel()
		if err := proc.Start(ctx); err != nil {
			logx.Warnf("plugin", "%s start failed: %s", p.Name, logx.SafeError(err))
			return
		}
		a.onPluginToolsChanged(p.Name)
	}()
}

// onPluginToolsChanged 在插件工具表变化后请求一次重建。它可能来自插件读取
// 协程，因此经 onMain 回到主线程再改注册表。
func (a *App) onPluginToolsChanged(name string) {
	logx.Verbosef("plugin", "%s tool list changed", name)
	a.onMain(func() { a.syncPluginTools() })
}

// syncPluginTools 用所有在跑插件当前的工具表整批替换注册表里的插件来源。
// 列表没变时 replaceSource 是空操作，因此可以无条件调用。
func (a *App) syncPluginTools() {
	reg := a.toolRegistry()
	entries := make([]tool.Entry, 0, 32)
	for _, rt := range a.PluginProcs {
		if rt.proc.State() != plugins.ProcRunning {
			continue
		}
		specs, err := rt.tools.List(context.Background())
		if err != nil {
			logx.Warnf("plugin", "%s tools list: %s", rt.plugin.Name, logx.SafeError(err))
			continue
		}
		for _, spec := range specs {
			full := plugins.PluginToolName(rt.plugin.Name, spec.Name)
			if full == "" {
				continue
			}
			spec.Name = full
			fullName := spec.Name
			pluginTools := rt.tools
			entries = append(entries, tool.Entry{
				Spec:   spec,
				Source: tool.SourcePlugin,
				Owner:  rt.plugin.Name,
				Handle: func(ctx context.Context, in tool.Input) tool.Result {
					return pluginTools.Call(ctx, pluginToolNameOf(fullName), ToolArguments(in.Call))
				},
			})
		}
	}
	if len(entries) > pluginToolLimit {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Spec.Name < entries[j].Spec.Name })
		logx.Warnf("plugin", "plugin tools exceed %d, truncating %d", pluginToolLimit, len(entries)-pluginToolLimit)
		entries = entries[:pluginToolLimit]
	}
	for _, skipped := range reg.ReplaceSource(tool.SourcePlugin, entries) {
		logx.Warnf("tool", "plugin tool %q skipped: name already registered", skipped)
	}
	a.pluginToolsMu.Lock()
	a.pluginToolCount = len(entries)
	a.pluginToolsMu.Unlock()
}

// pluginToolNameOf 从 plugin__<插件>__<工具> 取回插件侧的原始工具名。
func pluginToolNameOf(full string) string {
	if _, name, ok := plugins.SplitPluginToolName(full); ok {
		return name
	}
	return full
}

// StopPlugins 关闭全部插件进程并清空进程表。先 deactivate 再强杀，与 MCP
// 收尾同一条规则；不阻塞退出流程。
func (a *App) StopPlugins() {
	for _, rt := range a.PluginProcs {
		if err := rt.proc.Close(); err != nil {
			logx.Warnf("plugin", "%s close: %s", rt.plugin.Name, logx.SafeError(err))
		}
	}
	if len(a.PluginProcs) > 0 {
		logx.Noticef("plugin", "closed %d plugin processes", len(a.PluginProcs))
	}
	a.PluginProcs = nil
	a.refreshPluginHookMask()
	if a.toolReg != nil {
		a.toolReg.ReplaceSource(tool.SourcePlugin, nil)
	}
	a.pluginToolsMu.Lock()
	a.pluginToolCount = 0
	a.pluginToolsMu.Unlock()
}

// RestartStoppedPlugins 让崩溃到 stopped 状态的插件重新尝试启动，供
// /plugins reload 使用。运行中的插件不受影响。
func (a *App) RestartStoppedPlugins() {
	for _, rt := range a.PluginProcs {
		if rt.proc.State() != plugins.ProcStopped {
			continue
		}
		go func(rt *pluginRuntime) {
			defer a.Guard("plugin", "重启 "+rt.plugin.Name)()
			if err := rt.proc.Start(context.Background()); err != nil {
				logx.Warnf("plugin", "%s restart: %s", rt.plugin.Name, logx.SafeError(err))
				return
			}
			a.onMain(func() { a.syncPluginTools() })
		}(rt)
	}
}

// pluginTrustSet 把偏好里的信任记录转成集合，便于逐个插件判断。
func (a *App) pluginTrustSet() map[string]bool {
	set := make(map[string]bool, len(a.PluginTrust))
	for _, key := range a.PluginTrust {
		set[key] = true
	}
	return set
}

// pluginNeedsTrust 报告一个插件是否需要弹信任确认：清单正常、带可执行组件，
// 且这次「插件名@版本」既没被信任过也没被拒绝过。
func (a *App) pluginNeedsTrust(p plugins.Plugin) bool {
	if p.State != plugins.StateOK || p.Manifest.Main == "" || p.Manifest.Runtime == "" {
		return false
	}
	key := config.PluginTrustKey(p.Name, p.Manifest.Version)
	if a.pluginTrustSet()[key] {
		return false
	}
	for _, declined := range a.PluginDeclined {
		if declined == key {
			return false
		}
	}
	return true
}

// PendingTrustPlugin 返回下一个待确认的插件，没有时返回 nil。界面按它显示
// 信任弹框，一次只问一个，答完再问下一个。
func (a *App) PendingTrustPlugin() *plugins.Plugin {
	for i := range a.Plugins {
		if a.pluginNeedsTrust(a.Plugins[i]) {
			return &a.Plugins[i]
		}
	}
	return nil
}

// ResolvePluginTrust 记录用户对一个插件代码的态度。同意后该插件会被起进程
// （如果应用已就绪），拒绝则降级为仅声明式组件两处都不再询问。
func (a *App) ResolvePluginTrust(name string, allow bool) {
	var target *plugins.Plugin
	for i := range a.Plugins {
		if a.Plugins[i].Name == name {
			target = &a.Plugins[i]
			break
		}
	}
	if target == nil {
		return
	}
	key := config.PluginTrustKey(target.Name, target.Manifest.Version)
	a.PluginDeclined = removeKey(a.PluginDeclined, key)
	if allow {
		a.PluginTrust = appendUniqueKey(a.PluginTrust, key)
		logx.Noticef("plugin", "trusted %s for execution", key)
	} else {
		a.PluginTrust = removeKey(a.PluginTrust, key)
		a.PluginDeclined = appendUniqueKey(a.PluginDeclined, key)
		logx.Noticef("plugin", "declined execution for %s; declarative components only", key)
	}
	a.savePreferences()
	if allow {
		a.StartPlugins()
	}
}

// removeKey 去掉列表里的一个键，返回新切片。
func removeKey(list []string, key string) []string {
	out := list[:0]
	for _, item := range list {
		if item != key {
			out = append(out, item)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// appendUniqueKey 只在键不存在时追加，避免同一插件重复询问后积累重复项。
func appendUniqueKey(list []string, key string) []string {
	for _, item := range list {
		if item == key {
			return list
		}
	}
	return append(list, key)
}

// pluginRequestHandler 构造插件向宿主发请求时的路由。未实现的通道返回明确
// 错误，不返回空结果——插件据此能看出「宿主不支持」而不是「没有数据」。
func (a *App) pluginRequestHandler(p plugins.Plugin) func(ctx context.Context, method string, params json.RawMessage) (any, error) {
	return func(_ context.Context, method string, _ json.RawMessage) (any, error) {
		logx.Verbosef("plugin", "%s requested %s", p.Name, method)
		switch method {
		case "sessions/list", "sessions/read", "sessions/send", "notifications/show":
			return nil, errPluginChannelUnavailable(method)
		default:
			return nil, &pluginMethodError{method: method}
		}
	}
}

// pluginMethodError 是插件请求未知方法时的错误，文案中文。
type pluginMethodError struct{ method string }

func (e *pluginMethodError) Error() string {
	return "插件请求了宿主不支持的方法：" + e.method
}

// errPluginChannelUnavailable 是通道未接线时的错误。授权与通道本身在后续
// 阶段实现，这里先给出可辨认的拒绝，而不是让插件以为通道可用但没数据。
func errPluginChannelUnavailable(method string) error {
	return &channelUnavailableError{method: method}
}

type channelUnavailableError struct{ method string }

func (e *channelUnavailableError) Error() string {
	return "宿主通道暂未开放：" + e.method
}

// pluginProcLabel 把进程状态翻成中文，供 /plugins 与设置页标注；没有进程时
// 传入空串，返回空串。
func pluginProcLabel(state string) string {
	switch plugins.ProcState(state) {
	case plugins.ProcRunning:
		return "进程运行中"
	case plugins.ProcStarting:
		return "进程启动中"
	case plugins.ProcFailed:
		return "进程异常，等待重启"
	case plugins.ProcStopped:
		return "进程已停止自动重启"
	case plugins.ProcInactive:
		return "进程未运行"
	}
	return ""
}
