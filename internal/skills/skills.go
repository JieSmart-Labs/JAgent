// Package skills 发现技能与 AGENTS.md：读取项目与用户目录下的 SKILL.md，
// 解析 frontmatter，并加载每轮注入系统提示的说明文件。
package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"jagent/internal/logx"
	"jagent/internal/textutil"
)

const (
	skillBodyLimit       = 64 << 10
	instructionFileLimit = 32 << 10
)

// Skill 是一个被发现出来的技能。
type Skill struct {
	Name        string
	Description string
	Path        string
	Body        string
}

// Instruction 是一份已加载的 AGENTS.md。
type Instruction struct {
	Path string
	Text string
}

// SkillRoots 按发现顺序排列技能目录：工作区优先，然后是 ~/.jagent 与
// ~/.agents。同名时先到先得。
func SkillRoots(workspace, home string) []string {
	var dirs []string
	if workspace != "" {
		dirs = append(dirs, filepath.Join(workspace, ".agents", "skills"))
	}
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".jagent", "skills"),
			filepath.Join(home, ".agents", "skills"),
		)
	}
	return dirs
}

// LoadSkillsFrom 按顺序读取 SKILL.md；同名技能先出现者胜出。
func LoadSkillsFrom(dirs []string) []Skill {
	seen := make(map[string]bool)
	var out []Skill
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if !os.IsNotExist(err) {
				logx.Verbosef("skill", "read dir %s: %v", logx.SafePath(dir), logx.SafeError(err))
			}
			continue
		}
		for _, entry := range entries {
			// 用 Stat 而不是 DirEntry.IsDir，让软链接过来的技能目录
			// （~/.agents/skills 常见）仍被算作目录。
			skillPath := filepath.Join(dir, entry.Name())
			info, err := os.Stat(skillPath)
			if err != nil || !info.IsDir() {
				continue
			}
			path := filepath.Join(skillPath, "SKILL.md")
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			s := ParseSkill(entry.Name(), path, string(data))
			if seen[s.Name] {
				logx.Verbosef("skill", "duplicate skill %s at %s skipped", s.Name, logx.SafePath(path))
				continue
			}
			seen[s.Name] = true
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// InstructionPaths 选出生效的说明文件。同名用户文件按 ~/.jagent、
// ~/.agents 的顺序取第一份。
func InstructionPaths(workspace, home string) []string {
	var paths []string
	if home != "" {
		candidates := []string{
			filepath.Join(home, ".jagent", "AGENTS.md"),
			filepath.Join(home, ".agents", "AGENTS.md"),
		}
		for _, candidate := range candidates {
			if fileExists(candidate) {
				paths = append(paths, candidate)
				break
			}
		}
	}
	if workspace != "" {
		paths = append(paths, filepath.Join(workspace, "AGENTS.md"))
	}
	return paths
}

// LoadInstructionsFrom 读取并截断给定的说明文件。
func LoadInstructionsFrom(paths []string) []Instruction {
	var out []Instruction
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		text := string(data)
		if len(text) > instructionFileLimit {
			logx.Warnf("skill", "instructions %s truncated from %d to %d bytes", logx.SafePath(path), len(text), instructionFileLimit)
			text = textutil.TruncateUTF8(text, instructionFileLimit) + "\n…（已截断）"
		}
		out = append(out, Instruction{Path: path, Text: text})
	}
	return out
}

// ParseSkill 读取 SKILL.md 的 frontmatter 与正文。frontmatter 是技能使用的
// 最小 YAML 子集：key: value，以及 | 与 > 块。
func ParseSkill(defaultName, path, text string) Skill {
	meta, body := SplitFrontmatter(text)
	name := strings.TrimSpace(meta["name"])
	if name == "" {
		name = defaultName
	}
	description := textutil.TruncateRunes(strings.Join(strings.Fields(meta["description"]), " "), 240)
	if description == "" {
		for _, line := range strings.Split(body, "\n") {
			line = strings.TrimSpace(strings.TrimLeft(line, "#"))
			if line != "" {
				description = textutil.TruncateRunes(line, 160)
				break
			}
		}
	}
	if len(body) > skillBodyLimit {
		logx.Warnf("skill", "skill %s body truncated from %d to %d bytes", name, len(body), skillBodyLimit)
		body = textutil.TruncateUTF8(body, skillBodyLimit) + "\n…（技能内容过长，已截断）"
	}
	return Skill{Name: name, Description: description, Path: path, Body: strings.TrimSpace(body)}
}

// SplitFrontmatter 分离开头的 --- 块与正文，并解析简单的 key: value 对。
func SplitFrontmatter(text string) (map[string]string, string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return nil, text
	}
	rest := text[len("---\n"):]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return nil, text
	}
	header := rest[:end]
	body := rest[end+len("\n---"):]
	body = strings.TrimPrefix(body, "\n")
	meta := map[string]string{}
	lines := strings.Split(header, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		switch value {
		case "|", "|-", "|+", ">", ">-", ">+":
			folded := value[0] == '>'
			var block []string
			for i+1 < len(lines) {
				next := lines[i+1]
				if strings.TrimSpace(next) != "" && !strings.HasPrefix(next, " ") && !strings.HasPrefix(next, "\t") {
					break
				}
				i++
				block = append(block, strings.TrimSpace(next))
			}
			if folded {
				meta[key] = strings.TrimSpace(strings.Join(block, " "))
			} else {
				meta[key] = strings.TrimRight(strings.Join(block, "\n"), "\n")
			}
		default:
			meta[key] = strings.Trim(value, `"'`)
		}
	}
	return meta, body
}

// Tool 返回一个技能的完整说明，第二个返回值报告是否找到；找不到时文本是
// 给模型看的可用技能提示。
func Tool(list []Skill, name string) (string, bool) {
	name = strings.TrimSpace(name)
	var found Skill
	ok := false
	for _, s := range list {
		if strings.EqualFold(s.Name, name) {
			found, ok = s, true
			break
		}
	}
	if !ok {
		names := make([]string, 0, len(list))
		for _, s := range list {
			names = append(names, s.Name)
		}
		if len(names) == 0 {
			return "没有可用的技能。", false
		}
		return fmt.Sprintf("没有技能 %q。可用技能：%s", name, strings.Join(names, "、")), false
	}
	return fmt.Sprintf("# 技能：%s\n\n%s", found.Name, found.Body), true
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
