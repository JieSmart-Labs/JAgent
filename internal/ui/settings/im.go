package settings

import (
	"fmt"

	"jagent/internal/app"
	"jagent/internal/im"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// imSettings 是「消息通道」分区：列出配置里的通道，就地开关与编辑凭证。
//
// 与 MCP 分区同一套形态：列表在上，选中项的编辑器在下。保存即生效——写回
// config.json 后调 ReloadIM 重建运行时，不需要重启应用。
func imSettings(a *app.App, c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "消息通道").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "在 Telegram、微信等聊天里给这个 agent 发消息。每条聊天各占一条独立会话，默认只能调用只读工具。").
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2).LineHeight(1.4)

	imChannelList(a, c, t)

	if a.IMEditIndex >= 0 && a.IMEditIndex < len(a.IMChannels) {
		imChannelEditor(a, c, t)
	}
}

// imChannelList 是通道列表：每行显示名称、平台与状态，右侧是开关。
func imChannelList(a *app.App, c *ui.Context, t *ui.Theme) {
	ui.Box(c).FillWidth().MarginTop(16).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.20)).
		Children(func() {
			if len(a.IMChannels) == 0 {
				ui.Row(c).FillWidth().Padding(14, 16).Children(func() {
					ui.Text(c, "还没有通道。点下面的「添加通道」开始。").
						FontSize(kit.TextSmall).TextColor(t.TextMuted)
				})
			}
			for i := range a.IMChannels {
				channel := &a.IMChannels[i]
				imChannelRow(a, c, t, i, channel)
				settingsDivider(c, 0.4)
			}
			imAddChannelRow(a, c, t)
		})
}

// imChannelRow 是列表里的一行。
func imChannelRow(a *app.App, c *ui.Context, t *ui.Theme, index int, channel *app.IMChannel) {
	platform := im.Platform(channel.Kind)
	// 通道还没启动过时状态为空，显示成「未启动」而不是空白。
	status, ok := a.IMStatusFor(channel.Name)
	if !ok || status.State == "" {
		status = im.Status{Account: channel.Name, Platform: platform, State: im.StateStopped}
	}

	ui.Row(c).FillWidth().Padding(12, 14).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, channel.Name).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).
				SingleLine().Ellipsis("…")
			ui.Textf(c, "%s · %s", platform.Label(), status.State.Label()).
				FontSize(kit.TextMeta).TextColor(imStatusColor(status, t)).SingleLine()
			if status.Error != "" {
				ui.Text(c, status.Error).FontSize(kit.TextMeta).
					TextColor(t.Danger).SingleLine().Ellipsis("…")
			}
		})
		// 开关变了立刻保存并重建运行时，与 MCP 分区一致。键用行下标而不是
		// 通道名：名称可编辑，改名会让键跟着变、开关状态在下一帧丢失；下标
		// 与列表动作（编辑、删除）用的是同一个身份。
		if ui.Switch(c.Key(fmt.Sprintf("im-enabled-%d", index)), &channel.Enabled).
			Label("启用 " + channel.Name).Changed() {
			a.SaveConfig()
			a.ReloadIM()
		}
		if kit.ConfigButton(c, "编辑", kit.ConfigNeutral, false).Width(52).Clicked() {
			a.IMEditIndex = index
		}
	})
}

// imStatusColor 按状态给颜色：失败红、就绪绿、未配置灰。
func imStatusColor(status im.Status, t *ui.Theme) ui.Color {
	switch status.State {
	case im.StateReady:
		return t.Success
	case im.StateFailed:
		return t.Danger
	case im.StateConnecting:
		return t.Accent
	}
	return t.TextMuted
}

// imAddChannelRow 是列表末尾的「添加通道」。
func imAddChannelRow(a *app.App, c *ui.Context, t *ui.Theme) {
	ui.Row(c).FillWidth().Padding(12, 12).AlignItems(ui.Center).Children(func() {
		if kit.ConfigButton(c, "添加通道", kit.ConfigPrimary, false).Clicked() {
			a.AddIMChannel()
		}
	})
}

// imChannelEditor 是选中通道的编辑器：平台、凭证、删除。
func imChannelEditor(a *app.App, c *ui.Context, t *ui.Theme) {
	channel := &a.IMChannels[a.IMEditIndex]
	platform := im.Platform(channel.Kind)

	ui.Box(c).FillWidth().MarginTop(16).Padding(14, 16).Radius(kit.RadiusCard).
		Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.24)).
		Children(func() {
			ui.Text(c, "编辑通道").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Text)

			// 名称。输入框的读屏名用固定字段名，不拿当前值充当名字：值一变
			// 名字也跟着变，读屏念出来的是内容而不是这个字段是什么。
			kit.ConfigLabel(c, "名称")
			kit.ConfigInput(c, "im-name", "名称", "这个通道的显示名", &channel.Name).FillWidth()

			// 平台。下拉框用平台显示名作选中值，写回时换算成 kind。
			kit.ConfigLabel(c, "平台")
			a.SyncIMPlatformPick()
			if ui.Select(c, &a.IMPlatformLabel, imPlatformLabels()).Width(200).Label("平台").Changed() {
				if p, ok := imPlatformOfLabel(a.IMPlatformLabel); ok {
					channel.Kind = string(p)
				}
			}
			platform = im.Platform(channel.Kind)

			// 凭证字段按平台切换。
			switch platform {
			case im.PlatformTelegram:
				kit.ConfigLabel(c, "Bot Token")
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					key := kit.ConfigInput(c, "im-token", "Bot Token", "从 @BotFather 获取", &channel.Token).Grow(1)
					if !a.ConfigReveal {
						key.Password()
					}
					revealIM(a, c)
				})
				ui.Text(c, "明文保存在 ~/.jagent/config.json。").
					FontSize(kit.TextMeta).TextColor(t.TextMuted)
			case im.PlatformWeixin:
				imWeixinLoginBlock(a, c, t, a.IMEditIndex)
			case im.PlatformFeishu:
				imFeishuBlock(a, c, t, a.IMEditIndex)
			case im.PlatformQQ:
				imQQBlock(a, c, t, a.IMEditIndex)
			default:
				ui.Text(c, platform.Label()+" 通道尚未实现，配置会保存但不会连接。").
					FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(6)
			}

			// 与模型页、MCP 页一致：危险动作在最左，主动作靠右。
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).MarginTop(12).Children(func() {
				if kit.ConfigButton(c, "删除通道", kit.ConfigDanger, false).Clicked() {
					a.BeginDeleteIMChannel(a.IMEditIndex)
				}
				ui.Spacer(c)
				if kit.ConfigButton(c, "关闭", kit.ConfigNeutral, false).Clicked() {
					a.IMEditIndex = -1
				}
				if kit.ConfigButton(c, "保存", kit.ConfigPrimary, false).Clicked() {
					a.SaveConfig()
					a.ReloadIM()
				}
			})
		})
}

// revealIM 是凭证的显示/隐藏切换。
func revealIM(a *app.App, c *ui.Context) {
	label := "显示"
	if a.ConfigReveal {
		label = "隐藏"
	}
	if kit.ConfigButton(c, label, kit.ConfigNeutral, false).Clicked() {
		a.ConfigReveal = !a.ConfigReveal
	}
}

// imPlatforms 是可选平台，顺序与 imPlatformLabels 一致。
var imPlatforms = []im.Platform{
	im.PlatformTelegram,
	im.PlatformWeixin,
	im.PlatformFeishu,
	im.PlatformQQ,
}

// imPlatformLabels 返回平台下拉框的显示文本。
func imPlatformLabels() []string {
	out := make([]string, 0, len(imPlatforms))
	for _, p := range imPlatforms {
		out = append(out, p.Label())
	}
	return out
}

// imPlatformOfLabel 把下拉框显示名换回平台。
func imPlatformOfLabel(label string) (im.Platform, bool) {
	for _, p := range imPlatforms {
		if p.Label() == label {
			return p, true
		}
	}
	return "", false
}

// imWeixinLoginBlock 是微信通道的扫码登录区：二维码、状态与手动填 token。
//
// 优先扫码：token 由登录接口下发，手填几乎没有可操作性。扫完自动写回配置并
// 启用通道，用户不用再点保存。
func imWeixinLoginBlock(a *app.App, c *ui.Context, t *ui.Theme, index int) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		kit.ConfigLabel(c, "扫码登录")
		ui.Spacer(c)
		if a.WeixinLoginActive() {
			if kit.ConfigButton(c, "取消", kit.ConfigNeutral, false).Clicked() {
				a.CancelWeixinLogin()
			}
		} else if kit.ConfigButton(c, "获取二维码", kit.ConfigPrimary, false).Clicked() {
			a.BeginWeixinLogin(index)
		}
	})

	switch a.WeixinLoginState {
	case app.WeixinLoginIdle:
		ui.Text(c, "点「获取二维码」，用微信扫码并在手机上确认，通道会自动启用。").
			FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(6).LineHeight(1.4)
	case app.WeixinLoginLoading, app.WeixinLoginWaiting, app.WeixinLoginScanned:
		ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).MarginTop(10).Children(func() {
			if a.WeixinLoginQR != "" {
				imQRCode(a, c, a.WeixinLoginQR, 156)
			}
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, a.WeixinLoginMessage).FontSize(kit.TextSmall).TextColor(t.Text)
				ui.Text(c, "二维码几分钟内有效；扫码后请在手机上点确认。").
					FontSize(kit.TextMeta).TextColor(t.TextMuted).LineHeight(1.4)
			})
		})
	case app.WeixinLoginDone:
		ui.Text(c, a.WeixinLoginMessage).FontSize(kit.TextSmall).TextColor(t.Success).MarginTop(6)
	case app.WeixinLoginExpired, app.WeixinLoginFailed:
		ui.Text(c, a.WeixinLoginMessage).FontSize(kit.TextSmall).TextColor(t.Danger).MarginTop(6)
	}

	// 手动填 token：给已经拿到 token 或需要覆盖的情况留一条路。
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).MarginTop(12).Children(func() {
		kit.ConfigLabel(c, "或手动填 Token")
		key := kit.ConfigInput(c, "im-wxtoken", "Token", "已有 token 可直接粘贴", &a.IMChannels[index].Token).Grow(1)
		if !a.ConfigReveal {
			key.Password()
		}
		revealIM(a, c)
	})
	ui.Text(c, "明文保存在 ~/.jagent/config.json。token 会过期，过期后通道状态变「连接失败」，重新扫码即可。").
		FontSize(kit.TextMeta).TextColor(t.TextMuted).LineHeight(1.4)
}

// imFeishuBlock 是飞书通道的创建/凭证区。
//
// 优先扫码创建应用：飞书有官方的设备码流程，扫一下就自动建好应用并拿到
// App ID / Secret，比让用户去开放平台手工建应用、开权限、订阅事件省事得多。
// 已经建好的应用也可以手填凭据。
func imFeishuBlock(a *app.App, c *ui.Context, t *ui.Theme, index int) {
	channel := &a.IMChannels[index]

	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		kit.ConfigLabel(c, "扫码创建应用")
		ui.Spacer(c)
		if a.FeishuLoginActive() {
			if kit.ConfigButton(c, "取消", kit.ConfigNeutral, false).Clicked() {
				a.CancelFeishuLogin()
			}
		} else if kit.ConfigButton(c, "获取二维码", kit.ConfigPrimary, false).Clicked() {
			a.BeginFeishuLogin(index)
		}
	})

	switch a.FeishuLoginState {
	case app.FeishuLoginIdle:
		ui.Text(c, "点「获取二维码」，用飞书扫码并在页面上确认，应用会自动建好并启用。").
			FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(6).LineHeight(1.4)
	case app.FeishuLoginLoading, app.FeishuLoginWaiting:
		ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).MarginTop(10).Children(func() {
			if a.FeishuLoginQR != "" {
				imQRCode(a, c, a.FeishuLoginQR, 156)
			}
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, a.FeishuLoginMessage).FontSize(kit.TextSmall).TextColor(t.Text)
				ui.Text(c, "创建页一小时内有效。确认后会开启长连接事件订阅所需的权限，保存后自动重连。").
					FontSize(kit.TextMeta).TextColor(t.TextMuted).LineHeight(1.4)
			})
		})
	case app.FeishuLoginDone:
		ui.Text(c, a.FeishuLoginMessage).FontSize(kit.TextSmall).TextColor(t.Success).MarginTop(6)
	case app.FeishuLoginDenied, app.FeishuLoginExpired, app.FeishuLoginFailed:
		ui.Text(c, a.FeishuLoginMessage).FontSize(kit.TextSmall).TextColor(t.Danger).MarginTop(6)
	}

	// 已有应用的手填路径。
	ui.Text(c, "或手动填写已建好的应用").FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(12)
	kit.ConfigInput(c, "im-fs-appid", "App ID", "App ID（cli_ 开头）", &channel.AppID).FillWidth()
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		key := kit.ConfigInput(c, "im-fs-secret", "App Secret", "App Secret", &channel.Secret).Grow(1)
		if !a.ConfigReveal {
			key.Password()
		}
		revealIM(a, c)
	})

	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		kit.ConfigLabel(c, "版本")
		imSyncFeishuDomain(a)
		if ui.Select(c, &a.IMFeishuDomain, []string{"飞书", "Lark"}).Width(140).
			Label("版本").Changed() {
			if a.IMFeishuDomain == "Lark" {
				channel.Domain = "lark"
			} else {
				channel.Domain = "feishu"
			}
		}
	})

	ui.Text(c, "凭据明文保存在 ~/.jagent/config.json。手填的应用需在开放平台开启「长连接」事件订阅并订阅 im.message.receive_v1，否则连上也收不到消息。").
		FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(4).LineHeight(1.4)
}

// imSyncFeishuDomain 把下拉框显示与当前通道的 Domain 对齐。
func imSyncFeishuDomain(a *app.App) {
	if a.IMEditIndex < 0 || a.IMEditIndex >= len(a.IMChannels) {
		return
	}
	if a.IMChannels[a.IMEditIndex].Domain == "lark" {
		a.IMFeishuDomain = "Lark"
	} else {
		a.IMFeishuDomain = "飞书"
	}
}

// imQQBlock 是 QQ 通道的凭证区。
//
// QQ 开放平台没有设备码或扫码创应用的公开流程，机器人必须在管理端先建好，
// 因此这里只做手填 AppID / AppSecret。凭据语义与飞书一致，复用同一组字段。
func imQQBlock(a *app.App, c *ui.Context, t *ui.Theme, index int) {
	channel := &a.IMChannels[index]

	kit.ConfigLabel(c, "AppID")
	kit.ConfigInput(c, "im-qq-appid", "AppID", "开放平台管理端里的机器人 AppID", &channel.AppID).FillWidth()
	kit.ConfigLabel(c, "AppSecret")
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		key := kit.ConfigInput(c, "im-qq-secret", "AppSecret", "机器人 AppSecret", &channel.Secret).Grow(1)
		if !a.ConfigReveal {
			key.Password()
		}
		revealIM(a, c)
	})

	ui.Text(c, "凭据明文保存在 ~/.jagent/config.json。机器人要先在 q.qq.com 建好并拿到 AppID/AppSecret；收消息走官方 WebSocket 网关，"+
		"平台侧需为机器人开通单聊与群 @ 消息权限，否则连上也收不到消息。").
		FontSize(kit.TextMeta).TextColor(t.TextMuted).MarginTop(4).LineHeight(1.4)
}
