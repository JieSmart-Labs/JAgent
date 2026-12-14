package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"jagent/internal/logx"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

// attachmentLimit 是一条消息最多可携带的文件数。
const attachmentLimit = 5

// AttachmentKind 决定附件如何显示：缩略图、文本卡片或普通文件卡片。
type AttachmentKind int

const (
	attachFile AttachmentKind = iota
	AttachText
	AttachImage
)

// Attachment 是下一条消息携带的一个文件。Snippet 不为空时是文件里的一段
// 代码（带行号范围）：附件卡片显示位置，发送时把这段正文一起带上，模型
// 不必再读整个文件。Snippet 为空时按整份文件处理。
type Attachment struct {
	ID    int
	Name  string
	Path  string
	Kind  AttachmentKind
	Thumb ui.ImageSource
	// Media 与 Encoded 只对从剪贴板粘贴的图片有值：这类图片没有磁盘路径，
	// 正文先留在内存里，发送时直接用。Encoded 是 base64 编码的内容，与
	// chat.Image.Data 同一形式。
	Media   string
	Encoded []byte
	// LineFrom、LineTo 是从 1 开始的行号范围；Snippet 是那段原文。三者都
	// 只在从代码视图里挑一段加进对话时有值。
	LineFrom int
	LineTo   int
	Snippet  string
}

// imageExts 和 textExts 决定附件获得哪种卡片。
var (
	imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".tif": true, ".tiff": true}
	textExts  = map[string]bool{".txt": true, ".md": true, ".markdown": true, ".go": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true, ".csv": true, ".log": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true, ".css": true, ".html": true, ".py": true, ".rs": true, ".sh": true}
)

// attachmentThumbSize 是图片缩略图的最长边。附件卡片是 68 DIP 方块，按
// 2 倍屏留出余量即可，再大只是白占内存。
const attachmentThumbSize = 160

// attachmentMaxBytes 是一张图片编码进请求前的上限。超过它的原图先按
// attachmentMaxSide 缩小重编码，仍然超限就不带进请求。
const (
	attachmentMaxBytes = 4 << 20
	attachmentMaxSide  = 1568
)

// addAttachmentPaths 追加 paths 中的文件，直到达到上限，并解码图片缩略图。
// 它在 UI 线程上运行。
func (a *App) AddAttachmentPaths(paths []string) {
	before := len(a.Attachments)
	for _, path := range paths {
		if len(a.Attachments) >= attachmentLimit {
			logx.Verbosef("attachments", "limit reached count=%d", attachmentLimit)
			break
		}
		path = strings.TrimSpace(path)
		if path == "" || a.hasAttachmentPath(path) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			logx.Verbosef("attachments", "skip %s: %v", logx.SafePath(path), logx.SafeError(err))
			continue
		}
		att := Attachment{
			ID:   a.NextAttachID,
			Name: filepath.Base(path),
			Path: path,
			Kind: kindForAttachment(path),
		}
		a.NextAttachID++
		if att.Kind == AttachImage {
			// 图片要随请求发出去，这里就把正文读进内存：发送时不必再碰磁盘，
			// 文件之后被删或改也不影响已经加进来的这张图。
			data, readErr := os.ReadFile(path)
			if readErr == nil {
				att.Thumb = decodeAttachmentThumb(data)
			}
			if att.Thumb == nil {
				logx.Verbosef("attachments", "thumbnail failed for %s", logx.SafePath(path))
				att.Kind = attachFile
			} else if media, encoded, ok := prepareImageForRequest(data); ok {
				att.Media, att.Encoded = media, encoded
			} else {
				// 解不出可发送的图片正文时只保留文件卡片，别让发送时才发现。
				logx.Warnf("attachments", "image %s cannot be sent: %v", logx.SafePath(path), readErr)
				att.Kind = attachFile
				att.Thumb = nil
			}
		}
		a.Attachments = append(a.Attachments, att)
	}
	if added := len(a.Attachments) - before; added > 0 {
		logx.Verbosef("attachments", "added %d, total %d", added, len(a.Attachments))
	}
}

func (a *App) hasAttachmentPath(path string) bool {
	for _, att := range a.Attachments {
		if att.Path == path {
			return true
		}
	}
	return false
}

// AddRailSnippetToChat 把文件里的一段代码加进下一条消息的附件。fromLine 与
// toLine 是从 1 开始的行号（含两端），选定行超出文件范围时会夹回来。同一
// 个文件里的同一段重复加时不重复插入。
func (a *App) AddRailSnippetToChat(path string, fromLine, toLine int) {
	lines, err := readRailLines(path, fromLine, toLine)
	if err != nil {
		logx.Warnf("rail", "add snippet %s:%d-%d: %v", logx.SafePath(path), fromLine, toLine, logx.SafeError(err))
		return
	}
	if len(a.Attachments) >= attachmentLimit {
		logx.Verbosef("attachments", "limit reached count=%d", attachmentLimit)
		return
	}
	name := filepath.Base(path)
	for _, att := range a.Attachments {
		if att.Path == path && att.LineFrom == fromLine && att.LineTo == toLine {
			return
		}
	}
	a.Attachments = append(a.Attachments, Attachment{
		ID:       a.NextAttachID,
		Name:     name,
		Path:     path,
		Kind:     AttachText,
		LineFrom: fromLine,
		LineTo:   toLine,
		Snippet:  strings.Join(lines, "\n"),
	})
	a.NextAttachID++
	logx.Noticef("rail", "add snippet %s:%d-%d", logx.SafePath(path), fromLine, toLine)
}

// readRailLines 读文件里第 fromLine 到 toLine 行（从 1 开始，含两端），
// 夹到文件的实际行数内。
func readRailLines(path string, fromLine, toLine int) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	if fromLine < 1 {
		fromLine = 1
	}
	if toLine > len(lines) {
		toLine = len(lines)
	}
	if fromLine > toLine {
		return nil, os.ErrInvalid
	}
	return lines[fromLine-1 : toLine], nil
}

func kindForAttachment(path string) AttachmentKind {
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case imageExts[ext]:
		return AttachImage
	case textExts[ext]:
		return AttachText
	default:
		return attachFile
	}
}

// decodeAttachmentThumb 把位图缩小为缩略图；矢量文件按原样解码。
func decodeAttachmentThumb(data []byte) ui.ImageSource {
	if bmp, err := ui.DecodeBitmapScaled(data, attachmentThumbSize); err == nil {
		return bmp
	}
	if src, err := ui.DecodeImage(data); err == nil {
		return src
	}
	return nil
}

// prepareImageForRequest 把一张图片整理成可直接发给模型的正文：返回它的
// MIME 类型与 base64 编码后的内容。PNG 与 JPEG 原样发送；其他位图统一转成
// PNG。超过 attachmentMaxBytes 的图片按 attachmentMaxSide 缩小重编码，仍然
// 超限时返回 false，调用方据此降级成普通文件卡片。
func prepareImageForRequest(data []byte) (media string, encoded []byte, ok bool) {
	if len(data) == 0 {
		return "", nil, false
	}
	switch sniffImageMedia(data) {
	case "image/png", "image/jpeg":
		if len(data) <= attachmentMaxBytes {
			return sniffImageMedia(data), []byte(base64.StdEncoding.EncodeToString(data)), true
		}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", nil, false
	}
	if maxSide := attachmentMaxSide; imageLongSide(img) > maxSide {
		img = shrinkImage(img, maxSide)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", nil, false
	}
	if buf.Len() > attachmentMaxBytes {
		return "", nil, false
	}
	return "image/png", []byte(base64.StdEncoding.EncodeToString(buf.Bytes())), true
}

// sniffImageMedia 按文件头判断图片类型，只认模型接口普遍接受的两种。
func sniffImageMedia(data []byte) string {
	switch http.DetectContentType(data) {
	case "image/png":
		return "image/png"
	case "image/jpeg":
		return "image/jpeg"
	}
	return ""
}

// imageLongSide 返回图片较长一边的像素数。
func imageLongSide(img image.Image) int {
	b := img.Bounds()
	if w := b.Dx(); w > b.Dy() {
		return w
	}
	return b.Dy()
}

// shrinkImage 按最长边不超过 maxSide 缩小图片，保持宽高比。
func shrinkImage(img image.Image, maxSide int) image.Image {
	b := img.Bounds()
	long := imageLongSide(img)
	if long <= maxSide {
		return img
	}
	scale := float64(maxSide) / float64(long)
	w, h := int(float64(b.Dx())*scale), int(float64(b.Dy())*scale)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	// 双线性缩放：附件缩略图的用途，用最近邻会在文字截图上糊成一块。
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}

// removeAttachment 移除 id 对应的附件。
func (a *App) RemoveAttachment(id int) {
	for i, att := range a.Attachments {
		if att.ID == id {
			logx.Verbosef("attachments", "removed id=%d", id)
			a.Attachments = append(a.Attachments[:i], a.Attachments[i+1:]...)
			return
		}
	}
}

// PasteAttachment 把剪贴板里的图片加进附件。返回是否加了一张图：没有图
// 时返回 false，编辑器照常粘贴文字。它在 UI 线程上运行。
func (a *App) PasteAttachment() bool {
	if a.PasteImage == nil {
		return false
	}
	data, text := a.PasteImage()
	// 剪贴板里同时有文字时让文字走正常粘贴：复制了一段文字再粘，不该突然
	// 多出一张图。
	if len(data) == 0 || strings.TrimSpace(text) != "" {
		return false
	}
	if len(a.Attachments) >= attachmentLimit {
		logx.Verbosef("attachments", "limit reached count=%d", attachmentLimit)
		return true
	}
	media, encoded, ok := prepareImageForRequest(data)
	if !ok {
		logx.Warnf("attachments", "clipboard image cannot be sent: bytes=%d", len(data))
		return true
	}
	thumb := decodeAttachmentThumb(data)
	if thumb == nil {
		// 能编码进请求却解不出缩略图，说明是我们不支持的位图；不加入附件，
		// 免得发送后输入卡上是个空白格。
		logx.Warnf("attachments", "clipboard image has no thumbnail: media=%s", media)
		return true
	}
	a.Attachments = append(a.Attachments, Attachment{
		ID:      a.NextAttachID,
		Name:    fmt.Sprintf("粘贴的图片 %d", a.NextAttachID+1),
		Kind:    AttachImage,
		Thumb:   thumb,
		Media:   media,
		Encoded: encoded,
	})
	a.NextAttachID++
	logx.Verbosef("attachments", "pasted image media=%s bytes=%d total=%d", media, len(encoded), len(a.Attachments))
	return true
}

// attachmentImages 把附件里的图片抽成要随消息发送的列表。带 Path 的图片读
// 文件现编码，剪贴板的图直接用内存里的正文。它在发送前调用。
func attachmentImages(attachments []Attachment) []Image {
	var out []Image
	for _, att := range attachments {
		if att.Kind != AttachImage {
			continue
		}
		media, encoded := att.Media, att.Encoded
		if len(encoded) == 0 && att.Path != "" {
			data, err := os.ReadFile(att.Path)
			if err != nil {
				logx.Warnf("attachments", "read image %s: %v", logx.SafePath(att.Path), logx.SafeError(err))
				continue
			}
			var ok bool
			if media, encoded, ok = prepareImageForRequest(data); !ok {
				logx.Warnf("attachments", "encode image %s failed", logx.SafePath(att.Path))
				continue
			}
		}
		if media == "" || len(encoded) == 0 {
			continue
		}
		out = append(out, Image{Name: att.Name, Media: media, Data: string(encoded)})
	}
	return out
}

// MessageImage 返回一条消息里的一张图片解码后的位图，供视图显示。解码结果
// 按内容缓存在 App 上，同一张图只解码一次；解不出来时返回 nil，气泡里画
// 一个占位方块。它在 UI 线程上调用。
func (a *App) MessageImage(img Image) ui.ImageSource {
	key := imageCacheKey(img)
	if key == "" {
		return nil
	}
	if src, ok := a.MessageImages[key]; ok {
		return src
	}
	data, err := base64.StdEncoding.DecodeString(img.Data)
	if err != nil {
		logx.Warnf("chat", "decode message image: %v", logx.SafeError(err))
		a.MessageImages[key] = nil
		return nil
	}
	src := decodeAttachmentThumb(data)
	a.MessageImages[key] = src
	return src
}

// imageCacheKey 是消息图片在缓存里的键：媒体类型加正文的摘要。同一个会话
// 里重复引用同一张图时共用一次解码结果。
func imageCacheKey(img Image) string {
	if img.Data == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(img.Data))
	return fmt.Sprintf("%s:%x", img.Media, sum[:16])
}

// clearMessageImages 清空消息图片缓存：切会话时调用，避免把上一个会话的
// 位图一直留在内存里。
func (a *App) clearMessageImages() {
	if len(a.MessageImages) == 0 {
		return
	}
	a.MessageImages = map[string]ui.ImageSource{}
}

// pickFiles 打开系统文件选择器并添加返回的文件。它在 UI 线程之外运行，
// 通过 Update 回到主线程。
func (a *App) PickFiles() {
	win := a.Win
	if win == nil {
		return
	}
	go func() {
		defer a.Guard("attachments", "添加文件对话框")()
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   win,
			Title:    "添加文件",
			Multiple: true,
			Filters:  []mygo.FileFilter{{Name: "所有文件", Extensions: []string{"*"}}},
		})
		if err != nil {
			logx.Warnf("attachments", "open file dialog: %v", logx.SafeError(err))
			return
		}
		if len(paths) == 0 {
			return
		}
		win.Update(func() {
			defer a.Guard("attachments", "加入附件")()
			a.AddAttachmentPaths(paths)
		})
	}()
}

// pasteImageFromSystem 读系统剪贴板：图片是 PNG 正文，文字是纯文本。剪贴板
// 里没有图片时图片部分为空。
func pasteImageFromSystem() ([]byte, string) {
	return mygo.Clipboard.ReadImage(), mygo.Clipboard.ReadText()
}
