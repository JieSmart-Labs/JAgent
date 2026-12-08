package app

import (
	"context"

	"jagent/internal/tools"
)

// bashTool 是 internal/tools 命令执行器的 app 包装。
func (a *App) BashTool(ctx context.Context, call *ToolCall) ToolResult {
	return tools.Bash(ctx, a.WorkspaceRoot, call)
}
