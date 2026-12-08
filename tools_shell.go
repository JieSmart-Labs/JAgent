package main

import (
	"context"

	"jagent/internal/tools"
)

// bashTool 是 internal/tools 命令执行器的 app 包装。
func (a *app) bashTool(ctx context.Context, call *toolCall) toolResult {
	return tools.Bash(ctx, a.workspaceRoot, call)
}
