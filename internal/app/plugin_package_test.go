package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jagent/internal/plugins"
)

// TestPluginPackAndInstallAcrossDevices 模拟两台 JAgent 设备：设备 A 把本地
// 插件打包成 .jat，设备 B 导入该 .jat 后立即发现插件、加载技能与设置项。
func TestPluginPackAndInstallAcrossDevices(t *testing.T) {
	// 设备 A：创建一个完整插件并加载。
	deviceA := trustTestApp(t)
	pluginDirA := filepath.Join(deviceA.HomeDir, ".jagent", "plugins", "share-demo")
	if err := os.MkdirAll(filepath.Join(pluginDirA, "skills", "greet"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"name": "share-demo",
		"version": "1.0.0",
		"description": "跨设备分享测试",
		"skills": "skills",
		"settings": [{"key": "model", "type": "model", "title": "模型"}],
		"settingsUI": {"title": "分享插件", "icon": "sparkles", "entries": ["settings", "sidebar", "topRight"]}
	}`
	if err := os.WriteFile(filepath.Join(pluginDirA, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDirA, "skills", "greet", "SKILL.md"),
		[]byte("---\nname: greet\ndescription: 打招呼\n---\n你好"), 0o644); err != nil {
		t.Fatal(err)
	}
	deviceA.LoadPlugins()

	// 设备 A 打包成 .jat。
	jatPath := filepath.Join(t.TempDir(), "share-demo-1.0.0.jat")
	packInfo, err := deviceA.PackPlugin("share-demo", jatPath)
	if err != nil {
		t.Fatalf("PackPlugin: %v", err)
	}
	if packInfo.Files != 2 {
		t.Fatalf("打包文件数 = %d, want 2", packInfo.Files)
	}
	if deviceA.PluginNoticeBad || !strings.Contains(deviceA.PluginNotice, "share-demo") {
		t.Fatalf("打包提示异常：bad=%v text=%q", deviceA.PluginNoticeBad, deviceA.PluginNotice)
	}

	// 设备 B：全新用户目录，导入该 .jat 插件包。
	deviceB := trustTestApp(t)
	res, err := deviceB.InstallPluginPackage(jatPath)
	if err != nil {
		t.Fatalf("InstallPluginPackage: %v", err)
	}
	if res.Name != "share-demo" || res.Version != "1.0.0" || res.Replaced {
		t.Fatalf("res = %+v", res)
	}
	if len(deviceB.Plugins) != 1 || deviceB.Plugins[0].Name != "share-demo" || !deviceB.Plugins[0].Usable() {
		t.Fatalf("设备 B 未正确发现插件：%+v", deviceB.Plugins)
	}
	// 技能应已并入设备 B。
	foundSkill := false
	for _, s := range deviceB.Skills {
		if s.Name == "greet" {
			foundSkill = true
			break
		}
	}
	if !foundSkill {
		t.Fatalf("安装后技能未自动加载：%+v", deviceB.Skills)
	}
	// 三个入口都应立即生效。
	for _, slot := range []string{PluginEntrySettings, PluginEntrySidebar, PluginEntryTopRight} {
		entries := deviceB.PluginEntries(slot)
		if len(entries) != 1 || entries[0].Title != "分享插件" {
			t.Fatalf("slot %s entries = %+v", slot, entries)
		}
	}
}

// TestHandleDroppedFilesInstallsJat 验证拖放 .jat 文件直接安装插件，普通文件仍
// 走聊天附件，两者混合拖放时互不干扰。
func TestHandleDroppedFilesInstallsJat(t *testing.T) {
	a := trustTestApp(t)
	src := filepath.Join(t.TempDir(), "drop-demo")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "plugin.json"), []byte(`{"name":"drop-demo","version":"0.2.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	jatPath := filepath.Join(t.TempDir(), "drop-demo.jat")
	if _, err := plugins.Pack(src, jatPath); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(notePath, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.HandleDroppedFiles([]string{jatPath, notePath})
	if len(a.Plugins) != 1 || a.Plugins[0].Name != "drop-demo" {
		t.Fatalf("拖放 .jat 后未安装插件：%+v", a.Plugins)
	}
	if len(a.Attachments) != 1 || a.Attachments[0].Path != notePath {
		t.Fatalf("普通文件应成为附件，实际 %+v", a.Attachments)
	}
}

// TestCommandPluginsInstallAndPack 验证 /plugins pack 与 /plugins install 命令。
func TestCommandPluginsInstallAndPack(t *testing.T) {
	a := trustTestApp(t)
	dir := filepath.Join(a.HomeDir, ".jagent", "plugins", "cmd-demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"name":"cmd-demo","version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a.LoadPlugins()

	jatPath := filepath.Join(t.TempDir(), "cmd-demo.jat")
	a.RunCommand("/plugins", "pack cmd-demo "+jatPath)
	if _, err := os.Stat(jatPath); err != nil {
		t.Fatalf("/plugins pack 未产出文件：%v", err)
	}

	b := trustTestApp(t)
	b.RunCommand("/plugins", "install "+jatPath)
	if len(b.Plugins) != 1 || b.Plugins[0].Name != "cmd-demo" {
		t.Fatalf("/plugins install 未安装插件：%+v", b.Plugins)
	}
}
