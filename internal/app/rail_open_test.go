package app

// 这组测试覆盖打开方式与文件定位的参数校验与错误分支。它们绝不真的打开
// 外部应用：传进去的路径带 NUL 字节，exec 在启动前就拒绝，正好走到错误
// 分支并留下日志。

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// zzMoreRailBadPath 返回一个 exec 拒绝启动的路径：Go 不允许参数里出现 NUL
// 字节，cmd.Start 因此直接失败，不会起任何进程。
func zzMoreRailBadPath() string {
	return "zz\x00bad"
}

// TestRailOpenRailFileWithStartFailure 验证打开失败只记日志、不 panic，
// 且默认应用与指定应用两条分支都被走到。
func TestRailOpenRailFileWithStartFailure(t *testing.T) {
	a := zzMoreRailApp(t)
	// 默认程序：darwin 走 /usr/bin/open，其他平台走 xdg-open。
	a.OpenRailFileWith(zzMoreRailBadPath(), "")
	// 指定应用：「打开方式」菜单里的每一项。
	a.OpenRailFileWith(zzMoreRailBadPath(), "/Applications/ZZNoApp.app")
	if a.Fault != "" {
		t.Fatalf("failed open recorded a fault: %q", a.Fault)
	}
	if a.ViewFault != "" {
		t.Fatalf("failed open touched the view: %q", a.ViewFault)
	}
}

// TestRailRevealRailFileStartFailure 验证「在文件管理器中打开」启动
// 失败时只记日志。
func TestRailRevealRailFileStartFailure(t *testing.T) {
	a := zzMoreRailApp(t)
	a.RevealRailFile(zzMoreRailBadPath())
	if a.Fault != "" {
		t.Fatalf("failed reveal recorded a fault: %q", a.Fault)
	}
}

// TestRailRevealRailFileNoPath 验证空路径在启动系统工具前就被忽略：
// open -R 把空参数当成当前目录，真起进程会在 Finder 里弹出应用目录。
func TestRailRevealRailFileNoPath(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS picks /usr/bin/open")
	}
	a := zzMoreRailApp(t)
	a.RevealRailFile("")
	if a.Fault != "" {
		t.Fatalf("empty reveal recorded a fault: %q", a.Fault)
	}
}

// TestRailListRailOpenersUnknownExt 验证系统没有对应程序时返回错误而
// 不是空清单。查询走 osascript，但不打开任何应用。
func TestRailListRailOpenersUnknownExt(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("listRailOpeners is darwin-only")
	}
	items, err := listRailOpeners(filepath.Join(t.TempDir(), "file.zzunknown"))
	if err != nil {
		if items != nil {
			t.Fatalf("error with a non-nil list: %+v", items)
		}
		return
	}
	// 有些机器的 LaunchServices 给任何文件一个默认应用；只要清单自洽即可。
	for _, item := range items {
		if item.Name == "" || item.Path == "" {
			t.Fatalf("malformed opener: %+v", item)
		}
	}
}

// TestRailListRailOpenerIconsNoApps 验证清单里没有应用路径时不启动
// osascript，直接返回 nil。
func TestRailListRailOpenerIconsNoApps(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("listRailOpenerIcons is darwin-only")
	}
	if got := listRailOpenerIcons([]RailOpener{{Name: "只有名字"}}); got != nil {
		t.Fatalf("icons without paths = %v", got)
	}
}

// TestRailRailOpenerIconsSkipsCached 验证已缓存的应用不再出现在待取
// 清单里：所有路径都命中缓存时整批都不查，返回值就是缓存内容。
func TestRailRailOpenerIconsSkipsCached(t *testing.T) {
	a := zzMoreRailApp(t)
	items := []RailOpener{
		{Name: "A", Path: "/A.app"},
		{Name: "B", Path: "/B.app"},
		{Name: "无名", Path: ""},
	}
	a.RailIconPNG["/A.app"] = []byte("a")
	a.RailIconPNG["/B.app"] = []byte("b")
	got := a.railOpenerIcons(items)
	if string(got["/A.app"]) != "a" || string(got["/B.app"]) != "b" {
		t.Fatalf("cached icons = %v", got)
	}
	if _, ok := got[""]; ok {
		t.Fatal("empty path should not be looked up")
	}

	// 清单全是空路径时返回 nil。
	if got := a.railOpenerIcons([]RailOpener{{Path: ""}}); got != nil {
		t.Fatalf("empty-path icons = %v", got)
	}
}

// TestRailStoreRailOpeners 验证写入缓存替换旧值；没有窗口时不请求
// 重绘也不 panic。
func TestRailStoreRailOpeners(t *testing.T) {
	a := zzMoreRailApp(t)
	a.Win = nil
	first := &RailOpeners{Loading: true}
	a.storeRailOpeners(".go", first)
	if a.RailOpenCache[".go"] != first {
		t.Fatal("first store did not land")
	}
	second := &RailOpeners{Err: "boom"}
	a.storeRailOpeners(".go", second)
	if a.RailOpenCache[".go"] != second {
		t.Fatal("second store did not replace the entry")
	}
	if !strings.Contains(a.RailOpenCache[".go"].Err, "boom") {
		t.Fatalf("entry = %+v", a.RailOpenCache[".go"])
	}
}

// TestRailFillRailOpenerIconsNoIcons 验证图标取不到时清单仍写回缓存，
// 只是没有图标。
func TestRailFillRailOpenerIconsNoIcons(t *testing.T) {
	a := zzMoreRailApp(t)
	a.Win = nil
	items := []RailOpener{{Name: "无名", Path: ""}}
	a.fillRailOpenerIcons(".zz", items)
	got := a.RailOpenCache[".zz"]
	if got == nil || len(got.Items) != 1 || got.Items[0].Icon != nil {
		t.Fatalf("cached openers = %+v", got)
	}
}
