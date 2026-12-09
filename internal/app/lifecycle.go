package app

// Boot 加载配置、偏好与会话；窗口层在创建窗口前调用。会话载入后预热几个
// 常见开发工具的打开方式图标，首次点开文件时不必再等系统查询。
func (a *App) Boot() {
	a.loadConfig()
	a.LoadSettings()
	a.loadChat()
	a.InitVoice()
	a.WarmRailOpenerIcons()
}

// railWarmExtensions 是启动时预热的扩展名。挑的是常见开发工具会注册的
// 那些：源码、配置、Markdown、图片。预热只填缓存，不打开任何东西。
var railWarmExtensions = []string{".go", ".js", ".ts", ".py", ".rs", ".json", ".md", ".txt", ".png"}

// WarmRailOpenerIcons 在后台为常见开发工具准备打开方式与图标。每台机器上
// 这些扩展名背后的应用大体固定（编辑器、终端、浏览器、图片查看器），提前
// 查一次就能让第一次点开文件时图标立刻出现。它只填缓存，不改界面状态。
func (a *App) WarmRailOpenerIcons() {
	go func() {
		defer a.Guard("rail", "预热打开方式图标")()
		for _, ext := range railWarmExtensions {
			a.railOpenMu.Lock()
			_, cached := a.RailOpenCache[ext]
			a.railOpenMu.Unlock()
			if cached {
				continue
			}
			a.warmRailOpener(ext)
		}
	}()
}

// warmRailOpener 查一个扩展名的打开方式并补上图标，写进缓存。预热用的一条
// 假路径就够：LaunchServices 只按扩展名决定候选应用。查询失败的扩展名不写
// 缓存，留给真正点开文件时再试。
func (a *App) warmRailOpener(ext string) {
	probe := "warm" + ext
	items, err := listRailOpeners(probe)
	if err != nil || len(items) == 0 {
		return
	}
	a.railOpenMu.Lock()
	a.RailOpenCache[ext] = &RailOpeners{Items: items}
	a.railOpenMu.Unlock()
	a.fillRailOpenerIcons(ext, items)
}

// Shutdown 停止文件监听，取消在跑的子代理，关闭会话、全部终端与 MCP
// 连接；窗口层在退出时调用。重复调用是安全的。
func (a *App) Shutdown() {
	a.stopExplorerWatch()
	a.stopAllSubagents()
	a.closeChat()
	a.Term.Close()
	a.CloseRailTerminals()
	if a.voiceCancel != nil {
		a.voiceCancel()
		a.voiceCancel = nil
	}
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
