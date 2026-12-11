package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestPluginHelperProcess 是被测进程的替身：测试二进制用 -test.run 加环境
// 变量把它自己拉起来，它按 JAGENT_PLUGIN_HELPER 的模式扮演插件。
//
// 模式：echo（默认，完整协议）、silent（不应答激活）、die（应答激活后立即
// 退出，崩溃次数由 JAGENT_PLUGIN_COUNT 文件控制，前三次退出第四次存活）、
// hook（应答 hook/run；JAGENT_PLUGIN_HOOK_DECISION 指定决策，JAGENT_PLUGIN_HOOK_ECHO=1
// 时把载荷原样放进 text）。
func TestPluginHelperProcess(t *testing.T) {
	mode := os.Getenv("JAGENT_PLUGIN_HELPER")
	if mode == "" {
		return
	}
	logPath := os.Getenv("JAGENT_PLUGIN_LOG")
	logf := func(format string, args ...any) {
		if logPath == "" {
			return
		}
		f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		fmt.Fprintf(f, format+"\n", args...)
		f.Close()
	}
	write := func(value any) {
		body, err := json.Marshal(value)
		if err != nil {
			os.Exit(1)
		}
		os.Stdout.Write(append(body, '\n'))
	}
	answer := func(id json.RawMessage, result any) {
		write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "result": result})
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
		}
		if err := json.Unmarshal(line, &message); err != nil {
			continue
		}
		logf("method=%s", message.Method)
		switch message.Method {
		case "lifecycle/activate":
			switch mode {
			case "silent":
				continue
			case "flaky":
				// 第一次激活正常，之后每次都不应答，让自动重启必然超时。
				if dieCount() > 1 {
					continue
				}
			}
			answer(message.ID, map[string]any{})
			// 插件向宿主发一个请求，验证宿主侧应答通道；应答内容记进日志。
			write(map[string]any{"jsonrpc": "2.0", "id": 100, "method": "host/ping"})
			if mode == "die" {
				count := dieCount()
				if count <= 3 {
					os.Exit(3)
				}
			}
			if mode == "flaky" {
				os.Exit(4)
			}
		case "tools/list":
			answer(message.ID, map[string]any{"tools": []map[string]any{
				{
					"name":        "echo",
					"description": "Echo text",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{"text": map[string]any{"type": "string"}},
					},
					"readOnly": true,
				},
				{
					"name":        "fail",
					"description": "Always fails",
					"mutating":    true,
				},
				{
					"name":        "",
					"description": "Nameless tools are dropped",
				},
			}})
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(message.Params, &params)
			text, _ := params.Arguments["text"].(string)
			switch params.Name {
			case "slow":
				logf("slow-waiting")
				continue
			case "notify":
				write(map[string]any{"jsonrpc": "2.0", "method": "notifications/tools/list_changed"})
			}
			if params.Name == "fail" {
				answer(message.ID, map[string]any{
					"content": []map[string]any{{"type": "text", "text": "boom"}},
					"isError": true,
				})
				continue
			}
			answer(message.ID, map[string]any{
				"content": []map[string]any{{"type": "text", "text": "echo: " + text}},
			})
		case "lifecycle/deactivate":
			if mode == "stubborn" {
				continue
			}
			answer(message.ID, map[string]any{})
			os.Exit(0)
		case "hook/run":
			logf("hook=%s", strings.TrimSpace(string(message.Params)))
			switch mode {
			case "hook-echo":
				// 原样回显收到的载荷，供测试断言载荷没被改写。
				answer(message.ID, map[string]any{
					"decision": "allow",
					"text":     string(message.Params),
				})
			case "hook-silent":
				// 不应答，让调用方走到超时。
				continue
			default:
				decision := os.Getenv("JAGENT_PLUGIN_HOOK_DECISION")
				if decision == "" {
					decision = HookDecisionAllow
				}
				answer(message.ID, map[string]any{
					"decision": decision,
					"text":     os.Getenv("JAGENT_PLUGIN_HOOK_TEXT"),
					"continue": os.Getenv("JAGENT_PLUGIN_HOOK_CONTINUE") == "1",
				})
			}
		case "notifications/cancelled":
			logf("cancelled=%s", strings.TrimSpace(string(message.Params)))
		default:
			if len(message.ID) > 0 && message.Method != "" {
				// 这里可能是宿主对 host/ping 的应答（没有 method），上面已
				// 经被 method 为空的行跳过；真正的未知请求回 -32601。
				write(map[string]any{
					"jsonrpc": "2.0",
					"id":      json.RawMessage(message.ID),
					"error":   map[string]any{"code": -32601, "message": "不支持"},
				})
			}
		}
	}
	os.Exit(0)
}

// dieCount 在计数器文件上自增并返回新值，用来让 die 模式前三次崩溃、第四次
// 存活。
func dieCount() int {
	path := os.Getenv("JAGENT_PLUGIN_COUNT")
	if path == "" {
		return 99
	}
	data, _ := os.ReadFile(path)
	count, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	count++
	_ = os.WriteFile(path, []byte(strconv.Itoa(count)), 0o600)
	return count
}

// testPlugin 造一个清单已就绪的插件对象，Dir 指向临时目录。
func testPlugin(t *testing.T) Plugin {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	return Plugin{
		Name:  "demo",
		Dir:   dir,
		State: StateOK,
		Manifest: Manifest{
			Name:    "demo",
			Version: "1.0.0",
		},
	}
}

// helperProcess 返回以测试二进制自执行为插件的启动参数与日志路径。
func helperProcess(t *testing.T, mode string) (ProcessOptions, string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "helper.log")
	opts := ProcessOptions{
		commandLine:     []string{os.Args[0], "-test.run=TestPluginHelperProcess"},
		Env:             map[string]string{"JAGENT_PLUGIN_HELPER": mode, "JAGENT_PLUGIN_LOG": logPath},
		RestartDelay:    20 * time.Millisecond,
		ActivateTimeout: 300 * time.Millisecond,
	}
	if mode == "die" || mode == "flaky" {
		opts.Env["JAGENT_PLUGIN_COUNT"] = filepath.Join(t.TempDir(), "count")
	}
	return opts, logPath
}

// waitState 轮询进程状态，直到达到期望值或超时。
func waitState(t *testing.T, p *Process, want ProcState, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if p.State() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待状态 %q 超时，当前 %q", want, p.State())
}

// waitFileContains 轮询文件内容，直到包含 want 或超时。
func waitFileContains(t *testing.T, path, want string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		data, _ := os.ReadFile(path)
		last = string(data)
		if strings.Contains(last, want) {
			return last
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待 %s 包含 %q 超时，当前内容 %q", path, want, last)
	return last
}

func TestProcessLifecycle(t *testing.T) {
	plugin := testPlugin(t)
	opts, logPath := helperProcess(t, "echo")
	proc := NewProcess(plugin, opts)

	requested := make(chan string, 1)
	proc.OnRequest(func(_ context.Context, method string, params json.RawMessage) (any, error) {
		if method != "host/ping" {
			t.Errorf("意外的插件请求 %s", method)
		}
		requested <- method
		return map[string]any{"pong": true}, nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := proc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if proc.State() != ProcRunning {
		t.Fatalf("启动后状态 %q", proc.State())
	}
	if proc.Transport() == nil {
		t.Fatal("运行时应持有连接")
	}
	select {
	case <-requested:
	case <-time.After(3 * time.Second):
		t.Fatal("宿主没有收到插件的请求")
	}

	if err := proc.Stop(); err != nil {
		t.Fatal(err)
	}
	if proc.State() != ProcInactive {
		t.Fatalf("停止后状态 %q", proc.State())
	}
	if proc.Transport() != nil {
		t.Fatal("停止后不应持有连接")
	}
	// 重复停止与关闭都返回 nil。
	if err := proc.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := proc.Close(); err != nil {
		t.Fatal(err)
	}
	if err := proc.Close(); err != nil {
		t.Fatal(err)
	}
	if err := proc.Start(context.Background()); err == nil {
		t.Fatal("关闭后启动应报错")
	}
	waitFileContains(t, logPath, "method=lifecycle/activate", 3*time.Second)
	waitFileContains(t, logPath, "method=lifecycle/deactivate", 3*time.Second)
}

func TestProcessActivateTimeout(t *testing.T) {
	plugin := testPlugin(t)
	opts, _ := helperProcess(t, "silent")
	opts.ActivateTimeout = 200 * time.Millisecond
	proc := NewProcess(plugin, opts)
	defer proc.Close()

	start := time.Now()
	err := proc.Start(context.Background())
	if err == nil {
		t.Fatal("激活超时应报错")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("激活超时等待过久：%v", elapsed)
	}
	if proc.State() != ProcFailed {
		t.Fatalf("激活失败后状态 %q", proc.State())
	}
	if proc.Transport() != nil {
		t.Fatal("失败的启动不应留下连接")
	}
}

func TestProcessCrashBudgetAndManualRetry(t *testing.T) {
	plugin := testPlugin(t)
	opts, _ := helperProcess(t, "die")
	opts.ActivateTimeout = 2 * time.Second
	proc := NewProcess(plugin, opts)
	defer proc.Close()

	// 前三次启动成功后崩溃，第四次起存活。
	if err := proc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitState(t, proc, ProcStopped, 10*time.Second)

	// stopped 状态下不会自动重启。
	time.Sleep(150 * time.Millisecond)
	if proc.State() != ProcStopped {
		t.Fatalf("崩溃预算用尽后应停在 stopped，实际 %q", proc.State())
	}

	// 手动重试可以恢复。
	if err := proc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if proc.State() != ProcRunning {
		t.Fatalf("手动重试后应运行，实际 %q", proc.State())
	}
}

func TestProcessNoExecutable(t *testing.T) {
	plugin := testPlugin(t)
	proc := NewProcess(plugin, ProcessOptions{})
	defer proc.Close()
	if err := proc.Start(context.Background()); err != ErrNoExecutable {
		t.Fatalf("没有 main 时应返回 ErrNoExecutable，实际 %v", err)
	}
	if proc.State() != ProcFailed {
		t.Fatalf("状态 %q", proc.State())
	}
}

func TestProcessExecMissingMain(t *testing.T) {
	plugin := testPlugin(t)
	plugin.Manifest.Main = "bin/missing"
	plugin.Manifest.Runtime = RuntimeExec
	proc := NewProcess(plugin, ProcessOptions{})
	defer proc.Close()
	err := proc.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "不是可执行文件") {
		t.Fatalf("main 不存在时应报错，实际 %v", err)
	}
}

func TestProcessMainOutsideRoot(t *testing.T) {
	plugin := testPlugin(t)
	plugin.Manifest.Main = "../escape.js"
	plugin.Manifest.Runtime = RuntimeNode
	proc := NewProcess(plugin, ProcessOptions{})
	defer proc.Close()
	err := proc.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "插件目录之外") {
		t.Fatalf("越界 main 应报错，实际 %v", err)
	}
}

func TestProcessUnknownRuntime(t *testing.T) {
	plugin := testPlugin(t)
	plugin.Manifest.Main = "main.js"
	plugin.Manifest.Runtime = "python"
	proc := NewProcess(plugin, ProcessOptions{})
	defer proc.Close()
	err := proc.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "runtime") {
		t.Fatalf("未知 runtime 应报错，实际 %v", err)
	}
}

func TestProcessStartTwiceNoop(t *testing.T) {
	plugin := testPlugin(t)
	opts, _ := helperProcess(t, "echo")
	proc := NewProcess(plugin, opts)
	defer proc.Close()
	if err := proc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := proc.Transport()
	if err := proc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if proc.Transport() != first {
		t.Fatal("重复启动不应换连接")
	}
}

func TestProcessHandleRequestWithoutHandler(t *testing.T) {
	plugin := testPlugin(t)
	opts, logPath := helperProcess(t, "echo")
	proc := NewProcess(plugin, opts)
	defer proc.Close()
	if err := proc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 没有注册处理器时插件请求得到 -32601；helper 不记应答，这里只确认
	// 连接仍然可用。
	if proc.Transport() == nil {
		t.Fatal("连接应仍在")
	}
	waitFileContains(t, logPath, "method=lifecycle/activate", 3*time.Second)
}

func TestProcessDeactivateTimeoutKills(t *testing.T) {
	plugin := testPlugin(t)
	opts, _ := helperProcess(t, "stubborn")
	opts.DeactivateTimeout = 100 * time.Millisecond
	proc := NewProcess(plugin, opts)
	if err := proc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	transport := proc.Transport()
	start := time.Now()
	if err := proc.Stop(); err != nil {
		t.Fatal(err)
	}
	// deactivate 超时后应结束进程组，且整个 Stop 不超过几个超时周期。
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("停止耗时 %v", elapsed)
	}
	select {
	case <-transport.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("停止后进程仍在")
	}
	if proc.State() != ProcInactive {
		t.Fatalf("状态 %q", proc.State())
	}
}

func TestProcessAutoRestartFailureCountsAsCrash(t *testing.T) {
	plugin := testPlugin(t)
	opts, _ := helperProcess(t, "flaky")
	opts.ActivateTimeout = 150 * time.Millisecond
	proc := NewProcess(plugin, opts)
	defer proc.Close()

	if err := proc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 第一次重启起不来（插件不再应答激活），失败也要计入崩溃预算，
	// 最终停在 stopped 而不是无限重试。
	waitState(t, proc, ProcStopped, 10*time.Second)
	if err := proc.Start(context.Background()); err == nil {
		t.Fatal("手动重试激活超时应报错")
	}
}
