package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// attachmentLimit is how many files one message may carry.
const attachmentLimit = 5

// attachmentKind is how an attachment shows: a thumbnail, a text card or a
// plain file card.
type attachmentKind int

const (
	attachFile attachmentKind = iota
	attachText
	attachImage
)

// attachment is one file the next message carries.
type attachment struct {
	id    int
	name  string
	path  string
	kind  attachmentKind
	thumb ui.ImageSource
}

// imageExts and textExts pick the card an attachment gets.
var (
	imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".tif": true, ".tiff": true}
	textExts  = map[string]bool{".txt": true, ".md": true, ".markdown": true, ".go": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true, ".csv": true, ".log": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true, ".css": true, ".html": true, ".py": true, ".rs": true, ".sh": true}
)

// addAttachmentPaths appends the files at paths, up to the limit, and
// decodes image thumbnails. It runs on the UI thread.
func (a *app) addAttachmentPaths(paths []string) {
	before := len(a.attachments)
	for _, path := range paths {
		if len(a.attachments) >= attachmentLimit {
			break
		}
		path = strings.TrimSpace(path)
		if path == "" || a.hasAttachmentPath(path) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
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
				att.kind = attachFile
			}
		}
		a.attachments = append(a.attachments, att)
	}
	if added := len(a.attachments) - before; added > 0 {
		log.Printf("attachments: added %d, total %d", added, len(a.attachments))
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

// decodeAttachmentThumb shrinks a raster to a thumbnail; vector files decode
// as they are.
func decodeAttachmentThumb(data []byte) ui.ImageSource {
	if bmp, err := ui.DecodeBitmapScaled(data, 256); err == nil {
		return bmp
	}
	if src, err := ui.DecodeImage(data); err == nil {
		return src
	}
	return nil
}

// removeAttachment drops the attachment with id.
func (a *app) removeAttachment(id int) {
	for i, att := range a.attachments {
		if att.id == id {
			a.attachments = append(a.attachments[:i], a.attachments[i+1:]...)
			return
		}
	}
}

// pickFiles opens the system file picker and adds what it returns. It runs
// off the UI thread and comes back through Update.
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
			log.Printf("attachments: open file dialog: %v", err)
			return
		}
		if len(paths) == 0 {
			return
		}
		win.Update(func() { a.addAttachmentPaths(paths) })
	}()
}

// attachmentKindLabel names the card's second line.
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

// attachmentRow is the strip of attachments above the editor.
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

// imageChip is a 68 DIP thumbnail with its remove button in the corner.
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
		remove.Background(ui.RGBA(0, 0, 0, 0.62))
		if remove.Hovered() {
			remove.Background(ui.RGBA(0, 0, 0, 0.8))
		}
		remove.Children(func() {
			appIcon(c, iconX, 10, ui.RGBA(255, 255, 255, 0.94), remove.Hovered())
		})
		if remove.Clicked() {
			a.removeAttachment(att.id)
		}
	})
}

// fileChip is the 56 DIP card a text or plain file gets.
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
		if remove.Hovered() {
			remove.Background(t.SurfaceHover)
		}
		remove.Children(func() {
			appIcon(c, iconX, 11, t.TextMuted, remove.Hovered())
		})
		if remove.Clicked() {
			a.removeAttachment(att.id)
		}
	})
}
