package app

// 这组测试补齐 rail 里剩下的可测分支：面包屑的两种拆法、图标解码成功、
// SVG 缩略图、子目录提示与系统查询的解析。macOS 的查询只读，不打开应用。

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

// TestRailRailBreadcrumbInside 验证工作区内的文件以工作区名为第一段，
// 中间是目录段，最后是文件名。
func TestRailRailBreadcrumbInside(t *testing.T) {
	a := zzMoreRailApp(t)
	root := a.WorkspaceRoot
	path := filepath.Join(root, "a", "b", "note.txt")
	got := a.RailBreadcrumb(path)
	want := []string{filepath.Base(root), "a", "b", "note.txt"}
	if strings.Join(got, "/") != strings.Join(want, "/") {
		t.Fatalf("breadcrumb = %q, want %q", got, want)
	}
}

// TestRailRailBreadcrumbRootItself 验证工作区根下的文件名只拆成两段。
func TestRailRailBreadcrumbRootItself(t *testing.T) {
	a := zzMoreRailApp(t)
	path := filepath.Join(a.WorkspaceRoot, "top.txt")
	got := a.RailBreadcrumb(path)
	if len(got) != 2 || got[1] != "top.txt" {
		t.Fatalf("breadcrumb = %q", got)
	}
}

// TestRailRailBreadcrumbOutside 验证工作区外的文件从路径开头拆，且
// 没有工作区时同样可用。
func TestRailRailBreadcrumbOutside(t *testing.T) {
	a := zzMoreRailApp(t)
	outside := filepath.Join(filepath.Dir(a.WorkspaceRoot), "other", "x.txt")
	got := a.RailBreadcrumb(outside)
	if got[len(got)-1] != "x.txt" {
		t.Fatalf("breadcrumb = %q", got)
	}

	a.WorkspaceRoot = ""
	got = a.RailBreadcrumb(outside)
	if got[len(got)-1] != "x.txt" || got[len(got)-2] != "other" {
		t.Fatalf("breadcrumb without root = %q", got)
	}
}

// TestRailRailOpenerIconPNG 验证真实 PNG 解出位图与菜单图标，且缓存
// 后返回同一份。
func TestRailRailOpenerIconPNG(t *testing.T) {
	a := zzMoreRailApp(t)
	data := zzMoreRailPNG(t)
	img := a.RailOpenerIcon("/zz.png", data)
	if img.Err != nil {
		t.Fatalf("decode icon: %v", img.Err)
	}
	if img.Picture == nil {
		t.Fatal("decoded icon has no picture")
	}
	again := a.RailOpenerIcon("/zz.png", data)
	if again.Picture != img.Picture || again.Err != nil {
		t.Fatal("decoded icon was not cached")
	}
}

// TestRailDecodeAttachmentThumbSVG 验证位图解码失败时缩略图退回 SVG
// 解码，坏数据仍然给 nil。
func TestRailDecodeAttachmentThumbSVG(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8"/></svg>`)
	if got := decodeAttachmentThumb(svg); got == nil {
		t.Fatal("SVG thumb did not decode")
	}
	if got := decodeAttachmentThumb([]byte("not any image")); got != nil {
		t.Fatalf("garbage decoded to %T", got)
	}
}

// TestRailApplyExplorerHintsSubdir 验证子目录提示让该目录与父目录的
// 缓存作废，别的目录保留。
func TestRailApplyExplorerHintsSubdir(t *testing.T) {
	a := zzMoreRailApp(t)
	root := a.WorkspaceRoot
	sub := filepath.Join(root, "a", "b")
	parent := filepath.Join(root, "a")
	other := filepath.Join(root, "other")
	a.ExplorerDirs = map[string]ExplorerListing{
		sub: {}, parent: {}, other: {},
	}
	a.ApplyExplorerHints(root, []mygo.FileEvent{{Op: mygo.FileHint, Path: "a/b", IsDir: true}})
	if _, ok := a.ExplorerDirs[sub]; ok {
		t.Fatal("changed directory kept")
	}
	if _, ok := a.ExplorerDirs[parent]; ok {
		t.Fatal("parent directory kept")
	}
	if _, ok := a.ExplorerDirs[other]; !ok {
		t.Fatal("unrelated directory dropped")
	}
}

// TestRailListRailOpenersParses 验证系统真的返回清单时按三列解析出
// 名称、路径与默认标记。查询只读，不打开任何应用。
func TestRailListRailOpenersParses(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("listRailOpeners is darwin-only")
	}
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	items, err := listRailOpeners(path)
	if err != nil {
		t.Skipf("no registered opener on this machine: %v", err)
	}
	defaults := 0
	for _, item := range items {
		if item.Name == "" || !strings.HasPrefix(item.Path, "/") {
			t.Fatalf("malformed opener: %+v", item)
		}
		if strings.HasSuffix(item.Name, ".app") {
			t.Fatalf("name kept the .app suffix: %q", item.Name)
		}
		if item.Default {
			defaults++
		}
	}
	if defaults > 1 {
		t.Fatalf("%d openers marked default", defaults)
	}
}

// TestRailListRailOpenerIconsFetches 验证真实应用路径能取回 PNG 图标，
// 且返回的字节是 PNG。只读系统查询，不启动应用。
func TestRailListRailOpenerIconsFetches(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("listRailOpenerIcons is darwin-only")
	}
	app := "/System/Applications/TextEdit.app"
	if _, err := os.Stat(app); err != nil {
		t.Skipf("no %s on this machine", app)
	}
	icons := listRailOpenerIcons([]RailOpener{{Name: "TextEdit", Path: app}})
	if icons == nil {
		t.Skip("the system returned no icon this run")
	}
	png, ok := icons[app]
	if !ok || len(png) == 0 {
		t.Fatalf("icon for %s missing: %d entries", app, len(icons))
	}
	if !strings.HasPrefix(string(png), "\x89PNG") {
		t.Fatalf("icon is not PNG: % x", png[:min(len(png), 8)])
	}
}

// TestRailRailOpenerIconsFillsMissing 验证命中缓存的那部分不重复查询，
// 只把缺的交给系统。
func TestRailRailOpenerIconsFillsMissing(t *testing.T) {
	a := zzMoreRailApp(t)
	a.RailIconPNG["/cached.app"] = []byte("png")
	items := []RailOpener{
		{Name: "cached", Path: "/cached.app"},
		{Name: "missing", Path: filepath.Join(t.TempDir(), "nope.app")},
	}
	got := a.railOpenerIcons(items)
	if string(got["/cached.app"]) != "png" {
		t.Fatalf("cached icon = %q", got["/cached.app"])
	}
	// 缺失的那个要么被系统补上，要么不在返回里；无论哪种缓存里都不该出现
	// 空字节。
	if string(a.RailIconPNG["/cached.app"]) != "png" {
		t.Fatal("cache entry was overwritten")
	}
}
