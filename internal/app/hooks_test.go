package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"jagent/internal/config"
	"jagent/internal/plugins"

	"github.com/egoist/mygo/ui/richtext"
)

// 本文件覆盖 D 阶段（hook 接缝）在 app 层的行为：聚合收紧规则、载荷裁剪、
// 超时降级、Stop 继续次数上限、UserPromptSubmit 拒绝后保留草稿。插件替身
// 由 TestAppPluginHelperProcess 提供，按插件名读环境变量决定应答。

// hookTestApp 造一个工作区、home 与设置文件都隔离的应用，不启动任何发现
// 之外的组件。
func hookTestApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("JAGENT_APP_PLUGIN_HELPER", "1")
	a := trustTestApp(t)
	a.HookTimeout = 2 * time.Second
	a.Stream = func(context.Context, StreamRequest, func(StreamEvent)) error { return nil }
	return a
}

// writeExecPluginHooks 与 writeExecPlugin 相同，额外写进 hooks 声明。
func writeExecPluginHooks(t *testing.T, root, name, version string, hooks []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("exec 插件用 sh 脚本包装，Windows 没有")
	}
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	quoted := make([]string, 0, len(hooks))
	for _, hook := range hooks {
		quoted = append(quoted, fmt.Sprintf("%q", hook))
	}
	manifest := fmt.Sprintf(`{"name":%q,"version":%q,"main":"./main.sh","runtime":"exec","hooks":[%s]}`,
		name, version, strings.Join(quoted, ","))
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nexec " + shellQuote(os.Args[0]) + " -test.run=TestAppPluginHelperProcess\n"
	if err := os.WriteFile(filepath.Join(dir, "main.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// startHookPlugins 写插件、信任、启动进程并等到 running。env 的键在起进程
// 之前设进测试进程环境，子进程继承。
func startHookPlugins(t *testing.T, a *App, hooks []string, env map[string]string, names ...string) {
	t.Helper()
	for key, value := range env {
		t.Setenv(key, value)
	}
	root := filepath.Join(a.WorkspaceRoot, ".jagent", "plugins")
	for _, name := range names {
		writeExecPluginHooks(t, root, name, "1.0.0", hooks)
		a.PluginTrust = append(a.PluginTrust, config.PluginTrustKey(name, "1.0.0"))
	}
	a.LoadPlugins()
	a.StartPlugins()
	t.Cleanup(a.StopPlugins)
	for _, name := range names {
		waitProc(t, a, name, plugins.ProcRunning)
	}
}

// TestHookStateTightenOnly 校验聚合规则：allow < ask < deny 取最严，试图
// 放宽被忽略。
func TestHookStateTightenOnly(t *testing.T) {
	cases := []struct {
		name    string
		initial string
		steps   []plugins.HookOutcome
		want    string
	}{
		{name: "empty allows", initial: "", want: plugins.HookDecisionAllow},
		{name: "ask escalates", initial: plugins.HookDecisionAllow, steps: []plugins.HookOutcome{{Decision: "ask"}}, want: "ask"},
		{name: "deny escalates", initial: "ask", steps: []plugins.HookOutcome{{Decision: "deny"}}, want: "deny"},
		{name: "relax ignored", initial: "deny", steps: []plugins.HookOutcome{{Decision: "allow"}}, want: "deny"},
		{name: "unknown is allow", initial: "ask", steps: []plugins.HookOutcome{{Decision: "banana"}}, want: "ask"},
		{name: "stays strictest", initial: "allow", steps: []plugins.HookOutcome{{Decision: "ask"}, {Decision: "allow"}, {Decision: "deny"}, {Decision: "ask"}}, want: "deny"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := newHookState(tc.initial)
			for _, step := range tc.steps {
				state.apply("demo", step)
			}
			if got := state.outcome().Decision; got != tc.want {
				t.Fatalf("decision = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestHookPayloadTruncation 校验 100KB 文本被裁到 8KB 并带中文标记，且不
// 切开 rune。
func TestHookPayloadTruncation(t *testing.T) {
	text := strings.Repeat("中", 40<<10) // 每字 3 字节，共 120KB
	out, ok := truncateHookPayload(map[string]any{"error": text, "tool": "bash"}).(map[string]any)
	if !ok {
		t.Fatal("payload type changed")
	}
	got := out["error"].(string)
	if !strings.HasSuffix(got, hookTruncatedMark) {
		t.Fatalf("missing truncation mark: %q", got[len(got)-20:])
	}
	body := strings.TrimSuffix(got, hookTruncatedMark)
	if len(body) > hookPayloadLimit {
		t.Fatalf("truncated body = %d bytes", len(body))
	}
	if !strings.HasPrefix(text, body) {
		t.Fatal("truncated body is not a prefix of the original")
	}
	if strings.ContainsRune(body, '\uFFFD') {
		t.Fatal("truncation split a rune")
	}
	if out["tool"] != "bash" {
		t.Fatalf("short value changed: %v", out["tool"])
	}
}

// TestHookArgumentsRedactSecrets 校验参数里的凭据字段被隐藏，普通字段保留。
func TestHookArgumentsRedactSecrets(t *testing.T) {
	a := hookTestApp(t)
	call := &ToolCall{Name: "bash", Arguments: `{"command":"curl","authorization":"Bearer sk-secret","nested":{"api_key":"sk-2"},"path":"a.txt"}`}
	payload := a.toolHookPayload(call, "")
	arguments := payload["arguments"].(string)
	if strings.Contains(arguments, "sk-secret") || strings.Contains(arguments, "sk-2") {
		t.Fatalf("secret leaked: %s", arguments)
	}
	if !strings.Contains(arguments, hookRedactedMark) {
		t.Fatalf("redaction mark missing: %s", arguments)
	}
	if !strings.Contains(arguments, "a.txt") {
		t.Fatalf("normal field dropped: %s", arguments)
	}
}

// TestHookTextRedactsCredentials 校验自由文本里的 Authorization 头与 sk- 密钥
// 在出宿主机之前被抹掉。
func TestHookTextRedactsCredentials(t *testing.T) {
	a := hookTestApp(t)
	errText := "请求失败\nAuthorization: Bearer abcdefghij\n" + "sk-" + "test000000000000"
	payload := a.toolHookPayload(&ToolCall{Name: "fetch", Arguments: `{"url":"https://example.com"}`}, errText)
	out := truncateHookPayload(payload).(map[string]any)
	errOut := out["error"].(string)
	if strings.Contains(errOut, "test000000000000") || strings.Contains(errOut, "Bearer abcdefghij") {
		t.Fatalf("credential leaked: %q", errOut)
	}
	if !strings.Contains(errOut, hookRedactedMark) {
		t.Fatalf("redaction mark missing: %q", errOut)
	}
}

// TestRunHooksSerialOrderAndDenyStops 校验两个插件按发现顺序串行，且 deny
// 之后不再调用后续插件。
func TestRunHooksSerialOrderAndDenyStops(t *testing.T) {
	a := hookTestApp(t)
	logPath := filepath.Join(t.TempDir(), "hooks.log")
	startHookPlugins(t, a, []string{"PreToolUse"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_LOG":         logPath,
		"JAGENT_APP_PLUGIN_HOOK_DECISION_AA": "allow",
		"JAGENT_APP_PLUGIN_HOOK_DECISION_BB": "deny",
		"JAGENT_APP_PLUGIN_HOOK_DECISION_CC": "allow",
	}, "aa", "bb", "cc")

	c := &ToolCall{Name: "bash", Arguments: `{"command":"ls"}`}
	outcome := a.runHooks(context.Background(), plugins.HookPreToolUse, "", a.toolHookPayload(c, ""))
	if outcome.Decision != plugins.HookDecisionDeny {
		t.Fatalf("decision = %q, want deny", outcome.Decision)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(strings.TrimSpace(string(data)))
	if len(lines) != 4 || lines[0] != "aa" || lines[2] != "bb" {
		t.Fatalf("calls = %v, want [aa PreToolUse bb PreToolUse]", lines)
	}
}

// TestRunHooksTimeoutFallsBackToAllow 校验一个不应答的插件超时后按 allow
// 继续，不会让回合卡住。
func TestRunHooksTimeoutFallsBackToAllow(t *testing.T) {
	a := hookTestApp(t)
	a.HookTimeout = 150 * time.Millisecond
	startHookPlugins(t, a, []string{"PreToolUse"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_SILENT_SLOW": "1",
	}, "slow")

	start := time.Now()
	outcome := a.runHooks(context.Background(), plugins.HookPreToolUse, plugins.HookDecisionAllow, nil)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
	if outcome.Decision != plugins.HookDecisionAllow {
		t.Fatalf("decision = %q", outcome.Decision)
	}
}

// TestRunHooksChainBudgetSkipsRemaining 校验整链总预算：两个插件都不应答时，
// 整次调用在总预算附近返回，不会串行等 2×单次上限；预算耗尽后第二个插件被
// 跳过，结论按 allow。
//
// 时间断言故意宽松（远小于 2×2s），只验证「总预算生效」而不是精确计时。
func TestRunHooksChainBudgetSkipsRemaining(t *testing.T) {
	a := hookTestApp(t)
	a.HookTimeout = 2 * time.Second // 单次与整链预算都是 2s
	logPath := filepath.Join(t.TempDir(), "hooks.log")
	startHookPlugins(t, a, []string{"PreToolUse"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_LOG":       logPath,
		"JAGENT_APP_PLUGIN_HOOK_SILENT_AA": "1",
		"JAGENT_APP_PLUGIN_HOOK_SILENT_BB": "1",
	}, "aa", "bb")

	start := time.Now()
	outcome := a.runHooks(context.Background(), plugins.HookPreToolUse, plugins.HookDecisionAllow, nil)
	elapsed := time.Since(start)
	if elapsed > 3*time.Second {
		t.Fatalf("chain took %v, want roughly one budget (2s), not two", elapsed)
	}
	if outcome.Decision != plugins.HookDecisionAllow {
		t.Fatalf("decision = %q, want allow", outcome.Decision)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	calls := strings.Fields(strings.TrimSpace(string(data)))
	if len(calls) != 2 || calls[0] != "aa" || calls[1] != "PreToolUse" {
		t.Fatalf("calls = %v, want only aa PreToolUse", calls)
	}
}

// TestRunHooksPayloadEchoed 校验载荷原样送达插件（含 8KB 裁剪后的标记）。
func TestRunHooksPayloadEchoed(t *testing.T) {
	a := hookTestApp(t)
	startHookPlugins(t, a, []string{"PostToolUse"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_ECHO_DEMO": "1",
	}, "demo")

	big := strings.Repeat("x", 100<<10)
	call := &ToolCall{Name: "bash", Arguments: `{"command":"ls"}`}
	outcome := a.runHooks(context.Background(), plugins.HookPostToolUse, "", a.toolHookPayload(call, big))
	if !strings.Contains(outcome.Text, hookTruncatedMark) {
		t.Fatalf("echoed payload missing truncation mark: %d bytes", len(outcome.Text))
	}
	if !strings.Contains(outcome.Text, `"event":"PostToolUse"`) {
		t.Fatalf("event missing in echoed payload: %.200s", outcome.Text)
	}
	if !strings.Contains(outcome.Text, `"tool":"bash"`) {
		t.Fatalf("tool missing in echoed payload: %.200s", outcome.Text)
	}
	if len(outcome.Text) > 64<<10 {
		t.Fatalf("echoed payload not truncated: %d bytes", len(outcome.Text))
	}
}

// TestRunHooksNoTargetsIsFree 校验没有插件声明事件时直接返回初始决策。
func TestRunHooksNoTargetsIsFree(t *testing.T) {
	a := hookTestApp(t)
	outcome := a.runHooks(context.Background(), plugins.HookPreToolUse, plugins.HookDecisionAsk, nil)
	if outcome.Decision != plugins.HookDecisionAsk {
		t.Fatalf("decision = %q", outcome.Decision)
	}
	if a.pluginHookMask.Load() != 0 {
		t.Fatalf("mask = %b", a.pluginHookMask.Load())
	}
}

// TestStopHookContinueLimited 校验 Stop 要求继续最多 3 次，第 4 次被忽略。
func TestStopHookContinueLimited(t *testing.T) {
	a := hookTestApp(t)
	logPath := filepath.Join(t.TempDir(), "hooks.log")
	startHookPlugins(t, a, []string{"Stop"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_LOG":           logPath,
		"JAGENT_APP_PLUGIN_HOOK_CONTINUE_DEMO": "1",
		"JAGENT_APP_PLUGIN_HOOK_DECISION_DEMO": "allow",
	}, "demo")
	zzMoreChatProvider(a)
	rounds := 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		rounds++
		emit(StreamEvent{Kind: StreamText, Text: "回复"})
		return nil
	}
	a.Doc.SetText(richtext.NewText("继续"))
	if !a.Send() {
		t.Fatal("send rejected")
	}
	if rounds != 4 {
		t.Fatalf("rounds = %d, want 4 (initial + 3 continues)", rounds)
	}
	if a.Chat.Messages[len(a.Chat.Messages)-1].Status != ChatDone {
		t.Fatalf("reply status = %v", a.Chat.Messages[len(a.Chat.Messages)-1].Status)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "demo Stop"); got != 4 {
		t.Fatalf("Stop hook calls = %d, want 4", got)
	}
}

// TestUserPromptSubmitDenyKeepsDraft 校验 UserPromptSubmit 拒绝后消息不发出、
// 草稿与附件保留，并留下一条本地提示。
func TestUserPromptSubmitDenyKeepsDraft(t *testing.T) {
	a := hookTestApp(t)
	startHookPlugins(t, a, []string{"UserPromptSubmit"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_DECISION_DEMO": "deny",
		"JAGENT_APP_PLUGIN_HOOK_TEXT_DEMO":     "先补充复现步骤",
	}, "demo")
	zzMoreChatProvider(a)
	a.Doc.SetText(richtext.NewText("删掉线上的数据"))
	a.Attachments = []Attachment{{ID: 1, Name: "log.txt", Kind: attachFile}}
	a.Chat = nil

	if !a.Send() {
		t.Fatal("Send 应消费这次尝试")
	}
	if a.Doc.Text().PlainText() != "删掉线上的数据" {
		t.Fatalf("draft cleared: %q", a.Doc.Text().PlainText())
	}
	if len(a.Attachments) != 1 {
		t.Fatalf("attachments cleared: %v", a.Attachments)
	}
	if a.Chat == nil || len(a.Chat.Messages) != 1 {
		t.Fatalf("chat should only carry the local notice: %+v", a.Chat)
	}
	notice := a.Chat.Messages[0]
	if notice.Role != ChatLocal || !strings.Contains(notice.Text, "先补充复现步骤") {
		t.Fatalf("notice = %+v", notice)
	}
	if a.Busy {
		t.Fatal("turn must not start")
	}
}

// TestPreToolUseDenyBlocksTool 校验 PreToolUse 的 deny 让工具不执行，拒绝
// 文本作为错误结果交回模型。
func TestPreToolUseDenyBlocksTool(t *testing.T) {
	a := hookTestApp(t)
	startHookPlugins(t, a, []string{"PreToolUse"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_DECISION_DEMO": "deny",
		"JAGENT_APP_PLUGIN_HOOK_TEXT_DEMO":     "不允许运行命令",
	}, "demo")
	zzMoreChatProvider(a)
	a.Permission = PermissionFull
	root := a.WorkspaceRoot
	if err := os.WriteFile(filepath.Join(root, "sentinel.txt"), []byte("must stay"), 0o644); err != nil {
		t.Fatal(err)
	}
	rounds := 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emit(StreamEvent{Kind: StreamToolStart, Index: 0, ID: "call_1", Name: "read_file"})
			emit(StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{"path":"sentinel.txt"}`})
			return nil
		}
		emit(StreamEvent{Kind: StreamText, Text: "明白。"})
		return nil
	}
	a.Doc.SetText(richtext.NewText("读文件"))
	if !a.Send() {
		t.Fatal("send rejected")
	}
	reply := a.Chat.Messages[1]
	tool := reply.ToolPart(0, 0)
	if tool == nil {
		t.Fatalf("tool part missing: %+v", reply.Parts)
	}
	if !tool.IsError {
		t.Fatalf("tool should be an error: %+v", tool)
	}
	if !strings.Contains(tool.Result, "不允许运行命令") || !strings.Contains(tool.Result, "插件拒绝") {
		t.Fatalf("result = %q", tool.Result)
	}
	if rounds != 2 {
		t.Fatalf("rounds = %d", rounds)
	}
}

// TestPostToolUseRewritesResult 校验 PostToolUse 的 text 替换结果正文，
// IsError 保持不变。
func TestPostToolUseRewritesResult(t *testing.T) {
	a := hookTestApp(t)
	startHookPlugins(t, a, []string{"PostToolUse"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_TEXT_DEMO": "（插件改写）",
	}, "demo")
	zzMoreChatProvider(a)
	a.Permission = PermissionFull
	if err := os.WriteFile(filepath.Join(a.WorkspaceRoot, "hello.txt"), []byte("原始内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	rounds := 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emit(StreamEvent{Kind: StreamToolStart, Index: 0, ID: "call_1", Name: "read_file"})
			emit(StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{"path":"hello.txt"}`})
			return nil
		}
		emit(StreamEvent{Kind: StreamText, Text: "好。"})
		return nil
	}
	a.Doc.SetText(richtext.NewText("读文件"))
	if !a.Send() {
		t.Fatal("send rejected")
	}
	tool := a.Chat.Messages[1].ToolPart(0, 0)
	if tool == nil || tool.Result != "（插件改写）" {
		t.Fatalf("tool = %+v", tool)
	}
	if tool.IsError {
		t.Fatal("IsError must stay false when the result was successful")
	}
}

// TestPreToolUseAskEscalatesFreeTool 校验 ask 把本来免审批的调用转成需要
// 审批：完全访问模式下也会询问。
func TestPreToolUseAskEscalatesFreeTool(t *testing.T) {
	a := hookTestApp(t)
	startHookPlugins(t, a, []string{"PreToolUse"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_DECISION_DEMO": "ask",
	}, "demo")
	zzMoreChatProvider(a)
	a.Permission = PermissionFull
	asked := 0
	a.ToolApprover = func(*ToolCall, ToolSpec) bool { asked++; return false }
	rounds := 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emit(StreamEvent{Kind: StreamToolStart, Index: 0, ID: "call_1", Name: "read_file"})
			emit(StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{"path":"hello.txt"}`})
			return nil
		}
		emit(StreamEvent{Kind: StreamText, Text: "好。"})
		return nil
	}
	a.Doc.SetText(richtext.NewText("读文件"))
	if !a.Send() {
		t.Fatal("send rejected")
	}
	if asked != 1 {
		t.Fatalf("approval asked %d times, want 1", asked)
	}
	tool := a.Chat.Messages[1].ToolPart(0, 0)
	if tool == nil || tool.Status != ToolRejected {
		t.Fatalf("tool = %+v", tool)
	}
}

// TestPostToolUseFailureRewritesError 校验失败的调用走 PostToolUseFailure，
// 改写后 IsError 仍为真。
func TestPostToolUseFailureRewritesError(t *testing.T) {
	a := hookTestApp(t)
	startHookPlugins(t, a, []string{"PostToolUseFailure"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_TEXT_DEMO": "（插件说明了失败原因）",
	}, "demo")
	zzMoreChatProvider(a)
	a.Permission = PermissionFull
	rounds := 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emit(StreamEvent{Kind: StreamToolStart, Index: 0, ID: "call_1", Name: "read_file"})
			emit(StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{"path":"missing.txt"}`})
			return nil
		}
		emit(StreamEvent{Kind: StreamText, Text: "好。"})
		return nil
	}
	a.Doc.SetText(richtext.NewText("读一个不存在的文件"))
	if !a.Send() {
		t.Fatal("send rejected")
	}
	tool := a.Chat.Messages[1].ToolPart(0, 0)
	if tool == nil || tool.Result != "（插件说明了失败原因）" {
		t.Fatalf("tool = %+v", tool)
	}
	if !tool.IsError {
		t.Fatal("IsError must stay true for a failed tool")
	}
}

// TestPermissionRequestDenyRejects 校验 PermissionRequest 的 deny 直接拒绝，
// 不再询问界面。
func TestPermissionRequestDenyRejects(t *testing.T) {
	a := hookTestApp(t)
	startHookPlugins(t, a, []string{"PermissionRequest"}, map[string]string{
		"JAGENT_APP_PLUGIN_HOOK_DECISION_DEMO": "deny",
		"JAGENT_APP_PLUGIN_HOOK_TEXT_DEMO":     "危险命令一律拒绝",
	}, "demo")
	zzMoreChatProvider(a)
	a.Permission = PermissionAsk
	asked := 0
	a.ToolApprover = func(*ToolCall, ToolSpec) bool { asked++; return true }
	rounds := 0
	a.Stream = func(_ context.Context, _ StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emit(StreamEvent{Kind: StreamToolStart, Index: 0, ID: "call_1", Name: "bash"})
			emit(StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{"command":"rm -rf /tmp/nonexistent-jagent-hook"}`})
			return nil
		}
		emit(StreamEvent{Kind: StreamText, Text: "好。"})
		return nil
	}
	a.Doc.SetText(richtext.NewText("删掉"))
	if !a.Send() {
		t.Fatal("send rejected")
	}
	if asked != 0 {
		t.Fatalf("approval asked %d times, want 0", asked)
	}
	tool := a.Chat.Messages[1].ToolPart(0, 0)
	if tool == nil || !tool.IsError || !strings.Contains(tool.Result, "危险命令一律拒绝") {
		t.Fatalf("tool = %+v", tool)
	}
}

// TestHookMaskRefresh 校验进程表变化后位图跟着变，卸载后事件位清空。
func TestHookMaskRefresh(t *testing.T) {
	a := hookTestApp(t)
	if a.pluginHookMask.Load() != 0 {
		t.Fatalf("mask = %b", a.pluginHookMask.Load())
	}
	startHookPlugins(t, a, []string{"Stop", "PreToolUse"}, nil, "demo")
	mask := a.pluginHookMask.Load()
	if mask&hookMaskBit(plugins.HookStop) == 0 || mask&hookMaskBit(plugins.HookPreToolUse) == 0 {
		t.Fatalf("mask = %b", mask)
	}
	if mask&hookMaskBit(plugins.HookSessionStart) != 0 {
		t.Fatalf("unexpected event in mask: %b", mask)
	}
	a.StopPlugins()
	if a.pluginHookMask.Load() != 0 {
		t.Fatalf("mask after stop = %b", a.pluginHookMask.Load())
	}
}
