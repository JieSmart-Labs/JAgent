// Package agents 发现子代理定义：内置的 explore 与 general，以及项目与
// 用户目录下的 <name>.md。
//
// 结构与 internal/skills 保持一致：同名先到先得，项目目录优先于用户目录，
// frontmatter 复用同一套极简 YAML 解析。本包不依赖 UI。
package agents

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"jagent/internal/logx"
	"jagent/internal/skills"
	"jagent/internal/textutil"
)

// agentBodyLimit 是单个子代理提示正文的上限，与技能的正文上限一致。
const agentBodyLimit = 64 << 10

// 子代理类型。类型决定它能用哪些工具，自定义定义只能落在两者之一。
const (
	TypeExplore = "explore"
	TypeGeneral = "general"
)

// Agent 是一个子代理定义：名字、说明、类型、可选工具白名单，以及追加到
// 系统提示的正文。
type Agent struct {
	Name        string
	Description string
	Type        string
	// Tools 是自定义的工具白名单；为空表示按 Type 取默认集合。
	Tools []string
	// Model 是 "provider/model" 或 "provider:model" 形式的模型覆盖；为空
	// 表示跟随设置里为子代理选定的模型，再为空则跟随当前模型。
	Model string
	// Body 是追加到该子代理系统提示的正文。
	Body string
	// Path 是定义文件的位置；内置定义为空。
	Path string
	// Builtin 标记这是应用自带的定义，界面据此显示「内置」。
	Builtin bool
}

// AgentRoots 按发现顺序排列子代理目录：工作区优先，然后是 ~/.jagent 与
// ~/.agents。同名时先到先得。
func AgentRoots(workspace, home string) []string {
	var dirs []string
	if workspace != "" {
		dirs = append(dirs, filepath.Join(workspace, ".agents", "agents"))
	}
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".jagent", "agents"),
			filepath.Join(home, ".agents", "agents"),
		)
	}
	return dirs
}

// Builtins 返回内置的两个子代理：explore 只读，general 通用。
func Builtins() []Agent {
	return []Agent{
		{
			Name:        TypeExplore,
			Description: "只读调研：搜索代码、读文件、核对实现。适合摸清一个模块怎么工作、找出所有调用点。",
			Type:        TypeExplore,
			Builtin:     true,
		},
		{
			Name:        TypeGeneral,
			Description: "通用执行：除委派外的全部可用工具（含内置、MCP 与插件工具），可以改文件、跑命令。适合独立的实现与修复任务。",
			Type:        TypeGeneral,
			Builtin:     true,
		},
	}
}

// LoadAgentsFrom 按顺序读取目录下的 <name>.md；同名先出现者胜出。内置定义
// 由调用方先放进列表，因此自定义同名定义会覆盖内置实现。
func LoadAgentsFrom(dirs []string) []Agent {
	seen := make(map[string]bool)
	var out []Agent
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if !os.IsNotExist(err) {
				logx.Verbosef("agent", "read dir %s: %v", logx.SafePath(dir), logx.SafeError(err))
			}
			continue
		}
		for _, entry := range entries {
			// 用 Stat 而不是 DirEntry，让软链接过来的定义文件也算数。
			path := filepath.Join(dir, entry.Name())
			info, err := os.Stat(path)
			if err != nil || info.IsDir() {
				continue
			}
			if !strings.EqualFold(filepath.Ext(entry.Name()), ".md") {
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				logx.Verbosef("agent", "read %s: %v", logx.SafePath(path), logx.SafeError(err))
				continue
			}
			defaultName := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
			a := ParseAgent(defaultName, path, string(data))
			if seen[a.Name] {
				logx.Verbosef("agent", "duplicate agent %s at %s skipped", a.Name, logx.SafePath(path))
				continue
			}
			seen[a.Name] = true
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// LoadAgents 返回内置定义加上发现到的自定义定义。自定义同名定义替换内置
// 那一条，因此 explore 与 general 也能被用户改写。
func LoadAgents(dirs []string) []Agent {
	found := LoadAgentsFrom(dirs)
	custom := make(map[string]bool, len(found))
	for i := range found {
		// 禁止自定义定义把内置只读 explore 升级为可修改/执行命令的 general。
		if strings.EqualFold(found[i].Name, TypeExplore) {
			found[i].Type = TypeExplore
			found[i].Tools = nil
		}
		custom[found[i].Name] = true
	}
	out := make([]Agent, 0, len(found)+2)
	for _, builtin := range Builtins() {
		if custom[builtin.Name] {
			continue
		}
		out = append(out, builtin)
	}
	out = append(out, found...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ParseAgent 读取一份定义的 frontmatter 与正文。type 缺失或无法识别时按
// general 处理；tools 用逗号、顿号或空格分隔。
func ParseAgent(defaultName, path, text string) Agent {
	meta, body := skills.SplitFrontmatter(text)
	name := strings.TrimSpace(meta["name"])
	if name == "" {
		name = defaultName
	}
	a := Agent{
		Name:  name,
		Type:  NormalizeType(meta["type"]),
		Model: strings.TrimSpace(meta["model"]),
		Tools: SplitTools(meta["tools"]),
		Path:  path,
		Body:  strings.TrimSpace(body),
	}
	if strings.EqualFold(a.Name, TypeExplore) {
		a.Type = TypeExplore
		a.Tools = nil
	}
	a.Description = textutil.TruncateRunes(strings.Join(strings.Fields(meta["description"]), " "), 240)
	if a.Description == "" {
		a.Description = firstLine(a.Body, 160)
	}
	if len(a.Body) > agentBodyLimit {
		logx.Warnf("agent", "agent %s body truncated from %d to %d bytes", a.Name, len(a.Body), agentBodyLimit)
		a.Body = textutil.TruncateUTF8(a.Body, agentBodyLimit) + "\n…（定义过长，已截断）"
	}
	return a
}

// NormalizeType 把类型写法收成两个已知值，未知时退回 general。
func NormalizeType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TypeExplore, "readonly", "read-only":
		return TypeExplore
	default:
		return TypeGeneral
	}
}

// SplitTools 拆分工具白名单。空串表示不限（按类型取默认集合）。
func SplitTools(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ',', '，', '、', ' ', '\t', '|':
			return true
		}
		return false
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// Find 按名字查找一个定义，大小写不敏感。
func Find(list []Agent, name string) (Agent, bool) {
	name = strings.TrimSpace(name)
	for _, a := range list {
		if strings.EqualFold(a.Name, name) {
			return a, true
		}
	}
	return Agent{}, false
}

// Names 返回全部名字，供提示词与错误信息使用。
func Names(list []Agent) []string {
	out := make([]string, 0, len(list))
	for _, a := range list {
		out = append(out, a.Name)
	}
	return out
}

// firstLine 取正文第一行有内容的文字，作为缺失说明时的兜底。
func firstLine(body string, limit int) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		if line != "" {
			return textutil.TruncateRunes(line, limit)
		}
	}
	return ""
}
