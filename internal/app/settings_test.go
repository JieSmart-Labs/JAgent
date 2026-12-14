package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

func TestSettingsDialog(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "设置")
	if !a.SettingsOpen {
		t.Fatal("settings did not open")
	}
	for _, text := range []string{"设置", "外观", "亮色", "暗色", "模型"} {
		if !tt.HasText(text) {
			t.Fatalf("no %q in texts %q", text, tt.Texts())
		}
	}

	click(t, tt, "亮色")
	if a.Appearance != kit.AppearanceLight {
		t.Fatalf("appearance %d, want light", a.Appearance)
	}

	click(t, tt, "模型")
	if !tt.HasText("配置模型来源") {
		t.Fatalf("model section texts %q", tt.Texts())
	}
	if !tt.HasText("还没有配置提供商") {
		t.Fatalf("model section texts %q", tt.Texts())
	}
	click(t, tt, "添加提供商")
	if !a.ConfigNewProvider {
		t.Fatal("provider draft was not opened")
	}
	if !tt.HasText("协议") || !tt.HasText("获取模型列表") {
		t.Fatalf("provider editor texts %q", tt.Texts())
	}
	if !a.SettingsOpen {
		t.Fatal("settings closed on a provider")
	}
	info, ok := tt.AccessByRole(ui.RoleTextField, "名称")
	if !ok {
		t.Fatalf("no name field: texts %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Type("我的提供商")
	tt.Frame()
	click(t, tt, "保存")
	if len(a.Providers) != 1 {
		t.Fatalf("providers %d after save, want 1", len(a.Providers))
	}
	if !tt.HasText("我的提供商") {
		t.Fatalf("provider editor texts %q", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	if a.SettingsOpen {
		t.Fatal("settings stayed open after escape")
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	WriteSettings(path, AppSettings{Theme: "light", Model: 2})
	got := ReadSettings(path)
	if got.Theme != "light" || got.Model != 2 {
		t.Fatalf("read %+v", got)
	}

	if err := os.WriteFile(path, []byte(`{"theme":"sepia","model":99}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got = ReadSettings(path)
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
	a.LaunchRoot = launch
	a.WorkspaceRoot = launch
	// home 已在 newTester 里指向临时目录；这里再挪一次，是为了让工作区切换
	// 前后的技能与 AGENTS.md 计数不受任何遗留目录影响。
	a.HomeDir = t.TempDir()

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

	if !a.SetWorkspace(workspace, false) {
		t.Fatal("setWorkspace refused a directory")
	}
	if a.WorkspaceRoot != workspace {
		t.Fatalf("workspace %q", a.WorkspaceRoot)
	}
	if len(a.Files) == 0 {
		t.Fatal("file index is empty")
	}
	found := false
	for _, s := range a.Skills {
		if s.Name == "demo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("demo Skill not loaded: %+v", a.Skills)
	}
	if len(a.Instructions) != 1 || !strings.Contains(a.Instructions[0].Text, "项目规则") {
		t.Fatalf("instructions %+v", a.Instructions)
	}

	a.OpenSettingsTab(settingsWorkspace)
	tt.Frame()
	for _, want := range []string{"工作区", "选择文件夹", workspace, "1 个技能"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}

	a.UseLaunchWorkspace()
	if a.WorkspaceRoot != launch {
		t.Fatalf("after reset %q", a.WorkspaceRoot)
	}
}

func TestSettingsWorkspaceRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	WriteSettings(path, AppSettings{Theme: "dark", Model: 1, Workspace: "/tmp/work"})
	got := ReadSettings(path)
	if got.Workspace != "/tmp/work" || got.Model != 1 {
		t.Fatalf("read %+v", got)
	}
}
