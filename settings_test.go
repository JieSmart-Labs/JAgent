package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsDialog(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "设置")
	if !a.settingsOpen {
		t.Fatal("settings did not open")
	}
	for _, text := range []string{"设置", "外观", "亮色", "暗色", "模型"} {
		if !tt.HasText(text) {
			t.Fatalf("no %q in texts %q", text, tt.Texts())
		}
	}

	click(t, tt, "亮色")
	if a.appearance != appearanceLight {
		t.Fatalf("appearance %d, want light", a.appearance)
	}

	click(t, tt, "模型")
	if !tt.HasText("模型提供商") {
		t.Fatalf("model section texts %q", tt.Texts())
	}
	if !tt.HasText("还没有配置提供商") {
		t.Fatalf("model section texts %q", tt.Texts())
	}
	click(t, tt, "添加提供商")
	if len(a.providers) != 1 {
		t.Fatalf("providers %d, want 1", len(a.providers))
	}
	if !tt.HasText("协议") || !tt.HasText("获取模型列表") {
		t.Fatalf("provider editor texts %q", tt.Texts())
	}
	if !a.settingsOpen {
		t.Fatal("settings closed on a provider")
	}
	click(t, tt, "返回")
	if a.configProvider != -1 {
		t.Fatalf("provider view %d after back", a.configProvider)
	}
	if !tt.HasText("未命名提供商") {
		t.Fatalf("provider list texts %q", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	if a.settingsOpen {
		t.Fatal("settings stayed open after escape")
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	writeSettings(path, appSettings{Theme: "light", Model: 2})
	got := readSettings(path)
	if got.Theme != "light" || got.Model != 2 {
		t.Fatalf("read %+v", got)
	}

	if err := os.WriteFile(path, []byte(`{"theme":"sepia","model":99}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got = readSettings(path)
	if got.Theme != "dark" {
		t.Fatalf("theme %q, want the default", got.Theme)
	}
	if got.Model != 99 {
		t.Fatalf("model %d, want the saved index before clamping", got.Model)
	}
}

func TestWorkspaceSetting(t *testing.T) {
	a, tt := newTester(t)
	launch := t.TempDir()
	workspace := t.TempDir()
	a.launchRoot = launch
	a.workspaceRoot = launch
	// Keep the real ~/.agents skills and AGENTS.md out of the counts.
	a.homeDir = t.TempDir()

	if err := os.WriteFile(filepath.Join(workspace, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "AGENTS.md"), []byte("项目规则"), 0o644); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(workspace, ".agents", "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skill := "---\nname: demo\ndescription: 演示技能\n---\n正文\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skill), 0o644); err != nil {
		t.Fatal(err)
	}

	if !a.setWorkspace(workspace, false) {
		t.Fatal("setWorkspace refused a directory")
	}
	if a.workspaceRoot != workspace {
		t.Fatalf("workspace %q", a.workspaceRoot)
	}
	if len(a.files) == 0 {
		t.Fatal("file index is empty")
	}
	found := false
	for _, s := range a.skills {
		if s.Name == "demo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("demo skill not loaded: %+v", a.skills)
	}
	if len(a.instructions) != 1 || !strings.Contains(a.instructions[0].Text, "项目规则") {
		t.Fatalf("instructions %+v", a.instructions)
	}

	a.openSettingsTab(settingsWorkspace)
	tt.Frame()
	for _, want := range []string{"工作区", "选择文件夹", workspace, "1 个技能"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}

	a.useLaunchWorkspace()
	if a.workspaceRoot != launch {
		t.Fatalf("after reset %q", a.workspaceRoot)
	}
}

func TestSettingsWorkspaceRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	writeSettings(path, appSettings{Theme: "dark", Model: 1, Workspace: "/tmp/work"})
	got := readSettings(path)
	if got.Workspace != "/tmp/work" || got.Model != 1 {
		t.Fatalf("read %+v", got)
	}
}
