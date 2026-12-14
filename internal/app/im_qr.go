package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/skip2/go-qrcode"
)

// 二维码位图缓存。
//
// 视图每帧重建，同一串内容不能每帧重新编码：生成并解码一张 512px 的二维码
// 是几十毫秒级的活，每帧都做会把设置页拖到卡顿。只缓存最近一个内容——设置页
// 同一时刻只展示一个二维码，保留历史没有意义。

// imQRContent 是已编码的内容；imQRBitmap 是其结果，nil 表示编码失败。
var (
	imQRContent string
	imQRResult  *ui.Bitmap
	imQRFailed  bool
)

// IMQRBitmap 把二维码内容编码成位图并缓存。内容为空或编码失败时返回 nil。
//
// 只在视图线程调用：缓存是无锁的全局状态，视图每帧单线程访问。
func (a *App) IMQRBitmap(content string) *ui.Bitmap {
	if content == "" {
		return nil
	}
	if content == imQRContent {
		return imQRResult
	}
	imQRContent = content
	imQRResult = nil
	imQRFailed = false
	png, err := qrcode.Encode(content, qrcode.Medium, 512)
	if err != nil {
		imQRFailed = true
		return nil
	}
	bitmap, err := ui.DecodeBitmap(png)
	if err != nil {
		imQRFailed = true
		return nil
	}
	imQRResult = bitmap
	return bitmap
}

// IMQRFailed 报告最近一次编码是否失败，供视图决定是否退回显示原文。
func (a *App) IMQRFailed() bool { return imQRFailed }
