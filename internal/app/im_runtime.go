package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"jagent/internal/im"
	"jagent/internal/logx"
)

// IM 通道的启停与配置读写。
//
// 与 MCP 同一套模式：设置在设置页保存后整体 Reload，运行时按账号名重建通道，
// 不读配置文件。游标落盘到 ~/.jagent/im/<账号>.json。

// imCursorDir 返回游标文件目录。
func (a *App) imCursorDir() string {
	if a.HomeDir == "" {
		return ""
	}
	return filepath.Join(a.HomeDir, ".jagent", "im")
}

// StartIM 按配置启动全部启用的消息通道。重复调用是安全的：已在跑的通道
// 会被同名替换。
func (a *App) StartIM() {
	if a.IM == nil {
		a.IM = im.NewManager(func(msg im.Inbound) {
			// 收件回调在通道协程上，桥接器自己会开协程跑回合。
			a.imBridge.handle(msg)
		})
		a.imBridge = newIMBridge(a)
		a.IM.SetStatusSink(func(im.Status) {
			// 状态变化只驱动重绘，不在后台线程碰视图。
			a.onMain(func() { a.ProjectsDirty = true })
		})
	}
	logIMStartup(a.IMChannels)
	for _, channel := range a.IMChannels {
		a.IM.Start(a.imConfigOf(channel))
	}
}

// ReloadIM 先关掉全部通道再按当前配置重建。设置页保存后调用。
func (a *App) ReloadIM() {
	if a.IM != nil {
		a.IM.Close()
		a.IM = nil
	}
	a.StartIM()
}

// CloseIM 关闭全部通道。由 Shutdown 调用。
func (a *App) CloseIM() {
	if a.IM != nil {
		count := len(a.IM.Statuses())
		a.IM.Close()
		a.IM = nil
		logx.Noticef("im", "closed %d channels", count)
	}
}

// imConfigOf 把配置项转成运行时配置。
func (a *App) imConfigOf(channel IMChannel) im.Config {
	cfg := im.Config{
		Account:       channel.Name,
		Platform:      im.Platform(strings.TrimSpace(channel.Kind)),
		Enabled:       channel.Enabled,
		TelegramToken: strings.TrimSpace(channel.Token),
	}
	switch cfg.Platform {
	case im.PlatformWeixin:
		cfg.WeixinToken = strings.TrimSpace(channel.Token)
		cfg.WeixinSelfID = strings.TrimSpace(channel.SelfUserID)
	case im.PlatformFeishu:
		cfg.FeishuAppID = strings.TrimSpace(channel.AppID)
		cfg.FeishuSecret = strings.TrimSpace(channel.Secret)
		cfg.FeishuDomain = strings.TrimSpace(channel.Domain)
	case im.PlatformQQ:
		cfg.QQAppID = strings.TrimSpace(channel.AppID)
		cfg.QQAppSecret = strings.TrimSpace(channel.Secret)
	}
	if dir := a.imCursorDir(); dir != "" && channel.Name != "" {
		cfg.CursorFile = filepath.Join(dir, safeFileName(channel.Name)+".json")
	}
	return cfg
}

// IMStatuses 返回全部通道的状态，供设置页展示。
func (a *App) IMStatuses() []im.Status {
	if a.IM == nil {
		return nil
	}
	return a.IM.Statuses()
}

// IMStatusFor 返回指定账号的状态；没有时返回零值（未配置）。
func (a *App) IMStatusFor(account string) (im.Status, bool) {
	for _, st := range a.IMStatuses() {
		if st.Account == account {
			return st, true
		}
	}
	return im.Status{}, false
}

// safeFileName 把账号名换成安全文件名，避免路径分隔符与空格。
func safeFileName(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", " ", "_", "..", "_")
	out := replacer.Replace(strings.TrimSpace(name))
	if out == "" {
		return "channel"
	}
	return out
}

// logIMStartup 记录一次启动，便于排查「通道为什么没连上」。
func logIMStartup(channels []IMChannel) {
	enabled := 0
	for _, c := range channels {
		if c.Enabled {
			enabled++
		}
	}
	logx.Noticef("im", "startup channels=%d enabled=%d", len(channels), enabled)
}

// AddIMChannel 在配置末尾追加一条空通道并选中它，供设置页「添加通道」调用。
// 默认平台是 Telegram：它只需要一个 token，最容易先跑通。
func (a *App) AddIMChannel() {
	a.IMChannels = append(a.IMChannels, IMChannel{
		Name:    fmt.Sprintf("通道 %d", len(a.IMChannels)+1),
		Kind:    string(im.PlatformTelegram),
		Enabled: true,
	})
	a.IMEditIndex = len(a.IMChannels) - 1
	a.IMPlatformLabel = im.PlatformTelegram.Label()
	a.ConfigReveal = false
}

// BeginDeleteIMChannel 打开删除确认框。删除是持久化操作，统一走弹框。
func (a *App) BeginDeleteIMChannel(i int) {
	if i < 0 || i >= len(a.IMChannels) {
		return
	}
	name := strings.TrimSpace(a.IMChannels[i].Name)
	if name == "" {
		name = "未命名通道"
	}
	a.ConfirmKind = ConfirmIMChannel
	a.ConfirmID = ""
	a.ConfirmName = name
	a.ConfirmIndex = i
	a.ConfirmOpen = true
}

// DeleteIMChannel 删除指定通道，保存配置并重建运行时。
func (a *App) DeleteIMChannel(i int) {
	if i < 0 || i >= len(a.IMChannels) {
		return
	}
	a.IMChannels = append(a.IMChannels[:i], a.IMChannels[i+1:]...)
	if a.IMEditIndex >= len(a.IMChannels) {
		a.IMEditIndex = len(a.IMChannels) - 1
	}
	a.SaveConfig()
	a.ReloadIM()
}

// SyncIMPlatformPick 把下拉框选中项与当前编辑通道的平台对齐，供设置页在
// 切换编辑对象时调用，避免下拉框显示上一个通道的平台。
func (a *App) SyncIMPlatformPick() {
	if a.IMEditIndex < 0 || a.IMEditIndex >= len(a.IMChannels) {
		return
	}
	a.IMPlatformLabel = im.Platform(a.IMChannels[a.IMEditIndex].Kind).Label()
}
