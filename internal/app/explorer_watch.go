package app

import (
	"context"
	"path"
	"path/filepath"
	"time"

	"jagent/internal/logx"

	"github.com/egoist/mygo"
)

// startExplorerWatch 监听工作区，把变化转成文件树缓存的失效。监听开启
// HintsOnly：系统只报告哪个目录变了，而这正好足够决定下次绘制重读哪些
// 目录。工作区切换或窗口未就绪时不启动。
func (a *App) StartExplorerWatch() {
	a.stopExplorerWatch()
	if a.Win == nil || a.WorkspaceRoot == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.ExplorerWatchCancel = cancel
	root := a.WorkspaceRoot
	go func() {
		defer a.Guard("explorer", "文件树监听")()
		watch, err := mygo.WatchFiles(ctx, root, mygo.FileWatchOptions{
			Recursive: true,
			HintsOnly: true,
			Debounce:  120 * time.Millisecond,
			MaxDelay:  500 * time.Millisecond,
			Ignore:    explorerWatchIgnored,
		})
		if err != nil {
			// 超大目录可能超过监听的条目上限；文件树退化为不自动更新，
			// 但不影响浏览与其它功能。
			logx.Warnf("explorer", "watch %s: %v", logx.SafePath(root), logx.SafeError(err))
			return
		}
		defer watch.Close()
		for {
			events, err := watch.Next(ctx)
			if err != nil {
				if ctx.Err() == nil {
					logx.Warnf("explorer", "watch %s stopped: %v", logx.SafePath(root), logx.SafeError(err))
				}
				return
			}
			// 经 onMain 回到主线程：它带 Guard，窗口不存在时直接执行，
			// 监听协程因此不需要自己判空 Win。
			a.onMain(func() { a.ApplyExplorerHints(root, events) })
		}
	}()
}

// stopExplorerWatch 结束监听；切换工作区与退出时调用。
func (a *App) stopExplorerWatch() {
	if a.ExplorerWatchCancel == nil {
		return
	}
	a.ExplorerWatchCancel()
	a.ExplorerWatchCancel = nil
}

// explorerWatchIgnored 跳过不会被浏览的内部目录：它们的变化不改变树，
// 却可能是最频繁的写入来源。
func explorerWatchIgnored(rel string, isDir bool) bool {
	if !isDir {
		return false
	}
	switch path.Base(rel) {
	case ".git", "node_modules", "PathLogs":
		return true
	}
	return false
}

// applyExplorerHints 让变化目录与它的父目录的缓存作废；新建或删除目录
// 会改变父目录的列表，所以父目录也要重读。系统报告丢失变化时给根目录
// "."，此时全部作废。展开状态与滚动位置保持不动，正在查看的文件若落在
// 变化目录下则重读一次，看到的是磁盘上的新内容。
func (a *App) ApplyExplorerHints(root string, events []mygo.FileEvent) {
	for _, ev := range events {
		if ev.Op != mygo.FileHint {
			continue
		}
		if ev.Path == "." {
			a.ExplorerDirs = map[string]ExplorerListing{}
			a.ReloadRailFiles("")
			return
		}
		dir := filepath.Join(root, filepath.FromSlash(ev.Path))
		delete(a.ExplorerDirs, dir)
		delete(a.ExplorerDirs, filepath.Dir(dir))
		a.ReloadRailFiles(dir)
	}
}

// ReloadRailFiles 重读落在 changed 下或其本身被改动的已打开文件；changed
// 为空表示全部重读。读不了的文件保持原样，只是把原因换成新的，例如文件
// 已被删除。
func (a *App) ReloadRailFiles(changed string) {
	for i := range a.RailTabs {
		file := a.RailTabs[i].File
		if file == nil || file.Path == "" {
			continue
		}
		if changed != "" && file.Path != changed && filepath.Dir(file.Path) != changed {
			continue
		}
		fresh := readRailFile("", file.Path)
		// 内容没变就不重建编辑器，免得滚动位置和选区被频繁的目录事件冲掉。
		sameImage := (fresh.Image != nil) == (file.Image != nil)
		if fresh.Err == "" && file.Err == "" && fresh.Text == file.Text && sameImage {
			continue
		}
		// 保留用户在预览与源码之间的选择。
		if fresh.Editor != nil && file.Editor != nil {
			fresh.Mode = file.Mode
		}
		a.RailTabs[i].File = fresh
	}
}
