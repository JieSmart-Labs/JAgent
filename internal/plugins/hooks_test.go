package plugins

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// hookHelper 起一个扮演 hook 应答者的插件进程，返回它的 Hooks 通道。
// env 里的键会追加到子进程环境，覆盖 helperProcess 的默认值。
func hookHelper(t *testing.T, env map[string]string) (*Hooks, *Process) {
	t.Helper()
	plugin := testPlugin(t)
	plugin.Manifest.Hooks = []string{string(HookPreToolUse)}
	opts, _ := helperProcess(t, "hook")
	for key, value := range env {
		opts.Env[key] = value
	}
	proc := NewProcess(plugin, opts)
	t.Cleanup(func() { _ = proc.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := proc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return NewHooks(proc), proc
}

func TestHooksRunDecision(t *testing.T) {
	hooks, _ := hookHelper(t, map[string]string{
		"JAGENT_PLUGIN_HOOK_DECISION": "deny",
		"JAGENT_PLUGIN_HOOK_TEXT":     "不允许执行",
	})
	outcome, err := hooks.Run(context.Background(), HookPreToolUse, map[string]any{"tool": "bash"})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Decision != HookDecisionDeny {
		t.Fatalf("decision = %q", outcome.Decision)
	}
	if outcome.Text != "不允许执行" {
		t.Fatalf("text = %q", outcome.Text)
	}
	if outcome.Continue {
		t.Fatal("continue should be false")
	}
}

func TestHooksRunEmptyResponseIsAllow(t *testing.T) {
	hooks, _ := hookHelper(t, map[string]string{"JAGENT_PLUGIN_HOOK_DECISION": ""})
	outcome, err := hooks.Run(context.Background(), HookPreToolUse, nil)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Decision != HookDecisionAllow || outcome.Text != "" || outcome.Continue {
		t.Fatalf("outcome = %+v", outcome)
	}
}

func TestHooksRunInvalidDecisionIsAllow(t *testing.T) {
	hooks, _ := hookHelper(t, map[string]string{"JAGENT_PLUGIN_HOOK_DECISION": "maybe"})
	outcome, err := hooks.Run(context.Background(), HookPreToolUse, nil)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Decision != HookDecisionAllow {
		t.Fatalf("decision = %q", outcome.Decision)
	}
}

func TestHooksRunContinueFlag(t *testing.T) {
	hooks, _ := hookHelper(t, map[string]string{"JAGENT_PLUGIN_HOOK_CONTINUE": "1"})
	outcome, err := hooks.Run(context.Background(), HookStop, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Continue {
		t.Fatal("continue should be true")
	}
}

func TestHooksRunWhenInactive(t *testing.T) {
	plugin := testPlugin(t)
	proc := NewProcess(plugin, ProcessOptions{})
	t.Cleanup(func() { _ = proc.Close() })
	_, err := NewHooks(proc).Run(context.Background(), HookPreToolUse, nil)
	if err == nil || !strings.Contains(err.Error(), "未运行") {
		t.Fatalf("err = %v", err)
	}
}

func TestHooksRunPayloadRoundTrip(t *testing.T) {
	hooks, _ := hookHelper(t, map[string]string{"JAGENT_PLUGIN_HELPER": "hook-echo"})
	payload := map[string]any{"tool": "read_file", "arguments": `{"path":"a.txt"}`}
	outcome, err := hooks.Run(context.Background(), HookPreToolUse, payload)
	if err != nil {
		t.Fatal(err)
	}
	var echoed struct {
		Event      string         `json:"event"`
		Payload    map[string]any `json:"payload"`
		DeadlineMs *int64         `json:"deadlineMs"`
	}
	if err := json.Unmarshal([]byte(outcome.Text), &echoed); err != nil {
		t.Fatalf("echoed params is not JSON: %v (%q)", err, outcome.Text)
	}
	if echoed.Event != string(HookPreToolUse) {
		t.Fatalf("event = %q", echoed.Event)
	}
	if echoed.Payload["tool"] != "read_file" || echoed.Payload["arguments"] != `{"path":"a.txt"}` {
		t.Fatalf("payload = %+v", echoed.Payload)
	}
	if echoed.DeadlineMs == nil {
		t.Fatal("deadlineMs missing")
	}
}

func TestHooksRunDeadlineReported(t *testing.T) {
	hooks, _ := hookHelper(t, map[string]string{"JAGENT_PLUGIN_HELPER": "hook-echo"})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	outcome, err := hooks.Run(ctx, HookPreToolUse, nil)
	if err != nil {
		t.Fatal(err)
	}
	var echoed struct {
		DeadlineMs int64 `json:"deadlineMs"`
	}
	if err := json.Unmarshal([]byte(outcome.Text), &echoed); err != nil {
		t.Fatal(err)
	}
	if echoed.DeadlineMs <= 0 || echoed.DeadlineMs > 2000 {
		t.Fatalf("deadlineMs = %d", echoed.DeadlineMs)
	}
}

func TestHooksRunTimeout(t *testing.T) {
	hooks, _ := hookHelper(t, map[string]string{"JAGENT_PLUGIN_HELPER": "hook-silent"})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := hooks.Run(ctx, HookPreToolUse, nil); err == nil {
		t.Fatal("不给响应的插件应超时报错")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("超时等待过久：%v", elapsed)
	}
}

// TestHookEventsListed 校验导出的事件表顺序与判定函数一致。
func TestHookEventsListed(t *testing.T) {
	want := []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "PostToolUse", "PostToolUseFailure", "Stop"}
	if len(HookEvents) != len(want) {
		t.Fatalf("events = %v", HookEvents)
	}
	for i, name := range want {
		if string(HookEvents[i]) != name {
			t.Fatalf("event %d = %q, want %q", i, HookEvents[i], name)
		}
		if !ValidHookEvent(name) {
			t.Fatalf("%q should be valid", name)
		}
	}
	if ValidHookEvent("SessionEnd") {
		t.Fatal("SessionEnd must not be valid")
	}
}

// TestParseManifestHooks 校验 hooks 字段：去重保序、未知事件判非法。
func TestParseManifestHooks(t *testing.T) {
	dir := t.TempDir()
	pluginDir := writePlugin(t, dir, "hooked", `{"name":"hooked","hooks":["PreToolUse","Stop","PreToolUse"]}`)
	m, state, diags := ParseManifest("hooked", pluginDir, []byte(`{"name":"hooked","hooks":["PreToolUse","Stop","PreToolUse"]}`))
	if state != StateOK {
		t.Fatalf("state = %s (diags %v)", state, diags)
	}
	if len(m.Hooks) != 2 || m.Hooks[0] != "PreToolUse" || m.Hooks[1] != "Stop" {
		t.Fatalf("hooks = %v", m.Hooks)
	}

	bad := writePlugin(t, dir, "badhook", `{"name":"badhook","hooks":["PreToolUse","SessionEnd"]}`)
	_, state, diags = ParseManifest("badhook", bad, []byte(`{"name":"badhook","hooks":["PreToolUse","SessionEnd"]}`))
	if state != StateInvalid {
		t.Fatalf("state = %s", state)
	}
	if len(diags) != 1 || diags[0].Field != "hooks" {
		t.Fatalf("diags = %+v", diags)
	}
	if !strings.Contains(diags[0].Problem, "SessionEnd") {
		t.Fatalf("problem should name the offending value: %q", diags[0].Problem)
	}
}
