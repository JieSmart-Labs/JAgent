package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"jagent/internal/config"
	"jagent/internal/plugins"
	"jagent/internal/tool"
)

// TestAppPluginHelperProcess 是 app 层端到端测试用的插件替身：测试二进制
// 用 -test.run 把自己拉起来，应答 lifecycle 与 tools/*。它只实现编排测试
// 需要的最小协议：激活、关闭、工具表、工具调用（回显工具名）。
//
// hook/run 的应答按插件名从环境变量读取：JAGENT_APP_PLUGIN_HOOK_DECISION_<名字>
// 指定决策（默认 allow），JAGENT_APP_PLUGIN_HOOK_TEXT_<名字> 是改写文本，
// JAGENT_APP_PLUGIN_HOOK_CONTINUE_<名字>=1 要求继续，
// JAGENT_APP_PLUGIN_HOOK_SILENT_<名字>=1 时不应答（测试超时）。设了
// JAGENT_APP_PLUGIN_HOOK_LOG 时每次调用追加一行「名字 事件」，供测试断言
// 串行顺序。
func TestAppPluginHelperProcess(t *testing.T) {
	if os.Getenv("JAGENT_APP_PLUGIN_HELPER") == "" {
		return
	}
	write := func(value any) {
		body, err := json.Marshal(value)
		if err != nil {
			os.Exit(1)
		}
		os.Stdout.Write(append(body, '\n'))
	}
	logHook := func(text string) {
		path := os.Getenv("JAGENT_APP_PLUGIN_HOOK_LOG")
		if path == "" {
			return
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		fmt.Fprintln(f, text)
		f.Close()
	}
	var pluginName string
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(line, &message); err != nil {
			continue
		}
		answer := func(result any) {
			write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(message.ID), "result": result})
		}
		switch message.Method {
		case "lifecycle/activate":
			var params struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(message.Params, &params)
			pluginName = params.Name
			answer(map[string]any{})
		case "lifecycle/deactivate":
			answer(map[string]any{})
		case "tools/list":
			answer(map[string]any{"tools": []map[string]any{{
				"name":        "echo",
				"description": "回显",
				"inputSchema": map[string]any{"type": "object"},
				"readOnly":    true,
			}}})
		case "tools/call":
			var params struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(message.Params, &params)
			answer(map[string]any{"content": []map[string]any{{
				"type": "text",
				"text": "echo:" + params.Name,
			}}})
		case "hook/run":
			var params struct {
				Event   string `json:"event"`
				Payload any    `json:"payload"`
			}
			_ = json.Unmarshal(message.Params, &params)
			logHook(pluginName + " " + params.Event)
			suffix := strings.ToUpper(pluginName)
			if os.Getenv("JAGENT_APP_PLUGIN_HOOK_SILENT_"+suffix) == "1" {
				continue
			}
			if os.Getenv("JAGENT_APP_PLUGIN_HOOK_ECHO_"+suffix) == "1" {
				// 原样回显整个 params，供测试断言载荷原封到达。
				answer(map[string]any{"decision": "allow", "text": string(message.Params)})
				continue
			}
			decision := os.Getenv("JAGENT_APP_PLUGIN_HOOK_DECISION_" + suffix)
			if decision == "" {
				decision = "allow"
			}
			answer(map[string]any{
				"decision": decision,
				"text":     os.Getenv("JAGENT_APP_PLUGIN_HOOK_TEXT_" + suffix),
				"continue": os.Getenv("JAGENT_APP_PLUGIN_HOOK_CONTINUE_"+suffix) == "1",
			})
		}
	}
}

// writeExecPlugin 造一个 runtime=exec 的插件：main.sh 是一层包装，exec 到
// 测试二进制并让它扮演插件。环境变量由进程继承（helper 模式开关在测试里
// 用 t.Setenv 设好），因此不用改动生产代码的 ProcessOptions。
func writeExecPlugin(t *testing.T, root, name, version string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("exec 插件用 sh 脚本包装，Windows 没有")
	}
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`{"name":%q,"version":%q,"main":"./main.sh","runtime":"exec"}`, name, version)
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nexec " + shellQuote(os.Args[0]) + " -test.run=TestAppPluginHelperProcess\n"
	if err := os.WriteFile(filepath.Join(dir, "main.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// shellQuote 给路径加单引号，避免路径里的空格拆开命令行。
func shellQuote(path string) string {
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// waitProc 轮询进程状态，直到达到期望值或超时。
func waitProc(t *testing.T, a *App, name string, want plugins.ProcState) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if a.PluginProcState(name) == string(want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待 %s 进程状态 %q 超时，当前 %q", name, want, a.PluginProcState(name))
}

// TestPluginEndToEnd 走完一条真实链路：已信任的 exec 插件起进程、工具以
// plugin__ 前缀进注册表、能按名字调用并把结果带回、关闭后进程与工具都撤下。
func TestPluginEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("起真实子进程")
	}
	a := trustTestApp(t)
	t.Setenv("JAGENT_APP_PLUGIN_HELPER", "1")
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writeExecPlugin(t, root, "demo", "1.0.0")
	a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}

	a.LoadPlugins()
	a.StartPlugins()
	defer a.StopPlugins()

	if len(a.PluginProcs) != 1 {
		t.Fatalf("procs = %d, want 1", len(a.PluginProcs))
	}
	waitProc(t, a, "demo", plugins.ProcRunning)

	// 激活成功后工具应当已经进注册表。
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && a.PluginToolCount() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	full := plugins.PluginToolName("demo", "echo")
	if full != "plugin__demo__echo" {
		t.Fatalf("tool name = %q", full)
	}
	entry, ok := a.toolRegistry().Lookup(full)
	if !ok {
		t.Fatalf("plugin tool %q not registered; count=%d", full, a.PluginToolCount())
	}
	if entry.Source != tool.SourcePlugin || entry.Owner != "demo" {
		t.Fatalf("entry source=%v owner=%q", entry.Source, entry.Owner)
	}

	// 调用一次，结果应当回到宿主。
	res := a.executePluginTool(t, full)
	if res.IsError || !strings.Contains(res.Text, "echo:echo") {
		t.Fatalf("call result = %+v", res)
	}

	// 关闭后工具与进程都撤下。
	a.StopPlugins()
	if _, ok := a.toolRegistry().Lookup(full); ok {
		t.Fatal("plugin tool still registered after stop")
	}
	if a.PluginToolCount() != 0 {
		t.Fatalf("count = %d after stop", a.PluginToolCount())
	}
}

// executePluginTool 通过注册表执行一次插件工具。
func (a *App) executePluginTool(t *testing.T, name string) ToolResult {
	t.Helper()
	entry, ok := a.toolRegistry().Lookup(name)
	if !ok {
		t.Fatalf("tool %q not found", name)
	}
	call := &ToolCall{Name: name, Arguments: `{}`}
	return entry.Handle(context.Background(), tool.Input{Call: call})
}

// TestPluginUntrustedNeverStarts 检查未信任的带代码插件不起进程、不登记工具，
// 但它的技能等声明式组件仍然可用（降级）。
func TestPluginUntrustedNeverStarts(t *testing.T) {
	if testing.Short() {
		t.Skip("起真实子进程")
	}
	a := trustTestApp(t)
	t.Setenv("JAGENT_APP_PLUGIN_HELPER", "1")
	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writeExecPlugin(t, root, "demo", "1.0.0")
	// 不写 PluginTrust：等于用户还没同意。

	a.LoadPlugins()
	a.StartPlugins()
	defer a.StopPlugins()

	if len(a.PluginProcs) != 0 {
		t.Fatalf("untrusted plugin started %d processes", len(a.PluginProcs))
	}
	if a.PluginToolCount() != 0 {
		t.Fatalf("untrusted plugin registered tools")
	}
	if len(a.Plugins) != 1 || a.Plugins[0].State != plugins.StateOK {
		t.Fatalf("declarative part should stay available: %+v", a.Plugins)
	}
}
