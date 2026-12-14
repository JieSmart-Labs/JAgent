package app

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"jagent/internal/execenv"
	"jagent/internal/logx"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// RailOpener 是系统里能打开当前文件的一个应用。Path 为空表示交给系统的
// 默认处理（应用选择框取消时的兜底），Name 是界面上显示的名字，Icon 是
// 应用图标的 64 像素 PNG，第二拍查询拿到前为空。
type RailOpener struct {
	Name    string
	Path    string
	Default bool
	Icon    []byte
}

// RailOpeners 是一个文件可用的打开方式。查询在后台进行，查到之前 Loading
// 为真；平台给不出清单时 Items 为空，界面只剩「其他方式打开」。
type RailOpeners struct {
	Items   []RailOpener
	Loading bool
	Err     string
}

// RailOpenersFor 返回某个扩展名的打开方式，必要时在后台开始查询。结果按
// 扩展名缓存：同一个扩展名的默认应用通常相同，不必为每个文件重跑一次系统
// 查询。缓存读写都在互斥锁里，后台查询完成后再请求一帧重绘。
//
// 查询分两拍：先给出应用清单，菜单立刻可用；再取应用图标，拿到后替换缓存
// 里那份并再请求一帧。图标按应用路径缓存，同一种扩展名之外的应用不必重取。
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
		// panic 时缓存里仍是 Loading，菜单会一直转圈；换成错误项让它可读。
		defer func() {
			if r := recover(); r != nil {
				a.reportFault("rail", "查询打开方式", r)
				a.storeRailOpeners(key, &RailOpeners{Err: "内部错误，查询打开方式失败"})
			}
		}()
		items, err := listRailOpeners(path)
		a.storeRailOpeners(key, &RailOpeners{Items: items})
		if err != nil {
			logx.Warnf("rail", "list openers for %s: %v", logx.SafePath(path), logx.SafeError(err))
			a.storeRailOpeners(key, &RailOpeners{Err: err.Error()})
			return
		}
		if len(items) == 0 {
			return
		}
		a.fillRailOpenerIcons(key, items)
	}()
	return loading
}

// fillRailOpenerIcons 给清单补上图标并把结果写回缓存。图标取不到就保持
// 无图标，文字菜单照样能用。
func (a *App) fillRailOpenerIcons(key string, items []RailOpener) {
	if icons := a.railOpenerIcons(items); icons != nil {
		for i := range items {
			items[i].Icon = icons[items[i].Path]
		}
	}
	a.storeRailOpeners(key, &RailOpeners{Items: items})
}

// railOpenerIcons 返回每个应用图标的 PNG，按应用路径返回。先查缓存：同一
// 个应用能打开好几种扩展名，图标只该取一次。缺的那些一次 osascript 批量
// 取回，再写进缓存。整批都取不到时返回 nil。
func (a *App) railOpenerIcons(items []RailOpener) map[string][]byte {
	out := make(map[string][]byte, len(items))
	var missing []RailOpener
	a.railOpenMu.Lock()
	for _, item := range items {
		if item.Path == "" {
			continue
		}
		if png, ok := a.RailIconPNG[item.Path]; ok {
			out[item.Path] = png
			continue
		}
		missing = append(missing, item)
	}
	a.railOpenMu.Unlock()
	if len(missing) > 0 {
		if fetched := listRailOpenerIcons(missing); fetched != nil {
			a.railOpenMu.Lock()
			for path, png := range fetched {
				a.RailIconPNG[path] = png
				out[path] = png
			}
			a.railOpenMu.Unlock()
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// storeRailOpeners 换掉缓存里的一份结果并请求重绘。视图每帧重新取，所以
// 替换指针不会让某一帧读到半份数据。
func (a *App) storeRailOpeners(key string, result *RailOpeners) {
	a.railOpenMu.Lock()
	a.RailOpenCache[key] = result
	a.railOpenMu.Unlock()
	if a.Win != nil {
		a.Win.Update(func() {})
	}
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
		logx.Warnf("rail", "open %s with %q: %v", logx.SafePath(path), appPath, logx.SafeError(err))
		return
	}
	logx.Noticef("rail", "open %s app=%q", logx.SafePath(path), appPath)
	go func() { _ = cmd.Wait() }()
}

// OpenRailFileWithOther 让用户自己挑一个程序打开文件：macOS 弹系统的
// NSOpenPanel（与 Finder 右键「打开方式 → 其他…」同一个控件），Windows 弹
// 系统的「打开方式」，Linux 没有统一入口，退回默认程序。用户取消选择不算
// 错误，只记日志。
//
// macOS 的选择框由独立的 osascript 子进程弹出，但它要等用户点完才返回；
// 在视图线程上同步等会冻住整个界面，所以放到后台协程里等，选中的结果再经
// onMain 回到主线程去打开文件。
func (a *App) OpenRailFileWithOther(path string) {
	switch {
	case runtime.GOOS == "darwin" && pathExists("/usr/bin/osascript"):
		go func() {
			defer a.Guard("rail", "选择打开方式")()
			cmd := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", pickRailApplicationScript)
			out, err := cmd.Output()
			if err != nil {
				// 用户按取消时脚本以非零退出，不算失败，直接返回。
				logx.Verbosef("rail", "open as %s cancelled: %v", logx.SafePath(path), logx.SafeError(err))
				return
			}
			app := strings.TrimSpace(string(out))
			if app == "" {
				return
			}
			a.onMain(func() { a.OpenRailFileWith(path, app) })
		}()
	case execenv.IsWindows():
		cmd := exec.Command("rundll32.exe", "shell32.dll,OpenAs_RunDLL", path)
		if err := cmd.Start(); err != nil {
			logx.Warnf("rail", "open as %s: %v", logx.SafePath(path), logx.SafeError(err))
			return
		}
		logx.Noticef("rail", "open as %s", logx.SafePath(path))
		go func() { _ = cmd.Wait() }()
	default:
		a.OpenRailFileWith(path, "")
	}
}

// RailOpenerIcon 返回某个应用图标的解码结果，供按钮与菜单每帧直接挂上。
// 解码按应用路径缓存：菜单每帧重建，同一个图标不该每帧解一次 PNG，菜单图标
// 也不该每帧重做。data 是查询带回的 PNG，还没到或解码失败时返回零值。
// 只在视图线程调用。
func (a *App) RailOpenerIcon(appPath string, data []byte) RailOpenerIconImage {
	if img, ok := a.RailIconCache[appPath]; ok {
		return img
	}
	if len(data) == 0 {
		return RailOpenerIconImage{}
	}
	var img RailOpenerIconImage
	img.Picture, img.Err = ui.DecodeImage(data)
	if img.Err == nil {
		img.Menu, img.Err = mygo.NewMenuIcon(data, false)
	}
	// 解码失败也记一份零值，免得每帧对同一张坏图重试。
	a.RailIconCache[appPath] = img
	if img.Err != nil {
		logx.Warnf("rail", "decode opener icon %s: %v", logx.SafePath(appPath), img.Err)
	}
	return img
}

// RailOpenerIconImage 是一个应用图标在界面上的两种形态：按钮里画的位图，
// 与菜单项要的菜单图标。Err 记解码失败的原因，界面按没有图标处理。
type RailOpenerIconImage struct {
	Picture ui.ImageSource
	Menu    *mygo.MenuIcon
	Err     error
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
