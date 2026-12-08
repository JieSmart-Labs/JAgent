package app

import (
	"os"
	"path/filepath"
	"strings"

	"jagent/internal/logx"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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

// Attachment 是下一条消息携带的一个文件。
type Attachment struct {
	ID    int
	Name  string
	Path  string
	Kind  AttachmentKind
	Thumb ui.ImageSource
}

// imageExts 和 textExts 决定附件获得哪种卡片。
var (
	imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".tif": true, ".tiff": true}
	textExts  = map[string]bool{".txt": true, ".md": true, ".markdown": true, ".go": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true, ".csv": true, ".log": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true, ".css": true, ".html": true, ".py": true, ".rs": true, ".sh": true}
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
			logx.Verbosef("attachments", "skip %s: %v", logx.SafePath(path), err)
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
			if data, err := os.ReadFile(path); err == nil {
				att.Thumb = decodeAttachmentThumb(data)
			}
			if att.Thumb == nil {
				logx.Verbosef("attachments", "thumbnail failed for %s", logx.SafePath(path))
				att.Kind = attachFile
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
	if bmp, err := ui.DecodeBitmapScaled(data, 256); err == nil {
		return bmp
	}
	if src, err := ui.DecodeImage(data); err == nil {
		return src
	}
	return nil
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

// pickFiles 打开系统文件选择器并添加返回的文件。它在 UI 线程之外运行，
// 通过 Update 回到主线程。
func (a *App) PickFiles() {
	win := a.Win
	if win == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   win,
			Title:    "添加文件",
			Multiple: true,
			Filters:  []mygo.FileFilter{{Name: "所有文件", Extensions: []string{"*"}}},
		})
		if err != nil {
			logx.Warnf("attachments", "open file dialog: %v", err)
			return
		}
		if len(paths) == 0 {
			return
		}
		win.Update(func() { a.AddAttachmentPaths(paths) })
	}()
}
