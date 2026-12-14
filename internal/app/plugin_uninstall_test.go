package app

import (
	"os"
	"path/filepath"
	"testing"

	"jagent/internal/config"
	"jagent/internal/plugins"
)

// 批 3 的回归测试：停用的持久化与生效链路、卸载把目录移到废纸篓并清记录。

// TestPluginDisabledRoundTrip 检查停用记录经过三处偏好读写后保持原样。
func TestPluginDisabledRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	WriteSettings(path, AppSettings{PluginDisabled: []string{"demo", "other"}})
	got := ReadSettings(path)
	if len(got.PluginDisabled) != 2 || got.PluginDisabled[0] != "demo" {
		t.Fatalf("round trip = %v", got.PluginDisabled)
	}
	// 脏数据：空串与重复项在读盘时被清掉。
	WriteSettings(path, AppSettings{PluginDisabled: []string{"demo", "", "demo"}})
	got = ReadSettings(path)
	if len(got.PluginDisabled) != 1 || got.PluginDisabled[0] != "demo" {
		t.Fatalf("cleaned = %v", got.PluginDisabled)
	}
}

// TestSetPluginDisabledHidesComponents 检查停用让技能、子代理、MCP 与进程
// 全部消失，启用后回来。
func TestSetPluginDisabledHidesComponents(t *testing.T) {
	a := trustTestApp(t)
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writePluginDir(t, root, "demo", `{"name":"demo","skills":"skills","agents":"agents","mcpServers":{"demo-mcp":{"command":"npx"}}}`)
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
	a.PluginTrust = []string{config.PluginTrustKey("demo", "0.0.0")}

	// 启用态：技能、子代理、MCP 都在。
	a.LoadSkills()
	a.LoadAgentDefs()
	if _, ok := a.skillByName("plug"); !ok {
		t.Fatal("启用态应当有插件技能")
	}
	if _, ok := a.agentByName("helper"); !ok {
		t.Fatal("启用态应当有插件子代理")
	}
	if len(a.PluginServers()) != 1 {
		t.Fatalf("启用态应当有 1 个插件服务器：%+v", a.PluginServers())
	}

	a.SetPluginDisabled("demo", true)

	// 停用态：四样都消失，但插件仍在列表里且标记停用。
	if _, ok := a.skillByName("plug"); ok {
		t.Fatal("停用后技能仍在")
	}
	if _, ok := a.agentByName("helper"); ok {
		t.Fatal("停用后子代理仍在")
	}
	if len(a.PluginServers()) != 0 {
		t.Fatalf("停用后 MCP 服务器仍在：%+v", a.PluginServers())
	}
	infos := a.PluginList()
	if len(infos) != 1 || !infos[0].Disabled {
		t.Fatalf("停用后插件应当仍在列表且标记：%+v", infos)
	}
	if a.pluginNeedsTrust(a.Plugins[0]) {
		t.Fatal("停用的插件不该再问信任")
	}

	// 启用后恢复。
	a.SetPluginDisabled("demo", false)
	a.LoadSkills()
	a.LoadAgentDefs()
	if _, ok := a.skillByName("plug"); !ok {
		t.Fatal("启用后技能没回来")
	}
	if len(a.PluginServers()) != 1 {
		t.Fatalf("启用后服务器没回来：%+v", a.PluginServers())
	}
}

// TestUninstallPluginTrashesDirAndClearsRecords 检查卸载把目录移到废纸篓、
// 清掉信任/授权/停用记录，并让插件从发现结果里消失。
func TestUninstallPluginTrashesDirAndClearsRecords(t *testing.T) {
	a := trustTestApp(t)
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writePluginDir(t, root, "demo", `{"name":"demo"}`)
	a.LoadPlugins()

	// 造一些要在卸载后清掉的记录。
	a.PluginTrust = []string{config.PluginTrustKey("demo", "0.0.0")}
	a.PluginDeclined = []string{config.PluginTrustKey("demo", "0.0.0")}
	a.PluginGrants = []string{config.PluginGrantKey("demo", plugins.GrantSessionsRead)}
	a.PluginDisabled = []string{"demo"}

	var trashed string
	oldTrasher := PluginTrasher
	PluginTrasher = func(path string) error {
		trashed = path
		return os.RemoveAll(path)
	}
	t.Cleanup(func() { PluginTrasher = oldTrasher })

	a.UninstallPlugin("demo")

	if trashed != filepath.Join(root, "demo") {
		t.Fatalf("移到废纸篓的路径 = %q", trashed)
	}
	if len(a.Plugins) != 0 {
		t.Fatalf("卸载后仍能被发现：%+v", a.Plugins)
	}
	if len(a.PluginTrust) != 0 || len(a.PluginDeclined) != 0 || len(a.PluginGrants) != 0 || len(a.PluginDisabled) != 0 {
		t.Fatalf("记录没清干净：trust=%v declined=%v grants=%v disabled=%v",
			a.PluginTrust, a.PluginDeclined, a.PluginGrants, a.PluginDisabled)
	}
	if _, err := os.Stat(filepath.Join(root, "demo")); !os.IsNotExist(err) {
		t.Fatalf("目录还在：%v", err)
	}
}

// TestUninstallRejectsDirOutsideRoots 检查目录不在插件根下时拒绝移动。
func TestUninstallRejectsDirOutsideRoots(t *testing.T) {
	a := trustTestApp(t)
	outside := t.TempDir()
	// 手工造一个 Dir 指向插件根之外的插件。
	a.Plugins = []plugins.Plugin{{Name: "evil", Dir: outside, State: plugins.StateOK,
		Manifest: plugins.Manifest{Name: "evil"}}}

	called := false
	oldTrasher := PluginTrasher
	PluginTrasher = func(string) error { called = true; return nil }
	t.Cleanup(func() { PluginTrasher = oldTrasher })

	a.UninstallPlugin("evil")
	if called {
		t.Fatal("插件根之外的目录被移动了")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("目录被动了：%v", err)
	}
}

// TestUninstallConfirmCopy 检查确认框文案写明废纸篓、绝对路径与工作区提示。
func TestUninstallConfirmCopy(t *testing.T) {
	a := trustTestApp(t)
	wsDir := filepath.Join(a.WorkspaceRoot, ".jagent", "plugins", "wsdemo")
	a.Plugins = []plugins.Plugin{{Name: "wsdemo", Dir: wsDir, Scope: plugins.ScopeWorkspace,
		State: plugins.StateOK, Manifest: plugins.Manifest{Name: "wsdemo"}}}

	msg := PluginUninstallMessage("wsdemo", wsDir, string(plugins.ScopeWorkspace))
	for _, want := range []string{"废纸篓", wsDir, "工作区", "重新授权"} {
		if !contains(msg, want) {
			t.Fatalf("文案缺少 %q：%s", want, msg)
		}
	}
	if title := PluginUninstallTitle(); !contains(title, "卸载") {
		t.Fatalf("标题 = %q", title)
	}
}
