package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"jagent/internal/config"
	"jagent/internal/plugins"
)

// modelsTestApp 造一个带多个提供商与模型的测试应用，APIKey 故意填上特征串，
// 用来断言模型 API 绝不会把密钥吐给插件。
func modelsTestApp(t *testing.T) *App {
	t.Helper()
	a := trustTestApp(t)
	a.Providers = []ProviderConfig{
		{
			ID:       "openai",
			Name:     "OpenAI",
			Protocol: config.ProtocolOpenAIChat,
			APIKey:   "sk-secret-openai-do-not-leak",
			Models: []ModelConfig{
				{ID: "gpt-4o", Name: "GPT-4o", Context: 128000, Output: 16384, Efforts: []string{"低", "高"}},
				{ID: "gpt-4o-mini", Name: "GPT-4o Mini", Context: 128000, Output: 8192},
			},
		},
		{
			ID:       "claude",
			Name:     "Anthropic",
			Protocol: config.ProtocolAnthropicMessages,
			APIKey:   "sk-ant-secret-do-not-leak",
			Models: []ModelConfig{
				{ID: "claude-sonnet", Name: "Claude Sonnet", Context: 200000, Output: 16384},
			},
		},
	}
	a.Model = 0
	return a
}

// TestPluginModelsListAPI 验证插件通过 models/list API 读取 JAgent 的大模型列表
// 与当前默认模型，且绝不泄露 API Key。
func TestPluginModelsListAPI(t *testing.T) {
	a := modelsTestApp(t)
	p := plugins.Plugin{Name: "demo", State: plugins.StateOK, Manifest: plugins.Manifest{Name: "demo"}}

	res, err := a.handlePluginChannel(context.Background(), p, "models/list", nil)
	if err != nil {
		t.Fatalf("models/list: %v", err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "sk-secret") || strings.Contains(string(raw), "sk-ant-secret") {
		t.Fatalf("models/list 泄露了 API Key：%s", raw)
	}

	var parsed struct {
		Default *pluginModelEntry  `json:"default"`
		Models  []pluginModelEntry `json:"models"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Models) != 3 {
		t.Fatalf("models count = %d, want 3", len(parsed.Models))
	}
	if parsed.Default == nil || parsed.Default.Ref != "openai/gpt-4o" || !parsed.Default.IsDefault {
		t.Fatalf("default = %+v", parsed.Default)
	}

	// 切换 JAgent 默认模型后，API 实时反映新的默认模型。
	a.SetModel(2)
	res2, err := a.handlePluginChannel(context.Background(), p, "models/list", nil)
	if err != nil {
		t.Fatalf("models/list after switch: %v", err)
	}
	raw2, _ := json.Marshal(res2)
	if err := json.Unmarshal(raw2, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Default == nil || parsed.Default.Ref != "claude/claude-sonnet" {
		t.Fatalf("切换默认模型后 default = %+v", parsed.Default)
	}
}

// TestPluginModelsGetAPI 验证 models/get 的跟随默认、按引用选择与失效回退三种分支。
func TestPluginModelsGetAPI(t *testing.T) {
	a := modelsTestApp(t)
	a.Model = 2 // claude/claude-sonnet 作为默认模型
	p := plugins.Plugin{Name: "demo", State: plugins.StateOK, Manifest: plugins.Manifest{Name: "demo"}}

	// 1. 空 ref / "default" 跟随默认。
	for _, params := range []string{``, `{"ref":""}`, `{"ref":"default"}`} {
		res, err := a.handlePluginChannel(context.Background(), p, "models/get", json.RawMessage(params))
		if err != nil {
			t.Fatalf("models/get(%s): %v", params, err)
		}
		var out struct {
			FollowDefault bool              `json:"followDefault"`
			Fallback      bool              `json:"fallback"`
			Model         *pluginModelEntry `json:"model"`
		}
		raw, _ := json.Marshal(res)
		_ = json.Unmarshal(raw, &out)
		if !out.FollowDefault || out.Fallback || out.Model == nil || out.Model.Ref != "claude/claude-sonnet" {
			t.Fatalf("models/get(%s) = %+v", params, out)
		}
	}

	// 2. 显式选择非默认模型。
	res, err := a.handlePluginChannel(context.Background(), p, "models/get", json.RawMessage(`{"ref":"openai/gpt-4o-mini"}`))
	if err != nil {
		t.Fatalf("models/get explicit: %v", err)
	}
	var out struct {
		FollowDefault bool              `json:"followDefault"`
		Fallback      bool              `json:"fallback"`
		Model         *pluginModelEntry `json:"model"`
	}
	raw, _ := json.Marshal(res)
	_ = json.Unmarshal(raw, &out)
	if out.FollowDefault || out.Fallback || out.Model == nil || out.Model.Ref != "openai/gpt-4o-mini" {
		t.Fatalf("explicit = %+v", out)
	}

	// 3. 引用了已删除的模型：回退到默认并标记 fallback=true。
	res3, err := a.handlePluginChannel(context.Background(), p, "models/get", json.RawMessage(`{"ref":"openai/removed-model"}`))
	if err != nil {
		t.Fatalf("models/get missing: %v", err)
	}
	raw3, _ := json.Marshal(res3)
	out = struct {
		FollowDefault bool              `json:"followDefault"`
		Fallback      bool              `json:"fallback"`
		Model         *pluginModelEntry `json:"model"`
	}{}
	_ = json.Unmarshal(raw3, &out)
	if out.FollowDefault || !out.Fallback || out.Model == nil || out.Model.Ref != "claude/claude-sonnet" {
		t.Fatalf("fallback = %+v", out)
	}
}

// TestPluginModelSettingPicker 验证插件的 model 类型设置项在「跟随默认模型」与
// 具体模型之间往返保存与同步。
func TestPluginModelSettingPicker(t *testing.T) {
	a := modelsTestApp(t)
	a.Plugins = []plugins.Plugin{{
		Name:  "demo",
		State: plugins.StateOK,
		Manifest: plugins.Manifest{
			Name:    "demo",
			Version: "1.0.0",
			Settings: []plugins.SettingSpec{
				{Key: "model", Type: plugins.SettingModel, Title: "模型", Default: ""},
			},
		},
	}}

	opts := a.PluginModelOptions()
	if len(opts) != 4 || opts[0] != PluginModelFollowLabel {
		t.Fatalf("options = %v", opts)
	}

	pick := a.PluginModelPick("demo", "model", "")
	if *pick != PluginModelFollowLabel {
		t.Fatalf("初始应为跟随默认模型，实际 %q", *pick)
	}

	// 选择 Anthropic · Claude Sonnet
	a.SetPluginModelPick("demo", "model", "Anthropic · Claude Sonnet")
	values := a.pluginSettingsFor(a.Plugins[0])
	if values["model"] != "claude/claude-sonnet" {
		t.Fatalf("保存值 = %v, want claude/claude-sonnet", values["model"])
	}
	pick2 := a.PluginModelPick("demo", "model", values["model"].(string))
	if pick2 != pick || *pick2 != "Anthropic · Claude Sonnet" {
		t.Fatalf("同步后下拉文字 = %q", *pick2)
	}

	// 切回跟随默认模型。
	a.SetPluginModelPick("demo", "model", PluginModelFollowLabel)
	values2 := a.pluginSettingsFor(a.Plugins[0])
	if values2["model"] != "" {
		t.Fatalf("切回默认后应为空串，实际 %v", values2["model"])
	}
}

// TestPluginModelsAPIEndToEndViaJat 端到端验证：可执行插件打成 .jat 后安装到
// 新设备、信任启动子进程，子进程通过 JSON-RPC API 调用 models/list 与 models/get
// 获取大模型列表与默认模型。
func TestPluginModelsAPIEndToEndViaJat(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell 包装脚本仅在 POSIX 平台运行")
	}
	srcDir := filepath.Join(t.TempDir(), "model-reader")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := "#!/bin/sh\nexec \"" + os.Args[0] + "\" -test.run=^TestAppPluginHelperProcess$\n"
	if err := os.WriteFile(filepath.Join(srcDir, "run.sh"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"model-reader","version":"1.0.0","main":"run.sh","runtime":"exec"}`
	if err := os.WriteFile(filepath.Join(srcDir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	jatPath := filepath.Join(t.TempDir(), "model-reader-1.0.0.jat")
	if _, err := plugins.Pack(srcDir, jatPath); err != nil {
		t.Fatalf("Pack: %v", err)
	}

	resultFile := filepath.Join(t.TempDir(), "results.jsonl")
	t.Setenv("JAGENT_APP_PLUGIN_HELPER", "models")
	t.Setenv("JAGENT_APP_PLUGIN_RESULT", resultFile)

	a := modelsTestApp(t)
	defer a.StopPlugins()
	if _, err := a.InstallPluginPackage(jatPath); err != nil {
		t.Fatalf("InstallPluginPackage: %v", err)
	}
	a.ResolvePluginTrust("model-reader", true)

	deadline := time.Now().Add(5 * time.Second)
	var lines []string
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(resultFile)
		if err == nil {
			raw := strings.TrimSpace(string(data))
			if raw != "" {
				lines = strings.Split(raw, "\n")
				if len(lines) >= 3 {
					break
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(lines) < 3 {
		t.Fatalf("子进程未返回全部 3 条模型 API 响应，实际 %d 条：%v", len(lines), lines)
	}
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "sk-secret") || strings.Contains(joined, "sk-ant-secret") {
		t.Fatalf("子进程响应里出现 API Key：%s", joined)
	}
	if !strings.Contains(joined, `"ref":"openai/gpt-4o"`) || !strings.Contains(joined, `"ref":"claude/claude-sonnet"`) {
		t.Fatalf("子进程响应缺少预期模型：%s", joined)
	}
	if !strings.Contains(joined, `"followDefault":true`) {
		t.Fatalf("子进程 models/get 默认模型响应异常：%s", joined)
	}
}
