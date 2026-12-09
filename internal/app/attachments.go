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

// Attachment 是下一条消息携带的一个文件。Snippet 不为空时是文件里的一段
// 代码（带行号范围）：附件卡片显示位置，发送时把这段正文一起带上，模型
// 不必再读整个文件。Snippet 为空时按整份文件处理。
type Attachment struct {
	ID    int
	Name  string
	Path  string
	Kind  AttachmentKind
	Thumb ui.ImageSource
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

// AddRailSnippetToChat 把文件里的一段代码加进下一条消息的附件。fromLine 与
// toLine 是从 1 开始的行号（含两端），选定行超出文件范围时会夹回来。同一
// 个文件里的同一段重复加时不重复插入。
func (a *App) AddRailSnippetToChat(path string, fromLine, toLine int) {
	lines, err := readRailLines(path, fromLine, toLine)
	if err != nil {
		logx.Warnf("rail", "add snippet %s:%d-%d: %v", logx.SafePath(path), fromLine, toLine, err)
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
		defer a.Guard("attachments", "添加文件对话框")()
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
		win.Update(func() {
			defer a.Guard("attachments", "加入附件")()
			a.AddAttachmentPaths(paths)
		})
	}()
}
