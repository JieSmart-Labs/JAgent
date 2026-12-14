package app

import (
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/skip2/go-qrcode"
)

// 二维码位图缓存。
//
// 视图每帧重建，同一串内容不能每帧重新编码：生成并解码一张 512px 的二维码
// 是几十毫秒级的活，每帧都做会把设置页拖到卡顿。只缓存最近一个内容——设置页
// 同一时刻只展示一个二维码，保留历史没有意义。
//
// 缓存是包级状态：它只为这一处渲染服务。视图线程与测试可能并发访问（多个
// App 实例同时跑时就是如此），读写一律经过 imQRMu。

var (
	// imQRContent 是已编码的内容；imQRResult 是其结果，nil 表示编码失败。
	imQRMu      sync.Mutex
	imQRContent string
	imQRResult  *ui.Bitmap
	imQRFailed  bool
)

// IMQRBitmap 把二维码内容编码成位图并缓存。内容为空或编码失败时返回 nil。
//
// 只在视图线程调用；缓存本身加锁，避免同进程里的另一个 App 实例踩坏结果。
func (a *App) IMQRBitmap(content string) *ui.Bitmap {
	if content == "" {
		return nil
	}
	imQRMu.Lock()
	if content == imQRContent {
		bitmap := imQRResult
		imQRMu.Unlock()
		return bitmap
	}
	imQRMu.Unlock()

	// 编码与解码都不持锁：它们耗时，而其他调用可能正在读同一份缓存。
	png, err := qrcode.Encode(content, qrcode.Medium, 512)
	var bitmap *ui.Bitmap
	if err == nil {
		bitmap, err = ui.DecodeBitmap(png)
	}

	imQRMu.Lock()
	defer imQRMu.Unlock()
	// 编码期间可能已有别的调用把同一内容写进去了；以先写入的为准，保证
	// 返回值与缓存一致。
	if content != imQRContent {
		imQRContent = content
		imQRResult = bitmap
		imQRFailed = err != nil
	}
	return imQRResult
}

// IMQRFailed 报告最近一次编码是否失败，供视图决定是否退回显示原文。
func (a *App) IMQRFailed() bool {
	imQRMu.Lock()
	defer imQRMu.Unlock()
	return imQRFailed
}
