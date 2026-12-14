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
			PaddingY(4).PaddingLeft(indent).PaddingRight(2)
		return
	}
	active := activeFile(a)
	for _, entry := range listing.Entries {
		if entry.Dir {
			open := a.ExplorerExpanded[entry.Path]
			// ButtonBase 默认把子元素居中，树行必须显式靠左，否则窄栏里
			// 图标与名字会飘到中间。
			row := ui.ButtonBase(c).FillWidth().Height(26).Radius(kit.RadiusChip).
				AlignItems(ui.Center).Justify(ui.Start).Gap(5).
				Label(entry.Name).Cursor(ui.CursorPointer).
				PaddingY(0).PaddingLeft(indent).PaddingRight(2)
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
		explorerFileRow(a, c, entry, indent, active)
	}
	if listing.More > 0 {
		ui.Textf(c, "还有 %d 项未显示", listing.More).FontSize(kit.TextMeta).TextColor(t.TextMuted).
			PaddingY(4).PaddingLeft(indent + 14).PaddingRight(2)
	}
}

// explorerFileRow 绘制一个文件行：靠左排列，点击把文件读进文件标签，正在
// 看的文件用强调色染一层。右键菜单提供加入对话、在文件管理器中定位与复制
// 两种路径。
func explorerFileRow(a *app.App, c *ui.Context, entry app.ExplorerEntry, indent float32, active string) {
	t := c.Theme()
	selected := active != "" && entry.Path == active
	row := ui.ButtonBase(c).FillWidth().Height(26).Radius(kit.RadiusChip).
		AlignItems(ui.Center).Justify(ui.Start).Gap(5).
		Label(entry.Name).Tooltip(entry.Name).
		Cursor(ui.CursorPointer).PaddingY(0).PaddingLeft(indent).PaddingRight(2)
	color := t.TextMuted
	base := ui.Color{}
	if selected {
		color = t.Text
		base = t.Accent.Alpha(0.14)
	}
	// 选中行的悬停色是「选中底 + 悬停膜」的合成色，不是那一层薄膜本身：
	// 底色与悬停色只能各自经同一个 Background 画出来，换色就等于抽掉那层
	// 玫瑰底，指针扫过时选中标记会消失。未选中行没有底色，悬停就是薄膜。
	hover := t.SurfaceHover.Alpha(0.35)
	if selected {
		hover = blendOver(t.SurfaceHover.Alpha(0.35), base)
	}
	row.Background(kit.HoverTint(row, base, hover))
	row.Children(func() {
		ui.Box(c).Width(9)
		kit.AppIcon(c, fileIcon(entry.Name), 14, color, row.Hovered() && !selected)
		ui.Text(c, entry.Name).FontSize(kit.TextSmall).TextColor(color).
			SingleLine().Ellipsis("…")
	})
	if row.Clicked() {
		a.OpenRailFile(entry.Path)
	}
	// 从对话点开文件后树刚展开到目标目录，那一行可能在视口外：把它滚到
	// 中间，让用户一眼看到选中了哪个文件。
	if selected {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter, Animation: &ui.Smooth})
	}
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("添加到对话").Chosen() {
			a.AddRailFileToChat(entry.Path)
		}
		if m.Item("在文件管理器中打开").Chosen() {
			a.RevealRailFile(entry.Path)
		}
		m.Separator()
		if m.Item("复制相对路径").Chosen() {
			a.CopyRailFilePath(entry.Path, false)
		}
		if m.Item("复制绝对路径").Chosen() {
			a.CopyRailFilePath(entry.Path, true)
		}
	})
}

// blendOver 把 film 叠在 base 之上，返回一层可以直接画的半透明颜色。两者
// 都带 alpha，按预乘方式合成：结果是「先画 base、再盖 film」后从同一处透过
// 去看的颜色，因此可以用一次 Background 表达两层底色。
func blendOver(film, base ui.Color) ui.Color {
	fa := float32(film.A) / 255
	ba := float32(base.A) / 255
	a := fa + ba*(1-fa)
	if a <= 0 {
		return ui.Color{}
	}
	channel := func(f, b uint8) uint8 {
		v := (float32(f)*fa + float32(b)*ba*(1-fa)) / a
		return uint8(max(0, min(v+0.5, 255)))
	}
	return ui.RGBA(channel(film.R, base.R), channel(film.G, base.G), channel(film.B, base.B), a)
}

// activeFile 返回文件标签正在看的文件路径，供树高亮那一行。
func activeFile(a *app.App) string {
	tab := a.ActiveRailTab()
	if tab == nil || tab.Kind != app.RailTabFiles || tab.File == nil {
		return ""
	}
	return tab.File.Path
}

// fileIcon 根据文件扩展名选择图标。
func fileIcon(name string) kit.Icon {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".ico", ".icns":
		return kit.IconFileImage
	case ".go", ".md", ".txt", ".json", ".yaml", ".yml", ".toml", ".xml",
		".js", ".ts", ".tsx", ".jsx", ".css", ".html", ".sh", ".zsh", ".bash",
		".py", ".rs", ".c", ".h", ".cc", ".cpp", ".swift", ".kt", ".java",
		".mod", ".sum", ".lock", ".env":
		return kit.IconFileText
	default:
		return kit.IconFile
	}
}

// header 是树列顶部的文件夹名。
func header(a *app.App, c *ui.Context) {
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
}

// Tree 绘制文件树的目录列：顶部文件夹名，下面是可滚动、可展开的树。它
// 由右栏的文件标签嵌入，与文件内容并排；scroll 是该标签的滚动位置。
func Tree(a *app.App, c *ui.Context, scroll *ui.ScrollState) {
	header(a, c)
	ui.Scroll(c).FillWidth().Grow(1).TrackScroll(scroll).Children(func() {
		if a.WorkspaceRoot == "" {
			return
		}
		explorerDir(a, c, a.WorkspaceRoot, 0)
	})
}
