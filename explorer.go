package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"jagent/internal/logx"

	"github.com/egoist/mygo/ui"
)

// explorerEntry 是文件夹树中的一行。
type explorerEntry struct {
	Name string
	Path string
	Dir  bool
}

// explorerListing 是一次目录读取的结果，保留到面板刷新为止，避免树在每一帧
// 都访问磁盘。More 是被数量上限截掉的条目数。
type explorerListing struct {
	Entries []explorerEntry
	Err     string
	More    int
}

// explorerDirLimit 防止超大文件夹在一帧内生成数千行；其余条目会在一条
// 弱化文字中说明。
const explorerDirLimit = 500

// explorer 绘制右侧栏：当前会话的文件夹，无需离开对话即可浏览。
func (a *app) explorer(c *ui.Context) {
	t := c.Theme()
	root := a.workspaceRoot
	name := filepath.Base(root)
	if root == "" {
		name = "未选择文件夹"
	}
	ui.Row(c).FillWidth().Height(30).Gap(7).AlignItems(ui.Center).Children(func() {
		appIcon(c, iconFolder, 15, t.TextMuted, false)
		ui.Text(c, name).FontSize(textBody).FontWeight(500).TextColor(t.Text).
			SingleLine().Ellipsis("…").Tooltip(root)
	})
	ui.Scroll(c).FillWidth().Grow(1).TrackScroll(&a.explorerScroll).Children(func() {
		if root == "" {
			return
		}
		a.explorerDir(c, root, 0)
	})
}

// explorerDir 绘制一个目录的行，并为展开的目录绘制其子项。
func (a *app) explorerDir(c *ui.Context, dir string, depth int) {
	t := c.Theme()
	listing := a.loadExplorerDir(dir)
	indent := float32(6 + depth*13)
	if listing.Err != "" {
		ui.Text(c, "无法读取："+listing.Err).FontSize(textMeta).TextColor(t.Danger).
			PaddingY(4).PaddingLeft(indent).PaddingRight(6)
		return
	}
	for _, entry := range listing.Entries {
		if entry.Dir {
			open := a.explorerExpanded[entry.Path]
			row := ui.ButtonBase(c).FillWidth().Height(26).Radius(7).
				AlignItems(ui.Center).Gap(5).Label(entry.Name).Cursor(ui.CursorPointer).
				PaddingY(0).PaddingLeft(indent).PaddingRight(6)
			row.Background(hoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.35)))
			row.Children(func() {
				chev := appIcon(c, iconChevronDown, 9, t.TextMuted, row.Hovered())
				if !open {
					chev.Rotate(-90)
				}
				appIcon(c, iconFolder, 14, t.TextMuted, row.Hovered())
				ui.Text(c, entry.Name).FontSize(textSmall).TextColor(t.Text).
					SingleLine().Ellipsis("…")
			})
			if row.Clicked() {
				a.explorerExpanded[entry.Path] = !open
			}
			if open {
				a.explorerDir(c, entry.Path, depth+1)
			}
			continue
		}
		ui.Row(c).FillWidth().Height(26).Gap(5).AlignItems(ui.Center).
			PaddingY(0).PaddingLeft(indent).PaddingRight(6).Children(func() {
			ui.Box(c).Width(9)
			appIcon(c, fileIcon(entry.Name), 14, t.TextMuted, false)
			ui.Text(c, entry.Name).FontSize(textSmall).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…")
		})
	}
	if listing.More > 0 {
		ui.Textf(c, "还有 %d 项未显示", listing.More).FontSize(textMeta).TextColor(t.TextMuted).
			PaddingY(4).PaddingLeft(indent + 14).PaddingRight(6)
	}
}

// loadExplorerDir 读取一次目录并保留结果。
func (a *app) loadExplorerDir(dir string) explorerListing {
	if listing, ok := a.explorerDirs[dir]; ok {
		return listing
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		logx.Warnf("explorer", "read %s: %v", logx.SafePath(dir), err)
		listing := explorerListing{Err: err.Error()}
		a.explorerDirs[dir] = listing
		return listing
	}
	out := make([]explorerEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, explorerEntry{
			Name: entry.Name(),
			Path: filepath.Join(dir, entry.Name()),
			Dir:  entry.IsDir(),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	more := 0
	if len(out) > explorerDirLimit {
		more = len(out) - explorerDirLimit
		out = out[:explorerDirLimit]
		logx.Verbosef("explorer", "directory truncated path=%s more=%d", dir, more)
	}
	listing := explorerListing{Entries: out, More: more}
	a.explorerDirs[dir] = listing
	return listing
}

// resetExplorer 把树切换到当前文件夹，并忘记上一个文件夹中展开的目录。
func (a *app) resetExplorer() {
	logx.Verbosef("explorer", "reset root=%s", a.workspaceRoot)
	a.explorerDirs = map[string]explorerListing{}
	a.explorerExpanded = map[string]bool{}
	a.explorerScroll = ui.ScrollState{}
}

// fileIcon 根据文件扩展名选择图标。
func fileIcon(name string) *ui.SVG {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".ico", ".icns":
		return iconFileImage
	case ".go", ".md", ".txt", ".json", ".yaml", ".yml", ".toml", ".xml",
		".js", ".ts", ".tsx", ".jsx", ".css", ".html", ".sh", ".zsh", ".bash",
		".py", ".rs", ".c", ".h", ".cc", ".cpp", ".swift", ".kt", ".java",
		".mod", ".sum", ".lock", ".env":
		return iconFileLines
	default:
		return iconFile
	}
}
