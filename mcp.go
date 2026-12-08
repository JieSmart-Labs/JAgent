package main

import (
	"context"

	"jagent/internal/mcp"
	"jagent/internal/tool"
)

// MCP 的类型与客户端在 internal/mcp；这里保留短名与 app 编排。
type (
	mcpManager      = mcp.Manager
	mcpState        = mcp.State
	mcpServerStatus = mcp.ServerStatus
)

// mcpToolPrefix 是 MCP 工具名的固定前缀。
const mcpToolPrefix = tool.MCPPrefix

const (
	mcpIdle         = mcp.StateIdle
	mcpConnecting   = mcp.StateConnecting
	mcpReady        = mcp.StateReady
	mcpFailed       = mcp.StateFailed
	mcpUnconfigured = mcp.StateUnconfigured
)

func newMCPManager(workspace string, changed func()) *mcpManager {
	return mcp.NewManager(workspace, changed)
}

func mcpServerConfigured(cfg mcpServerConfig) bool { return mcp.Configured(cfg) }

func mcpTransportLabel(transport string) string { return mcp.TransportLabel(transport) }

func splitMCPToolName(name string) (string, string, bool) { return mcp.SplitToolName(name) }

// callMCPTool routes a prefixed call to its server.
func (a *app) callMCPTool(ctx context.Context, call *toolCall) toolResult {
	if a.mcp == nil {
		return toolResult{Text: "MCP 客户端不可用。", IsError: true}
	}
	return a.mcp.Call(ctx, call.Name, toolArguments(call))
}

// mcpStatuses is the settings page's view of the manager, safe before the
// manager exists (as in a bare test app).
func (a *app) mcpStatuses() []mcpServerStatus {
	if a.mcp == nil {
		return nil
	}
	return a.mcp.Statuses()
}

// reloadMCP applies the configured servers to the manager.
func (a *app) reloadMCP() {
	if a.mcp != nil {
		a.mcp.Reload(a.mcpServers)
	}
}
