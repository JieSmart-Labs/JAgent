package app

import (
	"context"

	"jagent/internal/mcp"
	"jagent/internal/plugins"
	"jagent/internal/tool"
)

// MCP 的类型与客户端在 internal/mcp；这里保留短名与 app 编排。
type (
	McpManager      = mcp.Manager
	McpState        = mcp.State
	McpServerStatus = mcp.ServerStatus
)

// McpToolPrefix 是 MCP 工具名的固定前缀。
const McpToolPrefix = tool.MCPPrefix

const (
	McpIdle         = mcp.StateIdle
	McpConnecting   = mcp.StateConnecting
	McpReady        = mcp.StateReady
	McpFailed       = mcp.StateFailed
	McpUnconfigured = mcp.StateUnconfigured
)

// NewMCPManager 构造 MCP 管理器；changed 在服务器状态变化时回调。
func NewMCPManager(workspace string, changed func()) *McpManager {
	return mcp.NewManager(workspace, changed)
}

func mcpServerConfigured(cfg McpServerConfig) bool { return mcp.Configured(cfg) }

// McpTransportLabel 返回传输类型的中文显示名。
func McpTransportLabel(transport string) string { return mcp.TransportLabel(transport) }

// SplitMCPToolName 把 mcp__<server>__<tool> 拆成服务器与工具名。
func SplitMCPToolName(name string) (string, string, bool) { return mcp.SplitToolName(name) }

// SplitPluginToolName 把 plugin__<插件>__<工具> 拆成插件与工具名。界面层只
// 依赖 app，构造与清洗在 internal/plugins，这里只转出拆分。
func SplitPluginToolName(name string) (string, string, bool) {
	return plugins.SplitPluginToolName(name)
}

// PluginToolPrefix 是插件工具名的固定前缀，与 SplitPluginToolName 配套，
// 让界面层按前缀分支时不必 import internal/tool。
const PluginToolPrefix = tool.PluginPrefix

// callMCPTool routes a prefixed call to its server.
func (a *App) callMCPTool(ctx context.Context, call *ToolCall) ToolResult {
	if a.Mcp == nil {
		return ToolResult{Text: "MCP 客户端不可用。", IsError: true}
	}
	return a.Mcp.Call(ctx, call.Name, ToolArguments(call))
}

// McpStatuses is the settings page's view of the manager, safe before the
// manager exists (as in a bare test app).
func (a *App) McpStatuses() []McpServerStatus {
	if a.Mcp == nil {
		return nil
	}
	return a.Mcp.Statuses()
}

// ReloadMCP 把配置里的服务器连同插件声明的服务器一起交给管理器。插件服务器
// 只存在于内存，不会写进配置文件。
func (a *App) ReloadMCP() {
	if a.Mcp != nil {
		a.Mcp.Reload(a.mcpServersForReload())
	}
}
