package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPluginsSettingsView 检查设置 → 插件分区只读展示插件、状态与来源，
// 不出现任何会写入配置的按钮，且与 /plugins 内容同源。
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

	for _, want := range []string{"插件", "demo", "1.2.3", "演示插件", "用户", "正常", "1 个 MCP 服务器", "来自 demo"} {
		if !tt.HasText(want) {
			t.Fatalf("插件分区缺少 %q，实际文本 %q", want, tt.Texts())
		}
	}
	if tt.HasText("添加服务器") || tt.HasText("保存") {
		t.Fatalf("插件分区出现了可写控件：%q", tt.Texts())
	}
	if len(a.McpServers) != 0 {
		t.Fatalf("插件服务器被写进配置：%+v", a.McpServers)
	}
}
