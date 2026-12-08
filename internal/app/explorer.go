package app

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"jagent/internal/logx"

	"github.com/egoist/mygo/ui"
)

// ExplorerEntry 是文件夹树中的一行。
type ExplorerEntry struct {
	Name string
	Path string
	Dir  bool
}

// ExplorerListing 是一次目录读取的结果，保留到面板刷新为止，避免树在每一帧
// 都访问磁盘。More 是被数量上限截掉的条目数。
type ExplorerListing struct {
	Entries []ExplorerEntry
	Err     string
	More    int
}

// explorerDirLimit 防止超大文件夹在一帧内生成数千行；其余条目会在一条
// 弱化文字中说明。
const explorerDirLimit = 500

// loadExplorerDir 读取一次目录并保留结果。
func (a *App) LoadExplorerDir(dir string) ExplorerListing {
	if listing, ok := a.ExplorerDirs[dir]; ok {
		return listing
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		logx.Warnf("explorer", "read %s: %v", logx.SafePath(dir), err)
		listing := ExplorerListing{Err: err.Error()}
		a.ExplorerDirs[dir] = listing
		return listing
	}
	out := make([]ExplorerEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, ExplorerEntry{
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
	listing := ExplorerListing{Entries: out, More: more}
	a.ExplorerDirs[dir] = listing
	return listing
}

// resetExplorer 把树切换到当前文件夹，并忘记上一个文件夹中展开的目录。
func (a *App) ResetExplorer() {
	logx.Verbosef("explorer", "reset root=%s", a.WorkspaceRoot)
	a.ExplorerDirs = map[string]ExplorerListing{}
	a.ExplorerExpanded = map[string]bool{}
	a.ExplorerScroll = ui.ScrollState{}
}
