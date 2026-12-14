package app

import (
	"fmt"
	"sort"
	"strings"

	"jagent/internal/config"
	"jagent/internal/logx"
	"jagent/internal/plugins"
)

// 插件编排：发现 ~/.jagent/plugins 与工作区 .jagent/plugins 下的目录，把
// 清单里的技能、子代理与 MCP 服务器并进应用。前期只加载声明式组件，不起
// 插件进程；插件点目录不存在是正常情况。

// PluginInfo 是 /plugins 与设置页共用的插件摘要。
type PluginInfo struct {
	Name        string
	Version     string
	Description string
	Scope       string
	State       string
	Skills      int
	Agents      int
	Servers     int
	// ProcState 是插件进程状态；没有代码组件或用户没信任时为空串。
	ProcState string
	// Trusted 报告这个插件的可执行内容是否已获信任。没有可执行内容的插件
	// （纯技能、子代理）恒为真，因为没有什么要放行。
	Trusted bool
	// HasCode 报告插件是否带代码组件，界面据此把「未信任」说成代码还是 MCP。
	HasCode bool
	// HasExecutable 报告插件是否有需要信任的内容（代码或 MCP 服务器）。
	HasExecutable bool
	// Disabled 报告插件是否被用户停用。停用插件仍然出现在列表里，组件与
	// 进程都不加载。
	Disabled bool
	// Diagnostics 是给人看的诊断行；DiagnosticWarnings 标记其中哪些是不阻止
	// 加载的警告（拼错的字段名之类），界面用不同颜色画。
	Diagnostics        []string
	DiagnosticWarnings []bool
}

// pluginDirs 返回插件根目录，工作区在前。
func (a *App) pluginDirs() []string {
	return plugins.Roots(a.WorkspaceRoot, a.HomeDir)
}

// pluginDisabledSet 把停用记录转成集合，供插件扫描与进程编排使用。
func (a *App) pluginDisabledSet() map[string]bool {
	if len(a.PluginDisabled) == 0 {
		return nil
	}
	set := make(map[string]bool, len(a.PluginDisabled))
	for _, name := range a.PluginDisabled {
		set[name] = true
	}
	return set
}

// LoadPlugins 重新扫描插件目录，刷新 App.Plugins 并返回状态正常且未停用的
// 插件。停用的插件仍然进 a.Plugins（供设置页列出与重新启用），只是 Usable
// 为假，组件与进程都不会加载。它只改内存状态，不触发 MCP 重连；调用方在
// 需要时自行 ReloadMCP。
func (a *App) LoadPlugins() []plugins.Plugin {
	a.Plugins = plugins.Discover(a.WorkspaceRoot, a.pluginDirs(), a.pluginDisabledSet())
	ok := plugins.OK(a.Plugins)
	valid, invalid, incompatible, disabled := 0, 0, 0, 0
	for _, p := range a.Plugins {
		if p.Disabled {
			disabled++
		}
		switch p.State {
		case plugins.StateOK:
			valid++
		case plugins.StateInvalid:
			invalid++
		case plugins.StateIncompatible:
			incompatible++
		}
	}
	logx.Infof("plugin", "discovered %d plugins (ok=%d invalid=%d incompatible=%d disabled=%d)",
		len(a.Plugins), valid, invalid, incompatible, disabled)
	return ok
}

// trustedPlugins 返回可以按清单执行外部内容的插件：没有可执行内容（纯技能、
// 子代理）的插件原样保留，其余必须是「插件名@版本」已被用户信任的。
//
// MCP 服务器与代码组件共用这个闸门：插件在清单里写的 command 会由宿主起成
// 子进程，未信任的插件不能借 mcpServers 绕开确认。技能与子代理不走这里，它们
// 只是文本，被拒绝代码执行的插件照样能用。
func (a *App) trustedPlugins() []plugins.Plugin {
	trusted := a.pluginTrustSet()
	out := make([]plugins.Plugin, 0, len(a.Plugins))
	for _, p := range a.Plugins {
		if p.Disabled {
			continue
		}
		if p.HasExecutable() && !trusted[config.PluginTrustKey(p.Name, p.Manifest.Version)] {
			continue
		}
		out = append(out, p)
	}
	return out
}

// pluginSkills 返回插件带来的技能目录，追加在应用自带技能目录之后，因此
// 同名技能由工作区或用户目录先到先得，插件最弱。
func (a *App) pluginSkills() []string {
	return plugins.Skills(a.Plugins)
}

// pluginAgents 返回插件带来的子代理目录。
func (a *App) pluginAgents() []string {
	return plugins.Agents(a.Plugins)
}

// mergedMCPServers 返回配置里的服务器在前、插件带来的在后，并给出被跳过的
// 同名服务器诊断。插件服务器只在本进程内合并，不写回 config.json。
//
// 插件部分只取已信任的：未信任或已拒绝的插件声明的 MCP 服务器不并入。
func (a *App) mergedMCPServers() ([]McpServerConfig, []plugins.Diagnostic) {
	merge := plugins.MergeMCP(a.McpServers, a.trustedPlugins())
	return merge.Servers, merge.Diagnostics
}

// mcpServersForReload 是 StartMCP、ReloadMCP 与 /reload 共用的入口：合并插件
// 服务器，并把被同名的配置服务器挡掉的条目记进调试日志后交给管理器。
func (a *App) mcpServersForReload() []McpServerConfig {
	servers, diags := a.mergedMCPServers()
	for _, diag := range diags {
		logx.Verbosef("plugin", "mcp %s", diag.String())
	}
	return servers
}

// PluginServerSource 返回插件带来的 MCP 服务器名到插件名的映射，设置页据此
// 标出来源；配置里的服务器不在返回结果里。
func (a *App) PluginServerSource() map[string]string {
	return plugins.PluginMCPServerNames(a.trustedPlugins())
}

// PluginServers 返回真正生效的插件 MCP 服务器，按名字排序，供设置页只读
// 展示。与配置同名的服务器由配置胜出，不算插件带来的，否则 MCP 分区会把它
// 再提一次。未信任或已拒绝的插件声明的服务器不算「生效」。
func (a *App) PluginServers() []McpServerConfig {
	configured := make(map[string]bool, len(a.McpServers))
	for _, srv := range a.McpServers {
		configured[srv.Name] = true
	}
	trusted := a.pluginTrustSet()
	var out []McpServerConfig
	for _, p := range a.Plugins {
		if !p.Usable() {
			continue
		}
		if p.HasExecutable() && !trusted[config.PluginTrustKey(p.Name, p.Manifest.Version)] {
			continue
		}
		for name, srv := range p.Manifest.MCPServers {
			if configured[name] {
				continue
			}
			srv.Name = name
			out = append(out, srv)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// PluginList 返回 /plugins 与设置页展示用的插件摘要，含诊断。
func (a *App) PluginList() []PluginInfo {
	trusted := a.pluginTrustSet()
	out := make([]PluginInfo, 0, len(a.Plugins))
	for _, p := range a.Plugins {
		skills, agents, servers := plugins.ComponentCount(p)
		executable := p.HasExecutable()
		info := PluginInfo{
			Name:          p.Name,
			Version:       p.Manifest.Version,
			Description:   p.Manifest.Description,
			Scope:         string(p.Scope),
			State:         string(p.State),
			Skills:        skills,
			Agents:        agents,
			Servers:       servers,
			ProcState:     a.PluginProcState(p.Name),
			Trusted:       !executable || trusted[config.PluginTrustKey(p.Name, p.Manifest.Version)],
			HasCode:       p.HasCode(),
			HasExecutable: executable,
			Disabled:      p.Disabled,
		}
		for _, diag := range p.Diagnostics {
			info.Diagnostics = append(info.Diagnostics, diag.String())
			info.DiagnosticWarnings = append(info.DiagnosticWarnings, diag.Warning)
		}
		out = append(out, info)
	}
	return out
}

// pluginsText 是 /plugins 的 Markdown 输出。
func (a *App) pluginsText() string {
	var b strings.Builder
	b.WriteString("## 插件\n\n")
	if len(a.Plugins) == 0 {
		b.WriteString("没有发现插件。把插件目录放进工作区的 `.jagent/plugins` 或 `~/.jagent/plugins`，每个目录需要有 `plugin.json`。\n")
		return b.String()
	}
	infos := a.PluginList()
	for _, info := range infos {
		fmt.Fprintf(&b, "- **%s** %s（%s，%s）", info.Name, info.Version,
			PluginScopeLabel(info.Scope), PluginStateLabel(info.State))
		parts := make([]string, 0, 3)
		if info.Skills > 0 {
			parts = append(parts, fmt.Sprintf("%d 个技能", info.Skills))
		}
		if info.Agents > 0 {
			parts = append(parts, fmt.Sprintf("%d 个子代理", info.Agents))
		}
		if info.Servers > 0 {
			parts = append(parts, fmt.Sprintf("%d 个 MCP 服务器", info.Servers))
		}
		if len(parts) > 0 {
			b.WriteString("：" + strings.Join(parts, "、"))
		}
		if label := pluginProcLabel(info.ProcState); label != "" {
			b.WriteString("；" + label)
		} else if info.HasExecutable && !info.Trusted && info.State == PluginStateOK {
			// 没有进程状态、但带可执行内容且未信任：说明为什么它没跑。
			if info.HasCode {
				b.WriteString("；代码未获信任，进程未启动")
			} else {
				b.WriteString("；MCP 服务器未获信任，未连接")
			}
		}
		if info.ProcState == string(plugins.ProcRunning) && a.PluginToolCount() > 0 {
			fmt.Fprintf(&b, "（%d 个插件工具）", a.PluginToolCount())
		}
		if info.Description != "" {
			b.WriteString(" — " + info.Description)
		}
		b.WriteString("\n")
		for _, diag := range info.Diagnostics {
			b.WriteString("  - " + diag + "\n")
		}
	}
	b.WriteString("\n放进或改完插件后运行 `/plugins reload` 重新扫描。\n")
	return b.String()
}

// PluginStateLabel 把状态翻成中文，供命令与设置页共用。
func PluginStateLabel(state string) string {
	switch plugins.State(state) {
	case plugins.StateOK:
		return "正常"
	case plugins.StateInvalid:
		return "清单非法"
	case plugins.StateIncompatible:
		return "版本不兼容"
	}
	return state
}

// pluginTag 返回一个技能或子代理路径的插件来源标注，形如「（插件 demo）」；
// 不属于任何插件时返回空串。
func (a *App) pluginTag(path string) string {
	if name, ok := plugins.NameForPath(a.Plugins, path); ok {
		return "（插件 " + name + "）"
	}
	return ""
}

// PluginInfo.State 的取值，供界面层比较与上色。
const (
	PluginStateOK           = string(plugins.StateOK)
	PluginStateInvalid      = string(plugins.StateInvalid)
	PluginStateIncompatible = string(plugins.StateIncompatible)
)

// PluginScopeLabel 把来源层级翻成中文。
func PluginScopeLabel(scope string) string {
	if plugins.Scope(scope) == plugins.ScopeWorkspace {
		return "工作区"
	}
	return "用户"
}
