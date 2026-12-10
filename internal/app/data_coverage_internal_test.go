package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// zzMoreDataApp 构造只带模型选择字段的应用，供 data.go 的索引收敛逻辑直接调用。
func zzMoreDataApp() *App {
	a := &App{}
	a.Providers = []ProviderConfig{{
		Name: "P", ID: "p",
		Models: []ModelConfig{
			{Name: "A", ID: "a", Efforts: []string{"低", "中", "高"}},
			{Name: "B", ID: "b", Efforts: []string{"简单", "深度"}},
		},
	}}
	return a
}

// TestLoadWorkspaceFilesFailures 检查没有 go.mod 的工作区返回 nil，以及
// 根目录不可遍历时仍能返回一个可用的清单（错误的条目被跳过）。
func TestLoadWorkspaceFilesFailures(t *testing.T) {
	if got := LoadWorkspaceFiles(filepath.Join(t.TempDir(), "missing")); got != nil {
		t.Fatalf("missing workspace listed %v", got)
	}

	root := t.TempDir()
	if got := LoadWorkspaceFiles(root); got != nil {
		t.Fatalf("workspace without go.mod listed %v", got)
	}

	// 有 go.mod 时列出相对路径，跳过隐藏文件与隐藏/生成目录。
	write := func(rel, body string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module demo\n")
	write("main.go", "package main\n")
	write(".hidden.go", "package main\n")
	write(".git/config", "x")
	write("node_modules/x/index.js", "x")
	write("build/out.bin", "x")
	write("internal/app/a.go", "package app\n")

	got := LoadWorkspaceFiles(root)
	want := []string{"go.mod", "internal/app/a.go", "main.go"}
	if len(got) != len(want) {
		t.Fatalf("files %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("files %v, want %v", got, want)
		}
	}

	// 根目录不可读时遍历回调收到错误并被跳过，至少不 panic。
	if runtime.GOOS != "windows" {
		locked := filepath.Join(root, "locked")
		if err := os.MkdirAll(locked, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(locked, "f.go"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
		if got := LoadWorkspaceFiles(root); len(got) < 3 {
			t.Fatalf("locked subtree broke the listing: %v", got)
		}
	}
}

// TestCurrentLevelsBounds 检查模型索引越界时回落到首个与最后一个模型，
// 没有模型时返回 nil。
func TestCurrentLevelsBounds(t *testing.T) {
	a := zzMoreDataApp()
	if got := a.CurrentLevels(); len(got) != 3 {
		t.Fatalf("levels at 0 = %v", got)
	}

	a.Model = -4
	if got := a.CurrentLevels(); len(got) != 3 || got[0] != "低" {
		t.Fatalf("negative index levels = %v", got)
	}

	a.Model = 2
	if got := a.CurrentLevels(); len(got) != 2 || got[0] != "简单" {
		t.Fatalf("oversized index levels = %v", got)
	}

	a.Providers = nil
	if got := a.CurrentLevels(); len(got) != 3 || got[0] != "简单" {
		t.Fatalf("demo levels = %v", got)
	}
	if got := a.levelCount(); got != 3 {
		t.Fatalf("demo level count = %d", got)
	}

	// 配置了提供商但没有任何模型时没有档位。
	a.Providers = []ProviderConfig{{Name: "Empty"}}
	if got := a.CurrentLevels(); got != nil {
		t.Fatalf("empty provider levels = %v", got)
	}
}

// TestSyncLevel 检查没有档位时清零，以及滑杆值被夹在两端并按四舍五入
// 对齐到档位。
func TestSyncLevel(t *testing.T) {
	a := &App{Providers: []ProviderConfig{{Name: "P", Models: []ModelConfig{{Name: "M", ID: "m"}}}}}
	a.Level, a.LevelValue = 3, 2.7
	a.SyncLevel()
	if a.Level != 0 || a.LevelValue != 0 {
		t.Fatalf("no levels: level=%d value=%v", a.Level, a.LevelValue)
	}

	a = zzMoreDataApp()
	a.LevelValue = -2
	a.SyncLevel()
	if a.LevelValue != 0 || a.Level != 0 {
		t.Fatalf("negative clamp: level=%d value=%v", a.Level, a.LevelValue)
	}

	a.LevelValue = 9
	a.SyncLevel()
	if a.LevelValue != 2 || a.Level != 2 {
		t.Fatalf("upper clamp: level=%d value=%v", a.Level, a.LevelValue)
	}

	a.LevelValue = 1.6
	a.SyncLevel()
	if a.Level != 2 || a.LevelValue != 1.6 {
		t.Fatalf("round: level=%d value=%v", a.Level, a.LevelValue)
	}
}

// TestModelAndLevelName 检查两个名字在索引越界与空档位时的回退。
func TestModelAndLevelName(t *testing.T) {
	a := zzMoreDataApp()
	a.Model = 0
	a.Level = 1
	if got := a.ModelName(); got != "A" {
		t.Fatalf("model name %q", got)
	}
	if got := a.LevelName(); got != "中" {
		t.Fatalf("level name %q", got)
	}

	a.Model = -1
	if got := a.ModelName(); got != "A" {
		t.Fatalf("negative model name %q", got)
	}
	a.Model = 9
	if got := a.ModelName(); got != "B" {
		t.Fatalf("oversized model name %q", got)
	}

	// 第二档只有两档，越界的高亮收回到最后一档。
	a.Level = 8
	if got := a.LevelName(); got != "深度" {
		t.Fatalf("oversized level name %q", got)
	}
	a.Level = -3
	if got := a.LevelName(); got != "简单" {
		t.Fatalf("negative level name %q", got)
	}

	// 没有提供商时回落到示例模型与它的档位。
	a.Providers = nil
	a.Model = 0
	a.Level = 0
	if got := a.ModelName(); got != "Claude Opus 4.5" {
		t.Fatalf("demo model name %q", got)
	}
	if got := a.LevelName(); got != "简单" {
		t.Fatalf("demo level name %q", got)
	}

	// 模型没有配置档位时返回空串。
	a = &App{Providers: []ProviderConfig{{Name: "P", Models: []ModelConfig{{Name: "Bare", ID: "bare"}}}}}
	if got := a.LevelName(); got != "" {
		t.Fatalf("bare model level name %q", got)
	}
	if got := a.ModelName(); got != "Bare" {
		t.Fatalf("bare model name %q", got)
	}

	// 完全没有模型时给出占位名。
	a = &App{}
	a.Providers = []ProviderConfig{{Name: "Empty"}}
	if got := a.Models(); len(got) != 0 {
		t.Fatalf("models %+v", got)
	}
	if got := a.ModelName(); got != "未配置模型" {
		t.Fatalf("empty model name %q", got)
	}
}

// TestClampPermission 检查越界的旧值回落到「请求批准」，合法值原样返回。
func TestClampPermission(t *testing.T) {
	if got := clampPermission(-1); got != PermissionAsk {
		t.Fatalf("negative permission %d", got)
	}
	if got := clampPermission(len(PermissionList)); got != PermissionAsk {
		t.Fatalf("oversized permission %d", got)
	}
	if got := clampPermission(PermissionFull); got != PermissionFull {
		t.Fatalf("valid permission %d", got)
	}
}
