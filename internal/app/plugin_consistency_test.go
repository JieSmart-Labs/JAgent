package app

import (
	"strings"
	"testing"

	"jagent/internal/config"
	"jagent/internal/plugins"
)

// 批 2 的回归测试：清单指纹重建、拒绝信任关进程、hook 载荷 result 键、
// 清单未知字段警告。

// TestReconcileRebuildsOnManifestChange 检查清单内容变了（版本、grants、
// hooks 任一）就关掉旧进程，按新清单重起，并让旧信任失效。
func TestReconcileRebuildsOnManifestChange(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*plugins.Manifest)
	}{
		{"版本变化", func(m *plugins.Manifest) { m.Version = "1.1.0" }},
		{"grants 变化", func(m *plugins.Manifest) { m.Grants = []string{"sessions.write"} }},
		{"hooks 变化", func(m *plugins.Manifest) { m.Hooks = []string{"Stop"} }},
		{"main 变化", func(m *plugins.Manifest) { m.Main = "./other.js" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := trustTestApp(t)
			old := pluginWithCode("demo", "1.0.0")
			old.Manifest.Grants = []string{"sessions.read"}
			old.Manifest.Hooks = []string{"PreToolUse"}
			proc := plugins.NewProcess(old, plugins.ProcessOptions{})
			a.PluginProcs = []*pluginRuntime{{plugin: old, proc: proc}}
			a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}

			next := old
			tc.mutate(&next.Manifest)
			a.Plugins = []plugins.Plugin{next}

			a.reconcilePluginProcs()

			// 旧进程必须被关掉；因为清单变了，信任也失效，新版不会自动起进程。
			if len(a.PluginProcs) != 0 {
				t.Fatalf("清单变化后旧进程还在：%d", len(a.PluginProcs))
			}
			if len(a.PluginTrust) != 0 {
				t.Fatalf("清单变化后旧信任还在：%v", a.PluginTrust)
			}
		})
	}
}

// TestReconcileKeepsUnchangedProcess 检查清单没变的插件保留同一个进程对象，
// 不会因为一次 reload 就重启。
func TestReconcileKeepsUnchangedProcess(t *testing.T) {
	a := trustTestApp(t)
	p := pluginWithCode("demo", "1.0.0")
	p.Manifest.Grants = []string{"sessions.read"}
	proc := plugins.NewProcess(p, plugins.ProcessOptions{})
	a.PluginProcs = []*pluginRuntime{{plugin: p, proc: proc}}
	a.Plugins = []plugins.Plugin{p}
	a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}

	a.reconcilePluginProcs()
	if len(a.PluginProcs) != 1 || a.PluginProcs[0].proc != proc {
		t.Fatal("清单没变却被重建了")
	}
	if len(a.PluginTrust) != 1 {
		t.Fatalf("信任被误清：%v", a.PluginTrust)
	}
}

// TestResolvePluginTrustDenyClosesProcess 检查用户点「不运行」时，已经在跑的
// 进程会被真正关掉，不只是改记录。
func TestResolvePluginTrustDenyClosesProcess(t *testing.T) {
	a := trustTestApp(t)
	p := pluginWithCode("demo", "2.0.0")
	proc := plugins.NewProcess(p, plugins.ProcessOptions{})
	a.Plugins = []plugins.Plugin{p}
	a.PluginProcs = []*pluginRuntime{{plugin: p, proc: proc}}
	// 旧版本被信任过；新版是待询问状态。
	a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}

	a.ResolvePluginTrust("demo", false)

	if len(a.PluginProcs) != 0 {
		t.Fatalf("拒绝后进程仍在跑：%d", len(a.PluginProcs))
	}
	if len(a.PluginDeclined) != 1 || a.PluginDeclined[0] != config.PluginTrustKey("demo", "2.0.0") {
		t.Fatalf("declined = %v", a.PluginDeclined)
	}
}

// TestToolHookPayloadSeparatesResultAndError 检查成功载荷用 result 键、失败
// 载荷用 error 键，两处不混。
func TestToolHookPayloadSeparatesResultAndError(t *testing.T) {
	a := trustTestApp(t)
	call := &ToolCall{Name: "read_file", Arguments: `{"path":"a.txt"}`}

	ok := a.toolHookResultPayload(call, "文件内容")
	if ok["result"] != "文件内容" {
		t.Fatalf("成功载荷缺 result：%+v", ok)
	}
	if _, has := ok["error"]; has {
		t.Fatalf("成功载荷不该有 error：%+v", ok)
	}

	bad := a.toolHookPayload(call, "读取失败")
	if bad["error"] != "读取失败" {
		t.Fatalf("失败载荷缺 error：%+v", bad)
	}
	if _, has := bad["result"]; has {
		t.Fatalf("失败载荷不该有 result：%+v", bad)
	}
}

// TestManifestUnknownFieldWarns 检查拼错的顶层字段名进警告、不阻止加载，
// 且给出相近字段提示。
func TestManifestUnknownFieldWarns(t *testing.T) {
	_, state, diags := plugins.ParseManifest("demo", "/tmp/demo", []byte(`{"name":"demo","hook":["PreToolUse"]}`))
	if state != plugins.StateOK {
		t.Fatalf("未知字段不该阻止加载：%v", state)
	}
	if len(diags) != 1 || !diags[0].Warning {
		t.Fatalf("diags = %+v", diags)
	}
	if !strings.Contains(diags[0].Problem, "hooks") {
		t.Fatalf("没有提示相近字段：%q", diags[0].Problem)
	}
}

// TestManifestKnownFieldsNoWarning 检查合法清单（含 hooks/grants）不产生警告。
func TestManifestKnownFieldsNoWarning(t *testing.T) {
	data := []byte(`{"name":"demo","version":"1.0.0","description":"d","engines":{"jagent":"^0.1.0"},"skills":"skills","agents":"agents","mcpServers":{},"main":"m.js","runtime":"node","grants":["sessions.read"],"hooks":["Stop"]}`)
	_, state, diags := plugins.ParseManifest("demo", "/tmp/demo", data)
	if state != plugins.StateOK {
		t.Fatalf("state = %v diags = %+v", state, diags)
	}
	for _, d := range diags {
		if d.Warning {
			t.Fatalf("合法清单出现警告：%+v", d)
		}
	}
}
