package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"jagent/internal/logx"
	"jagent/internal/tools"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// 文件查看器读盘上限：超过它的文件只说明大小，不在右栏里铺开。二进制
// 判断只看开头一段，避免整份文件读进来才发现不能用。
const (
	railFileMax = 8 << 20
	railSniff   = 4096
)

// 文件标签展示内容的模式：源码（代码视图）、预览（Markdown 渲染）与差异
// （一次写入或编辑的前后对比）。
const (
	RailFileSource = iota
	RailFilePreview
	RailFileDiff
)

// RailFile 是一个文件标签正在看的内容。Editor 是只读代码视图的状态，
// Preview 只给 Markdown 用，Image 给图片用，Diff 给对话里点开的写入差异
// 用；读不了的文件把原因放在 Err 里，界面直接显示它而不是空白。
type RailFile struct {
	Path string
	// Name 是标签标题：文件名。
	Name string
	// Text 是读进来的原文，预览与源码共用同一份，不再回读磁盘。
	Text    string
	Editor  *editor.State
	Preview *markdown.Options
	Image   ui.ImageSource
	Diff    *editor.DiffState
	Err     string
	// Mode 在源码、预览与差异之间切换，只有 Markdown 有预览，只有带前后
	// 文本的调用有差异。
	Mode int
}

// OpenRailFile 把文件读进当前文件标签。它不改标签种类：从文件标签里点
// 树上的文件只是换这一个标签的内容。相对路径按工作区解析。
func (a *App) OpenRailFile(path string) {
	tab := a.ActiveRailTab()
	if tab == nil || tab.Kind != RailTabFiles {
		return
	}
	file := readRailFile(a.WorkspaceRoot, path)
	tab.File = file
	tab.Scroll = ui.ScrollState{}
	logx.Noticef("rail", "open file=%s err=%q", logx.SafePath(path), file.Err)
}

// OpenRailFileAt 从对话里打开一个文件：展开右栏、让文件标签显示它，并把
// 树展开到它所在的目录。带前后文本时显示这次写入的差异，否则按文件类型
// 显示源码或 Markdown 预览。它是状态胶囊与工具卡里点文件路径的入口。
func (a *App) OpenRailFileAt(path, diffOld, diffNew string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	a.OpenRail()
	tab := a.ActiveRailTab()
	if tab == nil || tab.Kind != RailTabFiles {
		a.OpenRailTab(RailTabFiles)
		tab = a.ActiveRailTab()
	}
	if tab == nil || tab.Kind != RailTabFiles {
		// 右栏被关掉或标签建不起来时，打开本身已经失败：留下原因而不是
		// 让点击静默消失。
		logx.Warnf("rail", "open file from chat failed path=%s", logx.SafePath(path))
		return
	}
	file := readRailFile(a.WorkspaceRoot, path)
	if diffNew != "" || diffOld != "" {
		file.Diff = NewDiffState(file.Path, diffOld, diffNew)
		file.Mode = RailFileDiff
	}
	tab.File = file
	tab.Scroll = ui.ScrollState{}
	a.expandTreeTo(file.Path)
	logx.Noticef("rail", "open from chat file=%s diff=%v err=%q",
		logx.SafePath(path), file.Diff != nil, file.Err)
}

// ShowRailFileSource 把右栏当前文件的差异视图切回源码，并把视图停到这次
// 改动的第一处：第一段差异在新文本中的起始行。文件树同时再展开到它所在的
// 目录，选中行由树自己的滚动带进视口。不在看差异或文件没有可滚动正文时
// 什么也不做。
func (a *App) ShowRailFileSource() {
	tab := a.ActiveRailTab()
	if tab == nil || tab.Kind != RailTabFiles || tab.File == nil {
		return
	}
	file := tab.File
	if file.Mode != RailFileDiff || file.Diff == nil || file.Editor == nil {
		return
	}
	file.Mode = RailFileSource
	tab.Scroll = ui.ScrollState{}
	line := 0
	if hunks := file.Diff.Hunks(); len(hunks) > 0 {
		line = hunks[0].NewStart
	}
	// GoTo 把这一行带到编辑器中部；滚动在编辑器下次绘制时生效，这个标签
	// 这一帧已经按源码模式重画。
	file.Editor.GoTo(editor.Pos{Line: line})
	a.expandTreeTo(file.Path)
	logx.Noticef("rail", "view source file=%s line=%d", logx.SafePath(file.Path), line)
}

// RevealRailCrumb 在文件树里展开到面包屑点中的那一层。parts 是从工作区名
// 开始的路径段（RailBreadcrumb 的返回值），最后一段是目录名；工作区外的
// 路径不参与树，只记日志。
func (a *App) RevealRailCrumb(parts []string) {
	root := a.WorkspaceRoot
	if root == "" || len(parts) == 0 {
		return
	}
	// 第一段是工作区的目录名，从它下面开始拼。
	if a.ExplorerExpanded == nil {
		a.ExplorerExpanded = map[string]bool{}
	}
	cur := root
	for _, seg := range parts[1:] {
		cur = filepath.Join(cur, seg)
		a.ExplorerExpanded[cur] = true
	}
	logx.Verbosef("rail", "crumb reveal dir=%s", logx.SafePath(cur))
}

// gutterDigitsFor 返回行号槽该预留的位数：按文件行数的十进制位数，至少 1
// 位。MyGo 的默认值是 3 位，十几行的文件会因此空掉两个字符的宽度。
func gutterDigitsFor(lines int) int {
	if lines < 10 {
		return 1
	}
	digits := 0
	for ; lines > 0; lines /= 10 {
		digits++
	}
	return digits
}

// expandTreeTo 把文件树展开到目标文件的父目录。工作区外的路径不参与树，
// 只记日志，因为树上根本没有它。
func (a *App) expandTreeTo(abs string) {
	root := a.WorkspaceRoot
	if root == "" {
		return
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		logx.Verbosef("rail", "tree expand skipped outside=%s", logx.SafePath(abs))
		return
	}
	if a.ExplorerExpanded == nil {
		a.ExplorerExpanded = map[string]bool{}
	}
	dir := filepath.Dir(rel)
	if dir == "." {
		return
	}
	cur := root
	for _, seg := range strings.Split(filepath.ToSlash(dir), "/") {
		cur = filepath.Join(cur, seg)
		a.ExplorerExpanded[cur] = true
	}
}

// NewDiffState 用写入前后的文本建一份差异视图，并按文件名挑语言高亮。
// 对话里的工具卡与右栏共用它，两处的差异外观保持一致。
func NewDiffState(path, oldText, newText string) *editor.DiffState {
	before, after := editor.NewBuffer(oldText), editor.NewBuffer(newText)
	if path != "" {
		if lang := editor.LanguageForText(filepath.Base(path), newText); lang != nil {
			before.SetLanguage(lang)
			after.SetLanguage(lang)
		}
	}
	return &editor.DiffState{
		Old:          before,
		New:          after,
		Layout:       editor.DiffUnified,
		ContextLines: -1,
		Indicators:   editor.DiffClassic,
		FitContent:   true,
		Wrap:         true,
	}
}

// readRailFile 读盘并建好展示状态。工作区外的路径同样能看，只是不参与
// 文件树的监听与缓存。
func readRailFile(root, path string) *RailFile {
	abs, _ := tools.ResolvePath(root, path)
	file := &RailFile{Path: abs, Name: filepath.Base(abs)}
	info, err := os.Stat(abs)
	if err != nil {
		file.Err = err.Error()
		return file
	}
	if info.IsDir() {
		file.Err = "这是一个文件夹，请在左侧展开它。"
		return file
	}
	if info.Size() > railFileMax {
		file.Err = "文件太大（" + byteSize(info.Size()) + "），不在右栏里打开。"
		return file
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		file.Err = err.Error()
		return file
	}
	if isRailImage(abs) {
		file.Image = decodeRailImage(data)
		if file.Image == nil {
			file.Err = "无法解码这张图片。"
		}
		return file
	}
	if bytes.IndexByte(data[:min(len(data), railSniff)], 0) >= 0 {
		file.Err = "这是二进制文件，不在右栏里打开。"
		return file
	}
	file.Text = string(data)
	buf := editor.NewBuffer(file.Text)
	if lang := editor.LanguageForText(file.Name, file.Text); lang != nil {
		buf.SetLanguage(lang)
	}
	file.Editor = &editor.State{
		Buffer:      buf,
		ReadOnly:    true,
		LineNumbers: editor.LineNumbersOn,
		// 行号槽的位数按这个文件实际的行数给，不按 MyGo 默认的 3 位预留：
		// 十几行的文件左边会空出两三个字符的宽度。行数变多时编辑器自己会扩。
		GutterDigits: gutterDigitsFor(buf.LineCount()),
		// 只读预览不需要折叠：行号右侧那个倒三角既占宽度又没有实际用处，
		// 关掉之后行号能贴着文本。
		NoFolding: true,
		Label:     file.Name,
		SoftWrap:  isRailMarkdown(abs),
	}
	if isRailMarkdown(abs) {
		file.Mode = RailFilePreview
		file.Preview = &markdown.Options{
			LoadImage: markdown.FileImages(filepath.Dir(abs)),
		}
	}
	return file
}

// isRailMarkdown 判断是不是可以在右栏里渲染的 Markdown。
func isRailMarkdown(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
		return true
	}
	return false
}

// isRailImage 判断文件能否按图片解码显示。
func isRailImage(path string) bool {
	if imageExts[strings.ToLower(filepath.Ext(path))] {
		return true
	}
	return strings.EqualFold(filepath.Ext(path), ".svg")
} // decodeRailImage 把图片解成可直接绘制的位图；矢量按原样保留。
func decodeRailImage(data []byte) ui.ImageSource {
	if bmp, err := ui.DecodeBitmapScaled(data, 2048); err == nil {
		return bmp
	}
	if src, err := ui.DecodeImage(data); err == nil {
		return src
	}
	return nil
}

// byteSize 把字节数写成界面上的短表述。
func byteSize(n int64) string {
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	v := float64(n)
	for _, suffix := range []string{"KB", "MB", "GB"} {
		v /= unit
		if v < unit {
			return strconv.FormatFloat(v, 'f', 1, 64) + " " + suffix
		}
	}
	return strconv.FormatFloat(v, 'f', 1, 64) + " GB"
}
