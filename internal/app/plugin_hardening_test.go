package app

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"jagent/internal/config"
	"jagent/internal/plugins"
	"jagent/internal/tool"
)

// 批 1 的回归测试：MCP 服务器纳入信任闸门、tools/list 超时不冻结、
// 插件工具原名保留、空 inputSchema 兜底。

// pluginWithMCPOnly 构造一个只声明 MCP 服务器、没有代码组件的插件。
func pluginWithMCPOnly(name, version string) plugins.Plugin {
	return plugins.Plugin{
		Name:  name,
		Dir:   "/tmp/" + name,
		Scope: plugins.ScopeUser,
		State: plugins.StateOK,
		Manifest: plugins.Manifest{
			Name:    name,
			Version: version,
			MCPServers: map[string]config.MCPServer{
				name + "-mcp": {Name: name + "-mcp", Enabled: true, Command: "npx", Args: []string{"-y", name}},
			},
		},
	}
}

// TestPluginMCPRequiresTrust 检查只有 MCP 服务器的插件同样要过信任闸门：
// 未信任与已拒绝时它的服务器不并进 MCP 列表，信任后才并进。
func TestPluginMCPRequiresTrust(t *testing.T) {
	a := trustTestApp(t)
	p := pluginWithMCPOnly("demo", "1.0.0")
	a.Plugins = []plugins.Plugin{p}

	if got := len(a.PluginServers()); got != 0 {
		t.Fatalf("未信任插件的 MCP 服务器被当成生效：%d", got)
	}
	servers, _ := a.mergedMCPServers()
	for _, srv := range servers {
		if srv.Name == "demo-mcp" {
			t.Fatalf("未信任插件的服务器被合并进 MCP：%+v", servers)
		}
	}
	if !a.pluginNeedsTrust(p) {
		t.Fatal("只有 MCP 的插件应当需要信任")
	}

	// 拒绝：仍然不合并，且不再询问。
	a.PluginDeclined = []string{config.PluginTrustKey("demo", "1.0.0")}
	if a.pluginNeedsTrust(p) {
		t.Fatal("拒绝过的插件不该再问")
	}
	if len(a.PluginServers()) != 0 {
		t.Fatal("拒绝后服务器仍生效")
	}

	// 信任后并入。
	a.PluginDeclined = nil
	a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}
	if a.pluginNeedsTrust(p) {
		t.Fatal("信任过的插件不该再问")
	}
	found := false
	for _, srv := range a.PluginServers() {
		if srv.Name == "demo-mcp" {
			found = true
		}
	}
	if !found {
		t.Fatalf("信任后服务器没生效：%+v", a.PluginServers())
	}
}

// TestPluginTrustTitleByContent 检查标题把「代码」与「只有 MCP」区分开。
func TestPluginTrustTitleByContent(t *testing.T) {
	if got := PluginTrustTitle("demo", true); !strings.Contains(got, "代码") {
		t.Fatalf("有代码时标题 = %q", got)
	}
	if got := PluginTrustTitle("demo", false); !strings.Contains(got, "MCP") {
		t.Fatalf("只有 MCP 时标题 = %q", got)
	}
}

// TestPluginToolsListTimeoutDoesNotFreeze 检查插件不回 tools/list 时采集在
// 超时后返回、主线程不被卡住，其余插件的工具照常登记。
func TestPluginToolsListTimeoutDoesNotFreeze(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("起真实子进程")
	}
	a := trustTestApp(t)
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writeExecPlugin(t, root, "silent", "1.0.0")
	writeExecPlugin(t, root, "ok", "1.0.0")
	a.Plugins = plugins.OK(a.LoadPlugins())
	a.PluginTrust = []string{
		config.PluginTrustKey("silent", "1.0.0"),
		config.PluginTrustKey("ok", "1.0.0"),
	}
	t.Setenv("JAGENT_APP_PLUGIN_HELPER", "1")
	// 只有 silent 插件在 tools/list 上永不应答；ok 插件正常返回 echo。
	t.Setenv("JAGENT_APP_PLUGIN_TOOLS_SILENT_SILENT", "1")

	a.StartPlugins()
	t.Cleanup(a.StopPlugins)
	waitProc(t, a, "silent", plugins.ProcRunning)
	waitProc(t, a, "ok", plugins.ProcRunning)

	// 采集本身必须在有限时间内返回：超时上限是 5s，这里给足余量。
	done := make(chan []tool.Entry, 1)
	go func() { done <- a.collectPluginTools(a.PluginProcs) }()
	select {
	case entries := <-done:
		// ok 插件的 echo 应当还在；silent 的没有工具。
		var names []string
		for _, e := range entries {
			names = append(names, e.Spec.Name)
		}
		if !containsName(names, "plugin__ok__echo") {
			t.Fatalf("正常插件的工具没采集到：%v", names)
		}
		if containsName(names, "plugin__silent__echo") {
			t.Fatalf("不应答的插件不该产出工具：%v", names)
		}
	case <-time.After(pluginToolsListTimeout + 10*time.Second):
		t.Fatal("tools/list 采集没有在超时内返回，主线程会被卡住")
	}
}

// containsName 报告切片里是否含 target。
func containsName(names []string, target string) bool {
	for _, n := range names {
		if n == target {
			return true
		}
	}
	return false
}

// TestPluginToolCallUsesOriginalNameEndToEnd 检查插件工具名经清洗后，调用时
// 回传给插件的仍是它声明的原名（点号不能被换成下划线）。
func TestPluginToolCallUsesOriginalNameEndToEnd(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("起真实子进程")
	}
	a := trustTestApp(t)
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writeExecPlugin(t, root, "demo", "1.0.0")
	a.Plugins = plugins.OK(a.LoadPlugins())
	a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}
	t.Setenv("JAGENT_APP_PLUGIN_HELPER", "1")
	// 插件声明的工具名带点号：进注册表会被清洗成 demo__read_file_v2，
	// 但调用时必须回传 "read.file.v2"。
	t.Setenv("JAGENT_APP_PLUGIN_TOOL_NAME", "read.file.v2")

	a.StartPlugins()
	t.Cleanup(a.StopPlugins)
	waitProc(t, a, "demo", plugins.ProcRunning)

	entries := a.collectPluginTools(a.PluginProcs)
	if len(entries) != 1 {
		t.Fatalf("entries = %d", len(entries))
	}
	if got := entries[0].Spec.Name; got != "plugin__demo__read_file_v2" {
		t.Fatalf("注册名 = %q", got)
	}
	call := &ToolCall{Name: "plugin__demo__read_file_v2", Arguments: "{}"}
	res := entries[0].Handle(context.Background(), tool.Input{Call: call})
	// 替身把收到的 name 原样回显成 echo:<name>；必须是原名，不能是清洗后的。
	if res.IsError || !strings.Contains(res.Text, "echo:read.file.v2") {
		t.Fatalf("插件收到的工具名不是原名：%q", res.Text)
	}
}

// TestPluginToolsListFillsEmptySchema 检查插件没给 inputSchema 时宿主补一个
// 空对象 schema，而不是把 null 发给模型。
func TestPluginToolsListFillsEmptySchema(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("起真实子进程")
	}
	a := trustTestApp(t)
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writeExecPlugin(t, root, "demo", "1.0.0")
	a.Plugins = plugins.OK(a.LoadPlugins())
	a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}
	t.Setenv("JAGENT_APP_PLUGIN_HELPER", "1")
	t.Setenv("JAGENT_APP_PLUGIN_TOOL_NO_SCHEMA", "1")

	a.StartPlugins()
	t.Cleanup(a.StopPlugins)
	waitProc(t, a, "demo", plugins.ProcRunning)

	entries := a.collectPluginTools(a.PluginProcs)
	if len(entries) != 1 {
		t.Fatalf("entries = %d", len(entries))
	}
	schema := entries[0].Spec.InputSchema
	if schema == nil {
		t.Fatal("空 schema 没有被兜底，会以 null 发给模型")
	}
	if schema["type"] != "object" {
		t.Fatalf("schema = %+v", schema)
	}
}
