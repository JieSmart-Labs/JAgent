package main

import (
	"context"

	"jagent/internal/tools"
)

// webHTTPClient 是抓取工具使用的客户端；测试会替换它。
var webHTTPClient = tools.HTTPClient

// fetchTool 是 internal/tools 网页抓取器的 app 包装。
func (a *app) fetchTool(ctx context.Context, call *toolCall) toolResult {
	return tools.FetchWithClient(ctx, call, webHTTPClient)
}
