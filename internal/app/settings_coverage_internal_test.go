package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"jagent/internal/appearance"
	"jagent/internal/asr"

	"github.com/egoist/mygo"
)

// TestSettingsFileAndThemeSource 检查偏好文件位置随 HOME 走，窗口外观
// 跟随所选主题。
func TestSettingsFileAndThemeSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	got := settingsFile()
	if !strings.HasPrefix(got, home) {
		t.Fatalf("settings file = %q, want under %q", got, home)
	}
	if !strings.Contains(got, "JAgent") || !strings.HasSuffix(got, "settings.json") {
		t.Fatalf("settings file = %q", got)
	}

	a := &App{Appearance: appearance.Light}
	if src := a.ThemeSource(); src != mygo.ThemeLight {
		t.Fatalf("light source = %q", src)
	}
	a.Appearance = appearance.Dark
	if src := a.ThemeSource(); src != mygo.ThemeDark {
		t.Fatalf("dark source = %q", src)
	}
}

// TestReadSettingsNormalizes 检查读取失败、未知主题与越界模型都用
// 默认值，文本字段去空白，建议开关按保存值。
func TestReadSettingsNormalizes(t *testing.T) {
	if got := ReadSettings(""); got.Theme != "dark" || got.Model != 0 {
		t.Fatalf("empty path = %+v", got)
	}
	dir := filepath.Join(t.TempDir(), "settings-dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ReadSettings(dir); got.Theme != "dark" {
		t.Fatalf("directory path = %+v", got)
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	raw := `{"theme":"sepia","model":-3,"workspace":"  /w  ","subagent_provider":" p ",` +
		`"subagent_model":" m ","voice_locale":" zh ","voice_device":" dev ",` +
		`"voice_engine":" sherpa ","voice_mirror":" mirror ","suggest_next":false}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got := ReadSettings(path)
	if got.Theme != "dark" || got.Model != 0 {
		t.Fatalf("invalid theme/model kept: %+v", got)
	}
	if got.Workspace != "/w" || got.SubagentProvider != "p" || got.SubagentModel != "m" {
		t.Fatalf("trimmed fields = %+v", got)
	}
	if got.VoiceLocale != "zh" || got.VoiceDevice != "dev" || got.VoiceEngine != "sherpa" || got.VoiceMirror != "mirror" {
		t.Fatalf("voice fields = %+v", got)
	}
	if got.SuggestNext != nil && *got.SuggestNext {
		t.Fatal("saved false suggestion flag ignored")
	}

	WriteSettings(path, AppSettings{Theme: "light", Model: 2, Workspace: "/tmp/zz", SuggestNext: zzCoverBoolPtr(true)})
	got = ReadSettings(path)
	if got.Theme != "light" || got.Model != 2 || got.Workspace != "/tmp/zz" {
		t.Fatalf("round trip = %+v", got)
	}
	if got.SuggestNext == nil || !*got.SuggestNext {
		t.Fatal("saved true suggestion flag ignored")
	}
}

// TestWriteSettingsFailures 检查空路径与不可写路径都不会 panic，也不
// 留下文件。
func TestWriteSettingsFailures(t *testing.T) {
	WriteSettings("", AppSettings{Theme: "light"})

	if runtime.GOOS == "windows" {
		t.Skip("uses a Unix-only invalid path")
	}
	bad := filepath.Join("/dev/null", "zz-cover", "settings.json")
	WriteSettings(bad, AppSettings{Theme: "light"})
	if _, err := os.Stat(bad); err == nil {
		t.Fatalf("file written at an invalid path: %v", bad)
	}
}

// zzCoverLoadSettingsNoLoop 在后台调用 LoadSettings 并等到它把主题写进
// MyGo 的全局主题源。测试进程没有运行 UI 循环，LoadSettings 里的
// mygo.Theme.SetSource 会停在 onMain 上不再返回；主题源在阻塞之前写入，
// 因此可以用它作为「已执行到该行」的同步标记，后台 goroutine 留在原地不影响
// 测试进程退出。SetSource 之前的字段写入先于主题锁释放，轮询主题源后读取
// 它们是安全的。
//
// 注意：不要在这里 t.Cleanup 调 mygo.Theme.SetSource 去恢复主题——它在没有
// UI 循环时同样会阻塞在 onMain，把测试卡到超时。全局主题留在最后一个用例
// 的值上，但每个用例都会先 seed 成与目标不同的值，所以不会互相影响。
func zzCoverLoadSettingsNoLoop(t *testing.T, want mygo.ThemeSource, load func()) {
	t.Helper()
	// 先把全局主题源换成与目标不同的值，这样目标值出现时一定能被观察到。
	current := mygo.Theme.Source()
	var seed mygo.ThemeSource
	for _, candidate := range []mygo.ThemeSource{mygo.ThemeSystem, mygo.ThemeLight, mygo.ThemeDark} {
		if candidate != current && candidate != want {
			seed = candidate
			break
		}
	}
	go mygo.Theme.SetSource(seed)
	zzCoverWait(t, "theme seed", func() bool { return mygo.Theme.Source() == seed })

	go load()
	zzCoverWait(t, "settings loaded", func() bool { return mygo.Theme.Source() == want })
}

// TestLoadSettingsNormalizes 检查启动时把保存的索引收进范围、语音
// 引擎认不出的值回落到系统识别，并保留有效的子代理模型。
//
// 工作区恢复写在 SetSource 之后，测试环境没有 UI 循环因而到不了那里，由
// SetWorkspace 自己的用例覆盖。
func TestLoadSettingsNormalizes(t *testing.T) {
	t.Run("clamped model and level", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		a := NewApp()
		t.Cleanup(a.Shutdown)
		a.Providers = []ProviderConfig{{
			ID:   "p1",
			Name: "P1",
			Models: []ModelConfig{
				{ID: "m1", Name: "M1", Efforts: []string{"低", "中", "高", "极高"}},
				{ID: "m2", Name: "M2"},
				{ID: "m3", Name: "M3"},
			},
		}}
		WriteSettings(settingsFile(), AppSettings{
			Theme:         "sepia",
			Model:         9,
			SubagentModel: "m9",
			VoiceEngine:   "bogus",
			SuggestNext:   zzCoverBoolPtr(true),
		})
		zzCoverLoadSettingsNoLoop(t, mygo.ThemeDark, a.LoadSettings)
		if a.Appearance != appearance.Dark {
			t.Fatalf("appearance = %d, want dark for an unknown theme", a.Appearance)
		}
		if a.Model != 2 {
			t.Fatalf("model = %d, want the last index", a.Model)
		}
		if a.VoiceEngine != EngineApple {
			t.Fatalf("engine = %q, want apple", a.VoiceEngine)
		}
		if a.SubagentProvider != "" || a.SubagentModel != "" {
			t.Fatalf("subagent model without provider = %q/%q", a.SubagentProvider, a.SubagentModel)
		}
		if !a.SuggestNext {
			t.Fatal("suggest next should follow the saved true")
		}
	})

	t.Run("level reset and trimmed voice fields", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		a := NewApp()
		t.Cleanup(a.Shutdown)
		a.Providers = []ProviderConfig{{
			ID: "p1",
			Models: []ModelConfig{
				{ID: "m1", Efforts: []string{"一", "二", "三", "四"}},
			},
		}}
		WriteSettings(settingsFile(), AppSettings{
			Theme:            "light",
			Model:            0,
			SubagentProvider: "p1",
			SubagentModel:    "m1",
			VoiceLocale:      " zh-CN ",
			VoiceDevice:      " dev ",
			VoiceEngine:      string(EngineSherpa),
			VoiceMirror:      " mirror ",
		})
		zzCoverLoadSettingsNoLoop(t, mygo.ThemeLight, a.LoadSettings)
		if a.Appearance != appearance.Light {
			t.Fatalf("appearance = %d", a.Appearance)
		}
		if a.Level != 2 || a.LevelValue != 2 {
			t.Fatalf("level = %d value = %v", a.Level, a.LevelValue)
		}
		if a.SubagentProvider != "p1" || a.SubagentModel != "m1" {
			t.Fatalf("subagent model = %q/%q", a.SubagentProvider, a.SubagentModel)
		}
		if a.VoiceLocale != "zh-CN" || a.VoiceDevice != "dev" {
			t.Fatalf("voice fields not trimmed: %q/%q", a.VoiceLocale, a.VoiceDevice)
		}
		if a.VoiceEngine != EngineSherpa || a.VoiceMirror != "mirror" {
			t.Fatalf("engine=%q mirror=%q", a.VoiceEngine, a.VoiceMirror)
		}
	})
}

// TestSavePreferencesShape 检查落盘内容：主题、模型、工作区省略规则
// 与语音字段都按应用状态写出。
func TestSavePreferencesShape(t *testing.T) {
	a := zzCoverApp(t)
	a.savePreferences() // 没有偏好文件时直接返回

	a.SettingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.Appearance = appearance.Light
	a.LaunchRoot = t.TempDir()
	a.WorkspaceRoot = a.LaunchRoot
	a.Model = 2
	a.SubagentProvider = "p1"
	a.SubagentModel = "m1"
	a.VoiceLocale = "zh-CN"
	a.VoiceDevice = "dev"
	a.VoiceEngine = EngineSherpa
	a.VoiceMirror = "mirror"
	a.SuggestNext = false
	a.savePreferences()

	raw, err := os.ReadFile(a.SettingsFile)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["workspace"]; !ok {
		t.Fatalf("workspace should always be saved: %s", raw)
	}
	got := ReadSettings(a.SettingsFile)
	if got.Workspace != a.WorkspaceRoot {
		t.Fatalf("workspace = %q, want %q", got.Workspace, a.WorkspaceRoot)
	}
	if got.Theme != "light" || got.Model != 2 {
		t.Fatalf("theme/model = %+v", got)
	}
	if got.VoiceLocale != "zh-CN" || got.VoiceDevice != "dev" || got.VoiceEngine != "sherpa" || got.VoiceMirror != "mirror" {
		t.Fatalf("voice fields = %+v", got)
	}
	if got.SubagentProvider != "p1" || got.SubagentModel != "m1" {
		t.Fatalf("subagent fields = %+v", got)
	}
	if got.SuggestNext == nil || *got.SuggestNext {
		t.Fatal("suggest next should be saved as false")
	}

	a.WorkspaceRoot = t.TempDir()
	a.savePreferences()
	if got := ReadSettings(a.SettingsFile); got.Workspace != a.WorkspaceRoot {
		t.Fatalf("workspace = %q, want %q", got.Workspace, a.WorkspaceRoot)
	}
}

// TestSetSubagentModelPersists 检查子代理模型按稳定 ID 保存，清空时
// 提供商也一起清掉。
func TestSetSubagentModelPersists(t *testing.T) {
	a := zzCoverApp(t)
	a.SettingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.SubagentModelLabel = "旧标签"

	a.SetSubagentModel(" p1 ", " m1 ")
	if a.SubagentProvider != "p1" || a.SubagentModel != "m1" || a.SubagentModelLabel != "" {
		t.Fatalf("subagent = %q/%q label=%q", a.SubagentProvider, a.SubagentModel, a.SubagentModelLabel)
	}
	got := ReadSettings(a.SettingsFile)
	if got.SubagentProvider != "p1" || got.SubagentModel != "m1" {
		t.Fatalf("saved subagent = %+v", got)
	}

	a.SetSubagentModel("p1", "")
	if a.SubagentProvider != "" || a.SubagentModel != "" {
		t.Fatalf("cleared subagent = %q/%q", a.SubagentProvider, a.SubagentModel)
	}
	got = ReadSettings(a.SettingsFile)
	if got.SubagentProvider != "" || got.SubagentModel != "" {
		t.Fatalf("cleared prefs = %+v", got)
	}
}

// TestInstructionsSummary 检查设置页把已加载的 AGENTS.md 显示成
// 相对工作区、以顿号分隔的一行。
func TestInstructionsSummary(t *testing.T) {
	a := zzCoverApp(t)
	a.WorkspaceRoot = "/workspace"
	a.Instructions = []InstructionFile{
		{Path: "/workspace/AGENTS.md"},
		{Path: "/workspace/docs/AGENTS.md"},
	}
	got := a.InstructionsSummary(a.Instructions)
	if got != "AGENTS.md、docs/AGENTS.md" {
		t.Fatalf("summary = %q", got)
	}
	if empty := a.InstructionsSummary(nil); empty != "" {
		t.Fatalf("empty summary = %q", empty)
	}
}

// TestSetModelRejectsOutOfRange 检查越界下标不改变选择，合法下标重置
// 到中间档位。
func TestSetModelRejectsOutOfRange(t *testing.T) {
	a := zzCoverApp(t)
	a.Level = 1
	a.SetModel(-1)
	if a.Model != 0 || a.Level != 1 {
		t.Fatalf("negative index changed model/level to %d/%d", a.Model, a.Level)
	}
	a.SetModel(len(a.Models()))
	if a.Model != 0 || a.Level != 1 {
		t.Fatalf("out-of-range index changed model/level to %d/%d", a.Model, a.Level)
	}

	a.SetModel(1)
	if a.Model != 1 {
		t.Fatalf("model = %d", a.Model)
	}
	if want := len(a.Models()[1].Levels) / 2; a.Level != want {
		t.Fatalf("level = %d, want %d", a.Level, want)
	}
}

// TestOpenSettingsVoiceTab 检查打开语音分区会收起其他弹出层并刷新
// 设备与状态。
func TestOpenSettingsVoiceTab(t *testing.T) {
	a := zzCoverApp(t)
	f := &zzCoverVoice{
		devices: []asr.Device{{ID: "1", Name: "Mic"}},
		status:  asr.Status{Engine: asr.EngineApple, Locale: "zh-CN", Ready: true},
	}
	a.Voice = f
	a.SettingsTab = SettingsAppearance
	a.OpenSettings()
	if !a.SettingsOpen || a.SettingsTab != SettingsAppearance {
		t.Fatalf("open settings open=%v tab=%d", a.SettingsOpen, a.SettingsTab)
	}
	if len(a.VoiceDevices) != 0 {
		t.Fatal("appearance tab refreshed voice devices")
	}

	a.PlusOpen, a.PermissionOpen, a.ModelOpen, a.ContextOpen = true, true, true, true

	a.OpenSettingsTab(SettingsVoice)
	if !a.SettingsOpen || a.SettingsTab != SettingsVoice {
		t.Fatalf("settings open=%v tab=%d", a.SettingsOpen, a.SettingsTab)
	}
	if a.PlusOpen || a.PermissionOpen || a.ModelOpen || a.ContextOpen {
		t.Fatal("menus stayed open")
	}
	zzCoverWait(t, "voice tab refresh", func() bool {
		return len(a.VoiceDevices) == 1 && a.VoiceStatus.Locale == "zh-CN"
	})
}

// TestSetWorkspaceBranches 检查不存在与不是目录的路径被拒绝，相同
// 目录直接成功，reconnect 会刷新 MCP。
func TestSetWorkspaceBranches(t *testing.T) {
	a := zzCoverApp(t)
	if a.SetWorkspace(filepath.Join(t.TempDir(), "missing"), false) {
		t.Fatal("missing directory accepted")
	}
	file := filepath.Join(t.TempDir(), "plain.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if a.SetWorkspace(file, false) {
		t.Fatal("regular file accepted as a workspace")
	}
	if !a.SetWorkspace(a.WorkspaceRoot, false) {
		t.Fatal("current workspace rejected")
	}

	next := t.TempDir()
	if !a.SetWorkspace(next, true) {
		t.Fatal("new workspace rejected")
	}
	if a.WorkspaceRoot != next {
		t.Fatalf("workspace = %q", a.WorkspaceRoot)
	}
	if a.Chat != nil && a.Chat.Workspace != next {
		t.Fatalf("chat workspace = %q", a.Chat.Workspace)
	}
}

// TestUseLaunchWorkspace 检查回到启动目录：没有启动目录时不动，合法
// 时切回去，非法时保持原样。
func TestUseLaunchWorkspace(t *testing.T) {
	a := zzCoverApp(t)
	before := a.WorkspaceRoot
	a.LaunchRoot = ""
	a.UseLaunchWorkspace()
	if a.WorkspaceRoot != before {
		t.Fatalf("workspace changed without a launch root: %q", a.WorkspaceRoot)
	}

	launch := t.TempDir()
	a.LaunchRoot = launch
	a.UseLaunchWorkspace()
	if a.WorkspaceRoot != launch {
		t.Fatalf("workspace = %q, want the launch root", a.WorkspaceRoot)
	}

	a.LaunchRoot = filepath.Join(t.TempDir(), "gone")
	a.UseLaunchWorkspace()
	if a.WorkspaceRoot != launch {
		t.Fatalf("invalid launch root changed workspace to %q", a.WorkspaceRoot)
	}
}

// TestPickWorkspaceWithoutWindow 检查没有窗口时选择工作区是空操作，
// 不会启动系统对话框。
func TestPickWorkspaceWithoutWindow(t *testing.T) {
	a := zzCoverApp(t)
	before := a.WorkspaceRoot
	a.PickWorkspace()
	if a.WorkspaceRoot != before {
		t.Fatalf("workspace changed without a window: %q", a.WorkspaceRoot)
	}
}

// zzCoverBoolPtr 返回指向 b 的指针，用于构造偏好里的可选布尔字段。
func zzCoverBoolPtr(b bool) *bool { return &b }
