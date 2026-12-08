package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// A skill is a folder with a SKILL.md: a name, a one-line description, and
// instructions the model loads when the task matches. The app reads the
// project's .agents/skills, then the user's ~/.jagent and ~/.agents skill
// folders; the project's copy wins a name clash and ~/.jagent beats
// ~/.agents.
//
// AGENTS.md is the standing instruction file: the user's ~/.jagent/AGENTS.md
// (or ~/.agents/AGENTS.md) and the workspace's AGENTS.md ride in the system
// prompt of every turn.

const (
	skillBodyLimit       = 64 << 10
	instructionFileLimit = 32 << 10
)

// skill is one discovered skill.
type skill struct {
	Name        string
	Description string
	Path        string
	Body        string
}

// instructionFile is one AGENTS.md that was loaded.
type instructionFile struct {
	Path string
	Text string
}

// skillDirs is the discovery order: project folders first, then the user's
// ~/.jagent and ~/.agents, so the app's own folder wins a clash.
func (a *app) skillDirs() []string {
	return skillRoots(a.workspaceRoot, a.homeDir)
}

// skillRoots orders the skill folders: workspace, then ~/.jagent, then
// ~/.agents. The first copy of a name wins.
func skillRoots(workspace, home string) []string {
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

// loadSkills scans the skill folders. A missing folder is normal.
func (a *app) loadSkills() {
	a.skills = loadSkillsFrom(a.skillDirs())
	log.Printf("skill: loaded %d skills from %d folders", len(a.skills), len(a.skillDirs()))
}

// loadSkillsFrom reads SKILL.md files in order; the first copy of a name
// wins, so earlier roots take precedence.
func loadSkillsFrom(dirs []string) []skill {
	seen := make(map[string]bool)
	var out []skill
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			// Stat rather than DirEntry.IsDir so a skill folder linked
			// with a symlink, as ~/.agents/skills often does, still counts.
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
			s := parseSkill(entry.Name(), path, string(data))
			if seen[s.Name] {
				continue
			}
			seen[s.Name] = true
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// loadInstructions reads the AGENTS.md files that apply to the workspace.
// The user's ~/.jagent/AGENTS.md wins over ~/.agents/AGENTS.md; the
// workspace's own file is always included.
func (a *app) loadInstructions() {
	a.instructions = loadInstructionsFrom(instructionPaths(a.workspaceRoot, a.homeDir))
	log.Printf("skill: loaded %d instruction files", len(a.instructions))
}

// instructionPaths picks the standing instruction files. Same-named user
// files resolve in order: ~/.jagent, then ~/.agents.
func instructionPaths(workspace, home string) []string {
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

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// loadInstructionsFrom reads and truncates the given files.
func loadInstructionsFrom(paths []string) []instructionFile {
	var out []instructionFile
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		text := string(data)
		if len(text) > instructionFileLimit {
			text = truncateUTF8(text, instructionFileLimit) + "\n…（已截断）"
		}
		out = append(out, instructionFile{Path: path, Text: text})
	}
	return out
}

// parseSkill reads a SKILL.md's frontmatter and body. The frontmatter is the
// small YAML subset skills use: name, description, and folded blocks.
func parseSkill(defaultName, path, text string) skill {
	meta, body := splitFrontmatter(text)
	name := strings.TrimSpace(meta["name"])
	if name == "" {
		name = defaultName
	}
	description := strings.TrimSpace(meta["description"])
	if description == "" {
		for _, line := range strings.Split(body, "\n") {
			line = strings.TrimSpace(strings.TrimLeft(line, "#"))
			if line != "" {
				description = truncateRunes(line, 160)
				break
			}
		}
	}
	if len(body) > skillBodyLimit {
		body = truncateUTF8(body, skillBodyLimit) + "\n…（技能内容过长，已截断）"
	}
	return skill{Name: name, Description: description, Path: path, Body: strings.TrimSpace(body)}
}

// splitFrontmatter separates the leading --- block from the body and parses
// its simple key: value pairs.
func splitFrontmatter(text string) (map[string]string, string) {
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

// skillByName finds a skill case-insensitively.
func (a *app) skillByName(name string) (skill, bool) {
	name = strings.TrimSpace(name)
	for _, s := range a.skills {
		if strings.EqualFold(s.Name, name) {
			return s, true
		}
	}
	return skill{}, false
}

// skillTool loads one skill's full instructions for the model, from the
// turn's snapshot.
func (a *app) skillTool(call *toolCall, skills []skill) toolResult {
	var args struct {
		Name string `json:"name"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return toolResult{Text: err.Error(), IsError: true}
	}
	var found skill
	ok := false
	for _, s := range skills {
		if strings.EqualFold(s.Name, args.Name) {
			found, ok = s, true
			break
		}
	}
	if !ok {
		names := make([]string, 0, len(skills))
		for _, s := range skills {
			names = append(names, s.Name)
		}
		if len(names) == 0 {
			return toolResult{Text: "没有可用的技能。", IsError: true}
		}
		return toolResult{Text: fmt.Sprintf("没有技能 %q。可用技能：%s", args.Name, strings.Join(names, "、")), IsError: true}
	}
	return toolResult{Text: fmt.Sprintf("# 技能：%s\n\n%s", found.Name, found.Body)}
}

// namedSkillsFromDoc returns the skills the user explicitly named with $
// from the tagged runs, with a plain-text fallback for text typed by hand.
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

// resolveSkills returns the full skills behind the names, in order.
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

// skillsView is the sidebar's 技能 page: what was discovered, and whether
// AGENTS.md was found. Clicking a skill puts it in the composer.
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
					ui.Box(c).FillWidth().Padding(16, 14).Radius(12).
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

// skillRow is one skill in the page.
func (a *app) skillRow(c *ui.Context, s skill) {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Padding(10, 12).Gap(10).Radius(12).AlignItems(ui.Start).
		Cursor(ui.CursorPointer).Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18))
	if row.Hovered() {
		row.Background(t.SurfaceHover.Alpha(0.45))
	}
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

// truncateUTF8 keeps a prefix at a rune boundary.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
