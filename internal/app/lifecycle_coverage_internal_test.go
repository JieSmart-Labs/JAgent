package app

import (
	"runtime"
	"testing"

	"jagent/internal/appearance"

	"github.com/egoist/mygo"
)

// TestBootLoadsSavedState 检查启动依次加载配置与偏好。测试进程没有
// UI 循环，Boot 会停在 LoadSettings 的 Theme.SetSource 上；主题源在阻塞前
// 写入，因此等它出现后可以断言此前加载的状态。会话、语音与图标预热在其后，
// 分别由各自的用例覆盖。
func TestBootLoadsSavedState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	workspace := t.TempDir()
	a := NewApp()
	a.WorkspaceRoot = workspace
	a.LaunchRoot = workspace

	suggest := false
	WriteSettings(settingsFile(), AppSettings{
		Theme:       "light",
		Model:       1,
		Workspace:   workspace,
		VoiceLocale: "zh-CN",
		VoiceDevice: "CoreAudio-7",
		VoiceEngine: string(EngineSherpa),
		VoiceMirror: "https://mirror.example",
		SuggestNext: &suggest,
	})

	zzCoverLoadSettingsNoLoop(t, mygo.ThemeLight, a.Boot)

	if a.ConfigFile != LlmConfigFile() || a.SettingsFile != settingsFile() {
		t.Fatalf("config=%q settings=%q", a.ConfigFile, a.SettingsFile)
	}
	if a.Appearance != appearance.Light {
		t.Fatalf("appearance = %d, want light", a.Appearance)
	}
	if a.Model != 1 {
		t.Fatalf("model = %d", a.Model)
	}
	if a.Level != 2 || a.LevelValue != 2 {
		t.Fatalf("level = %d value = %v, want 2", a.Level, a.LevelValue)
	}
	if a.VoiceLocale != "zh-CN" || a.VoiceDevice != "CoreAudio-7" {
		t.Fatalf("voice = %q/%q", a.VoiceLocale, a.VoiceDevice)
	}
	if a.VoiceEngine != EngineSherpa {
		t.Fatalf("engine = %q", a.VoiceEngine)
	}
	if a.VoiceMirror != "https://mirror.example" {
		t.Fatalf("mirror = %q", a.VoiceMirror)
	}
	if a.SuggestNext {
		t.Fatal("suggest next should follow the saved false")
	}
}

// TestWarmRailOpenerIcons 检查预热循环会跳过已缓存的扩展名，并且
// 单个扩展名的查询要么写入非空清单、要么不写缓存。
func TestWarmRailOpenerIcons(t *testing.T) {
	a := zzCoverApp(t)
	for _, ext := range railWarmExtensions {
		a.RailOpenCache[ext] = &RailOpeners{Items: []RailOpener{{Name: "cached"}}}
	}
	// 留一个没缓存的扩展名让预热真的去查一次；其余只做命中检查。
	delete(a.RailOpenCache, ".md")
	a.WarmRailOpenerIcons()

	// 已缓存的清单不会被后台循环改动。
	a.railOpenMu.Lock()
	for _, ext := range railWarmExtensions {
		if ext == ".md" {
			continue
		}
		entry := a.RailOpenCache[ext]
		if entry == nil || len(entry.Items) != 1 || entry.Items[0].Name != "cached" {
			a.railOpenMu.Unlock()
			t.Fatalf("warm cache for %q was replaced: %+v", ext, entry)
		}
	}
	a.railOpenMu.Unlock()

	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		// 没有系统查询的平台不会凭空写缓存。
		a.warmRailOpener(".zz-cover")
		a.railOpenMu.Lock()
		_, cached := a.RailOpenCache[".zz-cover"]
		a.railOpenMu.Unlock()
		if cached {
			t.Fatal("linux warm probe wrote a cache entry")
		}
		return
	}
	a.warmRailOpener(".zz-cover")
	a.railOpenMu.Lock()
	entry, cached := a.RailOpenCache[".zz-cover"]
	a.railOpenMu.Unlock()
	if cached && len(entry.Items) == 0 {
		t.Fatalf("warm probe cached an empty list: %+v", entry)
	}
}

// TestShutdownIdempotent 检查重复退出安全，录音取消只调用一次，并且当前
// 工作区会写进偏好供下次启动沿用。
func TestShutdownIdempotent(t *testing.T) {
	a := zzCoverApp(t)
	a.SettingsFile = settingsFile()
	a.WorkspaceRoot = t.TempDir()
	canceled := 0
	a.voiceCancel = func() { canceled++ }

	a.Shutdown()
	a.Shutdown()

	if canceled != 1 {
		t.Fatalf("voice cancel calls = %d, want 1", canceled)
	}
	if a.voiceCancel != nil {
		t.Fatal("cancel handle not cleared")
	}
	if got := ReadSettings(a.SettingsFile).Workspace; got != a.WorkspaceRoot {
		t.Fatalf("saved workspace = %q, want %q", got, a.WorkspaceRoot)
	}
}

// TestStartMCP 检查连接入口对空配置与禁用服务器都不报错，也能重复
// 调用。
func TestStartMCP(t *testing.T) {
	a := zzCoverApp(t)
	if a.Mcp == nil {
		t.Fatal("NewApp should create an MCP manager")
	}

	a.McpServers = nil
	a.StartMCP()

	a.McpServers = []McpServerConfig{{Name: "disabled", Enabled: false}}
	a.StartMCP()
	a.StartMCP()
	if a.Mcp != nil {
		a.Mcp.Close()
	}
}
