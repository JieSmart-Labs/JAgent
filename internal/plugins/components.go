package plugins

import (
	"os"
	"path/filepath"
	"strings"

	"jagent/internal/config"
	"jagent/internal/logx"
)

// Skills 返回插件带来的技能目录，按插件名字排序。目录不存在时由技能加载
// 器自行跳过。
func Skills(list []Plugin) []string {
	var dirs []string
	for _, p := range list {
		if p.State != StateOK || p.Manifest.Skills == "" {
			continue
		}
		dirs = append(dirs, filepath.Join(p.Dir, p.Manifest.Skills))
	}
	return dirs
}

// Agents 返回插件带来的子代理目录，按插件名字排序。
func Agents(list []Plugin) []string {
	var dirs []string
	for _, p := range list {
		if p.State != StateOK || p.Manifest.Agents == "" {
			continue
		}
		dirs = append(dirs, filepath.Join(p.Dir, p.Manifest.Agents))
	}
	return dirs
}

// MCPMerge 描述合并插件 MCP 服务器后的结果。
type MCPMerge struct {
	// Servers 是配置里的服务器在前、插件带来的在后。
	Servers []config.MCPServer
	// Diagnostics 记录被跳过的同名服务器：配置胜出，插件带来的不生效。
	Diagnostics []Diagnostic
}

// MergeMCP 把插件声明的 MCP 服务器并入配置列表。同名时配置胜出，插件带来
// 的那条被跳过并记一条诊断。合并只在内存里发生，不写回配置文件。
func MergeMCP(configured []config.MCPServer, list []Plugin) MCPMerge {
	out := make([]config.MCPServer, len(configured))
	copy(out, configured)
	taken := make(map[string]bool, len(configured))
	for _, srv := range configured {
		taken[srv.Name] = true
	}
	merge := MCPMerge{Servers: out}
	for _, p := range list {
		if p.State != StateOK {
			continue
		}
		for _, name := range sortedServerNames(p.Manifest.MCPServers) {
			if taken[name] {
				merge.Diagnostics = append(merge.Diagnostics, Diagnostic{
					Field:   "mcpServers." + name,
					Problem: "与已有服务器同名，插件提供的被跳过",
				})
				logx.Warnf("plugin", "mcp server %s from plugin %s skipped: duplicate name", name, p.Name)
				continue
			}
			taken[name] = true
			merge.Servers = append(merge.Servers, p.Manifest.MCPServers[name])
		}
	}
	return merge
}

// PluginMCPServerNames 返回插件带来的服务器名，供设置页标注来源。
func PluginMCPServerNames(list []Plugin) map[string]string {
	out := make(map[string]string)
	for _, p := range list {
		if p.State != StateOK {
			continue
		}
		for name := range p.Manifest.MCPServers {
			if _, exists := out[name]; !exists {
				out[name] = p.Name
			}
		}
	}
	return out
}

// NameForPath 返回包含 path 的插件名。技能与子代理的路径落在插件目录内时，
// 用它标注来源。
func NameForPath(list []Plugin, path string) (string, bool) {
	if path == "" {
		return "", false
	}
	clean := filepath.Clean(path)
	for _, p := range list {
		if p.State != StateOK {
			continue
		}
		if insideDir(p.Dir, clean) {
			return p.Name, true
		}
	}
	return "", false
}

// ComponentCount 统计一个插件带来的声明式组件数量：技能目录、子代理目录与
// MCP 服务器各计一项，用于 /plugins 与设置页的一行摘要。
func ComponentCount(p Plugin) (skills, agents, servers int) {
	if p.State != StateOK {
		return 0, 0, 0
	}
	if p.Manifest.Skills != "" {
		skills = countFiles(filepath.Join(p.Dir, p.Manifest.Skills), true)
	}
	if p.Manifest.Agents != "" {
		agents = countFiles(filepath.Join(p.Dir, p.Manifest.Agents), false)
	}
	return skills, agents, len(p.Manifest.MCPServers)
}

// countFiles 数目录下的技能子目录或 md 文件；目录不存在返回 0。技能目录
// 用 Stat 判定，让软链接进来的技能也算数。
func countFiles(dir string, dirs bool) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		name := entry.Name()
		if len(name) > 0 && name[0] == '.' {
			continue
		}
		if dirs {
			if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.IsDir() {
				count++
			}
			continue
		}
		if !entry.IsDir() && strings.EqualFold(filepath.Ext(name), ".md") {
			count++
		}
	}
	return count
}
