package app

import (
	"testing"

	"jagent/internal/plugins"
)

// 插件设置项的 app 层测试：写入校验、越权拒绝、生效值合并。

// settingsTestApp 造一个带一个声明了设置项的插件的应用。
func settingsTestApp(t *testing.T) *App {
	t.Helper()
	a := trustTestApp(t)
	a.Plugins = []plugins.Plugin{{
		Name:  "demo",
		State: plugins.StateOK,
		Manifest: plugins.Manifest{
			Name:    "demo",
			Version: "1.0.0",
			Settings: []plugins.SettingSpec{
				{Key: "autoOpen", Type: plugins.SettingBool, Title: "自动打开", Default: true},
				{Key: "keepCount", Type: plugins.SettingInt, Title: "保留份数", Default: 0, Min: 0, Max: 10},
				{Key: "outputDir", Type: plugins.SettingPath, Title: "输出目录", Default: ""},
			},
		},
	}}
	return a
}

// TestSetPluginSettingWrites 检查写入后能读回，且插件激活时拿到新值。
func TestSetPluginSettingWrites(t *testing.T) {
	a := settingsTestApp(t)
	if err := a.SetPluginSetting("demo", "autoOpen", false); err != nil {
		t.Fatal(err)
	}
	if err := a.SetPluginSetting("demo", "keepCount", 5); err != nil {
		t.Fatal(err)
	}
	values := a.pluginSettingsFor(a.Plugins[0])
	if values["autoOpen"] != false {
		t.Fatalf("autoOpen = %v", values["autoOpen"])
	}
	if values["keepCount"] != 5 {
		t.Fatalf("keepCount = %v", values["keepCount"])
	}
	// 没设置过的项用默认值。
	if values["outputDir"] != "" {
		t.Fatalf("outputDir = %v", values["outputDir"])
	}
}

// TestSetPluginSettingRejectsUndeclared 检查写入未声明的键被拒。
func TestSetPluginSettingRejectsUndeclared(t *testing.T) {
	a := settingsTestApp(t)
	if err := a.SetPluginSetting("demo", "nope", true); err == nil {
		t.Fatal("未声明的键应当被拒绝")
	}
}

// TestSetPluginSettingRejectsWrongType 检查类型不匹配被拒。
func TestSetPluginSettingRejectsWrongType(t *testing.T) {
	a := settingsTestApp(t)
	// autoOpen 是 bool，塞字符串应被拒。
	if err := a.SetPluginSetting("demo", "autoOpen", "yes"); err == nil {
		t.Fatal("类型不对应当被拒绝")
	}
	// keepCount 是 int，塞 bool 应被拒。
	if err := a.SetPluginSetting("demo", "keepCount", true); err == nil {
		t.Fatal("int 项塞 bool 应当被拒绝")
	}
}

// TestSetPluginSettingClampsInt 检查越界的 int 被夹到区间内，不是报错。
func TestSetPluginSettingClampsInt(t *testing.T) {
	a := settingsTestApp(t)
	if err := a.SetPluginSetting("demo", "keepCount", 999); err != nil {
		t.Fatal(err)
	}
	values := a.pluginSettingsFor(a.Plugins[0])
	if values["keepCount"] != 10 {
		t.Fatalf("越界值应夹到上限 10，实际 %v", values["keepCount"])
	}
}

// TestPluginSettingViews 检查设置页视图带出声明与生效值。
func TestPluginSettingViews(t *testing.T) {
	a := settingsTestApp(t)
	if err := a.SetPluginSetting("demo", "outputDir", "/tmp/reports"); err != nil {
		t.Fatal(err)
	}
	infos := a.PluginList()
	if len(infos) != 1 {
		t.Fatalf("插件数 = %d", len(infos))
	}
	settings := infos[0].Settings
	if len(settings) != 3 {
		t.Fatalf("设置项数 = %d", len(settings))
	}
	// 顺序与声明一致，值已合并。
	byKey := map[string]PluginSetting{}
	for _, s := range settings {
		byKey[s.Key] = s
	}
	if byKey["outputDir"].Value != "/tmp/reports" {
		t.Fatalf("outputDir 值 = %v", byKey["outputDir"].Value)
	}
	if byKey["autoOpen"].Value != true {
		t.Fatalf("autoOpen 默认值 = %v", byKey["autoOpen"].Value)
	}
}

// TestPluginSettingTextBufferStable 检查编辑缓冲区跨帧是同一个地址，且保存后
// 被回填成规范化值。
func TestPluginSettingTextBufferStable(t *testing.T) {
	a := settingsTestApp(t)
	first := a.PluginSettingText("demo", "outputDir", "/initial")
	second := a.PluginSettingText("demo", "outputDir", "/ignored")
	if first != second {
		t.Fatal("同一设置项的缓冲区应当是同一个地址")
	}
	if *first != "/initial" {
		t.Fatalf("首个值 = %q", *first)
	}
	// 保存后回填。
	if err := a.SetPluginSetting("demo", "outputDir", "/saved"); err != nil {
		t.Fatal(err)
	}
	a.SetPluginSettingValue("demo", "outputDir", "/saved")
	if *first != "/saved" {
		t.Fatalf("保存后缓冲区 = %q", *first)
	}
}
