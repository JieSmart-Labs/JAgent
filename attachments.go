package main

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

// attachmentKind 决定附件如何显示：缩略图、文本卡片或普通文件卡片。
type attachmentKind int

const (
	attachFile attachmentKind = iota
	attachText
	attachImage
)

// attachment 是下一条消息携带的一个文件。
type attachment struct {
	id    int
	name  string
	path  string
	kind  attachmentKind
	thumb ui.ImageSource
}

// imageExts 和 textExts 决定附件获得哪种卡片。
var (
	imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".tif": true, ".tiff": true}
	textExts  = map[string]bool{".txt": true, ".md": true, ".markdown": true, ".go": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true, ".csv": true, ".log": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true, ".css": true, ".html": true, ".py": true, ".rs": true, ".sh": true}
)

// addAttachmentPaths 追加 paths 中的文件，直到达到上限，并解码图片缩略图。
// 它在 UI 线程上运行。
func (a *app) addAttachmentPaths(paths []string) {
	before := len(a.attachments)
	for _, path := range paths {
		if len(a.attachments) >= attachmentLimit {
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
		att := attachment{
			id:   a.nextAttachID,
			name: filepath.Base(path),
			path: path,
			kind: kindForAttachment(path),
		}
		a.nextAttachID++
		if att.kind == attachImage {
			if data, err := os.ReadFile(path); err == nil {
				att.thumb = decodeAttachmentThumb(data)
			}
			if att.thumb == nil {
				logx.Verbosef("attachments", "thumbnail failed for %s", logx.SafePath(path))
				att.kind = attachFile
			}
		}
		a.attachments = append(a.attachments, att)
	}
	if added := len(a.attachments) - before; added > 0 {
		logx.Verbosef("attachments", "added %d, total %d", added, len(a.attachments))
	}
}

func (a *app) hasAttachmentPath(path string) bool {
	for _, att := range a.attachments {
		if att.path == path {
			return true
		}
	}
	return false
}

func kindForAttachment(path string) attachmentKind {
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case imageExts[ext]:
		return attachImage
	case textExts[ext]:
		return attachText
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
func (a *app) removeAttachment(id int) {
	for i, att := range a.attachments {
		if att.id == id {
			logx.Verbosef("attachments", "removed id=%d", id)
			a.attachments = append(a.attachments[:i], a.attachments[i+1:]...)
			return
		}
	}
}

// pickFiles 打开系统文件选择器并添加返回的文件。它在 UI 线程之外运行，
// 通过 Update 回到主线程。
func (a *app) pickFiles() {
	win := a.win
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
		win.Update(func() { a.addAttachmentPaths(paths) })
	}()
}

// attachmentKindLabel 返回卡片第二行的文字。
func attachmentKindLabel(kind attachmentKind) string {
	switch kind {
	case attachText:
		return "文本"
	case attachImage:
		return "图片"
	default:
		return "文件"
	}
}

// attachmentRow 是编辑器上方的附件条。
func (a *app) attachmentRow(c *ui.Context) {
	if len(a.attachments) == 0 {
		return
	}
	t := c.Theme()
	ui.ScrollHorizontal(c).FillWidth().MarginBottom(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
			for _, att := range a.attachments {
				if att.kind == attachImage {
					a.imageChip(c, att, t)
				} else {
					a.fileChip(c, att, t)
				}
			}
		})
	})
}

// imageChip 是 68 DIP 的缩略图，角落带移除按钮。
func (a *app) imageChip(c *ui.Context, att attachment, t *ui.Theme) {
	chip := ui.Box(c).Size(68, 68).Radius(10).Clip()
	chip.Children(func() {
		if att.thumb != nil {
			ui.Image(c, att.thumb).Fill().Fit(ui.Cover)
		} else {
			ui.Box(c).Fill().Background(t.SurfaceHover.Alpha(0.6)).Center().Children(func() {
				appIcon(c, iconFileImage, 20, t.TextMuted, chip.Hovered())
			})
		}
		remove := ui.ButtonBase(c).Size(20, 20).Radius(10).Center().
			Label("移除附件：" + att.name).Tooltip("移除").
			Cursor(ui.CursorPointer)
		remove.Absolute().Right(2).Top(2)
		remove.Background(hoverTint(remove, ui.RGBA(0, 0, 0, 0.62), ui.RGBA(0, 0, 0, 0.8)))
		remove.Children(func() {
			appIcon(c, iconX, 10, ui.RGBA(255, 255, 255, 0.94), remove.Hovered())
		})
		if remove.Clicked() {
			a.removeAttachment(att.id)
		}
	})
}

// fileChip 是文本或普通文件获得的 56 DIP 卡片。
func (a *app) fileChip(c *ui.Context, att attachment, t *ui.Theme) {
	chip := ui.Row(c).Height(56).MaxWidth(220).Padding(0, 8).Gap(8).Radius(16).
		AlignItems(ui.Center).Background(t.SurfaceHover.Alpha(0.55))
	chip.Children(func() {
		ui.Box(c).Size(40, 40).Radius(12).Background(t.Surface).Center().Children(func() {
			icon := iconFile
			if att.kind == attachText {
				icon = iconFileLines
			}
			appIcon(c, icon, 18, t.TextMuted, chip.Hovered())
		})
		ui.Column(c).Gap(1).Shrink(1).Children(func() {
			ui.Text(c, att.name).FontSize(textSmall).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…")
			ui.Text(c, attachmentKindLabel(att.kind)).FontSize(textMeta).TextColor(t.TextMuted).SingleLine()
		})
		remove := ui.ButtonBase(c).Size(24, 24).Radius(12).Center().
			Label("移除附件：" + att.name).Tooltip("移除").
			Cursor(ui.CursorPointer)
		remove.Background(hoverTint(remove, ui.Color{}, t.SurfaceHover))
		remove.Children(func() {
			appIcon(c, iconX, 11, t.TextMuted, remove.Hovered())
		})
		if remove.Clicked() {
			a.removeAttachment(att.id)
		}
	})
}
