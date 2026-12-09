package app

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"jagent/internal/execenv"
	"jagent/internal/logx"
)

// RailOpener 是系统里能打开当前文件的一个应用。Path 为空表示交给系统的
// 默认处理，Name 是界面上显示的名字。
type RailOpener struct {
	Name    string
	Path    string
	Default bool
}

// RailOpeners 是一个文件可用的打开方式。查询在后台进行，查到之前 Loading
// 为真；平台给不出清单时 Items 为空，界面退回只显示「默认程序」。
type RailOpeners struct {
	Items   []RailOpener
	Loading bool
	Err     string
}

// RailOpenersFor 返回某个扩展名的打开方式，必要时在后台开始查询。结果按
// 扩展名缓存：同一个扩展名的默认应用通常相同，不必为每个文件重跑一次系统
// 查询。缓存读写都在互斥锁里，后台查询完成后再请求一帧重绘。
func (a *App) RailOpenersFor(path string) *RailOpeners {
	key := strings.ToLower(filepath.Ext(path))
	a.railOpenMu.Lock()
	if got, ok := a.RailOpenCache[key]; ok {
		a.railOpenMu.Unlock()
		return got
	}
	loading := &RailOpeners{Loading: true}
	a.RailOpenCache[key] = loading
	a.railOpenMu.Unlock()

	go func() {
		items, err := listRailOpeners(path)
		result := &RailOpeners{Items: items}
		if err != nil {
			result.Err = err.Error()
			logx.Warnf("rail", "list openers for %s: %v", logx.SafePath(path), err)
		}
		a.railOpenMu.Lock()
		a.RailOpenCache[key] = result
		a.railOpenMu.Unlock()
		// 只请求重绘，不改别的状态。
		if a.Win != nil {
			a.Win.Update(func() {})
		}
	}()
	return loading
}

// OpenRailFileWith 用指定应用打开文件；appPath 为空时交给系统默认程序。
// 打开失败只记日志：目标机器没有对应程序是真实可能的。
func (a *App) OpenRailFileWith(path, appPath string) {
	var cmd *exec.Cmd
	switch {
	case execenv.IsWindows():
		if appPath == "" {
			cmd = exec.Command("cmd", "/c", "start", "", path)
		} else {
			cmd = exec.Command(appPath, path)
		}
	case runtime.GOOS == "darwin" && pathExists("/usr/bin/open"):
		if appPath == "" {
			cmd = exec.Command("/usr/bin/open", path)
		} else {
			cmd = exec.Command("/usr/bin/open", "-a", appPath, path)
		}
	case pathExists("/usr/bin/xdg-open"):
		cmd = exec.Command("/usr/bin/xdg-open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		logx.Warnf("rail", "open %s with %q: %v", logx.SafePath(path), appPath, err)
		return
	}
	logx.Noticef("rail", "open %s app=%q", logx.SafePath(path), appPath)
	go func() { _ = cmd.Wait() }()
}

// RailBreadcrumb 把文件拆成从工作区根开始的路径段，最后一段是文件名。文件
// 在工作区外时从卷或路径开头拆，界面同样能读出位置。
func (a *App) RailBreadcrumb(path string) []string {
	root := a.WorkspaceRoot
	if root != "" {
		if rel, err := filepath.Rel(root, path); err == nil && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			parts := []string{filepath.Base(root)}
			if dir := filepath.Dir(rel); dir != "." {
				parts = append(parts, strings.Split(filepath.ToSlash(dir), "/")...)
			}
			return append(parts, filepath.Base(path))
		}
	}
	vol := filepath.VolumeName(path)
	rest := strings.TrimPrefix(path, vol)
	rest = strings.TrimPrefix(rest, string(filepath.Separator))
	parts := strings.Split(filepath.ToSlash(rest), "/")
	if vol != "" {
		parts = append([]string{vol}, parts...)
	}
	return parts
}
