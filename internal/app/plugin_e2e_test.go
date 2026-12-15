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
//
// JAGENT_APP_PLUGIN_HELPER 选模式：默认「1」只做上面这些；「sessions」在
// 激活后额外向宿主发 sessions/list、sessions/read、sessions/send 三个请求，
// 把应答里的结果记进 JAGENT_APP_PLUGIN_RESULT 指向的文件；「notify」发两条
// notifications/show，用它验证限流。模式只影响额外行为，默认模式的行为不变。
func TestAppPluginHelperProcess(t *testing.T) {
	mode := os.Getenv("JAGENT_APP_PLUGIN_HELPER")
	if mode == "" {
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
	// sender 以固定 id 向宿主发请求，并把结果写回 stdout 之外的地方：替身
	// 与宿主共用一个 stdout 通道，宿主请求与应答都走它，因此这里只把结果
	// 记到文件，测试读文件断言。
	nextID := 100
	send := func(method string, params any) {
		nextID++
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": nextID, "method": method, "params": params})
		os.Stdout.Write(append(body, '\n'))
	}
	record := func(line string) {
		if path := os.Getenv("JAGENT_APP_PLUGIN_RESULT"); path != "" {
			f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err != nil {
				return
			}
			f.WriteString(line + "\n")
			f.Close()
		}
	}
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
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(line, &message); err != nil {
			continue
		}
		answer := func(result any) {
			write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(message.ID), "result": result})
		}
		// 宿主对替身请求的应答：记一行结果，供测试断言拒绝码或数据。
		if message.Method == "" && len(message.ID) > 0 {
			record(string(line))
			continue
		}
		switch message.Method {
		case "lifecycle/activate":
			var params struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(message.Params, &params)
			pluginName = params.Name
			answer(map[string]any{})
			// 通道模式在激活之后才发请求：此时宿主已把工具与请求路由挂好。
			switch mode {
			case "sessions":
				send("sessions/list", map[string]any{})
				send("sessions/read", map[string]any{"id": os.Getenv("JAGENT_APP_PLUGIN_SESSION"), "limit": 10})
				send("sessions/send", map[string]any{"id": os.Getenv("JAGENT_APP_PLUGIN_SESSION"), "text": "来自插件的提醒"})
			case "notify":
				send("notifications/show", map[string]any{"title": "第一条", "body": "构建完成"})
				send("notifications/show", map[string]any{"title": "第二条", "body": "应当被限流"})
			case "models":
				send("models/list", map[string]any{})
				send("models/get", map[string]any{"ref": ""})
				send("models/get", map[string]any{"ref": "claude/claude-sonnet"})
			}
		case "lifecycle/deactivate":
			answer(map[string]any{})
		case "tools/list":
			// 按插件名区分：JAGENT_APP_PLUGIN_TOOLS_SILENT_<名字大写>=1 时不应答。
			if os.Getenv("JAGENT_APP_PLUGIN_TOOLS_SILENT_"+strings.ToUpper(pluginName)) == "1" {
				// 永不回应：宿主 tools/list 的超时与「不冻结主线程」靠它验证。
				continue
			}
			name := os.Getenv("JAGENT_APP_PLUGIN_TOOL_NAME")
			if name == "" {
				name = "echo"
			}
			item := map[string]any{
				"name":        name,
				"description": "回显",
				"readOnly":    true,
			}
			// 不写 schema 时验证宿主补空对象 schema，而不是把 null 发给模型。
			if os.Getenv("JAGENT_APP_PLUGIN_TOOL_NO_SCHEMA") != "1" {
				item["inputSchema"] = map[string]any{"type": "object"}
			}
			answer(map[string]any{"tools": []map[string]any{item}})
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

// writeExecPluginGrants 与 writeExecPlugin 相同，但清单里带上 grants，供
// 宿主通道的端到端测试使用。
func writeExecPluginGrants(t *testing.T, root, name, version string, grants ...string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("exec 插件用 sh 脚本包装，Windows 没有")
	}
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"name":    name,
		"version": version,
		"main":    "./main.sh",
		"runtime": "exec",
		"grants":  grants,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nexec " + shellQuote(os.Args[0]) + " -test.run=TestAppPluginHelperProcess\n"
	if err := os.WriteFile(filepath.Join(dir, "main.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// waitResultLines 等替身把 host 应答写满 n 行，返回这些行。
func waitResultLines(t *testing.T, path string, n int) []string {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) >= n {
				return lines
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	data, _ := os.ReadFile(path)
	t.Fatalf("等待 %d 行应答超时，当前内容 %q", n, string(data))
	return nil
}

// TestPluginChannelEndToEnd 走完通道的真实链路：插件进程在激活后主动请求
// sessions/list、sessions/read、sessions/send，宿主按已批准的 grant 应答，
// 消息带 plugin: 来源落库。
func TestPluginChannelEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("起真实子进程")
	}
	a := trustTestApp(t)
	st, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	a.ChatStore = st
	conv := NewConversation()
	conv.Title = "端到端"
	if err := st.CreateConversation(conv); err != nil {
		t.Fatal(err)
	}
	user := conv.Add(ChatUser, "原始问题", ChatDone)
	if err := st.AppendMessage(conv, user); err != nil {
		t.Fatal(err)
	}
	resultFile := filepath.Join(t.TempDir(), "result.log")
	t.Setenv("JAGENT_APP_PLUGIN_HELPER", "sessions")
	t.Setenv("JAGENT_APP_PLUGIN_RESULT", resultFile)
	t.Setenv("JAGENT_APP_PLUGIN_SESSION", conv.ID)
	a.PluginGrantApprover = func(plugin, grant string) bool { return true }

	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writeExecPluginGrants(t, root, "demo", "1.0.0",
		plugins.GrantSessionsRead, plugins.GrantSessionsWrite)
	a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}
	a.LoadPlugins()
	a.StartPlugins()
	defer a.StopPlugins()
	waitProc(t, a, "demo", plugins.ProcRunning)

	lines := waitResultLines(t, resultFile, 3)
	// 三条请求的应答是并发写回的，顺序不确定，按内容匹配。
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, `"title":"端到端"`) {
		t.Fatalf("sessions/list 应答缺失：%s", joined)
	}
	if !strings.Contains(joined, "原始问题") {
		t.Fatalf("sessions/read 应答缺失：%s", joined)
	}
	if !strings.Contains(joined, "delivered") {
		t.Fatalf("sessions/send 应答缺失：%s", joined)
	}
	reloaded, err := st.ConversationByID(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range reloaded.Messages {
		if m.Source == "plugin:demo" && m.Text == "来自插件的提醒" {
			found = true
		}
	}
	if !found {
		t.Fatalf("插件消息没有落库：%+v", reloaded.Messages)
	}
}

// TestPluginChannelEndToEndNotDeclared 检查未声明 grant 的插件收到拒绝码。
func TestPluginChannelEndToEndNotDeclared(t *testing.T) {
	if testing.Short() {
		t.Skip("起真实子进程")
	}
	a := trustTestApp(t)
	resultFile := filepath.Join(t.TempDir(), "result.log")
	t.Setenv("JAGENT_APP_PLUGIN_HELPER", "sessions")
	t.Setenv("JAGENT_APP_PLUGIN_RESULT", resultFile)
	t.Setenv("JAGENT_APP_PLUGIN_SESSION", "whatever")
	asked := 0
	a.PluginGrantApprover = func(string, string) bool { asked++; return true }

	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writeExecPluginGrants(t, root, "demo", "1.0.0")
	a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}
	a.LoadPlugins()
	a.StartPlugins()
	defer a.StopPlugins()
	waitProc(t, a, "demo", plugins.ProcRunning)

	lines := waitResultLines(t, resultFile, 3)
	for i, line := range lines {
		if !strings.Contains(line, plugins.GrantNotDeclared) {
			t.Fatalf("第 %d 行没有拒绝码：%s", i+1, line)
		}
	}
	if asked != 0 {
		t.Fatalf("未声明时不应询问用户，实际 %d 次", asked)
	}
}

// TestPluginNotifyEndToEnd 检查插件进程发两条通知时第二条被限流，第一条按
// 插件名前缀展示（通知本身由注入的 PluginNotifier 记录，不碰系统）。
func TestPluginNotifyEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("起真实子进程")
	}
	a := trustTestApp(t)
	resultFile := filepath.Join(t.TempDir(), "result.log")
	t.Setenv("JAGENT_APP_PLUGIN_HELPER", "notify")
	t.Setenv("JAGENT_APP_PLUGIN_RESULT", resultFile)
	a.PluginGrantApprover = func(string, string) bool { return true }
	var shown []string
	a.PluginNotifier = func(plugin, id, title, body string) error {
		shown = append(shown, plugin+"|"+title+"|"+body)
		return nil
	}

	root := filepath.Join(a.HomeDir, ".jagent", "plugins")
	writeExecPluginGrants(t, root, "demo", "1.0.0", plugins.GrantNotifications)
	a.PluginTrust = []string{config.PluginTrustKey("demo", "1.0.0")}
	a.LoadPlugins()
	a.StartPlugins()
	defer a.StopPlugins()
	waitProc(t, a, "demo", plugins.ProcRunning)

	lines := waitResultLines(t, resultFile, 2)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, `"shown":true`) {
		t.Fatalf("没有通知被放行：%s", joined)
	}
	if !strings.Contains(joined, pluginCodeNotifyThrottled) {
		t.Fatalf("第二条通知没有被限流：%s", joined)
	}
	// 两条请求并发到达，谁先谁后不确定；只有一条被展示，且标题带插件前缀。
	if len(shown) != 1 || !strings.Contains(shown[0], "demo · ") {
		t.Fatalf("shown = %v", shown)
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
