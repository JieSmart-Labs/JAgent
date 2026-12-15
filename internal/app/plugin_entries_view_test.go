package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"jagent/internal/app"
	"jagent/internal/config"

	"github.com/egoist/mygo/ui/richtext"
)

// TestPluginEntryPointsAllAndSelective 验证插件可在设置页左栏、左侧导航栏与
// 右上角图标区全部或选择性注册设置入口，点击后直接打开该插件的设置页。
func TestPluginEntryPointsAllAndSelective(t *testing.T) {
	a, tt := newTester(t)
	a.Providers = []app.ProviderConfig{{
		ID:       "openai",
		Name:     "OpenAI",
		Protocol: config.ProtocolOpenAIChat,
		Models:   []app.ModelConfig{{ID: "gpt-4o", Name: "GPT-4o"}},
	}}
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")

	// all-entries：三个位置全部注册。
	writeTestPlugin(t, root, "all-entries", `{
		"name": "all-entries",
		"version": "1.0.0",
		"description": "全入口插件",
		"settings": [
			{"key": "model", "type": "model", "title": "插件模型"},
			{"key": "enabled", "type": "bool", "title": "自动启用", "default": true}
		],
		"settingsUI": {
			"title": "全入口助手",
			"icon": "sparkles",
			"entries": ["settings", "sidebar", "topRight"]
		}
	}`)
	// only-topright：只在右上角注册，且关闭插件项内联设置。
	writeTestPlugin(t, root, "only-topright", `{
		"name": "only-topright",
		"version": "1.0.0",
		"settings": [{"key": "note", "type": "string", "title": "备注"}],
		"settingsUI": {
			"title": "右上快捷",
			"icon": "lightbulb",
			"entries": ["topRight"],
			"inline": false
		}
	}`)
	a.LoadPlugins()

	tt.Frame()
	// 1. 左侧导航只应包含「全入口助手」，不应包含只声明 topRight 的「右上快捷」。
	sidebarEntries := a.PluginEntries(app.PluginEntrySidebar)
	if len(sidebarEntries) != 1 || sidebarEntries[0].Name != "all-entries" {
		t.Fatalf("sidebar entries = %+v", sidebarEntries)
	}
	if topRightEntries := a.PluginEntries(app.PluginEntryTopRight); len(topRightEntries) != 2 {
		t.Fatalf("topRight entries = %+v", topRightEntries)
	}
	if !tt.HasText("全入口助手") {
		t.Fatalf("侧栏缺少全入口插件：%q", tt.Texts())
	}
	// 2. 点击右上角图标「右上快捷」直接打开 only-topright 设置页。
	if err := tt.Click("右上快捷"); err != nil {
		t.Fatalf("右上角缺少「右上快捷」图标按钮：%v", err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.SettingsOpen || a.SettingsPlugin != "only-topright" {
		t.Fatalf("点击右上角图标应打开 only-topright 设置页：open=%v plugin=%q", a.SettingsOpen, a.SettingsPlugin)
	}
	// 未声明 settings 左栏入口时应提供「返回插件」按钮与自身设置项。
	if !tt.HasText("返回插件") || !tt.HasText("备注") {
		t.Fatalf("插件独立设置页缺少预期元素：%q", tt.Texts())
	}

	// 3. 设置页左栏只应有「全入口助手」，没有「only-topright」；点开后展示 model 与 bool 设置。
	if settingsEntries := a.PluginEntries(app.PluginEntrySettings); len(settingsEntries) != 1 || settingsEntries[0].Name != "all-entries" {
		t.Fatalf("settings entries = %+v", settingsEntries)
	}
	if err := tt.Click("全入口助手"); err != nil {
		t.Fatalf("设置页左栏缺少「全入口助手」入口：%v", err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.SettingsPlugin != "all-entries" {
		t.Fatalf("SettingsPlugin = %q, want all-entries", a.SettingsPlugin)
	}
	for _, want := range []string{"全入口助手", "插件模型", "自动启用", app.PluginModelFollowLabel} {
		if !tt.HasText(want) {
			t.Fatalf("全入口插件设置页缺少 %q，实际 %q", want, tt.Texts())
		}
	}
}

// TestPluginItemCollapsibleSettingsAndInstallEntry 验证设置 → 插件页：
//   - 有「安装插件」与「打包」入口；
//   - 声明了 settings 且允许内联的插件卡片默认收起，点「设置」展开、再点「收起设置」收起；
//   - 显式 inline: false 或无 settings 的插件卡片不出现内联设置按钮。
func TestPluginItemCollapsibleSettingsAndInstallEntry(t *testing.T) {
	a, tt := newTester(t)
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")

	writeTestPlugin(t, root, "with-inline", `{
		"name": "with-inline",
		"version": "1.0.0",
		"settings": [{"key": "autoRun", "type": "bool", "title": "开机自启", "default": false}]
	}`)
	writeTestPlugin(t, root, "no-inline", `{
		"name": "no-inline",
		"version": "1.0.0",
		"settings": [{"key": "secretOpt", "type": "string", "title": "隐藏选项"}],
		"settingsUI": {"inline": false}
	}`)
	a.LoadPlugins()

	a.OpenSettingsTab(settingsPlugins)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{"安装插件", "重新扫描", "打包", "with-inline", "no-inline"} {
		if !tt.HasText(want) {
			t.Fatalf("插件分区缺少 %q，实际 %q", want, tt.Texts())
		}
	}
	// 默认收起：未点击展开前不应看到具体设置项。
	if tt.HasText("开机自启") {
		t.Fatalf("插件设置默认应当收起：%q", tt.Texts())
	}
	if tt.HasText("隐藏选项") {
		t.Fatalf("inline=false 的插件不应内联展开设置：%q", tt.Texts())
	}
	// inline=false 的插件不应有展开设置按钮。
	if err := tt.Click("展开设置：no-inline"); err == nil {
		t.Fatal("inline=false 的插件不应有展开设置按钮")
	}

	// 点击 with-inline 的「设置」按钮展开。
	if err := tt.Click("展开设置：with-inline"); err != nil {
		t.Fatalf("未找到 with-inline 的展开设置按钮：%v", err)
	}
	tt.Frame()
	if !tt.HasText("开机自启") || !tt.HasText("收起设置") {
		t.Fatalf("展开后应显示「开机自启」与「收起设置」，实际 %q", tt.Texts())
	}

	// 再次点击收起。
	if err := tt.Click("收起设置：with-inline"); err != nil {
		t.Fatalf("未找到 with-inline 的收起设置按钮：%v", err)
	}
	tt.Frame()
	if tt.HasText("开机自启") {
		t.Fatalf("收起后不应继续显示「开机自启」：%q", tt.Texts())
	}
}

// TestPluginsSettingsEmptyHasInstallButton 验证还没有插件时空态页也有安装入口。
func TestPluginsSettingsEmptyHasInstallButton(t *testing.T) {
	a, tt := newTester(t)
	a.OpenSettingsTab(settingsPlugins)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{"还没有插件", "安装插件 (.jat)", "安装插件"} {
		if !tt.HasText(want) {
			t.Fatalf("空态插件分区缺少 %q，实际 %q", want, tt.Texts())
		}
	}
}

// TestBuiltinPluginCreatorViewAndJatInstallDialog 验证：
//   - 内置 plugin-creator 在设置页显示「内置」标签、可展开设置、无「卸载」按钮；
//   - 自动识别到的 .jat 会弹出安装确认框，点「安装」后立即安装并出现在插件列表。
func TestBuiltinPluginCreatorViewAndJatInstallDialog(t *testing.T) {
	a, tt := newTester(t)
	t.Cleanup(a.StopPlugins)
	a.EnsureBuiltinPlugins()
	a.LoadPlugins()

	a.OpenSettingsTab(settingsPlugins)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{"plugin-creator", "内置", "打包", "停用"} {
		if !tt.HasText(want) {
			t.Fatalf("内置插件视图缺少 %q，实际 %q", want, tt.Texts())
		}
	}
	if err := tt.Click("卸载「plugin-creator」"); err == nil {
		t.Fatal("内置插件不应出现卸载按钮")
	}
	if err := tt.Click("展开设置：plugin-creator"); err != nil {
		t.Fatalf("内置插件应可展开设置：%v", err)
	}
	tt.Frame()
	if !tt.HasText("默认输出目录") || !tt.HasText("辅助模型") {
		t.Fatalf("展开内置插件设置后缺少预期设置项：%q", tt.Texts())
	}

	// 准备一个外部 .jat 并触发自动识别安装确认框。
	src := filepath.Join(t.TempDir(), "ext-jat")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "plugin.json"),
		[]byte(`{"name":"ext-jat","version":"1.0.0","description":"外部自动识别测试"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	jatPath := filepath.Join(t.TempDir(), "ext-jat.jat")
	a2, _ := newTester(t)
	extDir := filepath.Join(a2.HomeDir, ".jagent", "plugins", "ext-jat")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "plugin.json"),
		[]byte(`{"name":"ext-jat","version":"1.0.0","description":"外部自动识别测试"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a2.LoadPlugins()
	if _, err := a2.PackPlugin("ext-jat", jatPath); err != nil {
		t.Fatalf("PackPlugin: %v", err)
	}

	a.QueueJatInstall(jatPath, false)
	a.FlushPendingJat()
	tt.Frame()
	if !tt.HasText("安装插件「ext-jat」？") || !tt.HasText("外部自动识别测试") {
		t.Fatalf("未渲染 .jat 安装确认框：%q", tt.Texts())
	}
	if err := tt.Click("安装"); err != nil {
		t.Fatalf("点击确认框「安装」失败：%v", err)
	}
	tt.Frame()
	if _, ok := a.PluginByName("ext-jat"); !ok {
		t.Fatalf("点击安装后未安装 ext-jat：%+v", a.Plugins)
	}
}

// TestPluginAtMentionPopupView 验证在输入框键入 @ 唤出补全浮层时，只有清单声明
// mention 的插件出现在列表中，未声明的插件不出现，点击后插入 @插件名。
func TestPluginAtMentionPopupView(t *testing.T) {
	a, tt := newTester(t)
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writeTestPlugin(t, root, "summon-me", `{
		"name": "summon-me",
		"version": "1.0.0",
		"description": "可通过 @ 唤出",
		"mention": {"enabled": true, "icon": "sparkles"}
	}`)
	writeTestPlugin(t, root, "hide-me", `{
		"name": "hide-me",
		"version": "1.0.0",
		"description": "不通过 @ 唤出"
	}`)
	a.LoadPlugins()

	a.Doc.SetText(richtext.NewText("@"))
	a.Doc.Edit(func(e *richtext.Edit) { e.Select(1, 1) })
	tt.Frame()

	if !tt.HasText("summon-me") || !tt.HasText("可通过 @ 唤出") || !tt.HasText("插件") {
		t.Fatalf("@ 补全浮层缺少声明了 mention 的插件：%q", tt.Texts())
	}
	if tt.HasText("hide-me") {
		t.Fatalf("未声明 mention 的插件不应出现在 @ 补全浮层：%q", tt.Texts())
	}
}

func writeTestPlugin(t *testing.T, pluginsRoot, name, manifest string) {
	t.Helper()
	dir := filepath.Join(pluginsRoot, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}
