package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jagent/internal/config"
)

// writePluginDir 在 root/name 下建插件目录并写入 plugin.json 与可选组件。
func writePluginDir(t *testing.T, root, name, manifest string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestLoadPluginsScansWorkspaceAndHome 检查插件从工作区与用户目录被发现，
// 工作区同名插件胜出，坏清单带诊断。
func TestLoadPluginsScansWorkspaceAndHome(t *testing.T) {
	a := zzCoverApp(t)
	// NewApp 把工作区取成进程当前目录；换成临时目录，避免测试把插件写进
	// 源码树，也避免读到仓库里实际存在的插件。
	a.WorkspaceRoot = t.TempDir()
	wsRoot := filepath.Join(a.WorkspaceRoot, ".jagent", "plugins")
	homeRoot := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writePluginDir(t, wsRoot, "shared", `{"name":"shared","description":"ws"}`)
	writePluginDir(t, homeRoot, "shared", `{"name":"shared","description":"home"}`)
	writePluginDir(t, homeRoot, "good", `{"name":"good"}`)
	writePluginDir(t, homeRoot, "broken", `{"name":"broken","main":"/abs/x","runtime":"exec"}`)

	ok := a.LoadPlugins()
	if len(a.Plugins) != 3 {
		t.Fatalf("plugins = %d, want 3", len(a.Plugins))
	}
	if len(ok) != 2 {
		t.Fatalf("ok plugins = %d, want 2", len(ok))
	}
	source := a.PluginServerSource()
	if len(source) != 0 {
		t.Fatalf("unexpected server source %+v", source)
	}
	list := a.PluginList()
	var broken *PluginInfo
	for i := range list {
		if list[i].Name == "broken" {
			broken = &list[i]
		}
		if list[i].Name == "shared" && list[i].Description != "ws" {
			t.Fatalf("workspace plugin not preferred: %+v", list[i])
		}
	}
	if broken == nil || broken.State != PluginStateInvalid || len(broken.Diagnostics) == 0 {
		t.Fatalf("broken plugin = %+v", broken)
	}
}

// TestLoadPluginsMergesComponents 检查插件带来的技能与子代理出现在应用状态
// 里，且 MCP 服务器只在内存合并、不进配置。
func TestLoadPluginsMergesComponents(t *testing.T) {
	a := zzCoverApp(t)
	a.WorkspaceRoot = t.TempDir()
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writePluginDir(t, root, "demo", `{"name":"demo","skills":"skills","agents":"agents","mcpServers":{"demo":{"command":"npx","args":["-y","demo-mcp"]}}}`)
	pluginDir := filepath.Join(root, "demo")
	if err := os.MkdirAll(filepath.Join(pluginDir, "skills", "plug"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "skills", "plug", "SKILL.md"), []byte("---\nname: plug\ndescription: 插件技能\n---\n正文"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pluginDir, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "agents", "helper.md"), []byte("---\nname: helper\ndescription: 插件子代理\ntype: general\n---\n正文"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.LoadPlugins()
	// MCP 服务器与代码共用信任闸门：信任后才并入。
	a.PluginTrust = []string{config.PluginTrustKey("demo", "0.0.0")}
	a.LoadSkills()
	a.LoadAgentDefs()

	if _, ok := a.skillByName("plug"); !ok {
		t.Fatalf("plugin skill not loaded: %+v", a.Skills)
	}
	if _, ok := a.agentByName("helper"); !ok {
		t.Fatalf("plugin agent not loaded: %+v", a.Agents)
	}
	merged, diags := a.mergedMCPServers()
	if len(diags) != 0 {
		t.Fatalf("diagnostics = %+v", diags)
	}
	if len(merged) != 1 || merged[0].Name != "demo" {
		t.Fatalf("merged servers = %+v", merged)
	}
	if len(a.McpServers) != 0 {
		t.Fatalf("plugin server written into config: %+v", a.McpServers)
	}
	if src := a.PluginServerSource(); src["demo"] != "demo" {
		t.Fatalf("server source = %+v", src)
	}
	if servers := a.PluginServers(); len(servers) != 1 {
		t.Fatalf("plugin servers = %+v", servers)
	}
}

// TestSkillsTextMarksPluginSource 检查 /skills 给插件带来的技能与子代理标出
// 来源，非插件条目保持原样。
func TestSkillsTextMarksPluginSource(t *testing.T) {
	a := zzCoverApp(t)
	a.WorkspaceRoot = t.TempDir()
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writePluginDir(t, root, "demo", `{"name":"demo","skills":"skills","agents":"agents"}`)
	pluginDir := filepath.Join(root, "demo")
	if err := os.MkdirAll(filepath.Join(pluginDir, "skills", "plug"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "skills", "plug", "SKILL.md"), []byte("---\nname: plug\n---\nbody"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pluginDir, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "agents", "helper.md"), []byte("---\nname: helper\ntype: general\n---\nbody"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.LoadPlugins()
	a.LoadSkills()
	a.LoadAgentDefs()

	text := a.skillsText()
	if !strings.Contains(text, "`plug`（插件 demo）") {
		t.Fatalf("skill source not marked:\n%s", text)
	}
	if !strings.Contains(text, "`helper`（插件 demo）") {
		t.Fatalf("agent source not marked:\n%s", text)
	}
	if !strings.Contains(text, "`general`（general）") {
		t.Fatalf("builtin agent should have no plugin tag:\n%s", text)
	}
}

// TestMergedMCPConfigWins 检查配置里的服务器与插件同名时配置胜出并记诊断。
func TestMergedMCPConfigWins(t *testing.T) {
	a := zzCoverApp(t)
	a.WorkspaceRoot = t.TempDir()
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writePluginDir(t, root, "demo", `{"name":"demo","mcpServers":{"shared":{"command":"plugin-cmd"}}}`)
	a.McpServers = []McpServerConfig{{Name: "shared", Command: "config-cmd", Enabled: true}}
	a.LoadPlugins()
	// 插件声明的 MCP 服务器要先过信任闸门才会参与合并。
	a.PluginTrust = []string{config.PluginTrustKey("demo", "0.0.0")}
	merged, diags := a.mergedMCPServers()
	if len(merged) != 1 || merged[0].Command != "config-cmd" {
		t.Fatalf("merged = %+v", merged)
	}
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %+v", diags)
	}
	// 配置胜出的那条不算「插件带来的服务器」，否则设置页会把同一个名字
	// 在 MCP 分区与插件分区各提一次。
	if servers := a.PluginServers(); len(servers) != 0 {
		t.Fatalf("duplicate-named plugin server still listed: %+v", servers)
	}
}

// TestPluginsText 检查 /plugins 输出包含插件、状态与诊断。
func TestPluginsText(t *testing.T) {
	a := zzCoverApp(t)
	if text := a.pluginsText(); !strings.Contains(text, "没有发现插件") {
		t.Fatalf("empty plugins text = %q", text)
	}
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writePluginDir(t, root, "good", `{"name":"good","description":"演示"}`)
	writePluginDir(t, root, "bad", `{"name":"bad","runtime":"python","main":"m.py"}`)
	a.LoadPlugins()
	text := a.pluginsText()
	for _, want := range []string{"good", "bad", "正常", "清单非法", "runtime"} {
		if !strings.Contains(text, want) {
			t.Fatalf("plugins text missing %q:\n%s", want, text)
		}
	}
}

// TestCommandPluginsReload 检查 /plugins reload 会重扫并让新插件出现。
func TestCommandPluginsReload(t *testing.T) {
	a := zzCoverApp(t)
	a.RunCommand("/plugins", "")
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writePluginDir(t, root, "late", `{"name":"late"}`)
	a.RunCommand("/plugins", "reload")
	found := false
	for _, p := range a.Plugins {
		if p.Name == "late" {
			found = true
		}
	}
	if !found {
		t.Fatalf("plugin added after reload not discovered: %+v", a.Plugins)
	}
}

// TestPluginLabels 检查状态与来源的中文标签。
func TestPluginLabels(t *testing.T) {
	cases := map[string]string{
		PluginStateOK:           "正常",
		PluginStateInvalid:      "清单非法",
		PluginStateIncompatible: "版本不兼容",
	}
	for state, want := range cases {
		if got := PluginStateLabel(state); got != want {
			t.Fatalf("label(%s) = %q, want %q", state, got, want)
		}
	}
	if PluginScopeLabel("workspace") != "工作区" || PluginScopeLabel("user") != "用户" {
		t.Fatal("scope labels wrong")
	}
}
