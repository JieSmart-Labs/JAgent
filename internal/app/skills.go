package app

import (
	"regexp"
	"strings"

	"jagent/internal/logx"
	"jagent/internal/skills"
)

// 技能与 AGENTS.md 的发现、解析在 internal/skills；这里保留短名与技能页。
type (
	Skill           = skills.Skill
	InstructionFile = skills.Instruction
)

// SkillRoots 返回加载技能的目录顺序。
func SkillRoots(workspace, home string) []string {
	return skills.SkillRoots(workspace, home)
}

// LoadSkillsFrom 从目录加载技能。
func LoadSkillsFrom(dirs []string) []Skill { return skills.LoadSkillsFrom(dirs) }

// InstructionPaths 返回 AGENTS.md 候选路径。
func InstructionPaths(workspace, home string) []string {
	return skills.InstructionPaths(workspace, home)
}

// LoadInstructionsFrom 读取指令文件。
func LoadInstructionsFrom(paths []string) []InstructionFile {
	return skills.LoadInstructionsFrom(paths)
}

// ParseSkill 解析一个 SKILL.md。
func ParseSkill(defaultName, path, text string) Skill {
	return skills.ParseSkill(defaultName, path, text)
}

// SplitFrontmatter 把 SKILL.md 拆成 frontmatter 与正文。
func SplitFrontmatter(text string) (map[string]string, string) {
	return skills.SplitFrontmatter(text)
}

// skillDirs 是发现顺序：先项目目录，再用户的 ~/.jagent 与 ~/.agents，
// 最后是插件带来的技能目录；同名技能由先出现者胜出，插件最弱。
func (a *App) skillDirs() []string {
	dirs := SkillRoots(a.WorkspaceRoot, a.HomeDir)
	return append(dirs, a.pluginSkills()...)
}

// loadSkills 扫描技能目录；目录不存在是正常情况。
func (a *App) LoadSkills() {
	a.Skills = LoadSkillsFrom(a.skillDirs())
	logx.Infof("skill", "loaded %d skills from %d folders", len(a.Skills), len(a.skillDirs()))
}

// loadInstructions 读取适用于工作区的 AGENTS.md。用户的
// ~/.jagent/AGENTS.md 优先于 ~/.agents/AGENTS.md；工作区自己的文件总会
// 被包含。
func (a *App) loadInstructions() {
	a.Instructions = LoadInstructionsFrom(InstructionPaths(a.WorkspaceRoot, a.HomeDir))
	logx.Infof("skill", "loaded %d instruction files", len(a.Instructions))
}

// skillByName 以不区分大小写的方式查找技能。
func (a *App) skillByName(name string) (Skill, bool) {
	name = strings.TrimSpace(name)
	for _, s := range a.Skills {
		if strings.EqualFold(s.Name, name) {
			return s, true
		}
	}
	return Skill{}, false
}

// skillTool 从本轮快照加载一个技能的完整说明。
func (a *App) SkillTool(call *ToolCall, snapshot []Skill) ToolResult {
	var args struct {
		Name string `json:"name"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return ToolResult{Text: err.Error(), IsError: true}
	}
	text, ok := skills.Tool(snapshot, args.Name)
	if !ok {
		return ToolResult{Text: text, IsError: true}
	}
	return ToolResult{Text: text}
}

// namedSkillsFromDoc 返回用户用 $ 明确点名的技能：优先取带标记的文本段，
// 对手工输入的文本再用纯文本匹配兜底。
func (a *App) NamedSkillsFromDoc() []string {
	var names []string
	seen := make(map[string]bool)
	add := func(raw string) {
		name := strings.TrimSpace(strings.TrimLeft(raw, "$¥￥"))
		key := strings.ToLower(name)
		if key == "" || seen[key] {
			return
		}
		sk, ok := a.skillByName(name)
		if !ok {
			return
		}
		seen[key] = true
		names = append(names, sk.Name)
	}
	text := a.Doc.Text()
	for _, run := range text.Runs(0, text.Len()) {
		if run.Attributes.Tag == "Skill" {
			add(run.Text)
		}
	}
	for _, match := range skillMentionRe.FindAllString(text.String(), -1) {
		add(match)
	}
	return names
}

// resolveSkills 按顺序返回名称对应的完整技能。
func (a *App) resolveSkills(names []string) []Skill {
	out := make([]Skill, 0, len(names))
	for _, name := range names {
		if s, ok := a.skillByName(name); ok {
			out = append(out, s)
		}
	}
	return out
}

var skillMentionRe = regexp.MustCompile(`[$¥￥][A-Za-z0-9_.-]+`)
