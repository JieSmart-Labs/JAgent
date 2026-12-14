package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jagent/internal/config"
	"jagent/internal/version"
)

// writePlugin 在 dir/name 下写一个插件目录与 plugin.json，返回插件根目录。
func writePlugin(t *testing.T, root, name, manifest string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if manifest != "" {
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestParseManifestClassifies(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name     string
		dirName  string
		manifest string
		want     State
		field    string
	}{
		{
			name:     "minimal",
			dirName:  "minimal",
			manifest: `{"name":"minimal"}`,
			want:     StateOK,
		},
		{
			name:     "full",
			dirName:  "full",
			manifest: `{"name":"full","version":"1.2.3","description":"d","skills":"skills","agents":"agents","main":"main.js","runtime":"node","grants":["sessions.read"],"hooks":["PreToolUse"],"mcpServers":{"demo":{"command":"npx","args":["-y","demo"]}}}`,
			want:     StateOK,
		},
		{
			name:     "name mismatch",
			dirName:  "folder",
			manifest: `{"name":"other"}`,
			want:     StateInvalid,
			field:    "name",
		},
		{
			name:     "name missing",
			dirName:  "noname",
			manifest: `{}`,
			want:     StateInvalid,
			field:    "name",
		},
		{
			name:     "skills escapes root",
			dirName:  "escape",
			manifest: `{"name":"escape","skills":"../outside"}`,
			want:     StateInvalid,
			field:    "skills",
		},
		{
			name:     "absolute main",
			dirName:  "absmain",
			manifest: `{"name":"absmain","main":"/tmp/x","runtime":"exec"}`,
			want:     StateInvalid,
			field:    "main",
		},
		{
			name:     "bad runtime",
			dirName:  "python",
			manifest: `{"name":"python","main":"main.py","runtime":"python"}`,
			want:     StateInvalid,
			field:    "runtime",
		},
		{
			name:     "main without runtime",
			dirName:  "halfmain",
			manifest: `{"name":"halfmain","main":"main.js"}`,
			want:     StateInvalid,
			field:    "main",
		},
		{
			name:     "bad grant",
			dirName:  "grant",
			manifest: `{"name":"grant","grants":["root.shell"]}`,
			want:     StateInvalid,
			field:    "grants",
		},
		{
			name:     "bad json",
			dirName:  "broken",
			manifest: `{"name":`,
			want:     StateInvalid,
		},
		{
			name:     "incompatible",
			dirName:  "future",
			manifest: `{"name":"future","engines":{"jagent":"^99.0.0"}}`,
			want:     StateIncompatible,
			field:    "engines.jagent",
		},
		{
			name:     "compatible caret",
			dirName:  "caret",
			manifest: `{"name":"caret","engines":{"jagent":"^` + version.Number + `"}}`,
			want:     StateOK,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pluginDir := writePlugin(t, dir, tc.dirName, tc.manifest)
			_, state, diags := ParseManifest(tc.dirName, pluginDir, []byte(tc.manifest))
			if state != tc.want {
				t.Fatalf("state = %s, want %s (diags %v)", state, tc.want, diags)
			}
			if tc.field == "" {
				return
			}
			if len(diags) == 0 {
				t.Fatalf("want diagnostic on %s, got none", tc.field)
			}
			if diags[0].Field != tc.field {
				t.Fatalf("diagnostic field = %q, want %q (diags %+v)", diags[0].Field, tc.field, diags)
			}
		})
	}
}

func TestParseManifestEscapesRootNeverReads(t *testing.T) {
	dir := t.TempDir()
	pluginDir := writePlugin(t, dir, "escape", `{"name":"escape","skills":"../outside"}`)
	m, state, _ := ParseManifest("escape", pluginDir, []byte(`{"name":"escape","skills":"../outside"}`))
	if state != StateInvalid {
		t.Fatalf("state = %s", state)
	}
	if m.Skills != "" {
		t.Fatalf("skills path kept on invalid manifest: %q", m.Skills)
	}
}

// TestExamplePluginValid 校验随仓库交付的示例插件清单仍然合法：示例是手工
// 验收的入口，改坏模板会让人以为插件加载坏了。
//
// 清单放在 testdata 下而不是 docs/examples：docs/ 只在本地维护者的工作副本
// 里存在（不进仓库），拿它当测试夹具会让干净克隆上的 go test 直接失败。
// ParseManifest 不读盘，只需要这一个清单文件，被引用的 skills/agents 目录
// 只是清单里的字符串。
func TestExamplePluginValid(t *testing.T) {
	dir := filepath.Join("testdata", "demo-decl")
	data, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, state, diags := ParseManifest("demo-decl", dir, data)
	if state != StateOK {
		t.Fatalf("example manifest state = %s, diags %v", state, diags)
	}
	if m.Skills != "skills" || m.Agents != "agents" || len(m.MCPServers) != 1 {
		t.Fatalf("example manifest = %+v", m)
	}
}

func TestEngineSatisfied(t *testing.T) {
	cases := []struct {
		constraint string
		current    string
		want       bool
	}{
		{"^1.0.0", "1.2.3", true},
		{"^1.0.0", "0.9.0", false},
		{"^1.2.3", "1.2.2", false},
		{"1.2.3", "1.2.3", true},
		{"1.2.3", "1.2.4", false},
	}
	for _, tc := range cases {
		got, err := EngineSatisfied(tc.constraint, tc.current)
		if err != nil {
			t.Fatalf("%s vs %s: %v", tc.constraint, tc.current, err)
		}
		if got != tc.want {
			t.Fatalf("%s vs %s = %v, want %v", tc.constraint, tc.current, got, tc.want)
		}
	}
	if _, err := EngineSatisfied(">=1.0.0", "1.0.0"); err == nil {
		t.Fatal("range constraint accepted")
	}
}

func TestDiscoverOrderAndDuplicates(t *testing.T) {
	workspace := t.TempDir()
	home := t.TempDir()
	wsRoot := filepath.Join(workspace, ".jagent", "plugins")
	userRoot := filepath.Join(home, ".jagent", "plugins")

	writePlugin(t, wsRoot, "shared", `{"name":"shared","description":"workspace copy"}`)
	writePlugin(t, userRoot, "shared", `{"name":"shared","description":"user copy"}`)
	writePlugin(t, userRoot, "good", `{"name":"good"}`)
	writePlugin(t, userRoot, "broken", `{"name":"broken","runtime":"python","main":"m.py"}`)
	// 不在任何根里的目录与隐藏目录都不应被发现。
	if err := os.MkdirAll(filepath.Join(userRoot, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userRoot, "stray.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	list := Discover(workspace, Roots(workspace, home), nil)
	if len(list) != 3 {
		t.Fatalf("discovered %d plugins, want 3: %+v", len(list), list)
	}
	byName := make(map[string]Plugin, len(list))
	for _, p := range list {
		byName[p.Name] = p
	}
	if p := byName["shared"]; p.Scope != ScopeWorkspace || p.Manifest.Description != "workspace copy" {
		t.Fatalf("workspace copy not preferred: %+v", p)
	}
	if p := byName["broken"]; p.State != StateInvalid || len(p.Diagnostics) == 0 {
		t.Fatalf("broken plugin state = %+v", p)
	}
	if ok := OK(list); len(ok) != 2 {
		t.Fatalf("OK plugins = %d, want 2", len(ok))
	}
}

func TestDiscoverMissingRootIsFine(t *testing.T) {
	workspace := t.TempDir()
	home := t.TempDir()
	if list := Discover(workspace, Roots(workspace, home), nil); len(list) != 0 {
		t.Fatalf("discovered %d plugins under missing roots", len(list))
	}
}

func TestMergeMCPConfigWins(t *testing.T) {
	pluginList := []Plugin{{
		Name:     "p",
		State:    StateOK,
		Manifest: Manifest{MCPServers: map[string]config.MCPServer{"shared": {Name: "shared", Command: "plugin-cmd"}, "fresh": {Name: "fresh", Command: "fresh-cmd"}}},
	}}
	configured := []config.MCPServer{{Name: "shared", Command: "config-cmd"}}
	merge := MergeMCP(configured, pluginList)
	if len(merge.Servers) != 2 {
		t.Fatalf("servers = %+v", merge.Servers)
	}
	if merge.Servers[0].Command != "config-cmd" {
		t.Fatalf("configured server overridden: %+v", merge.Servers[0])
	}
	if len(merge.Diagnostics) != 1 || !strings.Contains(merge.Diagnostics[0].Field, "shared") {
		t.Fatalf("diagnostics = %+v", merge.Diagnostics)
	}
	if configured[0].Command != "config-cmd" {
		t.Fatal("MergeMCP mutated the configured slice")
	}
}

func TestSkillsAndAgentsDirs(t *testing.T) {
	dir := t.TempDir()
	pluginDir := writePlugin(t, dir, "p", `{"name":"p","skills":"skills","agents":"agents"}`)
	if err := os.MkdirAll(filepath.Join(pluginDir, "skills", "s1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "skills", "s1", "SKILL.md"), []byte("---\nname: s1\n---\nbody"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pluginDir, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "agents", "a.md"), []byte("---\nname: a\n---\nbody"), 0o644); err != nil {
		t.Fatal(err)
	}
	list := Discover("", []string{dir}, nil)
	if len(list) != 1 || list[0].State != StateOK {
		t.Fatalf("discover = %+v", list)
	}
	if dirs := Skills(list); len(dirs) != 1 || !strings.HasSuffix(dirs[0], filepath.Join("p", "skills")) {
		t.Fatalf("skills dirs = %v", dirs)
	}
	if dirs := Agents(list); len(dirs) != 1 || !strings.HasSuffix(dirs[0], filepath.Join("p", "agents")) {
		t.Fatalf("agents dirs = %v", dirs)
	}
	skills, agentCount, servers := ComponentCount(list[0])
	if skills != 1 || agentCount != 1 || servers != 0 {
		t.Fatalf("counts = %d/%d/%d", skills, agentCount, servers)
	}
	if name, ok := NameForPath(list, filepath.Join(pluginDir, "skills", "s1", "SKILL.md")); !ok || name != "p" {
		t.Fatalf("NameForPath = %q/%v", name, ok)
	}
}
