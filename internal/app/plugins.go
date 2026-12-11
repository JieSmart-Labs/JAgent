package app

import (
	"fmt"
	"sort"
	"strings"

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
	ProcState   string
	Diagnostics []string
}

// pluginDirs 返回插件根目录，工作区在前。
func (a *App) pluginDirs() []string {
	return plugins.Roots(a.WorkspaceRoot, a.HomeDir)
}

// LoadPlugins 重新扫描插件目录，刷新 App.Plugins 并返回状态正常的插件。
// 它只改内存状态，不触发 MCP 重连；调用方在需要时自行 ReloadMCP。
func (a *App) LoadPlugins() []plugins.Plugin {
	a.Plugins = plugins.Discover(a.WorkspaceRoot, a.pluginDirs())
	ok := plugins.OK(a.Plugins)
	valid, invalid, incompatible := 0, 0, 0
	for _, p := range a.Plugins {
		switch p.State {
		case plugins.StateOK:
			valid++
		case plugins.StateInvalid:
			invalid++
		case plugins.StateIncompatible:
			incompatible++
		}
	}
	logx.Infof("plugin", "discovered %d plugins (ok=%d invalid=%d incompatible=%d)",
		len(a.Plugins), valid, invalid, incompatible)
	return ok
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
func (a *App) mergedMCPServers() ([]McpServerConfig, []plugins.Diagnostic) {
	merge := plugins.MergeMCP(a.McpServers, a.Plugins)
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
	return plugins.PluginMCPServerNames(a.Plugins)
}

// PluginServers 返回真正生效的插件 MCP 服务器，按名字排序，供设置页只读
// 展示。与配置同名的服务器由配置胜出，不算插件带来的，否则 MCP 分区会把它
// 再提一次。
func (a *App) PluginServers() []McpServerConfig {
	configured := make(map[string]bool, len(a.McpServers))
	for _, srv := range a.McpServers {
		configured[srv.Name] = true
	}
	var out []McpServerConfig
	for _, p := range a.Plugins {
		if p.State != plugins.StateOK {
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
	out := make([]PluginInfo, 0, len(a.Plugins))
	for _, p := range a.Plugins {
		skills, agents, servers := plugins.ComponentCount(p)
		info := PluginInfo{
			Name:        p.Name,
			Version:     p.Manifest.Version,
			Description: p.Manifest.Description,
			Scope:       string(p.Scope),
			State:       string(p.State),
			Skills:      skills,
			Agents:      agents,
			Servers:     servers,
			ProcState:   a.PluginProcState(p.Name),
		}
		for _, diag := range p.Diagnostics {
			info.Diagnostics = append(info.Diagnostics, diag.String())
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
