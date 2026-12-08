package main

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
func (a *app) startExplorerWatch() {
	a.stopExplorerWatch()
	if a.win == nil || a.workspaceRoot == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.explorerWatchCancel = cancel
	root := a.workspaceRoot
	go func() {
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
			logx.Warnf("explorer", "watch %s: %v", logx.SafePath(root), err)
			return
		}
		defer watch.Close()
		for {
			events, err := watch.Next(ctx)
			if err != nil {
				if ctx.Err() == nil {
					logx.Warnf("explorer", "watch %s stopped: %v", logx.SafePath(root), err)
				}
				return
			}
			a.win.Update(func() { a.applyExplorerHints(root, events) })
		}
	}()
}

// stopExplorerWatch 结束监听；切换工作区与退出时调用。
func (a *app) stopExplorerWatch() {
	if a.explorerWatchCancel == nil {
		return
	}
	a.explorerWatchCancel()
	a.explorerWatchCancel = nil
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
// "."，此时全部作废。展开状态与滚动位置保持不动。
func (a *app) applyExplorerHints(root string, events []mygo.FileEvent) {
	for _, ev := range events {
		if ev.Op != mygo.FileHint {
			continue
		}
		if ev.Path == "." {
			a.explorerDirs = map[string]explorerListing{}
			return
		}
		dir := filepath.Join(root, filepath.FromSlash(ev.Path))
		delete(a.explorerDirs, dir)
		delete(a.explorerDirs, filepath.Dir(dir))
	}
}
