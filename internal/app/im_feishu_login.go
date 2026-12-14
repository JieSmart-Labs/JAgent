package app

import (
	"context"
	"time"

	"jagent/internal/im"
	"jagent/internal/logx"
)

// 飞书扫码创建应用的界面状态机，形状与微信扫码登录一致：
// 后台协程取码 → 轮询 → 成功写配置并重建通道，界面只读快照字段。

// FeishuLoginState 是飞书创建应用会话的阶段。
type FeishuLoginState string

const (
	// FeishuLoginIdle 表示没有进行中的创建。
	FeishuLoginIdle FeishuLoginState = ""
	// FeishuLoginLoading 表示正在向飞书申请创建页。
	FeishuLoginLoading FeishuLoginState = "loading"
	// FeishuLoginWaiting 表示创建页已就绪，等待扫码确认。
	FeishuLoginWaiting FeishuLoginState = "waiting"
	// FeishuLoginDone 表示创建成功，凭据已写入配置。
	FeishuLoginDone FeishuLoginState = "done"
	// FeishuLoginDenied 表示用户取消。
	FeishuLoginDenied FeishuLoginState = "denied"
	// FeishuLoginExpired 表示创建页过期。
	FeishuLoginExpired FeishuLoginState = "expired"
	// FeishuLoginFailed 表示失败。
	FeishuLoginFailed FeishuLoginState = "failed"
)

// FeishuLoginActive 报告是否有进行中的创建。
func (a *App) FeishuLoginActive() bool {
	switch a.FeishuLoginState {
	case FeishuLoginLoading, FeishuLoginWaiting:
		return true
	}
	return false
}

// BeginFeishuLogin 为指定下标的飞书通道开始扫码创建应用。
func (a *App) BeginFeishuLogin(index int) {
	if index < 0 || index >= len(a.IMChannels) {
		return
	}
	a.cancelFeishuLogin()
	ctx, cancel := context.WithCancel(context.Background())
	a.feishuLoginCancel = cancel
	// 序号由 cancelFeishuLogin 在取消上一轮时自增，这里记下新值；协程里每个
	// onMain 回调先比对它，过期的一律丢弃。
	seq := a.feishuLoginSeq

	a.FeishuLoginState = FeishuLoginLoading
	a.FeishuLoginMessage = "正在申请创建页…"
	a.FeishuLoginQR = ""
	a.FeishuLoginIndex = index

	reg := &im.FeishuRegistration{Domain: a.IMChannels[index].Domain}
	go func() {
		defer a.Guard("im", "飞书扫码创建应用")()
		code, err := reg.Begin(ctx)
		if err != nil {
			a.onMain(func() {
				if seq != a.feishuLoginSeq {
					return
				}
				a.FeishuLoginState = FeishuLoginFailed
				a.FeishuLoginMessage = err.Error()
			})
			return
		}
		a.onMain(func() {
			if seq != a.feishuLoginSeq {
				return
			}
			a.FeishuLoginState = FeishuLoginWaiting
			a.FeishuLoginMessage = "请用飞书扫码，在页面上确认创建应用"
			a.FeishuLoginQR = code.URL
		})
		logx.Noticef("im", "飞书创建页已生成 code=%s expires=%s", code.UserCode, code.ExpiresAt.Format(time.RFC3339))

		result := reg.Wait(ctx, code, func(r im.PollResult) {
			logx.Verbosef("im", "飞书创建状态=%s message=%q", r.State, r.Message)
		})

		logx.Noticef("im", "飞书创建结束 state=%s has_appid=%v message=%q",
			result.State, result.Credentials.AppID != "", result.Message)
		a.onMain(func() {
			if seq != a.feishuLoginSeq {
				return
			}
			switch result.State {
			case im.FeishuQRSuccess:
				a.applyFeishuLogin(index, result.Credentials)
			case im.FeishuQRDenied:
				a.FeishuLoginState = FeishuLoginDenied
				a.FeishuLoginMessage = "已取消创建"
				a.FeishuLoginQR = ""
			case im.FeishuQRExpired:
				a.FeishuLoginState = FeishuLoginExpired
				a.FeishuLoginMessage = "创建页已过期，请重新获取"
				a.FeishuLoginQR = ""
			default:
				a.FeishuLoginState = FeishuLoginFailed
				a.FeishuLoginMessage = result.Message
				a.FeishuLoginQR = ""
			}
		})
	}()
}

// applyFeishuLogin 把创建成功的应用凭据写进配置并重建通道。
func (a *App) applyFeishuLogin(index int, creds im.FeishuAppCredentials) {
	if index < 0 || index >= len(a.IMChannels) {
		return
	}
	a.IMChannels[index].AppID = creds.AppID
	a.IMChannels[index].Secret = creds.AppSecret
	if a.IMChannels[index].Domain == "" {
		a.IMChannels[index].Domain = "feishu"
	}
	a.IMChannels[index].Enabled = true
	a.FeishuLoginState = FeishuLoginDone
	a.FeishuLoginMessage = "创建成功，通道已启用"
	a.FeishuLoginQR = ""
	a.SaveConfig()
	a.ReloadIM()
	logx.Noticef("im", "飞书通道 %q 创建成功并已启用 app_id=%s", a.IMChannels[index].Name, creds.AppID)
}

// CancelFeishuLogin 取消进行中的创建。
func (a *App) CancelFeishuLogin() {
	a.cancelFeishuLogin()
	a.FeishuLoginState = FeishuLoginIdle
	a.FeishuLoginMessage = ""
	a.FeishuLoginQR = ""
}

// cancelFeishuLogin 只取消协程，不动界面字段。序号在这里自增，让被取消
// 的协程之后到达的回调全部失效。
func (a *App) cancelFeishuLogin() {
	a.feishuLoginSeq++
	if a.feishuLoginCancel != nil {
		a.feishuLoginCancel()
		a.feishuLoginCancel = nil
	}
}
