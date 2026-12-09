package app

// Boot 加载配置、偏好与会话；窗口层在创建窗口前调用。
func (a *App) Boot() {
	a.loadConfig()
	a.LoadSettings()
	a.loadChat()
}

// Shutdown 停止文件监听，取消在跑的子代理，关闭会话、全部终端与 MCP
// 连接；窗口层在退出时调用。重复调用是安全的。
func (a *App) Shutdown() {
	a.stopExplorerWatch()
	a.stopAllSubagents()
	a.closeChat()
	a.Term.Close()
	a.CloseRailTerminals()
	if a.Mcp != nil {
		a.Mcp.Close()
	}
}

// StartMCP 在后台连接配置中的 MCP 服务器；没有配置时不做任何事。
func (a *App) StartMCP() {
	if a.Mcp != nil {
		a.Mcp.Start(a.McpServers)
	}
}
