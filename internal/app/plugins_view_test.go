package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPluginsSettingsView 检查设置 → 插件分区展示插件、状态与来源，并且插件
// 声明的 MCP 服务器在未信任时标为未信任、不显示为「来自 demo」的生效服务器。
func TestPluginsSettingsView(t *testing.T) {
	a, tt := newTester(t)
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"),
		[]byte(`{"name":"demo","version":"1.2.3","description":"演示插件","mcpServers":{"demo-mcp":{"command":"npx"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a.LoadPlugins()

	a.OpenSettingsTab(settingsPlugins)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{"插件", "demo", "1.2.3", "演示插件", "用户", "1 个 MCP 服务器",
		// 只有 MCP 的插件在信任之前显示「未信任」，并提供可点的信任胶囊。
		"未信任", "停用", "卸载"} {
		if !tt.HasText(want) {
			t.Fatalf("插件分区缺少 %q，实际文本 %q", want, tt.Texts())
		}
	}
	// 未信任：它声明的 MCP 服务器不该出现在「生效的插件服务器」一节。
	if tt.HasText("来自 demo") {
		t.Fatalf("未信任插件的 MCP 服务器被当成生效：%q", tt.Texts())
	}
	if len(a.McpServers) != 0 {
		t.Fatalf("插件服务器被写进配置：%+v", a.McpServers)
	}
}

// TestPluginsSettingsViewTrusted 检查信任之后同一个插件带来的 MCP 服务器
// 出现在生效列表里，来源标注为「来自 demo」。
func TestPluginsSettingsViewTrusted(t *testing.T) {
	a, tt := newTester(t)
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"),
		[]byte(`{"name":"demo","version":"1.2.3","mcpServers":{"demo-mcp":{"command":"npx"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a.LoadPlugins()
	a.PluginTrust = []string{"demo@1.2.3"}

	a.OpenSettingsTab(settingsPlugins)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("来自 demo") {
		t.Fatalf("信任后插件服务器没出现在生效列表：%q", tt.Texts())
	}
	if len(a.McpServers) != 0 {
		t.Fatalf("插件服务器被写进配置：%+v", a.McpServers)
	}
}
