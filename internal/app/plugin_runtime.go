package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"time"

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
	plugin       plugins.Plugin
	workspace    string
	workspaceSet bool
	proc         *plugins.Process
	tools        *plugins.Tools
	hooks        *plugins.Hooks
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

// reconcilePluginProcs 让进程表与当前发现结果对齐：清单不再可用、已从目录
// 消失、或清单内容变了的插件关掉进程，新增的已信任插件起进程，崩溃到 stopped
// 的重新尝试。调用点在 /plugins reload：重扫之后、技能与 MCP 都刷新完之后。
//
// 清单比对按指纹而不是只看名字：只判名字会让升级版本、改 grants、改 hooks 之后
// 进程继续跑旧清单，用户点了「信任新版」也不生效，新版删掉的 grant 还会按旧
// 清单放行。指纹变了就关掉进程，交给后面的 StartPlugins 按新清单重起。
func (a *App) reconcilePluginProcs() {
	current := make(map[string]*plugins.Plugin, len(a.Plugins))
	for i := range a.Plugins {
		current[a.Plugins[i].Name] = &a.Plugins[i]
	}
	kept := make([]*pluginRuntime, 0, len(a.PluginProcs))
	for _, rt := range a.PluginProcs {
		p, ok := current[rt.plugin.Name]
		// 插件消失、变成非法清单、或去掉了代码组件时，进程没有继续存在的理由：
		// 关掉，工具随之从注册表撤下。只管代码组件——声明式 MCP 服务器不进
		// 进程表，与信任判定分开。
		if !ok || !p.HasCode() {
			if err := rt.proc.Close(); err != nil {
				logx.Warnf("plugin", "%s close: %s", rt.plugin.Name, logx.SafeError(err))
			}
			logx.Infof("plugin", "%s removed from discovery, process closed", rt.plugin.Name)
			continue
		}
		if pluginManifestFingerprint(rt.plugin) != pluginManifestFingerprint(*p) {
			if err := rt.proc.Close(); err != nil {
				logx.Warnf("plugin", "%s close: %s", rt.plugin.Name, logx.SafeError(err))
			}
			sameOrigin := rt.plugin.Scope == p.Scope && filepath.Clean(rt.plugin.Dir) == filepath.Clean(p.Dir)
			if sameOrigin {
				logx.Noticef("plugin", "%s manifest changed, process closed for restart", rt.plugin.Name)
				// 同一来源插件的清单变了，旧信任是对旧清单给的，清掉让用户重答一次。
				a.invalidatePluginTrustFor(rt.plugin)
			} else {
				logx.Noticef("plugin", "%s source changed (%s -> %s), process closed", rt.plugin.Name, rt.plugin.Scope, p.Scope)
			}
			continue
		}
		if rt.workspaceSet && rt.workspace != a.WorkspaceRoot {
			if err := rt.proc.Close(); err != nil {
				logx.Warnf("plugin", "%s close on workspace change: %s", rt.plugin.Name, logx.SafeError(err))
			}
			logx.Infof("plugin", "%s workspace changed, restarting process", rt.plugin.Name)
			continue
		}
		kept = append(kept, rt)
	}
	a.PluginProcs = kept
	a.refreshPluginHookMask()
	a.StartPlugins()
	a.RestartStoppedPlugins()
	a.refreshPluginTools()
}

// pluginManifestFingerprint 把影响进程行为的清单字段与来源路径拼成一行指纹。
// 作用域、目录、版本、入口、运行时、grants、hooks 与声明的 MCP 服务器变了都要重建
// 进程；描述、技能目录这类只影响声明式组件的字段不算。
func pluginManifestFingerprint(p plugins.Plugin) string {
	servers := make([]string, 0, len(p.Manifest.MCPServers))
	for name, srv := range p.Manifest.MCPServers {
		servers = append(servers, name+"="+srv.Command+"|"+srv.URL+"|"+strings.Join(srv.Args, ","))
	}
	sort.Strings(servers)
	grants := append([]string(nil), p.Manifest.Grants...)
	sort.Strings(grants)
	hooks := append([]string(nil), p.Manifest.Hooks...)
	sort.Strings(hooks)
	return strings.Join([]string{
		string(p.Scope),
		filepath.Clean(p.Dir),
		p.Manifest.Version,
		p.Manifest.Main,
		p.Manifest.Runtime,
		strings.Join(grants, ","),
		strings.Join(hooks, ","),
		strings.Join(servers, ";"),
	}, "\x00")
}

// pluginTrustKeyFor 返回插件对应的信任键：
//   - 内置插件带 builtin: 前缀，绝不与工作区或用户级同名插件共用信任；
//   - 工作区插件带 workspace:<目录>: 前缀，不同工作区或外部仓库无法借用户级/内置信任静默执行；
//   - 用户级插件沿用 <名字>@<版本>，兼容既有 settings.json 记录。
func pluginTrustKeyFor(p plugins.Plugin) string {
	base := config.PluginTrustKey(p.Name, p.Manifest.Version)
	switch p.Scope {
	case plugins.ScopeBuiltin:
		return "builtin:" + base
	case plugins.ScopeWorkspace:
		return "workspace:" + filepath.Clean(p.Dir) + ":" + base
	default:
		return base
	}
}

// isPluginTrusted 报告一个插件的可执行内容是否已获信任。
//   - 纯声明式插件无需信任，恒返回 true；
//   - 随应用发布的官方内置插件（ScopeBuiltin，且位于释放目录内）默认信任，
//     除非用户在偏好里明确拒绝了该内置版本；
//   - 用户级与工作区插件按各自隔离的信任键精确匹配，互不继承。
func (a *App) isPluginTrusted(p plugins.Plugin) bool {
	if !p.HasExecutable() {
		return true
	}
	if p.Scope == plugins.ScopeBuiltin {
		if a.BuiltinPluginRoot != "" && !plugins.SameOrInside(a.BuiltinPluginRoot, p.Dir) {
			return false
		}
		return !containsString(a.PluginDeclined, pluginTrustKeyFor(p))
	}
	return a.pluginTrustSet()[pluginTrustKeyFor(p)]
}

// invalidatePluginTrustFor 清掉指定插件当前来源与版本的信任与拒绝记录。
func (a *App) invalidatePluginTrustFor(p plugins.Plugin) {
	key := pluginTrustKeyFor(p)
	before := len(a.PluginTrust) + len(a.PluginDeclined)
	a.PluginTrust = removeKey(a.PluginTrust, key)
	a.PluginDeclined = removeKey(a.PluginDeclined, key)
	if len(a.PluginTrust)+len(a.PluginDeclined) != before {
		logx.Noticef("plugin", "cleared stale trust for %s after manifest change", key)
		a.savePreferences()
	}
}

// invalidatePluginTrust 清掉一个用户级插件某个版本的信任与拒绝记录，让它在下次
// 加载时重新询问。清单内容变了但版本号没升时用它：旧信任对应的是旧清单。
func (a *App) invalidatePluginTrust(name, version string) {
	key := config.PluginTrustKey(name, version)
	before := len(a.PluginTrust) + len(a.PluginDeclined)
	a.PluginTrust = removeKey(a.PluginTrust, key)
	a.PluginDeclined = removeKey(a.PluginDeclined, key)
	if len(a.PluginTrust)+len(a.PluginDeclined) != before {
		logx.Noticef("plugin", "cleared stale trust for %s after manifest change", key)
		a.savePreferences()
	}
}

// StartPlugins 为当前发现结果里可执行的插件起进程。顺序在 StartMCP 之后：
// 声明式组件（技能、子代理、MCP）先就位，插件进程随后，这样插件在激活时
// 看到的宿主状态已经是完整的。
//
// 只处理清单状态正常、带代码组件（main + runtime）、且用户已信任的插件；
// 其余插件降级为仅声明式组件。MCP 服务器的信任闸门在 mergedMCPServers，
// 这里只管进程。重复调用安全：已在跑的插件跳过。
func (a *App) StartPlugins() {
	var started int
	for _, p := range a.Plugins {
		if !p.HasCode() {
			continue
		}
		if !a.isPluginTrusted(p) {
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
	a.refreshPluginTools()
}

// startPlugin 起一个插件进程并挂上工具通道。启动失败只记日志：一个坏插件
// 不能拦住应用启动，它的状态停在 failed，/plugins 里能看到。
func (a *App) startPlugin(p plugins.Plugin) {
	proc := plugins.NewProcess(p, plugins.ProcessOptions{
		Workspace:    a.WorkspaceRoot,
		Settings:     a.pluginSettingsFor(p),
		SettingsFile: plugins.SettingsFile(a.HomeDir, p.Name),
	})
	chs := plugins.NewTools(proc)
	rt := &pluginRuntime{plugin: p, workspace: a.WorkspaceRoot, workspaceSet: true, proc: proc, tools: chs, hooks: plugins.NewHooks(proc)}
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
// 协程，随时可能发生，所以只发一个不阻塞的刷新请求。
func (a *App) onPluginToolsChanged(name string) {
	logx.Verbosef("plugin", "%s tool list changed", name)
	a.refreshPluginTools()
}

// pluginToolsListTimeout 是向单个插件请求 tools/list 的上限。tools/list 走
// 子进程的读写协程，插件卡住时没有这条上限就会把发起方一起拖住；MCP 侧同类
// 请求同样是固定上限。超时只影响这一个插件，其余插件的工具照常登记。
const pluginToolsListTimeout = 5 * time.Second

// refreshPluginTools 重建插件工具表：采集在后台协程上做（`tools/list` 是会
// 等待子进程应答的 IO，不能在主线程上等），结果经 onMain 回主线程写注册表。
//
// 代数用来丢弃过期结果：每次刷新先递增代数，回调时发现代数已变就放弃这次
// 结果，避免两次刷新交错时旧结果覆盖新结果（例如插件先报 list_changed 又
// 退出）。调用方可以在任何线程调用。
func (a *App) refreshPluginTools() {
	gen := a.pluginToolsGen.Add(1)
	// 采集前先在主线程取一份进程快照：PluginProcs 只在主线程改，后台协程直接
	// 读切片会与停插件、卸载交错。
	var snapshot []*pluginRuntime
	a.onMainSync(func() {
		snapshot = append(snapshot, a.PluginProcs...)
	})
	go func() {
		defer a.Guard("plugin", "采集插件工具表")()
		entries := a.collectPluginTools(snapshot)
		a.onMain(func() {
			if a.pluginToolsGen.Load() != gen {
				// 有更新的刷新在跑，这次结果已过期。
				return
			}
			a.applyPluginTools(entries)
		})
	}()
}

// collectPluginTools 逐个向在跑的插件请求工具表并拼成注册表条目。单个插件
// 失败或超时只跳过它自己，不影响其它插件。工具名在进注册表时改成
// plugin__<插件>__<工具>，但执行时用的是插件给出的原名——拼装会清洗非法字符
// （点号、斜杠、中文、超长截断），拿清洗后的名字回传插件会找不到工具。
func (a *App) collectPluginTools(procs []*pluginRuntime) []tool.Entry {
	entries := make([]tool.Entry, 0, 32)
	for _, rt := range procs {
		if rt.proc.State() != plugins.ProcRunning {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), pluginToolsListTimeout)
		specs, err := rt.tools.List(ctx)
		cancel()
		if err != nil {
			logx.Warnf("plugin", "%s tools list: %s", rt.plugin.Name, logx.SafeError(err))
			continue
		}
		for _, spec := range specs {
			original := spec.Name
			full := plugins.PluginToolName(rt.plugin.Name, original)
			if full == "" {
				continue
			}
			spec.Name = full
			pluginTools := rt.tools
			entries = append(entries, tool.Entry{
				Spec:   spec,
				Source: tool.SourcePlugin,
				Owner:  rt.plugin.Name,
				Handle: func(ctx context.Context, in tool.Input) tool.Result {
					return pluginTools.Call(ctx, original, ToolArguments(in.Call))
				},
			})
		}
	}
	return entries
}

// applyPluginTools 把采集结果整批写进注册表。只在主线程调用：注册表只在主
// 线程重建是既有约定。列表没变时 ReplaceSource 是空操作。
func (a *App) applyPluginTools(entries []tool.Entry) {
	if len(entries) > pluginToolLimit {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Spec.Name < entries[j].Spec.Name })
		logx.Warnf("plugin", "plugin tools exceed %d, truncating %d", pluginToolLimit, len(entries)-pluginToolLimit)
		entries = entries[:pluginToolLimit]
	}
	reg := a.toolRegistry()
	for _, skipped := range reg.ReplaceSource(tool.SourcePlugin, entries) {
		logx.Warnf("tool", "plugin tool %q skipped: name already registered", skipped)
	}
	a.pluginToolsMu.Lock()
	a.pluginToolCount = len(entries)
	a.pluginToolsMu.Unlock()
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
			a.refreshPluginTools()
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

// pluginNeedsTrust 报告一个插件是否需要弹信任确认：带可执行内容（代码组件或
// MCP 服务器），且这次「插件名@版本」既没被信任过也没被拒绝过。
//
// MCP 服务器与代码组件共用同一个闸门：插件在清单里写一段 command，宿主就会
// 按它起子进程，风险与插件自己的代码相同，不能因为「只是声明」就跳过确认。
func (a *App) pluginNeedsTrust(p plugins.Plugin) bool {
	if !p.HasExecutable() {
		return false
	}
	if a.isPluginTrusted(p) {
		return false
	}
	key := pluginTrustKeyFor(p)
	for _, declined := range a.PluginDeclined {
		if declined == key {
			return false
		}
	}
	return true
}

// PendingTrustPlugin 返回下一个待确认的插件，没有时返回 nil。界面按它显示
// 信任弹框，一次只问一个，答完再问下一个。停用的插件不问：用户已经决定不用它。
func (a *App) PendingTrustPlugin() *plugins.Plugin {
	for i := range a.Plugins {
		if a.Plugins[i].Disabled {
			continue
		}
		if a.pluginNeedsTrust(a.Plugins[i]) {
			return &a.Plugins[i]
		}
	}
	return nil
}

// ResolvePluginTrust 记录用户对一个插件可执行内容的态度。同意后代码组件会
// 起进程、声明的 MCP 服务器会连上；拒绝则两者都不运行，技能与子代理照常。
// 两处都不再询问同一个「插件名@版本」。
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
	key := pluginTrustKeyFor(*target)
	a.PluginDeclined = removeKey(a.PluginDeclined, key)
	if allow {
		if target.Scope != plugins.ScopeBuiltin {
			a.PluginTrust = appendUniqueKey(a.PluginTrust, key)
		}
		logx.Noticef("plugin", "trusted %s for execution", key)
	} else {
		a.PluginTrust = removeKey(a.PluginTrust, key)
		a.PluginDeclined = appendUniqueKey(a.PluginDeclined, key)
		logx.Noticef("plugin", "declined execution for %s; declarative components only", key)
		// 拒绝必须真正停下已经在跑的东西，否则用户刚点「不运行」，旧代码还在跑。
		a.stopPluginProc(name)
	}
	a.savePreferences()
	if allow {
		a.StartPlugins()
	}
	// MCP 服务器是否并入取决于信任，允许与拒绝都要重连一次。
	a.ReloadMCP()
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

// pluginRequestHandler 构造插件向宿主发请求时的路由。sessions/* 与
// notifications/show 先过授权，再交给 plugin_channels.go 的执行器；未知方法
// 返回明确错误，不返回空结果——插件据此能看出「宿主不支持」而不是「没有
// 数据」。
func (a *App) pluginRequestHandler(p plugins.Plugin) func(ctx context.Context, method string, params json.RawMessage) (any, error) {
	return func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		logx.Verbosef("plugin", "%s requested %s", p.Name, method)
		if pluginChannelMethods[method] {
			return a.handlePluginChannel(ctx, p, method, params)
		}
		return nil, &pluginMethodError{method: method}
	}
}

// pluginMethodError 是插件请求未知方法时的错误，文案中文。
type pluginMethodError struct{ method string }

func (e *pluginMethodError) Error() string {
	return "插件请求了宿主不支持的方法：" + e.method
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
