package app

// Boot 加载配置、偏好与会话；窗口层在创建窗口前调用。会话载入后预热几个
// 常见开发工具的打开方式图标，首次点开文件时不必再等系统查询。
func (a *App) Boot() {
	a.loadConfig()
	// 停用表要先于插件扫描读入：LoadPlugins 在偏好之前执行，而它需要知道哪些
	// 插件被停用了。这里只读 plugin_disabled 一个字段，LoadSettings 之后还会
	// 读一遍全量偏好，值相同。
	a.LoadPluginDisabled()
	// 释放随应用自带的内置插件（如 plugin-creator），优先级低于工作区与用户目录。
	a.EnsureBuiltinPlugins()
	// 插件先于偏好加载：偏好里的工作区会在 SetWorkspace 里重新扫描插件，
	// 而插件带来的技能、子代理与 MCP 服务器要在第一次请求前就位。
	a.LoadPlugins()
	// 偏好在插件之后加载：信任记录与工作区都在偏好里，SetWorkspace 会再扫
	// 一遍插件，重扫后进程表由 StartPlugins 对齐。
	a.LoadSettings()
	a.loadChat()
	a.InitVoice()
	a.WarmRailOpenerIcons()
	// 已信任且带代码的插件在这里起进程。信任弹框要等窗口就绪后再问，
	// 因此放在 Run 的 WhenReady 里，见 RequestPluginTrust。
	a.StartPlugins()
}

// LoadPluginDisabled 只把偏好里的停用插件名读进内存，供 Boot 早期的插件
// 扫描使用（那时 LoadSettings 还没跑）。它不改其它偏好字段，重复调用安全。
func (a *App) LoadPluginDisabled() {
	if a.SettingsFile == "" {
		a.SettingsFile = settingsFile()
	}
	if a.SettingsFile == "" {
		return
	}
	// 走 settings.go 的统一读取入口，不在这里直接碰 config：偏好文件的
	// 缺省值与归一化规则只有一处，两处各读一遍迟早会分叉。
	a.PluginDisabled = ReadSettings(a.SettingsFile).PluginDisabled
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

// Shutdown 停止文件监听，取消在跑的子代理与后台请求，关闭会话、全部终端
// 与 MCP 连接；窗口层在退出时调用。重复调用是安全的。退出前把当前工作区
// 写进偏好，下次启动的新会话沿用它所在的项目。
func (a *App) Shutdown() {
	a.savePreferences()
	a.stopExplorerWatch()
	a.stopAllSubagents()
	// 通话要早于关会话收尾：它的播报器与听写都在后台协程里，先停掉再
	// 让会话状态消失，避免最后一次识别结果写进正在关闭的会话。
	a.StopVoiceCall()
	a.closeChat()
	a.Term.Close()
	a.CloseRailTerminals()
	if a.voiceCancel != nil {
		a.voiceCancel()
		a.voiceCancel = nil
	}
	// 预测与引擎下载不跟随会话关闭：不取消的话，关窗后请求还会继续跑，
	// 下载还会往 ~/.jagent/voice 写半成品。
	a.clearSuggestion()
	a.CancelSherpaInstall()
	a.CancelCallBundleInstall()
	if a.Mcp != nil {
		a.Mcp.Close()
	}
	// 消息通道在 MCP 之后关闭：先停轮询，让游标落盘，再往下走插件收尾。
	a.cancelWeixinLogin()
	a.cancelFeishuLogin()
	a.cancelIMTurns()
	a.CloseIM()
	// 插件进程在 MCP 之后收尾：先 deactivate 再强杀，不阻塞退出流程。
	a.StopPlugins()
}

// StartMCP 在后台连接配置中的 MCP 服务器，以及插件声明的服务器；两者都
// 没有时不做任何事。
func (a *App) StartMCP() {
	if a.Mcp != nil {
		a.Mcp.Start(a.mcpServersForReload())
	}
}
