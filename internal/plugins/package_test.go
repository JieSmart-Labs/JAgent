package plugins

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestManifestSettingsUIAndModelSetting 覆盖 settingsUI 入口组合、inline 默认与
// 显式关闭，以及 model 类型设置项的解析与规范化。
func TestManifestSettingsUIAndModelSetting(t *testing.T) {
	dir := t.TempDir()
	raw := `{
		"name": "demo",
		"version": "1.2.0",
		"settings": [
			{"key": "model", "type": "model", "title": "推理模型"},
			{"key": "fallbackModel", "type": "model", "default": "openai/gpt-4o"}
		],
		"settingsUI": {
			"title": "演示入口",
			"icon": "Sparkles",
			"entries": ["settings", "sidebar", "topRight", "sidebar"],
			"inline": false
		}
	}`
	m, state, diags := ParseManifest("demo", dir, []byte(raw))
	if state != StateOK {
		t.Fatalf("state = %s, diags = %+v", state, diags)
	}
	if len(diags) != 0 {
		t.Fatalf("不应有警告，实际 %+v", diags)
	}
	if m.SettingsDisplayTitle() != "演示入口" || m.SettingsUI.Icon != "sparkles" {
		t.Fatalf("settingsUI = %+v", m.SettingsUI)
	}
	if len(m.SettingsUI.Entries) != 3 {
		t.Fatalf("去重后应有 3 个入口，实际 %v", m.SettingsUI.Entries)
	}
	for _, slot := range SettingsEntrySlots {
		if !m.HasSettingsEntry(slot) {
			t.Fatalf("缺少入口 %s", slot)
		}
	}
	if m.HasInlineSettings() {
		t.Fatal("显式设置 inline: false 时不应展示内联设置")
	}

	resolved := ResolveSettings(m.Settings, map[string]any{
		"model": "  anthropic/claude-sonnet  ",
	})
	if resolved["model"] != "anthropic/claude-sonnet" {
		t.Fatalf("model = %v", resolved["model"])
	}
	if resolved["fallbackModel"] != "openai/gpt-4o" {
		t.Fatalf("fallbackModel = %v", resolved["fallbackModel"])
	}
	// 默认未写 inline 但声明了 settings，应自动允许在插件项展开设置。
	m2, state2, _ := ParseManifest("demo", dir, []byte(`{
		"name": "demo",
		"settings": [{"key": "model", "type": "model"}]
	}`))
	if state2 != StateOK || !m2.HasInlineSettings() {
		t.Fatalf("默认应开启内联设置：state=%s inline=%v", state2, m2.HasInlineSettings())
	}
	if m2.SettingsDisplayTitle() != "demo" {
		t.Fatalf("默认标题应回落到插件名，实际 %q", m2.SettingsDisplayTitle())
	}

	// 非法入口位置应判清单非法。
	_, badState, badDiags := ParseManifest("demo", dir, []byte(`{
		"name": "demo",
		"settingsUI": {"entries": ["unknownArea"]}
	}`))
	if badState != StateInvalid || len(badDiags) == 0 {
		t.Fatalf("非法入口应判 invalid：state=%s diags=%+v", badState, badDiags)
	}
}

// TestManifestMentionConfig 验证 plugin.json 的 mention 字段：默认关闭、布尔
// 开关、对象形态自定义别名/说明/图标/提示词，以及非法值报错。
func TestManifestMentionConfig(t *testing.T) {
	dir := t.TempDir()

	// 1. 未写 mention 默认关闭。
	mOff, stOff, _ := ParseManifest("demo", dir, []byte(`{"name":"demo","description":"默认插件"}`))
	if stOff != StateOK || mOff.Mention.Enabled {
		t.Fatalf("默认 mention 应关闭：state=%s mention=%+v", stOff, mOff.Mention)
	}

	// 2. 布尔 true：继承插件名、描述与 settingsUI 图标。
	mBool, stBool, diagsBool := ParseManifest("demo", dir, []byte(`{
		"name": "demo",
		"description": "演示说明",
		"settingsUI": {"icon": "sparkles"},
		"mention": true
	}`))
	if stBool != StateOK || len(diagsBool) != 0 {
		t.Fatalf("mention=true 解析异常：state=%s diags=%+v", stBool, diagsBool)
	}
	if !mBool.Mention.Enabled || mBool.MentionName() != "demo" || mBool.Mention.Description != "演示说明" || mBool.Mention.Icon != "sparkles" {
		t.Fatalf("mention=true = %+v", mBool.Mention)
	}

	// 3. 对象形态：支持自定义别名、图标、说明与提示词。
	mObj, stObj, diagsObj := ParseManifest("demo", dir, []byte(`{
		"name": "demo",
		"mention": {
			"name": "my-alias",
			"description": "快捷别名",
			"icon": "Terminal",
			"prompt": "优先调用本插件工具"
		}
	}`))
	if stObj != StateOK || len(diagsObj) != 0 {
		t.Fatalf("mention 对象解析异常：state=%s diags=%+v", stObj, diagsObj)
	}
	if !mObj.Mention.Enabled || mObj.MentionName() != "my-alias" || mObj.Mention.Icon != "terminal" || mObj.Mention.Prompt != "优先调用本插件工具" {
		t.Fatalf("mention obj = %+v", mObj.Mention)
	}

	// 4. 对象显式 enabled: false 应关闭。
	mDis, stDis, _ := ParseManifest("demo", dir, []byte(`{"name":"demo","mention":{"enabled":false,"name":"nope"}}`))
	if stDis != StateOK || mDis.Mention.Enabled {
		t.Fatalf("enabled=false 应关闭：state=%s mention=%+v", stDis, mDis.Mention)
	}

	// 5. 非法别名与非法类型均判 invalid。
	for _, raw := range []string{
		`{"name":"demo","mention":"yes"}`,
		`{"name":"demo","mention":{"name":"Bad Name!"}}`,
	} {
		if _, st, _ := ParseManifest("demo", dir, []byte(raw)); st != StateInvalid {
			t.Fatalf("非法 mention %s 应判 invalid，实际 %s", raw, st)
		}
	}
}

// TestPackInspectInstallRoundTrip 验证打包为 .jat、检视与安装到另一目标目录
// 的完整闭环，包括子目录文件与可执行权限位保留、忽略 .git/.DS_Store。
func TestPackInspectInstallRoundTrip(t *testing.T) {
	src := filepath.Join(t.TempDir(), "my-tool")
	if err := os.MkdirAll(filepath.Join(src, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "skills", "hello"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"my-tool","version":"1.0.0","description":"可分享插件","skills":"skills","main":"bin/run","runtime":"exec"}`
	if err := os.WriteFile(filepath.Join(src, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "bin", "run"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "skills", "hello", "SKILL.md"), []byte("# Hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".DS_Store"), []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	jatPath := filepath.Join(t.TempDir(), "my-tool-1.0.0.jat")
	packInfo, err := Pack(src, jatPath)
	if err != nil {
		t.Fatalf("Pack: %v", err)
	}
	if packInfo.Manifest.Name != "my-tool" || packInfo.Files != 3 {
		t.Fatalf("packInfo = %+v", packInfo)
	}

	inspected, err := InspectPackage(jatPath)
	if err != nil {
		t.Fatalf("InspectPackage: %v", err)
	}
	if inspected.State != StateOK || inspected.Manifest.Version != "1.0.0" || inspected.Files != 3 {
		t.Fatalf("inspected = %+v", inspected)
	}

	targetRoot := filepath.Join(t.TempDir(), "plugins")
	res, err := InstallPackage(jatPath, targetRoot)
	if err != nil {
		t.Fatalf("InstallPackage: %v", err)
	}
	if res.Name != "my-tool" || res.Version != "1.0.0" || res.Replaced {
		t.Fatalf("res = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(res.Dir, "skills", "hello", "SKILL.md")); err != nil {
		t.Fatalf("缺少技能文件：%v", err)
	}
	if _, err := os.Stat(filepath.Join(res.Dir, ".DS_Store")); !os.IsNotExist(err) {
		t.Fatal(".DS_Store 不应被打包")
	}
	if _, err := os.Stat(filepath.Join(res.Dir, ".git")); !os.IsNotExist(err) {
		t.Fatal(".git 不应被打包")
	}
	if runtime.GOOS != "windows" {
		binInfo, err := os.Stat(filepath.Join(res.Dir, "bin", "run"))
		if err != nil {
			t.Fatal(err)
		}
		if binInfo.Mode()&0o111 == 0 {
			t.Fatalf("可执行位丢失：mode=%o", binInfo.Mode())
		}
	}

	// 同名再安装应标记 Replaced=true。
	res2, err := InstallPackage(jatPath, targetRoot)
	if err != nil {
		t.Fatalf("第二次 InstallPackage: %v", err)
	}
	if !res2.Replaced {
		t.Fatal("覆盖安装应返回 Replaced=true")
	}
}

// TestPackageRequiresJatExtension 检查打包与安装都强制 .jat 后缀。
func TestPackageRequiresJatExtension(t *testing.T) {
	src := filepath.Join(t.TempDir(), "demo")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "plugin.json"), []byte(`{"name":"demo"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Pack(src, filepath.Join(t.TempDir(), "demo.zip")); err == nil || !strings.Contains(err.Error(), ".jat") {
		t.Fatalf("非 .jat 后缀应失败，实际 %v", err)
	}
	if _, err := InstallPackage(filepath.Join(t.TempDir(), "demo.zip"), t.TempDir()); err == nil || !strings.Contains(err.Error(), ".jat") {
		t.Fatalf("安装非 .jat 文件应失败，实际 %v", err)
	}
}

// TestInstallPackageWrapperDir 检查包内套了一层目录的 .jat 也能正常解包安装。
func TestInstallPackageWrapperDir(t *testing.T) {
	jatPath := filepath.Join(t.TempDir(), "wrapped.jat")
	writeCustomZip(t, jatPath, map[string]string{
		"wrapped/plugin.json":       `{"name":"wrapped","version":"2.0.0"}`,
		"wrapped/skills/a/SKILL.md": "# A\n",
		"__MACOSX/._plugin.json":    "junk",
	})
	res, err := InstallPackage(jatPath, t.TempDir())
	if err != nil {
		t.Fatalf("InstallPackage: %v", err)
	}
	if res.Name != "wrapped" || res.Version != "2.0.0" {
		t.Fatalf("res = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(res.Dir, "skills", "a", "SKILL.md")); err != nil {
		t.Fatalf("缺少解压后的文件：%v", err)
	}
}

// TestInstallPackageRejectsUnsafeEntries 检查路径穿越、缺清单与缺入口文件会被拒绝。
func TestInstallPackageRejectsUnsafeEntries(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
	}{
		{
			name: "zip-slip",
			files: map[string]string{
				"plugin.json": `{"name":"evil"}`,
				"../pwn.txt":  "boom",
			},
		},
		{
			name: "missing-manifest",
			files: map[string]string{
				"readme.txt": "hello",
			},
		},
		{
			name: "missing-main",
			files: map[string]string{
				"plugin.json": `{"name":"broken","main":"main.js","runtime":"node"}`,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			jatPath := filepath.Join(t.TempDir(), tc.name+".jat")
			writeCustomZip(t, jatPath, tc.files)
			if _, err := InstallPackage(jatPath, t.TempDir()); err == nil {
				t.Fatalf("用例 %s 应当被拒绝", tc.name)
			}
		})
	}
}

func writeCustomZip(t *testing.T, dst string, files map[string]string) {
	t.Helper()
	f, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
