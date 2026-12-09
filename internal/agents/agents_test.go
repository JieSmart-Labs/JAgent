package agents

import (
	"os"
	"path/filepath"
	"testing"
)

// writeAgent 在 dir 下写一份定义文件。
func writeAgent(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return path
}

func TestParseAgentReadsFrontmatter(t *testing.T) {
	text := `---
name: reviewer
description: 审查改动
type: explore
tools: grep, glob、read_file
model: local/deepseek
---

先读 diff，再逐条列问题。
`
	a := ParseAgent("fallback", "/tmp/x.md", text)
	if a.Name != "reviewer" {
		t.Fatalf("name = %q", a.Name)
	}
	if a.Description != "审查改动" {
		t.Fatalf("description = %q", a.Description)
	}
	if a.Type != TypeExplore {
		t.Fatalf("type = %q", a.Type)
	}
	if len(a.Tools) != 3 || a.Tools[0] != "grep" || a.Tools[2] != "read_file" {
		t.Fatalf("tools = %q", a.Tools)
	}
	if a.Model != "local/deepseek" {
		t.Fatalf("model = %q", a.Model)
	}
	if a.Body != "先读 diff，再逐条列问题。" {
		t.Fatalf("body = %q", a.Body)
	}
}

func TestParseAgentDefaults(t *testing.T) {
	a := ParseAgent("named", "/tmp/named.md", "第一行说明\n第二行\n")
	if a.Name != "named" {
		t.Fatalf("name = %q", a.Name)
	}
	if a.Type != TypeGeneral {
		t.Fatalf("type = %q, want general", a.Type)
	}
	if a.Description != "第一行说明" {
		t.Fatalf("description = %q", a.Description)
	}
}

func TestNormalizeType(t *testing.T) {
	cases := map[string]string{
		"explore":   TypeExplore,
		"Explore":   TypeExplore,
		"readonly":  TypeExplore,
		"read-only": TypeExplore,
		"general":   TypeGeneral,
		"":          TypeGeneral,
		"whatever":  TypeGeneral,
	}
	for in, want := range cases {
		if got := NormalizeType(in); got != want {
			t.Errorf("NormalizeType(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestLoadAgentsOrderAndOverride 验证工作区定义先于用户目录，且自定义同名
// 定义覆盖内置。
func TestLoadAgentsOrderAndOverride(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "ws")
	home := filepath.Join(root, "home")

	// 工作区与用户目录都定义了 reviewer，工作区那份应当胜出。
	writeAgent(t, filepath.Join(workspace, ".agents", "agents"), "reviewer.md",
		"---\ndescription: 工作区版\ntype: explore\n---\n工作区正文")
	writeAgent(t, filepath.Join(home, ".jagent", "agents"), "reviewer.md",
		"---\ndescription: 用户版\ntype: general\n---\n用户正文")
	// 自定义 explore 覆盖内置。
	writeAgent(t, filepath.Join(workspace, ".agents", "agents"), "explore.md",
		"---\ndescription: 我自己的调研员\n---\n只读")

	got := LoadAgents(AgentRoots(workspace, home))
	reviewer, ok := Find(got, "reviewer")
	if !ok {
		t.Fatalf("reviewer missing in %v", Names(got))
	}
	if reviewer.Description != "工作区版" || reviewer.Type != TypeExplore {
		t.Fatalf("reviewer = %+v", reviewer)
	}
	explore, ok := Find(got, "explore")
	if !ok {
		t.Fatalf("explore missing")
	}
	if explore.Description != "我自己的调研员" || explore.Builtin {
		t.Fatalf("explore not overridden: %+v", explore)
	}
	// general 没有被覆盖，应当仍是内置定义。
	general, ok := Find(got, "general")
	if !ok || !general.Builtin {
		t.Fatalf("general = %+v ok=%v", general, ok)
	}
}

func TestLoadAgentsIgnoresNonMarkdown(t *testing.T) {
	dir := t.TempDir()
	writeAgent(t, dir, "notes.txt", "not an agent")
	writeAgent(t, dir, "real.md", "---\ntype: explore\n---\n正文")
	got := LoadAgentsFrom([]string{dir})
	if len(got) != 1 || got[0].Name != "real" {
		t.Fatalf("got %v", Names(got))
	}
}

func TestAgentRootsOrder(t *testing.T) {
	dirs := AgentRoots("/ws", "/home")
	want := []string{
		filepath.Join("/ws", ".agents", "agents"),
		filepath.Join("/home", ".jagent", "agents"),
		filepath.Join("/home", ".agents", "agents"),
	}
	if len(dirs) != len(want) {
		t.Fatalf("dirs = %v", dirs)
	}
	for i := range want {
		if dirs[i] != want[i] {
			t.Fatalf("dirs[%d] = %q want %q", i, dirs[i], want[i])
		}
	}
}
