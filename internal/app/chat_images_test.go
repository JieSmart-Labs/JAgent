package app_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

// chatImagePNG 生成一张测试用 PNG。
func chatImagePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 240, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestImageViewRenders 验证带图消息渲染出图片，纯图消息不崩，文字与图片
// 同处一条气泡。
func TestImageViewRenders(t *testing.T) {
	a, tt := newTester(t)
	a.PasteImage = func() ([]byte, string) { return chatImagePNG(t, 24, 16), "" }
	if !a.PasteAttachment() {
		t.Fatal("paste failed")
	}
	a.Doc.SetText(richtext.NewText("看一下这张图"))
	if !a.Send() {
		t.Fatal("send failed")
	}
	tt.Frame()
	if !tt.HasText("看一下这张图") {
		t.Fatalf("texts %q", tt.Texts())
	}
	// 渲染过程中图片解进了缓存，说明气泡确实拿到了位图。
	if len(a.MessageImages) == 0 {
		t.Fatal("message image was not decoded for the view")
	}

	// 纯图片消息：不发文字也能画。
	a.PasteImage = func() ([]byte, string) { return chatImagePNG(t, 8, 8), "" }
	if !a.PasteAttachment() {
		t.Fatal("second paste failed")
	}
	if !a.Send() {
		t.Fatal("image-only send failed")
	}
	tt.Frame()
}

// TestNewChatClearsImageCache 验证切到新会话时清掉上一个会话的图片位图，
// 不让它一直占内存。
func TestNewChatClearsImageCache(t *testing.T) {
	a, tt := newTester(t)
	a.PasteImage = func() ([]byte, string) { return chatImagePNG(t, 12, 12), "" }
	if !a.PasteAttachment() {
		t.Fatal("paste failed")
	}
	if !a.Send() {
		t.Fatal("send failed")
	}
	tt.Frame()
	if len(a.MessageImages) == 0 {
		t.Fatal("no image cached after send")
	}
	a.NewChat()
	if len(a.MessageImages) != 0 {
		t.Fatalf("cache survived the new chat: %d", len(a.MessageImages))
	}
}
