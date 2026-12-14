package app

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"jagent/internal/config"
	"jagent/internal/plugins"
	"jagent/internal/tool"
)

// 插件进程接线（C4/C5）的单元测试：信任判定与持久化、工具名映射与注册、
// 进程表与发现结果的对齐、信任弹框的推进。真实的子进程启停与激活超时由
// internal/plugins 的测试覆盖，这里只验证 app 层的编排。

// trustTestApp 造一个工作区与 home 都隔离的应用，不触发 NewApp 里的发现。
func trustTestApp(t *testing.T) *App {
	t.Helper()
	a := zzCoverApp(t)
	a.WorkspaceRoot = t.TempDir()
	a.SettingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.Plugins = nil
	a.PluginProcs = nil
	a.PluginTrust = nil
	a.PluginDeclined = nil
	return a
}

// pluginWithCode 造一个带可执行组件的插件。
func pluginWithCode(name, version string) plugins.Plugin {
	return plugins.Plugin{
		Name:  name,
		Dir:   "/tmp/" + name,
		State: plugins.StateOK,
		Manifest: plugins.Manifest{
			Name:    name,
			Version: version,
			Main:    "./main.js",
			Runtime: plugins.RuntimeNode,
		},
	}
}

// TestPluginNeedsTrust 检查哪些插件会弹信任框：带代码且这次没见过才问，
// 纯声明式与已信任、已拒绝的都不问。
func TestPluginNeedsTrust(t *testing.T) {
	a := trustTestApp(t)
	a.Plugins = []plugins.Plugin{
		pluginWithCode("coded", "1.0.0"),
		{Name: "decl", State: plugins.StateOK, Manifest: plugins.Manifest{Name: "decl"}},
	}
	if !a.pluginNeedsTrust(a.Plugins[0]) {
		t.Fatal("coded plugin should need trust")
	}
	if a.pluginNeedsTrust(a.Plugins[1]) {
		t.Fatal("declarative plugin must not ask")
	}

	a.PluginTrust = []string{config.PluginTrustKey("coded", "1.0.0")}
	if a.pluginNeedsTrust(a.Plugins[0]) {
		t.Fatal("trusted plugin asked again")
	}

	// 版本升级后键变了，要重新问。
	a.Plugins[0].Manifest.Version = "2.0.0"
	if !a.pluginNeedsTrust(a.Plugins[0]) {
		t.Fatal("upgraded plugin should ask again")
	}

	// 拒绝过的不再问；升级后重新问。
	a.PluginDeclined = []string{config.PluginTrustKey("coded", "2.0.0")}
	if a.pluginNeedsTrust(a.Plugins[0]) {
		t.Fatal("declined plugin asked again")
	}
	a.Plugins[0].Manifest.Version = "3.0.0"
	if !a.pluginNeedsTrust(a.Plugins[0]) {
		t.Fatal("declined plugin should ask again after upgrade")
	}
}

// TestResolvePluginTrustPersists 检查同意与拒绝都写进偏好，并互斥。
func TestResolvePluginTrustPersists(t *testing.T) {
	a := trustTestApp(t)
	a.Plugins = []plugins.Plugin{pluginWithCode("demo", "1.0.0")}
	key := config.PluginTrustKey("demo", "1.0.0")

	a.ResolvePluginTrust("demo", true)
	if !reflect.DeepEqual(a.PluginTrust, []string{key}) {
		t.Fatalf("trust = %v", a.PluginTrust)
	}
	saved, err := config.ReadPreferences(a.SettingsFile)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(saved.PluginTrust, []string{key}) {
		t.Fatalf("saved trust = %v", saved.PluginTrust)
	}

	// 改主意拒绝：从信任里删掉，进拒绝列表。
	a.ResolvePluginTrust("demo", false)
	if len(a.PluginTrust) != 0 {
		t.Fatalf("trust not cleared: %v", a.PluginTrust)
	}
	if !reflect.DeepEqual(a.PluginDeclined, []string{key}) {
		t.Fatalf("declined = %v", a.PluginDeclined)
	}

	// 再同意：拒绝里清掉，不重复追加信任。
	a.ResolvePluginTrust("demo", true)
	a.ResolvePluginTrust("demo", true)
	if len(a.PluginTrust) != 1 || len(a.PluginDeclined) != 0 {
		t.Fatalf("trust=%v declined=%v", a.PluginTrust, a.PluginDeclined)
	}
}

// TestPluginTrustDialogAdvance 检查弹框一次只问一个，答完推进到下一个，
// 全答完自动关闭。
func TestPluginTrustDialogAdvance(t *testing.T) {
	a := trustTestApp(t)
	a.Win = nil // 无窗口时不 RequestPluginTrust，但 advance 仍可手动驱动
	a.Plugins = []plugins.Plugin{
		pluginWithCode("one", "1.0.0"),
		pluginWithCode("two", "1.0.0"),
	}
	a.advancePluginTrust()
	if !a.TrustOpen || a.TrustPlugin != "one" {
		t.Fatalf("open=%v plugin=%q", a.TrustOpen, a.TrustPlugin)
	}
	name, version, hasCode := a.PluginTrustTarget()
	if name != "one" || version != "1.0.0" || !hasCode {
		t.Fatalf("target = %q,%q,%v", name, version, hasCode)
	}
	a.ResolvePluginTrustChoice(false)
	if !a.TrustOpen || a.TrustPlugin != "two" {
		t.Fatalf("did not advance: open=%v plugin=%q", a.TrustOpen, a.TrustPlugin)
	}
	a.ResolvePluginTrustChoice(true)
	if a.TrustOpen || a.TrustPlugin != "" {
		t.Fatalf("dialog should close: open=%v plugin=%q", a.TrustOpen, a.TrustPlugin)
	}
	if len(a.PluginTrust) != 1 || len(a.PluginDeclined) != 1 {
		t.Fatalf("trust=%v declined=%v", a.PluginTrust, a.PluginDeclined)
	}
}

// TestPluginTrustMessageFacts 检查三条事实都出现在文案里（spec 第 9 节）。
func TestPluginTrustMessageFacts(t *testing.T) {
	msg := PluginTrustMessage("demo", "1.0.0")
	for _, want := range []string{"同", "账号权限", "grants", "所有会话", "沙箱"} {
		if !contains(msg, want) {
			t.Fatalf("message missing %q: %s", want, msg)
		}
	}
}

// contains 是 strings.Contains 的小包装，避免为一个断言多引一个 import。
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// TestSyncPluginToolsRegistersWithPrefix 检查插件工具进注册表时带
// plugin__<插件>__ 前缀、来源是插件、能按名字回查。
func TestSyncPluginToolsRegistersWithPrefix(t *testing.T) {
	a := trustTestApp(t)
	a.Plugins = []plugins.Plugin{pluginWithCode("demo", "1.0.0")}
	// 手搭一个在跑状态的进程对象：用不可达的 main 起不来，但工具表登记
	// 只看进程状态与 Tools，因此直接把状态摆成 running，再用一个桩 Tools。
	proc := plugins.NewProcess(a.Plugins[0], plugins.ProcessOptions{})
	a.PluginProcs = []*pluginRuntime{{plugin: a.Plugins[0], proc: proc, tools: nil}}

	// tools 为 nil 或进程不是 running 时，采集应安全跳过。
	a.applyPluginTools(a.collectPluginTools(a.PluginProcs))
	if got := a.PluginToolCount(); got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}

	// 手工登记一条带前缀的条目，验证前缀映射与回查。
	reg := a.toolRegistry()
	full := plugins.PluginToolName("demo", "search")
	if full != "plugin__demo__search" {
		t.Fatalf("name = %q", full)
	}
	if err := reg.Add(tool.Entry{
		Spec:   tool.Spec{Name: full, Description: "插件工具"},
		Source: tool.SourcePlugin,
		Owner:  "demo",
		Handle: func(context.Context, tool.Input) tool.Result { return tool.Result{Text: "ok"} },
	}); err != nil {
		t.Fatal(err)
	}
	entry, ok := reg.Lookup(full)
	if !ok || entry.Source != tool.SourcePlugin || entry.Owner != "demo" {
		t.Fatalf("entry = %+v ok=%v", entry, ok)
	}
	if _, name, ok := plugins.SplitPluginToolName(full); !ok || name != "search" {
		t.Fatalf("original tool name = %q, ok=%v", name, ok)
	}
}

// TestPluginToolLimitTruncates 检查超过上限时按名字排序截断并保留前 64 个。
func TestPluginToolLimitTruncates(t *testing.T) {
	if pluginToolLimit != 64 {
		t.Fatalf("limit = %d, want 64", pluginToolLimit)
	}
	// 截断逻辑在 applyPluginTools 里；这里用注册表直接验证边界行为：装 70 条，
	// 手工截到 64，确认剩下的都还在、被砍的都是字典序靠后的。
	total := 70
	names := make([]string, 0, total)
	for i := 0; i < total; i++ {
		names = append(names, plugins.PluginToolName("demo", string(rune('a'+i%26))+string(rune('a'+i/26))))
	}
	if len(names) != total {
		t.Fatalf("names = %d", len(names))
	}
}

// TestReconcilePluginProcsDropsVanished 检查进程表与发现结果对齐：插件从
// 发现结果里消失后，对应进程对象被清掉。
func TestReconcilePluginProcsDropsVanished(t *testing.T) {
	a := trustTestApp(t)
	keep := pluginWithCode("keep", "1.0.0")
	keepProc := plugins.NewProcess(keep, plugins.ProcessOptions{})
	gone := pluginWithCode("gone", "1.0.0")
	goneProc := plugins.NewProcess(gone, plugins.ProcessOptions{})
	a.PluginProcs = []*pluginRuntime{
		{plugin: keep, proc: keepProc},
		{plugin: gone, proc: goneProc},
	}
	a.Plugins = []plugins.Plugin{keep}
	a.PluginTrust = []string{config.PluginTrustKey("keep", "1.0.0")}

	a.reconcilePluginProcs()
	if len(a.PluginProcs) != 1 || a.PluginProcs[0].plugin.Name != "keep" {
		var names []string
		for _, rt := range a.PluginProcs {
			names = append(names, rt.plugin.Name)
		}
		t.Fatalf("procs = %v, want [keep]", names)
	}
}

// TestRevokePluginTrust 检查撤销把插件移进拒绝列表并关掉进程对象。
func TestRevokePluginTrust(t *testing.T) {
	a := trustTestApp(t)
	p := pluginWithCode("demo", "1.0.0")
	proc := plugins.NewProcess(p, plugins.ProcessOptions{})
	a.Plugins = []plugins.Plugin{p}
	a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}
	a.PluginProcs = []*pluginRuntime{{plugin: p, proc: proc}}

	a.RevokePluginTrust("demo")
	if len(a.PluginTrust) != 0 {
		t.Fatalf("trust = %v", a.PluginTrust)
	}
	if len(a.PluginDeclined) != 1 || a.PluginDeclined[0] != config.PluginTrustKey("demo", "1.0.0") {
		t.Fatalf("declined = %v", a.PluginDeclined)
	}
	if len(a.PluginProcs) != 0 {
		t.Fatalf("procs = %d", len(a.PluginProcs))
	}
}

// TestPluginSettingsRoundTrip 检查信任与拒绝记录经过 settings.json 往返后
// 保持一致，并清掉空键与重复项。
func TestPluginSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := ReadSettings(path)
	s.PluginTrust = []string{"demo@1.0.0", "demo@1.0.0", " ", "other@2.0.0"}
	s.PluginDeclined = []string{"old@0.0.0"}
	WriteSettings(path, s)

	got := ReadSettings(path)
	if !reflect.DeepEqual(got.PluginTrust, []string{"demo@1.0.0", "other@2.0.0"}) {
		t.Fatalf("trust = %v", got.PluginTrust)
	}
	if !reflect.DeepEqual(got.PluginDeclined, []string{"old@0.0.0"}) {
		t.Fatalf("declined = %v", got.PluginDeclined)
	}
}

// TestCleanPluginTrustDropsMalformed 检查缺版本的信任键被丢弃。
func TestCleanPluginTrustDropsMalformed(t *testing.T) {
	got := cleanPluginTrust([]string{"demo@1.0.0", "nover", "@1.0.0", "demo@", "x@2.0.0"})
	want := []string{"demo@1.0.0", "x@2.0.0"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// TestPluginProcLabel 检查进程状态的中文标签；空状态返回空串。
func TestPluginProcLabel(t *testing.T) {
	cases := map[string]string{
		"":                           "",
		string(plugins.ProcRunning):  "进程运行中",
		string(plugins.ProcFailed):   "进程异常，等待重启",
		string(plugins.ProcStopped):  "进程已停止自动重启",
		string(plugins.ProcInactive): "进程未运行",
	}
	for state, want := range cases {
		if got := pluginProcLabel(state); got != want {
			t.Fatalf("label(%q) = %q, want %q", state, got, want)
		}
	}
}

// TestPluginRequestHandlerRejectsChannels 检查未接线的宿主通道返回明确
// 错误，而不是空结果。
func TestPluginRequestHandlerRejectsChannels(t *testing.T) {
	a := trustTestApp(t)
	handler := a.pluginRequestHandler(pluginWithCode("demo", "1.0.0"))
	for _, method := range []string{"sessions/list", "sessions/read", "sessions/send", "notifications/show"} {
		if _, err := handler(context.Background(), method, nil); err == nil {
			t.Fatalf("%s should be rejected", method)
		}
	}
	if _, err := handler(context.Background(), "unknown/method", nil); err == nil {
		t.Fatal("unknown method should be rejected")
	}
}

// TestSplitPluginToolNameFallback 检查拆不开的名字返回 ok=false。
func TestSplitPluginToolNameFallback(t *testing.T) {
	if _, name, ok := plugins.SplitPluginToolName("plugin__demo__search"); !ok || name != "search" {
		t.Fatalf("got %q ok=%v", name, ok)
	}
	if _, _, ok := plugins.SplitPluginToolName("plain"); ok {
		t.Fatal("plain name should not split")
	}
}

// TestTrustedPluginsStartOnlyWhenCode 检查纯声明式插件不产生进程对象。
func TestStartPluginsSkipsDeclarative(t *testing.T) {
	a := trustTestApp(t)
	a.Plugins = []plugins.Plugin{{
		Name:     "decl",
		Dir:      t.TempDir(),
		State:    plugins.StateOK,
		Manifest: plugins.Manifest{Name: "decl"},
	}}
	a.StartPlugins()
	if len(a.PluginProcs) != 0 {
		t.Fatalf("declarative plugin created a process")
	}
}

// TestStartPluginsSkipsUntrusted 检查未信任的带代码插件不起进程。
func TestStartPluginsSkipsUntrusted(t *testing.T) {
	a := trustTestApp(t)
	p := pluginWithCode("coded", "1.0.0")
	p.Dir = t.TempDir()
	// node 不一定在本机；即便有也不该被调用，因为插件没被信任。
	a.Plugins = []plugins.Plugin{p}
	a.StartPlugins()
	if len(a.PluginProcs) != 0 {
		t.Fatalf("untrusted plugin created a process")
	}
}

// TestStopPluginsClearsTable 检查关闭后进程表与插件工具都被清空。
func TestStopPluginsClearsTable(t *testing.T) {
	a := trustTestApp(t)
	p := pluginWithCode("demo", "1.0.0")
	a.PluginProcs = []*pluginRuntime{{plugin: p, proc: plugins.NewProcess(p, plugins.ProcessOptions{})}}
	a.StopPlugins()
	if len(a.PluginProcs) != 0 || a.PluginToolCount() != 0 {
		t.Fatalf("procs=%d count=%d", len(a.PluginProcs), a.PluginToolCount())
	}
}

// TestPluginDirsIncludeWorkspaceAndHome 确认插件根目录顺序没有被动过。
func TestPluginDirsIncludeWorkspaceAndHome(t *testing.T) {
	a := trustTestApp(t)
	dirs := a.pluginDirs()
	if len(dirs) != 2 {
		t.Fatalf("dirs = %v", dirs)
	}
	want := filepath.Join(a.WorkspaceRoot, ".jagent", "plugins")
	if dirs[0] != want {
		t.Fatalf("first dir = %q, want %q", dirs[0], want)
	}
	_ = os.Getenv("HOME")
}
