package explorer

import (
	"path/filepath"
	"strings"

	"jagent/internal/app"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// explorerDir 绘制一个目录的行，并为展开的目录绘制其子项。
func explorerDir(a *app.App, c *ui.Context, dir string, depth int) {
	t := c.Theme()
	listing := a.LoadExplorerDir(dir)
	indent := float32(6 + depth*13)
	if listing.Err != "" {
		ui.Text(c, "无法读取："+listing.Err).FontSize(kit.TextMeta).TextColor(t.Danger).
			PaddingY(4).PaddingLeft(indent).PaddingRight(6)
		return
	}
	for _, entry := range listing.Entries {
		if entry.Dir {
			open := a.ExplorerExpanded[entry.Path]
			row := ui.ButtonBase(c).FillWidth().Height(26).Radius(7).
				AlignItems(ui.Center).Gap(5).Label(entry.Name).Cursor(ui.CursorPointer).
				PaddingY(0).PaddingLeft(indent).PaddingRight(6)
			row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.35)))
			row.Children(func() {
				chev := kit.AppIcon(c, kit.IconChevronDown, 9, t.TextMuted, row.Hovered())
				if !open {
					chev.Rotate(-90)
				}
				kit.AppIcon(c, kit.IconFolder, 14, t.TextMuted, row.Hovered())
				ui.Text(c, entry.Name).FontSize(kit.TextSmall).TextColor(t.Text).
					SingleLine().Ellipsis("…")
			})
			if row.Clicked() {
				a.ExplorerExpanded[entry.Path] = !open
			}
			if open {
				explorerDir(a, c, entry.Path, depth+1)
			}
			continue
		}
		ui.Row(c).FillWidth().Height(26).Gap(5).AlignItems(ui.Center).
			PaddingY(0).PaddingLeft(indent).PaddingRight(6).Children(func() {
			ui.Box(c).Width(9)
			kit.AppIcon(c, fileIcon(entry.Name), 14, t.TextMuted, false)
			ui.Text(c, entry.Name).FontSize(kit.TextSmall).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…")
		})
	}
	if listing.More > 0 {
		ui.Textf(c, "还有 %d 项未显示", listing.More).FontSize(kit.TextMeta).TextColor(t.TextMuted).
			PaddingY(4).PaddingLeft(indent + 14).PaddingRight(6)
	}
}

// fileIcon 根据文件扩展名选择图标。
func fileIcon(name string) *ui.SVG {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".ico", ".icns":
		return kit.IconFileImage
	case ".go", ".md", ".txt", ".json", ".yaml", ".yml", ".toml", ".xml",
		".js", ".ts", ".tsx", ".jsx", ".css", ".html", ".sh", ".zsh", ".bash",
		".py", ".rs", ".c", ".h", ".cc", ".cpp", ".swift", ".kt", ".java",
		".mod", ".sum", ".lock", ".env":
		return kit.IconFileLines
	default:
		return kit.IconFile
	}
}

// explorer 绘制右侧栏：当前会话的文件夹，无需离开对话即可浏览。
func View(a *app.App, c *ui.Context) {
	t := c.Theme()
	root := a.WorkspaceRoot
	name := filepath.Base(root)
	if root == "" {
		name = "未选择文件夹"
	}
	ui.Row(c).FillWidth().Height(30).Gap(7).AlignItems(ui.Center).Children(func() {
		kit.AppIcon(c, kit.IconFolder, 15, t.TextMuted, false)
		ui.Text(c, name).FontSize(kit.TextBody).FontWeight(500).TextColor(t.Text).
			SingleLine().Ellipsis("…").Tooltip(root)
	})
	ui.Scroll(c).FillWidth().Grow(1).TrackScroll(&a.ExplorerScroll).Children(func() {
		if root == "" {
			return
		}
		explorerDir(a, c, root, 0)
	})
}
