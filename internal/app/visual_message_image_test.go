//go:build visual

package app_test

import (
	"image"
	"image/color"
	"image/png"
	"testing"

	"jagent/internal/app"

	"github.com/egoist/mygo/ui/richtext"
)

// visualChatPNG 生成一张有渐变与色块的图片，截图里能看出缩略图是否真的画上。
func visualChatPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8(120 + x*100/w),
				G: uint8(60 + y*120/h),
				B: 190,
				A: 255,
			})
		}
	}
	// 左上角画一个深色方块，缩放后仍能认出方向。
	for y := 0; y < h/4; y++ {
		for x := 0; x < w/4; x++ {
			img.Set(x, y, color.RGBA{R: 30, G: 30, B: 40, A: 255})
		}
	}
	var buf zipBuffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// zipBuffer 是截图测试里最小的 PNG 缓冲。
type zipBuffer struct{ b []byte }

func (z *zipBuffer) Write(p []byte) (int, error) { z.b = append(z.b, p...); return len(p), nil }
func (z *zipBuffer) Bytes() []byte               { return z.b }

// TestVisualMessageImage 看用户气泡里的图片与纯图片消息在亮暗两色下的样子。
func TestVisualMessageImage(t *testing.T) {
	a, tt := newTester(t)
	data := visualChatPNG(t, 480, 300)
	a.PasteImage = func() ([]byte, string) { return data, "" }
	if !a.PasteAttachment() {
		t.Fatal("paste failed")
	}
	a.Doc.SetText(richtext.NewText("这张截图里有什么问题？"))
	if !a.Send() {
		t.Fatal("send failed")
	}
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/message-image-light.png")
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/message-image-dark.png")

	// 纯图片消息。
	a.Chat = app.NewConversation()
	a.PasteImage = func() ([]byte, string) { return data, "" }
	a.PasteAttachment()
	a.Send()
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/message-image-only-light.png")
}
