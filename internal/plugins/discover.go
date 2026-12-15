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
	// ScopeBuiltin 是应用自带的内置插件目录，优先级最低（工作区 > 用户 > 内置）。
	ScopeBuiltin Scope = "builtin"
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
	// Disabled 表示用户停用了这个插件。停用是整套不生效：技能、子代理、MCP、
	// 代码进程与 hook 都不加载，但插件仍然出现在列表里，可以重新启用。
	Disabled bool
}

// Usable 报告插件的声明式组件是否可以加载：清单正常且未被停用。所有组件
// 收集函数都走它，停用插件因此在声明式层面整体消失。
func (p Plugin) Usable() bool {
	return p.State == StateOK && !p.Disabled
}

// HasCode 报告插件是否声明了可执行组件（main 与 runtime 同时给出）。只有这类
// 插件需要起子进程；只有声明式组件的插件不走进程层。停用的插件不起进程。
func (p Plugin) HasCode() bool {
	return p.Usable() && p.Manifest.Main != "" && p.Manifest.Runtime != ""
}

// HasExecutable 报告加载这个插件会不会让本机执行外部代码或进程。代码组件与
// 声明的 MCP 服务器都算：MCP 服务器最后由宿主按清单里的 command 起子进程，
// 与插件自己的代码同等风险，因此两者共用同一个信任闸门。
func (p Plugin) HasExecutable() bool {
	if !p.Usable() {
		return false
	}
	return (p.Manifest.Main != "" && p.Manifest.Runtime != "") || len(p.Manifest.MCPServers) > 0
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
func rootScope(workspace, builtinRoot, dir string) Scope {
	clean := filepath.Clean(dir)
	if workspace != "" && clean == filepath.Clean(filepath.Join(workspace, ".jagent", "plugins")) {
		return ScopeWorkspace
	}
	if builtinRoot != "" && clean == filepath.Clean(builtinRoot) {
		return ScopeBuiltin
	}
	return ScopeUser
}

// Discover 扫描给定的插件根目录并解析清单。同名插件先到先得：工作区里
// 已出现的名字会挡住用户目录里的同名插件，被挡掉的写一条调试日志。
// 非目录与隐藏目录跳过；根目录不存在是正常情况。
//
// disabled 是用户停用的插件名集合，nil 表示没有停用任何插件。停用的插件照样
// 进结果并带 Disabled=true：设置页要能列出它、让用户重新启用。它是否会挡住
// 用户目录里的同名插件取决于先到先得：停用的是一个具体插件，不是这个名字。
func Discover(workspace string, roots []string, disabled map[string]bool) []Plugin {
	return DiscoverWithBuiltin(workspace, "", roots, disabled)
}

// DiscoverWithBuiltin 在工作区与用户目录之后追加内置插件目录：工作区与用户
// 目录的同名插件优先胜出，便于二次定制；未覆盖的内置插件默认可用。
func DiscoverWithBuiltin(workspace, builtinRoot string, roots []string, disabled map[string]bool) []Plugin {
	allRoots := make([]string, 0, len(roots)+1)
	allRoots = append(allRoots, roots...)
	if builtinRoot != "" {
		allRoots = append(allRoots, builtinRoot)
	}
	seen := make(map[string]bool)
	var out []Plugin
	for _, root := range allRoots {
		entries, err := os.ReadDir(root)
		if err != nil {
			if !os.IsNotExist(err) {
				logx.Verbosef("plugin", "read dir %s: %v", logx.SafePath(root), logx.SafeError(err))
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
				Scope:       rootScope(workspace, builtinRoot, root),
				Manifest:    manifest,
				State:       state,
				Diagnostics: diags,
				Disabled:    disabled[name],
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// OK 返回状态为正常且未被停用的插件，按名字排序。只有这些插件的组件会被
// 加载；停用插件仍然由 Discover 返回，供设置页展示与重新启用。
func OK(list []Plugin) []Plugin {
	out := make([]Plugin, 0, len(list))
	for _, p := range list {
		if p.Usable() {
			out = append(out, p)
		}
	}
	return out
}
