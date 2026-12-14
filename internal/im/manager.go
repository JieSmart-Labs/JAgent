package im

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"jagent/internal/logx"
)

// 运行时参数。
const (
	// restartDelay 是一条通道意外退出后的重试间隔。适配器自己处理可恢复
	// 错误，这里只兜住「适配器彻底返回」的情况。
	restartDelay = 10 * time.Second
	// stopTimeout 是关闭时等待一条通道退出协程的上限。
	stopTimeout = 5 * time.Second
	// inboundBuffer 是每个通道收件通道的缓冲深度。上游处理慢时先攒着，
	// 攒满后会阻塞适配器，形成天然背压。
	inboundBuffer = 16
)

// Config 是一条通道的启动配置。凭证字段由调用方从配置读好再传进来，
// 运行时不碰配置文件。
type Config struct {
	// Account 是通道显示名，同时作为运行时的唯一键。
	Account string
	// Platform 是平台。
	Platform Platform
	// Enabled 是启用开关；false 时运行时不同它，状态记为已停止。
	Enabled bool
	// Telegram 相关。
	TelegramToken string
	// 微信 iLink 相关。Token 由扫码登录得到，SelfUserID 是机器人自己的 id。
	WeixinToken  string
	WeixinSelfID string
	// 飞书相关。Domain 是 feishu 或 lark，空表示 feishu。
	FeishuAppID  string
	FeishuSecret string
	FeishuDomain string
	// QQ 相关。AppID 与 AppSecret 来自 QQ 开放平台管理端。
	QQAppID     string
	QQAppSecret string
	// CursorFile 是游标持久化文件；为空时游标只留在内存里。
	CursorFile string
}

// Cursors 是持久化的平台游标。不同平台需要的字段不同：Telegram 用 offset，
// 微信用 buf，QQ 用网关会话 id 与事件序号，所以分开存，互不干扰。
type Cursors struct {
	TelegramOffset *int64 `json:"telegram_offset,omitempty"`
	WeixinBuf      string `json:"weixin_buf,omitempty"`
	QQSessionID    string `json:"qq_session_id,omitempty"`
	QQSeq          *int64 `json:"qq_seq,omitempty"`
}

// Runnable 报告这条配置是否具备启动条件。缺必填凭证时返回 false 与原因，
// 运行时据此把状态记成未配置，而不是反复重连。
func (c Config) Runnable() (bool, string) {
	if !c.Platform.Valid() {
		return false, "不支持的平台：" + string(c.Platform)
	}
	switch c.Platform {
	case PlatformTelegram:
		if c.TelegramToken == "" {
			return false, "缺少 bot token"
		}
	case PlatformWeixin:
		if c.WeixinToken == "" {
			return false, "缺少登录 token，请先扫码登录"
		}
	case PlatformFeishu:
		if c.FeishuAppID == "" || c.FeishuSecret == "" {
			return false, "缺少 App ID 或 App Secret"
		}
	case PlatformQQ:
		if c.QQAppID == "" || c.QQAppSecret == "" {
			return false, "缺少 AppID 或 AppSecret"
		}
	}
	return true, ""
}

// Channel 是一条正在运行的通道。
type Channel struct {
	cfg     Config
	adapter Adapter
	cancel  context.CancelFunc
	done    chan struct{}
}

// Manager 管理一组通道的运行状态：启动、停止、上报状态、持久化游标。
//
// Manager 不读配置文件、不碰 UI，只接收运行时配置和收件回调。所有导出方法
// 都可在任意协程调用。
type Manager struct {
	// onInbound 是收到的消息的处理入口；为空时消息被丢弃。
	onInbound func(Inbound)

	mu       sync.Mutex
	channels map[string]*Channel
	statuses map[string]Status
	// onStatus 在状态变化时调用，用于驱动界面重绘。
	onStatus func(Status)
	closed   bool
	// buildOverride 只给测试用：替换 buildAdapter，让通道指向假服务端。
	buildOverride func(Config) (Adapter, error)
}

// NewManager 创建一个空的管理器。onInbound 可以为空。
func NewManager(onInbound func(Inbound)) *Manager {
	return &Manager{
		onInbound: onInbound,
		channels:  make(map[string]*Channel),
		statuses:  make(map[string]Status),
	}
}

// SetStatusSink 设置状态变化回调。会在任意协程被调用，调用方需自行回主线程。
func (m *Manager) SetStatusSink(fn func(Status)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onStatus = fn
}

// Statuses 返回所有通道的状态快照，按账号名排序。
func (m *Manager) Statuses() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, 0, len(m.statuses))
	for _, st := range m.statuses {
		out = append(out, st)
	}
	// 稳定的展示顺序：按账号名。
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Account < out[j-1].Account; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Start 启动或重启一条通道。已存在同名通道时先停掉旧的。
//
// 这是「设置改了马上生效」的入口：调用方保存配置后整体调 Apply。
func (m *Manager) Start(cfg Config) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	// 先摘掉同名旧通道，避免新旧同时跑。
	old := m.channels[cfg.Account]
	delete(m.channels, cfg.Account)
	m.mu.Unlock()
	if old != nil {
		m.stopChannel(old)
	}

	if !cfg.Enabled {
		m.setStatus(Status{Account: cfg.Account, Platform: cfg.Platform, State: StateStopped})
		return
	}
	if ok, reason := cfg.Runnable(); !ok {
		// 启用但缺凭证是最常见的「点了没反应」，必须留下痕迹，否则用户只能猜。
		logx.Warnf("im", "%s 未启动：%s", cfg.Account, reason)
		m.setStatus(Status{Account: cfg.Account, Platform: cfg.Platform, State: StateUnconfigured, Error: reason})
		return
	}
	build := buildAdapter
	if m.buildOverride != nil {
		build = m.buildOverride
	}
	adapter, err := build(cfg)
	if err != nil {
		logx.Warnf("im", "%s 未启动：%s", cfg.Account, logx.SafeError(err))
		m.setStatus(Status{Account: cfg.Account, Platform: cfg.Platform, State: StateUnconfigured, Error: err.Error()})
		return
	}
	if err := m.loadCursor(cfg, adapter); err != nil {
		// 游标读不出来不算致命：从头拉会有重复消息，但通道仍可用。
		logx.Warnf("im", "%s 读取游标失败：%s", cfg.Account, logx.SafeError(err))
	}

	ctx, cancel := context.WithCancel(context.Background())
	ch := &Channel{cfg: cfg, adapter: adapter, cancel: cancel, done: make(chan struct{})}
	m.mu.Lock()
	m.channels[cfg.Account] = ch
	m.mu.Unlock()

	logx.Noticef("im", "%s 通道启动 platform=%s", cfg.Account, cfg.Platform)
	m.setStatus(Status{Account: cfg.Account, Platform: cfg.Platform, State: StateConnecting})
	go m.run(ctx, ch)
}

// Stop 停掉一条通道。
func (m *Manager) Stop(account string) {
	m.mu.Lock()
	ch := m.channels[account]
	delete(m.channels, account)
	m.mu.Unlock()
	if ch != nil {
		m.stopChannel(ch)
	}
}

// Close 停掉全部通道并阻止后续启动。可重复调用。
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	channels := make([]*Channel, 0, len(m.channels))
	for _, ch := range m.channels {
		channels = append(channels, ch)
	}
	m.channels = make(map[string]*Channel)
	m.mu.Unlock()

	for _, ch := range channels {
		m.stopChannel(ch)
	}
}

// run 是一条通道的协程：跑适配器，把消息转给 onInbound，退出后按需重连。
func (m *Manager) run(ctx context.Context, ch *Channel) {
	defer close(ch.done)
	inbound := make(chan Inbound, inboundBuffer)
	// 收件转发协程：适配器只管写，这里把它交给上层并记录到达时间。
	// 同时在每条消息落定后顺手把游标写盘：进程被强杀时游标不会退回太多，
	// 顶多多拉到一两条已处理的消息（平台侧仍会按 update_id 去重）。
	forwardDone := make(chan struct{})
	go func() {
		defer close(forwardDone)
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-inbound:
				if !ok {
					return
				}
				// 收到消息是整条链路的关键一跳，必须留下痕迹：排查「发了没反应」
				// 时先看这条有没有出现，就能判断卡在收消息还是在回合。
				logx.Noticef("im", "%s 收到消息 chat=%s user=%s bytes=%d",
					ch.cfg.Account, msg.ChatID, msg.UserID, len(msg.Text))
				m.noteInbound(ch.cfg.Account, msg)
				if m.onInbound != nil {
					m.onInbound(msg)
				}
				if err := m.persistCursor(ch.cfg, ch.adapter); err != nil {
					logx.Warnf("im", "%s 保存游标失败：%s", ch.cfg.Account, logx.SafeError(err))
				}
			}
		}
	}()

	err := ch.adapter.Start(ctx, inbound)
	close(inbound)
	<-forwardDone

	if ctx.Err() != nil {
		return
	}
	if err != nil {
		// 适配器彻底退出：记失败并保留原因。自动重连由外层调用方在设置页
		// 「重新连接」或重启应用触发，不在这里无限重试，避免把错误刷屏。
		logx.Warnf("im", "%s 通道退出：%s", ch.cfg.Account, logx.SafeError(err))
		m.setStatus(Status{
			Account:  ch.cfg.Account,
			Platform: ch.cfg.Platform,
			State:    StateFailed,
			Error:    logx.SafeError(err),
		})
	}
}

// stopChannel 取消并等待一条通道退出。
func (m *Manager) stopChannel(ch *Channel) {
	ch.cancel()
	select {
	case <-ch.done:
	case <-time.After(stopTimeout):
		logx.Warnf("im", "%s 通道关闭超时", ch.cfg.Account)
	}
	if err := m.persistCursor(ch.cfg, ch.adapter); err != nil {
		logx.Warnf("im", "%s 保存游标失败：%s", ch.cfg.Account, logx.SafeError(err))
	}
	m.setStatus(Status{Account: ch.cfg.Account, Platform: ch.cfg.Platform, State: StateStopped})
}

// noteInbound 记录一次收到消息的时间，并把状态刷成已连接。
func (m *Manager) noteInbound(account string, msg Inbound) {
	m.mu.Lock()
	st := m.statuses[account]
	st.Account = account
	st.Platform = msg.Platform
	st.State = StateReady
	st.Error = ""
	st.LastInboundAt = msg.At
	m.statuses[account] = st
	sink := m.onStatus
	snapshot := st
	m.mu.Unlock()
	if sink != nil {
		sink(snapshot)
	}
}

// NoteOutbound 记录一次成功发出回复的时间。上层发完消息后调用。
func (m *Manager) NoteOutbound(account string, at time.Time) {
	m.mu.Lock()
	st, ok := m.statuses[account]
	if !ok {
		m.mu.Unlock()
		return
	}
	st.LastOutboundAt = at
	m.statuses[account] = st
	sink := m.onStatus
	snapshot := st
	m.mu.Unlock()
	if sink != nil {
		sink(snapshot)
	}
}

// setStatus 写入状态并通知订阅者。
func (m *Manager) setStatus(st Status) {
	m.mu.Lock()
	m.statuses[st.Account] = st
	sink := m.onStatus
	m.mu.Unlock()
	if sink != nil {
		sink(st)
	}
}

// Adapter 返回某条通道正在用的适配器，供上层发消息。没有时返回 nil。
func (m *Manager) Adapter(account string) Adapter {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ch, ok := m.channels[account]; ok {
		return ch.adapter
	}
	return nil
}

// buildAdapter 按配置构造适配器。
func buildAdapter(cfg Config) (Adapter, error) {
	switch cfg.Platform {
	case PlatformTelegram:
		return &TelegramAdapter{
			Token:       cfg.TelegramToken,
			AccountName: cfg.Account,
		}, nil
	case PlatformWeixin:
		return &WeixinAdapter{
			Token:       cfg.WeixinToken,
			SelfUserID:  cfg.WeixinSelfID,
			AccountName: cfg.Account,
		}, nil
	case PlatformFeishu:
		return &FeishuAdapter{
			AppID:       cfg.FeishuAppID,
			AppSecret:   cfg.FeishuSecret,
			Domain:      cfg.FeishuDomain,
			AccountName: cfg.Account,
		}, nil
	case PlatformQQ:
		return &QQAdapter{
			AppID:       cfg.QQAppID,
			AppSecret:   cfg.QQAppSecret,
			AccountName: cfg.Account,
		}, nil
	}
	return nil, errors.New("没有可用的适配器：" + string(cfg.Platform))
}

// loadCursor 把持久化的游标装回适配器。
func (m *Manager) loadCursor(cfg Config, adapter Adapter) error {
	if cfg.CursorFile == "" {
		return nil
	}
	data, err := os.ReadFile(cfg.CursorFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var cursors Cursors
	if err := json.Unmarshal(data, &cursors); err != nil {
		return err
	}
	switch a := adapter.(type) {
	case *TelegramAdapter:
		a.Offset = cursors.TelegramOffset
	case *WeixinAdapter:
		a.Buf = cursors.WeixinBuf
	case *QQAdapter:
		a.setCursor(cursors.QQSessionID, cursors.QQSeq)
	}
	return nil
}

// persistCursor 把适配器的当前游标写回文件。
func (m *Manager) persistCursor(cfg Config, adapter Adapter) error {
	if cfg.CursorFile == "" {
		return nil
	}
	var cursors Cursors
	switch a := adapter.(type) {
	case *TelegramAdapter:
		cursors.TelegramOffset = a.Offset
	case *WeixinAdapter:
		cursors.WeixinBuf = a.Buf
	case *QQAdapter:
		sessionID, seq := a.cursor()
		cursors.QQSessionID = sessionID
		if _, ok := a.seq(); ok {
			cursors.QQSeq = &seq
		}
	}
	data, err := json.MarshalIndent(cursors, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cfg.CursorFile), 0o700); err != nil {
		return err
	}
	return os.WriteFile(cfg.CursorFile, data, 0o600)
}

// RegisterForTest 把一个已经构造好的适配器登记成运行中的通道，供上层测试
// 绕过真实网络验证回合桥。生产代码不应调用它。
func (m *Manager) RegisterForTest(account string, adapter Adapter) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.channels[account] = &Channel{
		cfg:     Config{Account: account, Platform: adapter.Platform(), Enabled: true},
		adapter: adapter,
		cancel:  func() {},
		done:    make(chan struct{}),
	}
	m.statuses[account] = Status{Account: account, Platform: adapter.Platform(), State: StateReady}
}
