package settings

import (
	"github.com/egoist/mygo/ui"

	"jagent/internal/app"
	"jagent/internal/ui/kit"
)

// imQRCode 把二维码内容渲染成图片。
//
// 内容来自微信登录接口，是一串 URL 而不是图片本身（实测返回
// https://liteapp.weixin.qq.com/q/...），所以要在本地编码成二维码。编码与
// 位图解码在 app 侧按内容缓存，这里只负责画。
func imQRCode(a *app.App, c *ui.Context, content string, size float32) {
	if content == "" {
		return
	}
	bitmap := a.IMQRBitmap(content)
	if bitmap != nil {
		ui.Image(c, bitmap).Width(size).Height(size)
		return
	}
	// 编码失败时把原文显示出来，不假装成功。
	t := c.Theme()
	ui.Text(c, content).FontSize(kit.TextMeta).TextColor(t.TextMuted).
		SingleLine().Ellipsis("…").Width(size).Tooltip(content)
}
