package app

import (
	"context"

	"jagent/internal/tools"
)

// WebHTTPClient 是抓取工具使用的客户端；测试会替换它。
var WebHTTPClient = tools.HTTPClient

// fetchTool 是 internal/tools 网页抓取器的 app 包装。
func (a *App) FetchTool(ctx context.Context, call *ToolCall) ToolResult {
	return tools.FetchWithClient(ctx, call, WebHTTPClient)
}
