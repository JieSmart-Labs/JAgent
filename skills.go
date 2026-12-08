package main

import (
	"regexp"
	"strings"

	"jagent/internal/logx"
	"jagent/internal/skills"

	"github.com/egoist/mygo/ui"
)

// 技能与 AGENTS.md 的发现、解析在 internal/skills；这里保留短名与技能页。
type (
	skill           = skills.Skill
	instructionFile = skills.Instruction
)

func skillRoots(workspace, home string) []string {
	return skills.SkillRoots(workspace, home)
}

func loadSkillsFrom(dirs []string) []skill { return skills.LoadSkillsFrom(dirs) }

func instructionPaths(workspace, home string) []string {
	return skills.InstructionPaths(workspace, home)
}

func loadInstructionsFrom(paths []string) []instructionFile {
	return skills.LoadInstructionsFrom(paths)
}

func parseSkill(defaultName, path, text string) skill {
	return skills.ParseSkill(defaultName, path, text)
}

func splitFrontmatter(text string) (map[string]string, string) {
	return skills.SplitFrontmatter(text)
}

// skillDirs 是发现顺序：先项目目录，再用户的 ~/.jagent 与 ~/.agents，
// 同名技能由先出现者胜出。
func (a *app) skillDirs() []string {
	return skillRoots(a.workspaceRoot, a.homeDir)
}

// loadSkills 扫描技能目录；目录不存在是正常情况。
func (a *app) loadSkills() {
	a.skills = loadSkillsFrom(a.skillDirs())
	logx.Infof("skill", "loaded %d skills from %d folders", len(a.skills), len(a.skillDirs()))
}

// loadInstructions 读取适用于工作区的 AGENTS.md。用户的
// ~/.jagent/AGENTS.md 优先于 ~/.agents/AGENTS.md；工作区自己的文件总会
// 被包含。
func (a *app) loadInstructions() {
	a.instructions = loadInstructionsFrom(instructionPaths(a.workspaceRoot, a.homeDir))
	logx.Infof("skill", "loaded %d instruction files", len(a.instructions))
}

// skillByName 以不区分大小写的方式查找技能。
func (a *app) skillByName(name string) (skill, bool) {
	name = strings.TrimSpace(name)
	for _, s := range a.skills {
		if strings.EqualFold(s.Name, name) {
			return s, true
		}
	}
	return skill{}, false
}

// skillTool 从本轮快照加载一个技能的完整说明。
func (a *app) skillTool(call *toolCall, snapshot []skill) toolResult {
	var args struct {
		Name string `json:"name"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return toolResult{Text: err.Error(), IsError: true}
	}
	text, ok := skills.Tool(snapshot, args.Name)
	if !ok {
		return toolResult{Text: text, IsError: true}
	}
	return toolResult{Text: text}
}

// namedSkillsFromDoc 返回用户用 $ 明确点名的技能：优先取带标记的文本段，
// 对手工输入的文本再用纯文本匹配兜底。
func (a *app) namedSkillsFromDoc() []string {
	var names []string
	seen := make(map[string]bool)
	add := func(raw string) {
		name := strings.TrimSpace(strings.TrimLeft(raw, "$¥￥"))
		if name == "" || seen[name] {
			return
		}
		if _, ok := a.skillByName(name); !ok {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	text := a.doc.Text()
	for _, run := range text.Runs(0, text.Len()) {
		if run.Attributes.Tag == "skill" {
			add(run.Text)
		}
	}
	for _, match := range skillMentionRe.FindAllString(text.String(), -1) {
		add(match)
	}
	return names
}

// resolveSkills 按顺序返回名称对应的完整技能。
func (a *app) resolveSkills(names []string) []skill {
	out := make([]skill, 0, len(names))
	for _, name := range names {
		if s, ok := a.skillByName(name); ok {
			out = append(out, s)
		}
	}
	return out
}

var skillMentionRe = regexp.MustCompile(`[$¥￥][A-Za-z0-9_.-]+`)

// skillsView 是侧栏的技能页：展示发现的技能以及是否加载了 AGENTS.md。
// 点击技能会把它放进输入卡。
func (a *app) skillsView(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).FillWidth().Grow(1).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(768).Padding(12, 0).Gap(10).Children(func() {
				ui.Text(c, "技能").FontSize(textSection).FontWeight(600).TextColor(t.Text)
				ui.Text(c, "在输入框里输入 $ 选择技能，模型也可以按描述自己加载。").
					FontSize(textSmall).TextColor(t.TextMuted)
				if len(a.instructions) > 0 {
					for _, file := range a.instructions {
						ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Children(func() {
							appIcon(c, iconFileLines, 13, ui.Hex("#2f9e68"), false)
							ui.Text(c, "已加载 "+a.toolDisplayPath(file.Path)).FontSize(textMeta).
								TextColor(t.TextMuted).SingleLine().Ellipsis("…")
						})
					}
				}
				if len(a.skills) == 0 {
					ui.Box(c).FillWidth().Padding(16, 14).Radius(radiusCard).
						Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.22)).Children(func() {
						ui.Text(c, "没有找到技能。把 <技能名>/SKILL.md 放进项目的 .agents/skills、~/.jagent/skills 或 ~/.agents/skills。").
							FontSize(textSmall).TextColor(t.TextMuted)
					})
					return
				}
				for _, s := range a.skills {
					a.skillRow(c, s)
				}
			})
		})
	})
}

// skillRow 是技能页中的一个技能条目。
func (a *app) skillRow(c *ui.Context, s skill) {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Padding(10, 12).Gap(10).Radius(12).AlignItems(ui.Start).
		Cursor(ui.CursorPointer).Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18))
	row.Background(hoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.45)))
	row.Children(func() {
		appIcon(c, iconSparkles, 15, t.TextMuted, row.Hovered()).MarginTop(1)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, s.Name).FontSize(textSmall).FontWeight(500).TextColor(t.Text)
			ui.Text(c, s.Description).FontSize(textMeta).TextColor(t.TextMuted)
			ui.Text(c, a.toolDisplayPath(s.Path)).FontSize(textMeta).TextColor(t.TextMuted.Alpha(0.8)).SingleLine().Ellipsis("…")
		})
	})
	if row.Clicked() {
		a.section = 0
		a.doc.InsertText("$" + s.Name + " ")
		a.focusComposer = true
	}
}
