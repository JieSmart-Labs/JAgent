package app

import (
	"context"
	"time"

	"jagent/internal/im"
	"jagent/internal/logx"
)

// 微信扫码登录的界面状态机。
//
// 会话在后台协程里跑：取码 → 轮询状态 → 成功后写回配置并重建通道。界面只读
// 快照字段，所有写回都经 onMain。

// WeixinLoginState 是登录会话当前所处的阶段，供设置页渲染。
type WeixinLoginState string

const (
	// WeixinLoginIdle 表示没有进行中的登录。
	WeixinLoginIdle WeixinLoginState = ""
	// WeixinLoginLoading 表示正在向微信申请二维码。
	WeixinLoginLoading WeixinLoginState = "loading"
	// WeixinLoginWaiting 表示二维码已就绪，等待扫码。
	WeixinLoginWaiting WeixinLoginState = "waiting"
	// WeixinLoginScanned 表示已扫码，等待手机确认。
	WeixinLoginScanned WeixinLoginState = "scanned"
	// WeixinLoginDone 表示登录成功，凭据已写入配置。
	WeixinLoginDone WeixinLoginState = "done"
	// WeixinLoginExpired 表示二维码过期。
	WeixinLoginExpired WeixinLoginState = "expired"
	// WeixinLoginFailed 表示登录失败。
	WeixinLoginFailed WeixinLoginState = "failed"
)

// BeginWeixinLogin 为指定下标的微信通道开始扫码登录。
//
// 会取消上一个仍在进行的登录：同一时刻只允许一个二维码，避免用户面对两个
// 都不知道哪个有效的码。
func (a *App) BeginWeixinLogin(index int) {
	if index < 0 || index >= len(a.IMChannels) {
		return
	}
	a.cancelWeixinLogin()
	ctx, cancel := context.WithCancel(context.Background())
	a.weixinLoginCancel = cancel
	// 序号在发起时取：cancelWeixinLogin 已经自增过一次，这里记下新值，让
	// 被取消的上一轮协程的迟到回调全部作废。只在这里与 onMain 回调里读写，
	// 均在主线程。
	seq := a.weixinLoginSeq

	a.WeixinLoginState = WeixinLoginLoading
	a.WeixinLoginMessage = "正在申请二维码…"
	a.WeixinLoginQR = ""
	a.WeixinLoginIndex = index

	login := &im.WeixinLogin{}
	go func() {
		defer a.Guard("im", "微信扫码登录")()
		code, err := login.Begin(ctx)
		if err != nil {
			a.onMain(func() {
				if seq != a.weixinLoginSeq {
					return
				}
				a.WeixinLoginState = WeixinLoginFailed
				a.WeixinLoginMessage = err.Error()
			})
			return
		}
		a.onMain(func() {
			if seq != a.weixinLoginSeq {
				return
			}
			a.WeixinLoginState = WeixinLoginWaiting
			a.WeixinLoginMessage = "请用微信扫描二维码，并在手机上确认"
			a.WeixinLoginQR = code.Image
		})
		logx.Noticef("im", "微信登录二维码已生成 expires=%s", code.ExpiresAt.Format(time.RFC3339))

		result := login.Wait(ctx, code.Code, func(r im.LoginResult) {
			// 每个状态都记一条：扫码没反应时这是唯一能看出卡在哪里的线索。
			logx.Noticef("im", "微信扫码状态=%s message=%q", r.State, r.Message)
			a.onMain(func() {
				if seq != a.weixinLoginSeq {
					return
				}
				switch r.State {
				case im.QRScanned:
					a.WeixinLoginState = WeixinLoginScanned
					a.WeixinLoginMessage = "已扫码，请在手机上确认"
				case im.QRExpired:
					a.WeixinLoginState = WeixinLoginExpired
					a.WeixinLoginMessage = "二维码已过期，请重新获取"
				case im.QRFailed:
					a.WeixinLoginState = WeixinLoginFailed
					a.WeixinLoginMessage = r.Message
				}
			})
		})

		logx.Noticef("im", "微信登录结束 state=%s token=%v botid=%q message=%q",
			result.State, result.Token != "", result.BotID, result.Message)
		a.onMain(func() {
			if seq != a.weixinLoginSeq {
				return
			}
			switch result.State {
			case im.QRSuccess:
				a.applyWeixinLogin(index, result)
			case im.QRExpired:
				a.WeixinLoginState = WeixinLoginExpired
				a.WeixinLoginMessage = "二维码已过期，请重新获取"
			case im.QRFailed:
				a.WeixinLoginState = WeixinLoginFailed
				a.WeixinLoginMessage = result.Message
			}
		})
	}()
}

// applyWeixinLogin 把登录成功的凭据写进配置并重建通道。
func (a *App) applyWeixinLogin(index int, result im.LoginResult) {
	if index < 0 || index >= len(a.IMChannels) {
		return
	}
	a.IMChannels[index].Token = result.Token
	if result.BotID != "" {
		a.IMChannels[index].SelfUserID = result.BotID
	}
	a.IMChannels[index].Enabled = true
	a.WeixinLoginState = WeixinLoginDone
	a.WeixinLoginMessage = "登录成功，通道已启用"
	a.WeixinLoginQR = ""
	a.SaveConfig()
	a.ReloadIM()
	logx.Noticef("im", "微信通道 %q 登录成功并已启用", a.IMChannels[index].Name)
}

// CancelWeixinLogin 取消进行中的登录。没有登录时是空操作。
func (a *App) CancelWeixinLogin() {
	a.cancelWeixinLogin()
	a.WeixinLoginState = WeixinLoginIdle
	a.WeixinLoginMessage = ""
	a.WeixinLoginQR = ""
}

// cancelWeixinLogin 只取消协程，不动界面字段。序号在这里自增，让被取消
// 的协程之后到达的回调全部失效。
func (a *App) cancelWeixinLogin() {
	a.weixinLoginSeq++
	if a.weixinLoginCancel != nil {
		a.weixinLoginCancel()
		a.weixinLoginCancel = nil
	}
}

// WeixinLoginActive 报告是否有进行中的登录。
func (a *App) WeixinLoginActive() bool {
	switch a.WeixinLoginState {
	case WeixinLoginLoading, WeixinLoginWaiting, WeixinLoginScanned:
		return true
	}
	return false
}
