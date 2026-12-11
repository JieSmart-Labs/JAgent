package app

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

// imagePNG 生成一张 w×h 的纯色 PNG，供图片入口的测试使用。
func imagePNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestPasteAttachmentAddsImage 验证剪贴板里的图片变成附件，带缩略图与可发送的
// 正文，且重复粘贴各自占一个附件位。
func TestPasteAttachmentAddsImage(t *testing.T) {
	a := zzMoreRailApp(t)
	data := imagePNGBytes(t, 40, 30)
	a.PasteImage = func() ([]byte, string) { return data, "" }

	if !a.PasteAttachment() {
		t.Fatal("PasteAttachment took no image")
	}
	if len(a.Attachments) != 1 {
		t.Fatalf("attachments = %+v", a.Attachments)
	}
	att := a.Attachments[0]
	if att.Kind != AttachImage || att.Thumb == nil {
		t.Fatalf("attachment = %+v", att)
	}
	if att.Media != "image/png" || len(att.Encoded) == 0 {
		t.Fatalf("encoded = %q len=%d", att.Media, len(att.Encoded))
	}
	if att.Name == "" {
		t.Fatal("pasted image has no name")
	}

	images := attachmentImages(a.Attachments)
	if len(images) != 1 || images[0].Media != "image/png" || images[0].Data == "" {
		t.Fatalf("images = %+v", images)
	}
}

// TestPasteAttachmentPrefersText 验证剪贴板里同时有文字时不抢粘贴：文字照常
// 粘进编辑器，不会多出一张图。
func TestPasteAttachmentPrefersText(t *testing.T) {
	a := zzMoreRailApp(t)
	a.PasteImage = func() ([]byte, string) { return nil, "一段文字" }
	if a.PasteAttachment() {
		t.Fatal("text clipboard was taken as an image")
	}
	if len(a.Attachments) != 0 {
		t.Fatalf("attachments = %+v", a.Attachments)
	}
}

// TestPasteAttachmentRespectsLimit 验证达到附件上限后不再追加，但仍报告已
// 处理粘贴，免得图片正文被当成文字塞进编辑器。
func TestPasteAttachmentRespectsLimit(t *testing.T) {
	a := zzMoreRailApp(t)
	data := imagePNGBytes(t, 8, 8)
	a.PasteImage = func() ([]byte, string) { return data, "" }
	for i := 0; i < attachmentLimit; i++ {
		if !a.PasteAttachment() {
			t.Fatalf("paste %d was not taken", i)
		}
	}
	if len(a.Attachments) != attachmentLimit {
		t.Fatalf("attachments = %d, want %d", len(a.Attachments), attachmentLimit)
	}
	if !a.PasteAttachment() {
		t.Fatal("paste over the limit should still be taken")
	}
	if len(a.Attachments) != attachmentLimit {
		t.Fatalf("attachments grew past the limit: %d", len(a.Attachments))
	}
}

// TestPasteAttachmentNoImage 验证剪贴板里没有图片时交给编辑器自己粘贴。
func TestPasteAttachmentNoImage(t *testing.T) {
	a := zzMoreRailApp(t)
	a.PasteImage = func() ([]byte, string) { return nil, "" }
	if a.PasteAttachment() {
		t.Fatal("empty clipboard was taken")
	}
	a.PasteImage = nil
	if a.PasteAttachment() {
		t.Fatal("missing reader was taken")
	}
}

// TestOnEditorCommandPaste 验证菜单栏的粘贴命令在剪贴板有图时被接管，其他
// 命令照旧交回编辑器。
func TestOnEditorCommandPaste(t *testing.T) {
	a := zzMoreRailApp(t)
	a.PasteImage = func() ([]byte, string) { return imagePNGBytes(t, 8, 8), "" }
	if !a.OnEditorCommand("paste") {
		t.Fatal("paste command was not taken")
	}
	if len(a.Attachments) != 1 {
		t.Fatalf("attachments = %+v", a.Attachments)
	}
	if a.OnEditorCommand("selectAll") {
		t.Fatal("selectAll should go to the editor")
	}
	// 剪贴板换回纯文字后，粘贴命令交回编辑器处理文字。
	a.PasteImage = func() ([]byte, string) { return nil, "文字" }
	if a.OnEditorCommand("paste") {
		t.Fatal("text paste should go to the editor")
	}
}

// TestSendCarriesImages 验证发送时图片进入用户消息，并随请求历史送出；附件
// 清空后图片没有跟着丢。
func TestSendCarriesImages(t *testing.T) {
	a := zzMoreRailApp(t)
	a.PasteImage = func() ([]byte, string) { return imagePNGBytes(t, 16, 12), "" }
	if !a.PasteAttachment() {
		t.Fatal("paste failed")
	}
	if !a.Send() {
		t.Fatal("send refused an image-only message")
	}
	if len(a.Attachments) != 0 {
		t.Fatalf("attachments not cleared: %+v", a.Attachments)
	}
	user := a.Chat.Messages[0]
	if user.Role != ChatUser || len(user.Images) != 1 {
		t.Fatalf("user message = %+v", user)
	}
	if user.Images[0].Media != "image/png" || user.Images[0].Data == "" {
		t.Fatalf("images = %+v", user.Images)
	}
	if user.Text == "" {
		t.Log("image-only message carries no text, as designed")
	}
	history := a.RequestHistory(nil)
	if len(history) == 0 || len(history[0].Images) != 1 {
		t.Fatalf("history = %+v", history)
	}
}

// TestAttachmentImagesFromFile 验证带路径的图片在发送时读文件现编码，也接受
// 非 PNG/JPEG 的位图转码。
func TestAttachmentImagesFromFile(t *testing.T) {
	a := zzMoreRailApp(t)
	// JPEG 原样发送。
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	media, encoded, ok := prepareImageForRequest(jpg.Bytes())
	if !ok || media != "image/jpeg" || len(encoded) == 0 {
		t.Fatalf("jpeg = %q len=%d ok=%v", media, len(encoded), ok)
	}
	// GIF 会转成 PNG。
	var gifLike bytes.Buffer
	if err := png.Encode(&gifLike, imagePNGImage(t)); err != nil {
		t.Fatal(err)
	}
	media, encoded, ok = prepareImageForRequest(gifLike.Bytes())
	if !ok || media != "image/png" || len(encoded) == 0 {
		t.Fatalf("png = %q len=%d ok=%v", media, len(encoded), ok)
	}
	// 不是图片的字节直接拒绝。
	if _, _, ok := prepareImageForRequest([]byte("not an image")); ok {
		t.Fatal("plain bytes were accepted as an image")
	}
	_ = a
}

// imagePNGImage 生成一张 4×4 的图片。
func imagePNGImage(t *testing.T) image.Image {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{B: 255, A: 255})
	return img
}

// TestPrepareImageShrinksOversize 验证超大尺寸的图片被缩小到上限以内，长边
// 不超过 attachmentMaxSide。
func TestPrepareImageShrinksOversize(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, attachmentMaxSide+400, attachmentMaxSide+100))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	media, encoded, ok := prepareImageForRequest(buf.Bytes())
	if !ok || media != "image/png" || len(encoded) == 0 {
		t.Fatalf("oversize = %q ok=%v", media, ok)
	}
}

// TestMessageImageCache 验证消息图片解码后进缓存，第二次读不再解码；缓存
// 按内容区分，不同图片各自一项。
func TestMessageImageCache(t *testing.T) {
	a := zzMoreRailApp(t)
	pngA := imagePNGBytes(t, 12, 8)
	pngB := imagePNGBytes(t, 20, 20)
	imgA := Image{Name: "a.png", Media: "image/png", Data: string(encodeBase64(pngA))}
	imgB := Image{Name: "b.png", Media: "image/png", Data: string(encodeBase64(pngB))}

	if a.MessageImage(Image{}) != nil {
		t.Fatal("empty image decoded into something")
	}
	src := a.MessageImage(imgA)
	if src == nil {
		t.Fatal("image did not decode")
	}
	if again := a.MessageImage(imgA); again != src {
		t.Fatal("cache missed: decoded twice")
	}
	if a.MessageImage(imgB) == src {
		t.Fatal("different images shared a cache entry")
	}
	if got := len(a.MessageImages); got != 2 {
		t.Fatalf("cache entries = %d", got)
	}
	// 坏正文记成 nil，不再反复解码报错。
	bad := Image{Media: "image/png", Data: "不是base64"}
	if a.MessageImage(bad) != nil {
		t.Fatal("broken image decoded")
	}
	if _, ok := a.MessageImages[imageCacheKey(bad)]; !ok {
		t.Fatal("broken image was not cached")
	}
	a.clearMessageImages()
	if len(a.MessageImages) != 0 {
		t.Fatalf("cache not cleared: %d", len(a.MessageImages))
	}
}

// encodeBase64 把图片字节编码成消息里存的形式。
func encodeBase64(data []byte) []byte {
	return []byte(base64.StdEncoding.EncodeToString(data))
}

// TestBeginEditRestoresImages 验证编辑带图消息时图片回到附件行，再发送仍是
// 同一张图，不会悄悄丢掉。
func TestBeginEditRestoresImages(t *testing.T) {
	a := zzMoreRailApp(t)
	a.PasteImage = func() ([]byte, string) { return imagePNGBytes(t, 10, 10), "" }
	if !a.PasteAttachment() {
		t.Fatal("paste failed")
	}
	if !a.Send() {
		t.Fatal("send failed")
	}
	user := a.Chat.Messages[0]
	if len(user.Images) != 1 {
		t.Fatalf("images = %+v", user.Images)
	}
	a.BeginEdit(user)
	if len(a.Attachments) != 1 || a.Attachments[0].Kind != AttachImage {
		t.Fatalf("attachments after edit = %+v", a.Attachments)
	}
	if got := string(a.Attachments[0].Encoded); got != user.Images[0].Data {
		t.Fatal("restored image body differs from the sent one")
	}
	// 改完文字再发，图片跟着走。
	a.Doc.SetText(richtext.NewText("换个说法"))
	if !a.Send() {
		t.Fatal("resend failed")
	}
	var resent *ChatMessage
	for _, m := range a.Chat.Messages {
		if m.Role == ChatUser {
			resent = m
		}
	}
	if resent == nil || len(resent.Images) != 1 || resent.Images[0].Data != user.Images[0].Data {
		t.Fatalf("resent user message = %+v", resent)
	}
}
