package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 落地页项目胶囊后面的分支名来自 git。读法是直接解析 .git，而不是执行 git
// 命令：它会被视图反复问到，起子进程太重，而分支名就写在 HEAD 里。
//
// HEAD 有两种形态：
//   - "ref: refs/heads/<name>"，普通分支，取 <name>；
//   - 40 位提交号，分离头指针，写成 "detached@<短号>"。
//
// 工作区可能是仓库的子目录，因此逐级向上找 .git；.git 也可能是文件
// （worktree、submodule），内容形如 "gitdir: <path>"，路径相对工作区。

// gitBranchEntry 是一条工作区路径的分支名缓存。找仓库要沿路径逐级 stat，
// 是这组读盘里最贵的一步，所以仓库位置与分支名一起缓存；每帧只 stat 一次
// HEAD 核对修改时间，切分支后立刻能看到新名字。rootMod 让「这里不是仓库」
// 这个结论也能失效：在工作区里 git init 会改动工作区目录本身。
type gitBranchEntry struct {
	repo    string // 找到的 git 目录；为空表示这里不是仓库
	branch  string
	headMod time.Time
	rootMod time.Time
}

// BranchName 返回工作区所在仓库的当前分支名；不在仓库里或读不到时为空。
// 分离头指针时返回 "detached@<短号>"。
func (a *App) BranchName() string {
	root := a.WorkspaceRoot
	if root == "" {
		return ""
	}
	entry, cached := a.gitBranchCache[root]
	rootMod := dirModTime(root)
	if !cached || (entry.repo == "" && !rootMod.Equal(entry.rootMod)) {
		entry = resolveGitDir(root)
		entry.rootMod = rootMod
	}
	stale := false
	if entry.repo != "" {
		// HEAD 被改写（切分支、客户端改引用）时修改时间会变，这一帧就重读。
		if info, err := os.Stat(filepath.Join(entry.repo, "HEAD")); err != nil {
			// 仓库被删掉或 .git 被换成别的东西：丢掉这条缓存，下一帧重新找。
			stale = true
		} else if !info.ModTime().Equal(entry.headMod) {
			entry.headMod = info.ModTime()
			entry.branch = readHead(entry.repo)
		}
	}
	if a.gitBranchCache == nil {
		a.gitBranchCache = map[string]gitBranchEntry{}
	}
	if stale {
		delete(a.gitBranchCache, root)
	} else {
		a.gitBranchCache[root] = entry
	}
	return entry.branch
}

// dirModTime 返回目录的修改时间；读不到时为零值，缓存下一帧就会重建。
func dirModTime(dir string) time.Time {
	info, err := os.Stat(dir)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// resolveGitDir 沿工作区逐级向上找 git 目录并读出当前分支，结果连同 HEAD 的
// 修改时间一起返回。
func resolveGitDir(root string) gitBranchEntry {
	repo, err := findGitDir(root)
	if err != nil {
		// 不是仓库也是一个有效结论，缓存下来免得每帧沿整条路径 stat。
		return gitBranchEntry{}
	}
	entry := gitBranchEntry{repo: repo}
	if info, err := os.Stat(filepath.Join(repo, "HEAD")); err == nil {
		entry.headMod = info.ModTime()
	}
	entry.branch = readHead(repo)
	return entry
}

// findGitDir 返回包含 HEAD 的 git 目录绝对路径。.git 是文件时按其中记录的
// gitdir 走，相对路径以工作区为基准。
func findGitDir(root string) (string, error) {
	dir := filepath.Clean(root)
	for {
		git := filepath.Join(dir, ".git")
		info, err := os.Stat(git)
		if err == nil {
			if info.IsDir() {
				return git, nil
			}
			data, err := os.ReadFile(git)
			if err != nil {
				return "", err
			}
			target := strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:"))
			if target == "" {
				return "", errors.New("gitdir 为空")
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(dir, target)
			}
			return filepath.Clean(target), nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("不在 git 仓库里")
		}
		dir = parent
	}
}

// readHead 读 git 目录里的 HEAD 并返回分支名。
func readHead(repo string) string {
	data, err := os.ReadFile(filepath.Join(repo, "HEAD"))
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(data))
	if ref, ok := strings.CutPrefix(text, "ref:"); ok {
		// 普通分支是 refs/heads/<name>；其它引用（标签、远端）只留末段。
		name := strings.TrimPrefix(strings.TrimSpace(ref), "refs/heads/")
		return strings.TrimPrefix(name, "refs/")
	}
	if len(text) >= 7 {
		return "detached@" + text[:7]
	}
	return ""
}
