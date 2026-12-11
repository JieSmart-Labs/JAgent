package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"jagent/internal/config"
	"jagent/internal/logx"
	"jagent/internal/plugins"
)

// 插件宿主通道的授权接线。判定层在 internal/plugins：Grants 先看清单声明，
// 再看批准表。这里补三件事：运行时的批准表、首次询问（弹框）、批准与拒绝
// 的持久化与审计。真正的通道执行在 plugin_channels.go。
//
// 并发：请求来自插件进程的读取协程，判定与等待都在那条协程上；弹框经
// onMain 回主线程，批准表的记录也经 onMainSync 回主线程写，因此 App 的
// PluginGrants / PluginGrantDeclined 仍只在主线程改，和其它偏好一样。

// pluginAskTimeout 限制一次授权询问的等待时间。Transport.answer 给每次应答
// 30 秒的 ctx，询问必须更短，否则授权框还开着、应答窗口已经关了，插件会先
// 收到超时。
const pluginAskTimeout = 20 * time.Second

// 通道拒绝码。与 plugins 的拒绝码并存：授权层用 GrantNotDeclared /
// GrantNotApproved，通道自身的问题（存储不可用、通知限流、无窗口）用下面
// 这些码，插件按码分支即可。
const (
	// pluginCodeHostError 表示宿主侧暂时不可用（会话存储打不开、读库失败）。
	pluginCodeHostError = "host_error"
	// pluginCodeNotFound 表示请求的会话不存在。
	pluginCodeNotFound = "session_not_found"
	// pluginCodeNotifyThrottled 表示这条通知被限流丢弃。
	pluginCodeNotifyThrottled = "notify_throttled"
	// pluginCodeNoWindow 表示宿主没有窗口，通知无法展示。
	pluginCodeNoWindow = "no_window"
)

// pluginChannelError 是宿主通道对插件请求的拒绝。Code 是稳定码，Message 是
// 中文原因。Transport 的 rpcError 只有 message 一个字段可带（系一个
// JSON-RPC 错误对象，code 固定 -32603），因此错误码拼进文案开头，形如
// "[grant_not_declared] 插件 demo 未声明 sessions.read…"；插件用前缀匹配
// 取值，不要匹配后面的中文。
type pluginChannelError struct {
	code    string
	message string
}

// Error 返回带拒绝码的文案。
func (e *pluginChannelError) Error() string {
	if e.code == "" {
		return e.message
	}
	return "[" + e.code + "] " + e.message
}

// Code 返回稳定的拒绝码，没有码时为空串。
func (e *pluginChannelError) Code() string { return e.code }

// PluginGrantMessage 返回通道授权框的说明文案。内容按 spec 第 9 节第 2、3
// 条：grant 只控制宿主通道，不改变插件进程已有的文件与网络权限；授予会话
// 权限等于读写全部会话。通知通道另写明限流上限。
func PluginGrantMessage(plugin, grant string) string {
	var b strings.Builder
	switch grant {
	case plugins.GrantSessionsRead:
		b.WriteString("允许「" + plugin + "」读取你的全部会话标题与消息正文。")
	case plugins.GrantSessionsWrite:
		b.WriteString("允许「" + plugin + "」向你的会话发消息，消息会标注来自这个插件。")
	case plugins.GrantNotifications:
		fmt.Fprintf(&b, "允许「%s」发送系统通知，每个插件最多 %d 条/分钟、%d 条/24 小时。",
			plugin, plugins.NotifyPerMinute, plugins.NotifyPerDay)
	default:
		b.WriteString("允许「" + plugin + "」使用 " + grant + " 通道。")
	}
	b.WriteString("\n\ngrants 只控制宿主提供的通道（读会话、发消息、系统通知），不改变插件进程已有的文件与网络权限：它仍以你的账号权限运行，能读写你能读写的任何文件，也能访问网络。")
	if grant == plugins.GrantSessionsRead || grant == plugins.GrantSessionsWrite {
		b.WriteString("\n授予一个插件的会话权限，等于允许它读写你所有会话。")
	}
	b.WriteString("\n拒绝后这个通道保持关闭，插件不再为此重复询问。")
	return b.String()
}

// PluginGrantTitle 返回通道授权框的标题，按 grant 说清要放行什么。
func PluginGrantTitle(plugin, grant string) string {
	switch grant {
	case plugins.GrantSessionsRead:
		return "允许「" + plugin + "」读取会话？"
	case plugins.GrantSessionsWrite:
		return "允许「" + plugin + "」向会话发消息？"
	case plugins.GrantNotifications:
		return "允许「" + plugin + "」发送通知？"
	default:
		return "允许「" + plugin + "」使用 " + grant + "？"
	}
}

// grantsTable 返回运行时批准表，首次调用时用偏好里的批准记录灌入。延迟
// 构造：视图每帧重建，不能每帧 new 一份；插件进程启动前 Boot 里已经
// LoadSettings，生产路径上首次判定时记录已经就位。
func (a *App) grantsTable() *plugins.Grants {
	a.pluginGrantMu.Lock()
	defer a.pluginGrantMu.Unlock()
	return a.ensureGrantsLocked()
}

// ensureGrantsLocked 在持 pluginGrantMu 时构造或返回批准表。
func (a *App) ensureGrantsLocked() *plugins.Grants {
	if a.pluginGrants != nil {
		return a.pluginGrants
	}
	g := plugins.NewGrants()
	for _, key := range a.PluginGrants {
		plugin, grant, ok := splitPluginGrantKey(key)
		if !ok || !pluginGrantKnown(grant) {
			continue
		}
		g.Set(plugin, grant, true)
	}
	a.pluginGrants = g
	return a.pluginGrants
}

// splitPluginGrantKey 把「插件名@grant」拆回两段。插件名由清单规则保证不含
// @，因此从最后一个 @ 切；任一段为空时返回 ok=false。
func splitPluginGrantKey(key string) (plugin, grant string, ok bool) {
	i := strings.LastIndex(key, "@")
	if i <= 0 || i == len(key)-1 {
		return "", "", false
	}
	return strings.TrimSpace(key[:i]), strings.TrimSpace(key[i+1:]), true
}

// pluginGrantDeclined 报告某个「插件名@grant」是否被用户明确拒绝过。调用方
// 必须持有 pluginGrantMu：列表由主线程写，判定在插件协程读。
func (a *App) pluginGrantDeclined(key string) bool {
	for _, item := range a.PluginGrantDeclined {
		if item == key {
			return true
		}
	}
	return false
}

// pluginGrantDeclinedLocked 在持锁状态下判断拒绝记录。
func (a *App) pluginGrantDeclinedLocked(key string) bool {
	a.pluginGrantMu.Lock()
	defer a.pluginGrantMu.Unlock()
	return a.pluginGrantDeclined(key)
}

// authorizePluginChannel 是对所有宿主通道的统一判定。未声明直接拒绝；声明
// 未批准时先查「拒绝过」记录，再看是否需要弹框；用户批准后写批准表与偏好，
// 拒绝则写拒绝列表，之后不再询问。
func (a *App) authorizePluginChannel(ctx context.Context, p plugins.Plugin, grant string) error {
	denial := a.grantsTable().Authorize(p.Manifest, grant)
	if denial == nil {
		return nil
	}
	var grantDenial *plugins.GrantDenial
	if !errors.As(denial, &grantDenial) {
		return denial
	}
	if grantDenial.Code() != plugins.GrantNotApproved {
		return &pluginChannelError{code: grantDenial.Code(), message: grantDenial.Error()}
	}
	key := config.PluginGrantKey(p.Name, grant)
	if key == "" {
		return &pluginChannelError{code: grantDenial.Code(), message: grantDenial.Error()}
	}
	if a.pluginGrantDeclinedLocked(key) {
		return &pluginChannelError{
			code:    plugins.GrantNotApproved,
			message: "插件 " + p.Name + " 的 " + grant + " 通道已被你拒绝，宿主不开放该通道",
		}
	}
	allowed, answered := a.askPluginGrant(ctx, p.Name, grant)
	if !answered {
		logx.Warnf("plugin", "%s grant %s was not answered; channel stays closed", p.Name, grant)
		return &pluginChannelError{
			code:    plugins.GrantNotApproved,
			message: "插件 " + p.Name + " 的 " + grant + " 通道这次没有得到批准",
		}
	}
	a.onMainSync(func() { a.recordPluginGrant(p.Name, grant, allowed) })
	if !allowed {
		return &pluginChannelError{
			code:    plugins.GrantNotApproved,
			message: "插件 " + p.Name + " 的 " + grant + " 通道已被你拒绝，宿主不开放该通道",
		}
	}
	return nil
}

// askPluginGrant 询问用户是否放行一个通道，返回 (是否允许, 是否得到回答)。
// 没有回答（超时、ctx 取消、没有窗口）时 answered 为 false：这种拒绝不写
// 进「拒绝过」列表，下一次请求仍会再问。
//
// 没有窗口时无人可问，按拒绝处理；测试通过 PluginGrantApprover 代替界面
// 作答，与 ToolApprover 同一种注入方式。
//
// 一次只问一个：并发请求先排队拿槽位，等槽位与等答复共用同一个
// pluginAskTimeout 预算，因此任何一次询问的总时长都不会超过 Transport 的
// 30 秒应答窗口。
func (a *App) askPluginGrant(ctx context.Context, plugin, grant string) (bool, bool) {
	if a.PluginGrantApprover != nil {
		return a.PluginGrantApprover(plugin, grant), true
	}
	if a.Win == nil {
		logx.Warnf("plugin", "%s asked for %s with no window; declined", plugin, grant)
		return false, false
	}
	askCtx, cancel := context.WithTimeout(ctx, pluginAskTimeout)
	defer cancel()
	slot := a.grantAskSlot()
	select {
	case <-slot:
	case <-askCtx.Done():
		logx.Warnf("plugin", "%s grant %s asked too soon after another ask; channel stays closed", plugin, grant)
		return false, false
	}
	defer func() { slot <- struct{}{} }()

	answer := make(chan bool, 1)
	// 只投递不等待：主线程如果正被 hook 调用阻塞，弹框会晚一点出现，但不能
	// 让这条插件请求跟着一起等死；等待预算由下面的 askCtx 统一兜住。
	a.onMain(func() {
		a.GrantOpen = true
		a.GrantPlugin = plugin
		a.GrantName = grant
		a.GrantAnswer = answer
	})
	select {
	case allowed := <-answer:
		return allowed, true
	case <-askCtx.Done():
		if ctx.Err() != nil {
			logx.Warnf("plugin", "%s grant %s ask canceled: %s", plugin, grant, logx.SafeError(ctx.Err()))
		} else {
			logx.Warnf("plugin", "%s grant %s ask timed out after %s", plugin, grant, pluginAskTimeout)
		}
	}
	a.onMain(func() {
		if a.GrantAnswer == answer {
			a.clearGrantAsk()
		}
	})
	return false, false
}

// grantAskSlot 返回授权询问的槽位信号量，首次调用时构造并放一个令牌。槽位
// 让并发询问串行，同时保留「一次只开一个框」的约束。
func (a *App) grantAskSlot() chan struct{} {
	a.grantAskOnce.Do(func() {
		a.grantAskSlots = make(chan struct{}, 1)
		a.grantAskSlots <- struct{}{}
	})
	return a.grantAskSlots
}

// clearGrantAsk 关掉授权框并丢弃应答通道；只在主线程调用。
func (a *App) clearGrantAsk() {
	a.GrantOpen = false
	a.GrantPlugin = ""
	a.GrantName = ""
	a.GrantAnswer = nil
}

// ResolvePluginGrantChoice 是授权框的答复，由视图线程调用。allow 为真表示
// 放行；否则这个通道保持关闭。记录批准态与落盘由等待中的请求在主线程完成，
// 这里只交出选择。
func (a *App) ResolvePluginGrantChoice(allow bool) {
	answer := a.GrantAnswer
	a.clearGrantAsk()
	if answer == nil {
		return
	}
	answer <- allow
}

// recordPluginGrant 记录一次授权决定并落盘。只在主线程调用：偏好字段和
// 批准表都在主线程改，避免与视图线程竞争。审计日志只写插件名、grant 与
// 结果，不含任何消息正文。
func (a *App) recordPluginGrant(plugin, grant string, allow bool) {
	key := config.PluginGrantKey(plugin, grant)
	if key == "" {
		return
	}
	a.pluginGrantMu.Lock()
	a.ensureGrantsLocked().Set(plugin, grant, allow)
	if allow {
		a.PluginGrantDeclined = removeKey(a.PluginGrantDeclined, key)
		a.PluginGrants = appendUniqueKey(a.PluginGrants, key)
	} else {
		a.PluginGrants = removeKey(a.PluginGrants, key)
		a.PluginGrantDeclined = appendUniqueKey(a.PluginGrantDeclined, key)
	}
	a.pluginGrantMu.Unlock()
	if allow {
		logx.Noticef("plugin", "approved grant %s for %s", grant, plugin)
	} else {
		logx.Noticef("plugin", "declined grant %s for %s; channel stays closed", grant, plugin)
	}
	a.savePreferences()
}

// RevokePluginGrants 撤销一个插件的全部通道批准，供设置页或卸载时使用。
// 批准表与偏好一起清空，拒绝列表也一并清掉，下次请求会重新询问。
func (a *App) RevokePluginGrants(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	a.pluginGrantMu.Lock()
	if a.pluginGrants != nil {
		a.pluginGrants.RevokeAll(name)
	}
	keptApproved := a.PluginGrants[:0]
	for _, key := range a.PluginGrants {
		if plugin, _, ok := splitPluginGrantKey(key); ok && plugin == name {
			continue
		}
		keptApproved = append(keptApproved, key)
	}
	a.PluginGrants = keptApproved
	keptDeclined := a.PluginGrantDeclined[:0]
	for _, key := range a.PluginGrantDeclined {
		if plugin, _, ok := splitPluginGrantKey(key); ok && plugin == name {
			continue
		}
		keptDeclined = append(keptDeclined, key)
	}
	a.PluginGrantDeclined = keptDeclined
	a.pluginGrantMu.Unlock()
	a.savePreferences()
	logx.Noticef("plugin", "revoked all grants for %s", name)
}
