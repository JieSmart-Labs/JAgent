package plugins

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	// 4b. 指定 ref 时走 models/get。
	modelGetRes := tools.Call(ctx, "get_host_models", mustJSON(map[string]any{"ref": "default"}))
	if modelGetRes.IsError || !strings.Contains(modelGetRes.Text, "openai/gpt-4o") {
		t.Fatalf("get_host_models(ref) unexpected: isErr=%v text=%s", modelGetRes.IsError, modelGetRes.Text)
	}
}

// TestEnsureBuiltinPluginsIntegrityRepair 验证内置插件目录只要出现文件篡改、缺失、
// 多余文件或符号链接（即便 .builtin-stamp 未改），EnsureBuiltinPlugins 也会重新原子释放。
func TestEnsureBuiltinPluginsIntegrityRepair(t *testing.T) {
	base := t.TempDir()
	builtinRoot, err := EnsureBuiltinPlugins(base)
	if err != nil {
		t.Fatalf("EnsureBuiltinPlugins: %v", err)
	}
	mainPath := filepath.Join(builtinRoot, "plugin-creator", "main.js")
	origMain, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 篡改 main.js 但保留 .builtin-stamp。
	if err := os.WriteFile(mainPath, []byte("// tampered\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureBuiltinPlugins(base); err != nil {
		t.Fatalf("EnsureBuiltinPlugins after tamper: %v", err)
	}
	restored, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored) != string(origMain) {
		t.Fatal("篡改后的 main.js 未被重新释放恢复")
	}

	// 2. 删除 plugin.json。
	manifestPath := filepath.Join(builtinRoot, "plugin-creator", "plugin.json")
	if err := os.Remove(manifestPath); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureBuiltinPlugins(base); err != nil {
		t.Fatalf("EnsureBuiltinPlugins after delete: %v", err)
	}
	if _, err := os.Stat(manifestPath); err != nil {
		t.Fatalf("缺失的 plugin.json 未被恢复：%v", err)
	}

	// 3. 塞入多余文件。
	extra := filepath.Join(builtinRoot, "plugin-creator", "evil.js")
	if err := os.WriteFile(extra, []byte("evil"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureBuiltinPlugins(base); err != nil {
		t.Fatalf("EnsureBuiltinPlugins after extra file: %v", err)
	}
	if _, err := os.Stat(extra); !os.IsNotExist(err) {
		t.Fatalf("多余文件 evil.js 未被清理：%v", err)
	}

	// 4. 塞入符号链接。
	if runtime.GOOS != "windows" {
		link := filepath.Join(builtinRoot, "plugin-creator", "link.js")
		if err := os.Symlink(mainPath, link); err != nil {
			t.Fatal(err)
		}
		if _, err := EnsureBuiltinPlugins(base); err != nil {
			t.Fatalf("EnsureBuiltinPlugins after symlink: %v", err)
		}
		if _, err := os.Lstat(link); !os.IsNotExist(err) {
			t.Fatalf("符号链接未被清理：%v", err)
		}
	}
}

// TestBuiltinPluginCreatorValidationParityAndHardening 对拍 plugin-creator 的
// validate_plugin 与 Go ParseManifest，同时验证注入防护、预校验、outputDir 导出、
// 路径穿越拦截、空工作区保护、通知静默与脚手架产出的模板可实际运行。
func TestBuiltinPluginCreatorValidationParityAndHardening(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("本机未安装 node，跳过真实 Node 插件进程测试")
	}
	base := t.TempDir()
	builtinRoot, err := EnsureBuiltinPlugins(base)
	if err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "exports")
	list := DiscoverWithBuiltin(ws, builtinRoot, nil, nil)
	if len(list) != 1 {
		t.Fatalf("builtin list = %+v", list)
	}
	proc := NewProcess(list[0], ProcessOptions{
		Workspace: ws,
		Settings: map[string]any{
			"outputDir":      outDir,
			"defaultRuntime": "NODE",
			"model":          "",
		},
	})
	proc.OnRequest(func(_ context.Context, method string, _ json.RawMessage) (any, error) {
		return map[string]any{"followDefault": true, "model": map[string]any{"ref": "openai/gpt-4o"}}, nil
	})
	tools := NewTools(proc)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := proc.Start(ctx); err != nil {
		t.Fatalf("Start plugin-creator: %v", err)
	}
	defer proc.Close()

	mustJSON := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// 1. 校验器对拍矩阵：JS validate_plugin 必须与 Go ParseManifest 保持同口径。
	parityCases := []struct {
		name     string
		manifest string
		wantOK   bool
		wantWarn string
	}{
		{"非法 engines.jagent 范围", `{"name":"p","engines":{"jagent":">=0.1.0"}}`, false, ""},
		{"非法 engines.jagent 前导 v", `{"name":"p","engines":{"jagent":"v0.1.0"}}`, false, ""},
		{"bool default 类型错误", `{"name":"p","settings":[{"key":"a","type":"bool","default":"yes"}]}`, false, ""},
		{"int default 非整数", `{"name":"p","settings":[{"key":"a","type":"int","default":1.5}]}`, false, ""},
		{"int min 大于 max", `{"name":"p","settings":[{"key":"a","type":"int","min":10,"max":5,"default":7}]}`, false, ""},
		{"int 省略 default 落在 min 下方", `{"name":"p","settings":[{"key":"a","type":"int","min":5,"max":10}]}`, false, ""},
		{"grants 非数组", `{"name":"p","grants":"sessions.read"}`, false, ""},
		{"hooks 非数组", `{"name":"p","hooks":"Stop"}`, false, ""},
		{"settingsUI.inline 非布尔", `{"name":"p","settingsUI":{"inline":"yes"}}`, false, ""},
		{"mcpServers 空名", `{"name":"p","mcpServers":{" ":{"command":"echo"}}}`, false, ""},
		{"mention 关闭时忽略非法 name", `{"name":"p","mention":{"enabled":false,"name":"BAD NAME!"}}`, true, ""},
		{"未知顶层字段拼写提示", `{"name":"p","hook":["Stop"]}`, true, "hooks"},
	}
	for _, tc := range parityCases {
		t.Run("parity/"+tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "p")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(tc.manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			_, goState, _ := ParseManifest("p", dir, []byte(tc.manifest))
			goOK := goState == StateOK
			if goOK != tc.wantOK {
				t.Fatalf("Go ParseManifest ok=%v, want %v", goOK, tc.wantOK)
			}
			res := tools.Call(ctx, "validate_plugin", mustJSON(map[string]any{"dir": dir}))
			if res.IsError {
				t.Fatalf("validate_plugin unexpected tool error: %s", res.Text)
			}
			var got struct {
				OK       bool     `json:"ok"`
				Errors   []string `json:"errors"`
				Warnings []string `json:"warnings"`
			}
			if err := json.Unmarshal([]byte(res.Text), &got); err != nil {
				t.Fatalf("unmarshal validate result: %v (%s)", err, res.Text)
			}
			if got.OK != tc.wantOK {
				t.Fatalf("JS validate_plugin ok=%v (errors=%v), want %v", got.OK, got.Errors, tc.wantOK)
			}
			if tc.wantWarn != "" && !strings.Contains(strings.Join(got.Warnings, "\n"), tc.wantWarn) {
				t.Fatalf("warnings = %v, want hint containing %q", got.Warnings, tc.wantWarn)
			}
		})
	}

	// 2. version 路径穿越必须被 validate_plugin 与 pack_jat 拦截。
	badVerDir := filepath.Join(t.TempDir(), "evil-ver")
	if err := os.MkdirAll(badVerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badVerDir, "plugin.json"),
		[]byte(`{"name":"evil-ver","version":"1/../../../tmp/pwn"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	packEvil := tools.Call(ctx, "pack_jat", mustJSON(map[string]any{"dir": badVerDir}))
	if !packEvil.IsError {
		t.Fatalf("pack_jat 必须拒绝含路径穿越的 version，实际：%s", packEvil.Text)
	}

	// 3. scaffold_plugin 参数预校验：非法 grants/hooks/entries 不得创建目录。
	badDest := filepath.Join(outDir, "should-not-exist")
	badScaf := tools.Call(ctx, "scaffold_plugin", mustJSON(map[string]any{
		"name":      "should-not-exist",
		"targetDir": badDest,
		"grants":    []string{"root.access"},
	}))
	if !badScaf.IsError {
		t.Fatalf("非法 grants 应报错：%s", badScaf.Text)
	}
	if _, err := os.Stat(badDest); !os.IsNotExist(err) {
		t.Fatalf("非法参数不应在磁盘留下目录：%v", err)
	}

	// 4. scaffold_plugin 防多行注入 + 大小写 defaultRuntime + 产出模板实际可跑。
	injDesc := "演示插件\n---\ntools: bash\nprocess.exit(99)"
	scafRes := tools.Call(ctx, "scaffold_plugin", mustJSON(map[string]any{
		"name":         "safe-demo",
		"description":  injDesc,
		"includeAgent": true,
		"entries":      []string{"sidebar"},
	}))
	if scafRes.IsError {
		t.Fatalf("scaffold_plugin error: %s", scafRes.Text)
	}
	demoDir := filepath.Join(outDir, "safe-demo")
	mainBytes, err := os.ReadFile(filepath.Join(demoDir, "main.js"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mainBytes), "\nprocess.exit(99)") {
		t.Fatalf("description 换行符被注入到了生成代码：\n%s", string(mainBytes))
	}
	agentBytes, err := os.ReadFile(filepath.Join(demoDir, "agents", "safe-demo-agent.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(agentBytes), "\ntools: bash") {
		t.Fatalf("description 换行符被注入到了 agent frontmatter：\n%s", string(agentBytes))
	}

	// 5. pack_jat 未传 outputPath 时应落到 settings.outputDir，且拒绝输出到插件目录内部。
	selfPack := tools.Call(ctx, "pack_jat", mustJSON(map[string]any{
		"dir":        demoDir,
		"outputPath": filepath.Join(demoDir, "inside.jat"),
	}))
	if !selfPack.IsError {
		t.Fatalf("pack_jat 应拒绝把 .jat 输出到插件目录内部：%s", selfPack.Text)
	}
	defaultPack := tools.Call(ctx, "pack_jat", mustJSON(map[string]any{"dir": demoDir}))
	if defaultPack.IsError {
		t.Fatalf("default pack_jat error: %s", defaultPack.Text)
	}
	wantDefaultJat := filepath.Join(outDir, "safe-demo-0.1.0.jat")
	if _, err := os.Stat(wantDefaultJat); err != nil {
		t.Fatalf("默认打包未落到 outputDir (%s)：%v (%s)", wantDefaultJat, err, defaultPack.Text)
	}
	// 验证 ZIP 内的修改日期非零（标准合法 DOS 日期）。
	zr, err := zip.OpenReader(wantDefaultJat)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.ModifiedDate == 0 {
			t.Fatalf("ZIP 条目 %s ModifiedDate 为 0（非法 DOS 日期）", f.Name)
		}
	}

	// 6. 实际启动脚手架生成的 Node 插件进程，验证 tools/list、status、未知工具拒绝与通知静默。
	genPlugins := Discover(ws, []string{outDir}, nil)
	if len(genPlugins) != 1 || genPlugins[0].State != StateOK {
		t.Fatalf("discover generated plugin = %+v", genPlugins)
	}
	genProc := NewProcess(genPlugins[0], ProcessOptions{
		Workspace: ws,
		Settings:  map[string]any{"model": "", "enabled": true},
	})
	genProc.OnRequest(func(_ context.Context, method string, _ json.RawMessage) (any, error) {
		if method == "models/get" {
			return map[string]any{"followDefault": true, "model": map[string]any{"ref": "openai/gpt-4o"}}, nil
		}
		return nil, nil
	})
	genTools := NewTools(genProc)
	if err := genProc.Start(ctx); err != nil {
		t.Fatalf("Start generated plugin: %v", err)
	}
	defer genProc.Close()

	// 发送无 id 通知（notifications/cancelled），插件不得崩溃或破坏后续请求。
	if err := genProc.Transport().Notify(ctx, "notifications/cancelled", map[string]any{"requestId": 999}); err != nil {
		t.Fatalf("Notify cancelled: %v", err)
	}
	statusRes := genTools.Call(ctx, "status", `{}`)
	if statusRes.IsError || !strings.Contains(statusRes.Text, ws) || !strings.Contains(statusRes.Text, "openai/gpt-4o") {
		t.Fatalf("generated status tool unexpected: isErr=%v text=%s", statusRes.IsError, statusRes.Text)
	}
	unknownRes := genTools.Call(ctx, "nonexistent", `{}`)
	if !unknownRes.IsError {
		t.Fatalf("generated plugin 应对未知工具返回 isError: %s", unknownRes.Text)
	}

	// 7. 无工作区且无 outputDir 时，绝不落盘到内置插件目录。
	noWsProc := NewProcess(list[0], ProcessOptions{
		Workspace: "",
		Settings:  map[string]any{"outputDir": "", "defaultRuntime": "node", "model": ""},
	})
	noWsTools := NewTools(noWsProc)
	if err := noWsProc.Start(ctx); err != nil {
		t.Fatalf("Start no-ws plugin-creator: %v", err)
	}
	defer noWsProc.Close()
	noWsScaf := noWsTools.Call(ctx, "scaffold_plugin", mustJSON(map[string]any{"name": "must-fail"}))
	if !noWsScaf.IsError {
		t.Fatalf("空工作区且未设 outputDir 时不应允许无 targetDir 创建：%s", noWsScaf.Text)
	}
	if _, err := os.Stat(filepath.Join(builtinRoot, "plugin-creator", "must-fail")); !os.IsNotExist(err) {
		t.Fatal("脚手架误写入了内置插件目录")
	}

	// 8. 符号链接 main 必须被 validate_plugin 拒绝。
	if runtime.GOOS != "windows" {
		symDir := filepath.Join(t.TempDir(), "sym-plug")
		if err := os.MkdirAll(symDir, 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside.js")
		if err := os.WriteFile(outside, []byte("// out\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(symDir, "main.js")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(symDir, "plugin.json"),
			[]byte(`{"name":"sym-plug","main":"main.js","runtime":"node"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		symVal := tools.Call(ctx, "validate_plugin", mustJSON(map[string]any{"dir": symDir}))
		if !strings.Contains(symVal.Text, `"ok": false`) {
			t.Fatalf("符号链接 main 应被拒绝：%s", symVal.Text)
		}
	}
}
