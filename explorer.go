package main

import (
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

// explorerEntry is one row of the folder tree.
type explorerEntry struct {
	Name string
	Path string
	Dir  bool
}

// explorerListing is what reading one directory returned, kept until the
// panel refreshes so the tree does not hit the disk every frame. More is
// how many entries the cap left out.
type explorerListing struct {
	Entries []explorerEntry
	Err     string
	More    int
}

// explorerDirLimit stops a huge folder from building thousands of rows in
// one frame; the rest are named in a muted line.
const explorerDirLimit = 500

// explorer is the right rail: the active conversation's folder, browsable
// without leaving the chat.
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
		ui.Spacer(c)
		if b := chatAction(c, "刷新", true); b.Clicked() {
			a.refreshExplorer()
		}
	})
	ui.Scroll(c).FillWidth().Grow(1).TrackScroll(&a.explorerScroll).Children(func() {
		if root == "" {
			return
		}
		a.explorerDir(c, root, 0)
	})
}

// explorerDir draws one directory's rows and, for open directories, their
// children.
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
			if row.Hovered() {
				row.Background(t.SurfaceHover.Alpha(0.35))
			}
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

// loadExplorerDir reads a directory once and keeps the result.
func (a *app) loadExplorerDir(dir string) explorerListing {
	if listing, ok := a.explorerDirs[dir]; ok {
		return listing
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Printf("explorer: read %s: %v", dir, err)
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
	}
	listing := explorerListing{Entries: out, More: more}
	a.explorerDirs[dir] = listing
	return listing
}

// refreshExplorer drops the cached listings; open directories reload as
// they are drawn again.
func (a *app) refreshExplorer() {
	a.explorerDirs = map[string]explorerListing{}
	a.explorerScroll = ui.ScrollState{}
}

// resetExplorer switches the tree to the current folder and forgets the
// directories that were open in the last one.
func (a *app) resetExplorer() {
	a.explorerDirs = map[string]explorerListing{}
	a.explorerExpanded = map[string]bool{}
	a.explorerScroll = ui.ScrollState{}
}

// fileIcon picks a glyph from the file's extension.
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
