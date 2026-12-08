package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitFrontmatter(t *testing.T) {
	text := "---\nname: demo\ndescription: >-\n  MyGo 框架\n  开发\n---\n# Demo\n\n正文。\n"
	meta, body := SplitFrontmatter(text)
	if meta["name"] != "demo" {
		t.Fatalf("name %q", meta["name"])
	}
	if meta["description"] != "MyGo 框架 开发" {
		t.Fatalf("description %q", meta["description"])
	}
	if !strings.Contains(body, "# Demo") || strings.Contains(body, "name:") {
		t.Fatalf("body %q", body)
	}

	meta, body = SplitFrontmatter("没有 frontmatter\n")
	if meta != nil || body != "没有 frontmatter\n" {
		t.Fatalf("plain: %+v %q", meta, body)
	}

	text = "---\ndescription: |\n  line one\n  line two\n---\nbody"
	meta, _ = SplitFrontmatter(text)
	if meta["description"] != "line one\nline two" {
		t.Fatalf("literal block %q", meta["description"])
	}
}

func TestParseSkillFallbacks(t *testing.T) {
	s := ParseSkill("folder-name", "/x/SKILL.md", "# 标题\n\n第一行说明\n")
	if s.Name != "folder-name" {
		t.Fatalf("name %q", s.Name)
	}
	if s.Description != "标题" {
		t.Fatalf("description %q", s.Description)
	}
	if !strings.Contains(s.Body, "第一行说明") {
		t.Fatalf("body %q", s.Body)
	}
}

func TestSkillRootsOrder(t *testing.T) {
	dirs := SkillRoots("/work", "/home/me")
	want := []string{
		"/work/.agents/skills",
		"/home/me/.jagent/skills",
		"/home/me/.agents/skills",
	}
	if len(dirs) != len(want) {
		t.Fatalf("dirs %+v", dirs)
	}
	for i := range want {
		if dirs[i] != want[i] {
			t.Fatalf("dirs %+v, want %+v", dirs, want)
		}
	}
}

// writeTestSkill puts a SKILL.md under dir/<name>/.
func writeTestSkill(t *testing.T, dir, name, description, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	text := "---\nname: " + name + "\ndescription: " + description + "\n---\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadSkillsPrecedence(t *testing.T) {
	project := t.TempDir()
	jagent := t.TempDir()
	agent := t.TempDir()
	writeTestSkill(t, project, "project-only", "项目技能", "项目正文")
	writeTestSkill(t, jagent, "dup", ".jagent 版本", "jagent 正文")
	writeTestSkill(t, agent, "dup", ".agent 版本", "agent 正文")
	writeTestSkill(t, agent, "agent-only", "user agent 技能", "agent 正文")

	skills := LoadSkillsFrom([]string{project, jagent, agent})
	seen := map[string]Skill{}
	for _, s := range skills {
		seen[s.Name] = s
	}
	if _, ok := seen["project-only"]; !ok {
		t.Fatalf("project skill missing: %+v", skills)
	}
	if got := seen["dup"]; got.Description != ".jagent 版本" || got.Body != "jagent 正文" {
		t.Fatalf("dup resolved to %+v", got)
	}
	if _, ok := seen["agent-only"]; !ok {
		t.Fatalf("agent skill missing: %+v", skills)
	}
}

func TestInstructionPathsPreferJagent(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	jagentDir := filepath.Join(home, ".jagent")
	agentDir := filepath.Join(home, ".agents")
	for _, dir := range []string{jagentDir, agentDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(jagentDir, "AGENTS.md"), []byte("jagent 规则"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "AGENTS.md"), []byte("agent 规则"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "AGENTS.md"), []byte("项目规则"), 0o644); err != nil {
		t.Fatal(err)
	}

	paths := InstructionPaths(workspace, home)
	if len(paths) != 2 || paths[0] != filepath.Join(jagentDir, "AGENTS.md") || paths[1] != filepath.Join(workspace, "AGENTS.md") {
		t.Fatalf("paths %+v", paths)
	}
	files := LoadInstructionsFrom(paths)
	if len(files) != 2 || !strings.Contains(files[0].Text, "jagent 规则") || !strings.Contains(files[1].Text, "项目规则") {
		t.Fatalf("files %+v", files)
	}

	// Without ~/.jagent, ~/.agents stands in.
	if err := os.Remove(filepath.Join(jagentDir, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	paths = InstructionPaths(workspace, home)
	if len(paths) != 2 || paths[0] != filepath.Join(agentDir, "AGENTS.md") {
		t.Fatalf("fallback paths %+v", paths)
	}
}
