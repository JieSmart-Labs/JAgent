package plugins

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestEnsureBuiltinPluginsAndDiscover 验证内嵌的 plugin-creator 能正确释放、
// 幂等复用，并按「工作区 > 用户 > 内置」优先级被 DiscoverWithBuiltin 发现。
func TestEnsureBuiltinPluginsAndDiscover(t *testing.T) {
	base := t.TempDir()
	builtinRoot, err := EnsureBuiltinPlugins(base)
	if err != nil {
		t.Fatalf("EnsureBuiltinPlugins: %v", err)
	}
	// 第二次调用走戳记命中，路径一致。
	builtinRoot2, err := EnsureBuiltinPlugins(base)
	if err != nil || builtinRoot2 != builtinRoot {
		t.Fatalf("第二次调用返回 (%q, %v)，期望 %q", builtinRoot2, err, builtinRoot)
	}

	home := t.TempDir()
	ws := t.TempDir()
	list := DiscoverWithBuiltin(ws, builtinRoot, Roots(ws, home), nil)
	if len(list) != 1 {
		t.Fatalf("应发现 1 个内置插件，实际 %+v", list)
	}
	p := list[0]
	if p.Name != "plugin-creator" || p.State != StateOK || p.Scope != ScopeBuiltin {
		t.Fatalf("builtin plugin = %+v", p)
	}
	if !p.HasCode() || p.Manifest.Runtime != RuntimeNode || p.Manifest.Main != "main.js" {
		t.Fatalf("plugin-creator 应带 node 代码入口：%+v", p.Manifest)
	}
	if !p.Manifest.HasInlineSettings() || len(p.Manifest.Settings) != 3 {
		t.Fatalf("plugin-creator 设置项异常：%+v", p.Manifest.Settings)
	}

	// 用户目录同名插件应覆盖内置版本。
	userDir := filepath.Join(home, ".jagent", "plugins", "plugin-creator")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDir, "plugin.json"),
		[]byte(`{"name":"plugin-creator","version":"9.9.9","description":"用户覆盖版"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	list2 := DiscoverWithBuiltin(ws, builtinRoot, Roots(ws, home), nil)
	if len(list2) != 1 || list2[0].Scope != ScopeUser || list2[0].Manifest.Version != "9.9.9" {
		t.Fatalf("用户目录应覆盖内置版本：%+v", list2)
	}
}

// TestBuiltinPluginCreatorNodeTools 启动真实的 plugin-creator Node 子进程，端到端
// 验证 scaffold_plugin、validate_plugin、pack_jat（且产出的 .jat 可被 Go 侧
// InstallPackage 直接安装）与 get_host_models 四个工具。
func TestBuiltinPluginCreatorNodeTools(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("本机未安装 node，跳过真实 Node 插件进程测试")
	}
	base := t.TempDir()
	builtinRoot, err := EnsureBuiltinPlugins(base)
	if err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	list := DiscoverWithBuiltin(ws, builtinRoot, nil, nil)
	if len(list) != 1 {
		t.Fatalf("builtin list = %+v", list)
	}
	proc := NewProcess(list[0], ProcessOptions{
		Workspace: ws,
		Settings: map[string]any{
			"outputDir":      ws,
			"defaultRuntime": "node",
			"model":          "openai/gpt-4o",
		},
	})
	proc.OnRequest(func(_ context.Context, method string, _ json.RawMessage) (any, error) {
		if method == "models/list" {
			return map[string]any{
				"default": map[string]any{"ref": "openai/gpt-4o", "name": "GPT-4o"},
				"models":  []map[string]any{{"ref": "openai/gpt-4o", "name": "GPT-4o", "isDefault": true}},
			}, nil
		}
		return map[string]any{"followDefault": false, "model": map[string]any{"ref": "openai/gpt-4o"}}, nil
	})
	tools := NewTools(proc)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := proc.Start(ctx); err != nil {
		t.Fatalf("Start plugin-creator: %v", err)
	}
	defer proc.Close()

	specs, err := tools.List(ctx)
	if err != nil {
		t.Fatalf("tools.List: %v", err)
	}
	if len(specs) != 4 {
		t.Fatalf("tool count = %d, want 4 (%+v)", len(specs), specs)
	}

	mustJSON := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// 1. 生成一个新插件脚手架。
	scafRes := tools.Call(ctx, "scaffold_plugin", mustJSON(map[string]any{
		"name":        "hello-demo",
		"description": "由创建器生成的演示插件",
		"mode":        "node",
		"entries":     []string{"settings", "sidebar", "topRight"},
	}))
	if scafRes.IsError {
		t.Fatalf("scaffold_plugin error: %s", scafRes.Text)
	}
	pluginDir := filepath.Join(ws, "hello-demo")

	// 2. 校验生成的插件。
	valRes := tools.Call(ctx, "validate_plugin", mustJSON(map[string]any{"dir": pluginDir}))
	if valRes.IsError || !strings.Contains(valRes.Text, `"ok": true`) {
		t.Fatalf("validate_plugin unexpected: isErr=%v text=%s", valRes.IsError, valRes.Text)
	}

	// 3. 用 Node 纯 JS 打包器打成 .jat，再用 Go 侧 InstallPackage 安装验证互操作。
	jatPath := filepath.Join(t.TempDir(), "hello-demo.jat")
	packRes := tools.Call(ctx, "pack_jat", mustJSON(map[string]any{
		"dir":        pluginDir,
		"outputPath": jatPath,
	}))
	if packRes.IsError {
		t.Fatalf("pack_jat error: %s", packRes.Text)
	}
	installRoot := filepath.Join(t.TempDir(), "installed")
	installed, err := InstallPackage(jatPath, installRoot)
	if err != nil {
		t.Fatalf("Go InstallPackage 无法安装 Node 打包的 .jat：%v", err)
	}
	if installed.Name != "hello-demo" || installed.Manifest.Runtime != RuntimeNode {
		t.Fatalf("installed = %+v", installed)
	}
	if !installed.Manifest.HasSettingsEntry(EntryTopRight) || !installed.Manifest.HasInlineSettings() {
		t.Fatalf("installed manifest settingsUI = %+v", installed.Manifest.SettingsUI)
	}

	// 4. 通过插件调用宿主 models/list API。
	modelsRes := tools.Call(ctx, "get_host_models", mustJSON(map[string]any{}))
	if modelsRes.IsError || !strings.Contains(modelsRes.Text, "openai/gpt-4o") {
		t.Fatalf("get_host_models unexpected: isErr=%v text=%s", modelsRes.IsError, modelsRes.Text)
	}
}
