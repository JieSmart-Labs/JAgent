package plugins

import (
	"os"
	"path/filepath"
	"sort"

	"jagent/internal/logx"
)

// Scope 标记插件来自哪个目录层级。同名插件先到先得，工作区版本胜过用户
// 版本，与技能、子代理的规则一致。
type Scope string

const (
	// ScopeWorkspace 是工作区里的 .jagent/plugins。
	ScopeWorkspace Scope = "workspace"
	// ScopeUser 是 ~/.jagent/plugins。
	ScopeUser Scope = "user"
)

// Plugin 是一个被发现出来的插件目录。清单非法时 State 为 StateInvalid，
// Diagnostics 说明原因；组件是否可用只看 State。
type Plugin struct {
	Name        string
	Dir         string
	Scope       Scope
	Manifest    Manifest
	State       State
	Diagnostics []Diagnostic
}

// Roots 按优先级返回插件根目录：工作区在前，用户目录在后。
func Roots(workspace, home string) []string {
	var dirs []string
	if workspace != "" {
		dirs = append(dirs, filepath.Join(workspace, ".jagent", "plugins"))
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".jagent", "plugins"))
	}
	return dirs
}

// rootScope 把根目录映射回它所属的层级，供 Plugin.Scope 使用。
func rootScope(workspace, dir string) Scope {
	if workspace != "" && filepath.Clean(dir) == filepath.Clean(filepath.Join(workspace, ".jagent", "plugins")) {
		return ScopeWorkspace
	}
	return ScopeUser
}

// Discover 扫描给定的插件根目录并解析清单。同名插件先到先得：工作区里
// 已出现的名字会挡住用户目录里的同名插件，被挡掉的写一条调试日志。
// 非目录与隐藏目录跳过；根目录不存在是正常情况。
func Discover(workspace string, roots []string) []Plugin {
	seen := make(map[string]bool)
	var out []Plugin
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			if !os.IsNotExist(err) {
				logx.Verbosef("plugin", "read dir %s: %v", logx.SafePath(root), err)
			}
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if len(name) > 0 && name[0] == '.' {
				continue
			}
			// 用 Stat 而不是 DirEntry.IsDir，让软链接进来的插件目录也算数。
			dir := filepath.Join(root, name)
			info, err := os.Stat(dir)
			if err != nil || !info.IsDir() {
				continue
			}
			if seen[name] {
				logx.Verbosef("plugin", "duplicate plugin %s at %s skipped", name, logx.SafePath(dir))
				continue
			}
			seen[name] = true
			manifest, state, diags := readManifest(name, dir)
			out = append(out, Plugin{
				Name:        name,
				Dir:         dir,
				Scope:       rootScope(workspace, root),
				Manifest:    manifest,
				State:       state,
				Diagnostics: diags,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// OK 返回状态为正常的插件，按名字排序。只有这些插件的组件会被加载。
func OK(list []Plugin) []Plugin {
	out := make([]Plugin, 0, len(list))
	for _, p := range list {
		if p.State == StateOK {
			out = append(out, p)
		}
	}
	return out
}
