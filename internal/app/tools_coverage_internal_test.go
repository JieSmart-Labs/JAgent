package app

// 这组测试直接调用 tools.go、tools_fs.go 与 mcp.go 的未导出实现：schema
// 构造器、风险词表、遍历与原子写、工具分派。全部在临时目录里跑，不碰真实
// home，也不访问网络（fetch 用 httptest）。

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// zzMoreToolsApp 构造一个隔离的 App：HOME 与工作区都是临时目录，退出时关掉
// 后台的 MCP 管理器与终端。
func zzMoreToolsApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.SuggestNext = false
	a.WorkspaceRoot = t.TempDir()
	a.LaunchRoot = a.WorkspaceRoot
	t.Cleanup(a.Shutdown)
	return a
}

// TestToolSchemaHelpers 检查 schema 构造器的输出形状：对象带类型与
// 属性，required 只在有必填项时出现；三种属性各自带类型与描述。
func TestToolSchemaHelpers(t *testing.T) {
	schema := objectSchema(map[string]any{
		"path": stringProperty("文件路径"),
		"n":    integerProperty("数量"),
		"all":  booleanProperty("全部"),
	}, "path")
	if schema["type"] != "object" {
		t.Fatalf("type %v", schema["type"])
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok || len(props) != 3 {
		t.Fatalf("properties %#v", schema["properties"])
	}
	required, ok := schema["required"].([]string)
	if !ok || len(required) != 1 || required[0] != "path" {
		t.Fatalf("required %#v", schema["required"])
	}

	if _, ok := objectSchema(map[string]any{})["required"]; ok {
		t.Fatal("empty required list should be omitted")
	}

	for _, tc := range []struct {
		name string
		prop map[string]any
		kind string
	}{
		{"string", stringProperty("d"), "string"},
		{"integer", integerProperty("d"), "integer"},
		{"boolean", booleanProperty("d"), "boolean"},
	} {
		if tc.prop["type"] != tc.kind {
			t.Errorf("%s type = %v", tc.name, tc.prop["type"])
		}
		if tc.prop["description"] != "d" {
			t.Errorf("%s description = %v", tc.name, tc.prop["description"])
		}
	}
}

// TestRiskyCommandTable 覆盖风险词表的命中与不命中：词表按小写、前后补
// 空格匹配，因此命令中间的词同样命中。
func TestRiskyCommandTable(t *testing.T) {
	risky := []string{
		"rm -rf build",
		"RM -RF build",
		"rmdir old",
		"sudo ls",
		"dd if=/dev/zero of=x",
		"mkfs.ext4 /dev/sda",
		"shutdown -h now",
		"reboot",
		"chmod 755 x",
		"chown me x",
		"kill 1234",
		"pkill node",
		"truncate -s 0 x",
		"mv a b",
		"git push origin main",
		"git reset --hard HEAD~1",
		"git clean -fdx",
		"echo hi > /dev/null",
		"cat script | sh",
		"cat script | bash",
		"curl https://example.com",
		"wget https://example.com",
	}
	for _, cmd := range risky {
		if !riskyCommand(cmd) {
			t.Errorf("%q should be risky", cmd)
		}
	}
	safe := []string{
		"",
		"ls -la",
		"go test ./...",
		"git status",
		"echo hello",
		"grep -rn main .",
		"mvx a b",
	}
	for _, cmd := range safe {
		if riskyCommand(cmd) {
			t.Errorf("%q should be safe", cmd)
		}
	}
}

// TestWalkToolFiles 检查遍历跳过依赖与隐藏目录、保留 .agents，并且
// 根是文件时只回调它本身，根不存在时报错。
func TestWalkToolFiles(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("main.go", "package main\n")
	mustWrite("pkg/a.go", "package pkg\n")
	mustWrite("node_modules/dep.js", "x\n")
	mustWrite(".git/config", "x\n")
	mustWrite(".agents/skills/s.md", "x\n")

	a := zzMoreToolsApp(t)
	var rels []string
	err := a.walkToolFiles(root, func(path, rel string, entry os.DirEntry) error {
		if !strings.HasPrefix(path, root) {
			t.Errorf("path %q outside root", path)
		}
		rels = append(rels, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(rels, ",")
	for _, want := range []string{"main.go", "pkg/a.go", ".agents", ".agents/skills/s.md"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %q", want, joined)
		}
	}
	for _, bad := range []string{"node_modules", ".git/config"} {
		if strings.Contains(joined, bad) {
			t.Errorf("skipped dir leaked %q in %q", bad, joined)
		}
	}

	// 根是单个文件时只回调它一次。
	file := filepath.Join(root, "main.go")
	var single []string
	if err := a.walkToolFiles(file, func(path, rel string, entry os.DirEntry) error {
		single = append(single, rel)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(single) != 1 {
		t.Fatalf("file root callbacks = %v", single)
	}

	if err := a.walkToolFiles(filepath.Join(root, "missing"), func(string, string, os.DirEntry) error {
		return nil
	}); err == nil {
		t.Fatal("missing root should fail")
	}
}

// TestWriteFileAtomic 检查原子写：新建带父目录、覆盖保留权限、父路径
// 是普通文件时失败。
func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "a.txt")
	if err := writeFileAtomic(path, []byte("第一版")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "第一版" {
		t.Fatalf("content %q err %v", data, err)
	}

	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := writeFileAtomic(path, []byte("第二版")); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("mode after overwrite = %o, want 600", got)
		}
		data, _ = os.ReadFile(path)
		if string(data) != "第二版" {
			t.Fatalf("content after overwrite %q", data)
		}
	}

	// 父路径是一个普通文件，MkdirAll 必然失败。
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(filepath.Join(blocker, "child.txt"), []byte("x")); err == nil {
		t.Fatal("write under a regular file should fail")
	}
}

// TestRunBuiltinToolDispatch 逐个走 executeTool 的内置工具分支，检查
// 结果与分派文本；未知工具与未实现工具都返回错误而不是崩溃。
func TestRunBuiltinToolDispatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("网页正文"))
	}))
	defer server.Close()
	oldClient := WebHTTPClient
	WebHTTPClient = server.Client()
	defer func() { WebHTTPClient = oldClient }()

	a := zzMoreToolsApp(t)
	root := a.WorkspaceRoot
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("一\n二\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if res := a.executeTool(ctx, &ToolCall{Name: "read_file", Arguments: `{"path":"a.txt"}`}, nil); res.IsError || !strings.Contains(res.Text, "1: 一") {
		t.Fatalf("read_file %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "write_file", Arguments: `{"path":"b.txt","content":"x"}`}, nil); res.IsError {
		t.Fatalf("write_file %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "edit_file", Arguments: `{"path":"b.txt","old_string":"x","new_string":"y"}`}, nil); res.IsError {
		t.Fatalf("edit_file %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "list_dir", Arguments: `{}`}, nil); res.IsError || !strings.Contains(res.Text, "a.txt") {
		t.Fatalf("list_dir %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "glob", Arguments: `{"pattern":"*.txt"}`}, nil); res.IsError || !strings.Contains(res.Text, "a.txt") {
		t.Fatalf("glob %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "grep", Arguments: `{"pattern":"二"}`}, nil); res.IsError || !strings.Contains(res.Text, "a.txt") {
		t.Fatalf("grep %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "bash", Arguments: `{"command":"echo hi"}`}, nil); res.IsError || !strings.Contains(res.Text, "hi") {
		t.Fatalf("bash %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "fetch", Arguments: `{"url":"` + server.URL + `"}`}, nil); res.IsError || !strings.Contains(res.Text, "网页正文") {
		t.Fatalf("fetch %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "skill", Arguments: `{"name":"没有这个技能"}`}, nil); !res.IsError {
		t.Fatalf("error should be reported for a missing skill: %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "task", Arguments: `{}`}, nil); !res.IsError || !strings.Contains(res.Text, "prompt") {
		t.Fatalf("task %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "agent", Arguments: `{}`}, nil); !res.IsError || !strings.Contains(res.Text, "action") {
		t.Fatalf("agent %+v", res)
	}
	if res := a.executeTool(ctx, &ToolCall{Name: "checkout", Arguments: `{}`}, nil); !res.IsError || !strings.Contains(res.Text, "未知工具") {
		t.Fatalf("unknown tool %+v", res)
	}

	// 注册表里没有的名字给出占位错误，而不是静默成功。
	if res := a.executeTool(ctx, &ToolCall{Name: "nope"}, nil); !res.IsError || !strings.Contains(res.Text, "未知工具") {
		t.Fatalf("unregistered %+v", res)
	}
	if res := unimplementedTool("nope"); !res.IsError || !strings.Contains(res.Text, "还没有实现") {
		t.Fatalf("unimplemented %+v", res)
	}
}

// TestMCPNameAndMissingManager 检查 MCP 工具名拆分的畸形输入，以及
// 没有管理器时的调用与状态查询。
func TestMCPNameAndMissingManager(t *testing.T) {
	for _, tc := range []struct {
		name   string
		server string
		tool   string
		ok     bool
	}{
		{"mcp__fs__read", "fs", "read", true},
		{"mcp__fs__read__extra", "fs", "read__extra", true},
		{"read__fs", "", "", false},
		{"mcp__fs", "", "", false},
		{"mcp____x", "", "", false},
		{"mcp__fs__", "", "", false},
		{"", "", "", false},
	} {
		server, tool, ok := SplitMCPToolName(tc.name)
		if ok != tc.ok || server != tc.server || tool != tc.tool {
			t.Errorf("%q: got %q/%q/%v want %q/%q/%v", tc.name, server, tool, ok, tc.server, tc.tool, tc.ok)
		}
	}

	a := zzMoreToolsApp(t)
	a.Mcp = nil
	if res := a.callMCPTool(context.Background(), &ToolCall{Name: "mcp__fs__read"}); !res.IsError || !strings.Contains(res.Text, "不可用") {
		t.Fatalf("callMCPTool without manager %+v", res)
	}
	if got := a.McpStatuses(); got != nil {
		t.Fatalf("statuses without manager = %+v", got)
	}
	a.ReloadMCP() // 没有管理器时是空操作，不能 panic。
}

// TestComposerEditorKeys 覆盖 OnEditorKey 的补全方向键、未消费按键、
// 回复中吞掉 Enter 与空草稿 Enter。
func TestComposerEditorKeys(t *testing.T) {
	a := zzMoreToolsApp(t)
	a.Files = []string{"main.go", "pkg/a.go"}

	// 普通按键原样交还编辑器。
	if a.OnEditorKey(ui.KeyEscape, 0) {
		t.Fatal("escape without a completion should not be consumed")
	}

	// 输入 @ 打开文件补全，上下键移动高亮，Enter 采纳。
	a.Doc.SetText(richtext.NewText("@"))
	if !a.OnEditorKey(ui.KeyDown, 0) || !a.Completion.Open {
		t.Fatalf("down key did not consume: open=%v", a.Completion.Open)
	}
	if !a.OnEditorKey(ui.KeyUp, 0) {
		t.Fatal("up key was not consumed")
	}
	if !a.OnEditorKey(ui.KeyEnter, 0) {
		t.Fatal("enter did not choose a completion")
	}
	if got := a.Doc.Text().PlainText(); !strings.HasPrefix(got, "@") {
		t.Fatalf("draft after choosing = %q", got)
	}

	// Esc 关闭补全。
	a.Doc.SetText(richtext.NewText("@"))
	a.ScanCompletion()
	if !a.Completion.Open {
		t.Fatal("completion did not open for @")
	}
	if !a.OnEditorKey(ui.KeyEscape, 0) || a.Completion.Open {
		t.Fatal("escape should dismiss the completion")
	}

	// 空草稿按 Enter 不发送。
	a.Doc.SetText(richtext.NewText(""))
	if a.OnEditorKey(ui.KeyEnter, 0) {
		t.Fatal("enter on an empty draft was consumed")
	}
	if len(a.Chat.Messages) != 0 {
		t.Fatalf("messages %+v", a.Chat.Messages)
	}

	// 回复进行中，Enter 被吞掉：既不发送也不换行。
	a.Busy = true
	if !a.OnEditorKey(ui.KeyEnter, 0) {
		t.Fatal("enter while busy should be swallowed")
	}
	if len(a.Chat.Messages) != 0 {
		t.Fatalf("messages after busy enter %+v", a.Chat.Messages)
	}
	a.Busy = false

	// 带修饰键的 Enter 不当作发送。
	a.Doc.SetText(richtext.NewText("hi"))
	if a.OnEditorKey(ui.KeyEnter, ui.Shift) {
		t.Fatal("shift+enter should go to the editor")
	}
}

// TestComposerSuggestionKey 覆盖右方向键采纳预测的分支。
func TestComposerSuggestionKey(t *testing.T) {
	a := zzMoreToolsApp(t)
	a.Doc.SetText(richtext.NewText(""))
	a.SuggestNext = true
	a.Chat = NewConversation()
	a.suggestion = "继续优化"
	a.suggestionPending = false
	a.suggestionChat = a.Chat.ID
	a.suggestionEpoch = a.ChatEpoch

	if !a.OnEditorKey(ui.KeyRight, 0) {
		t.Fatal("right key did not accept the suggestion")
	}
	if got := a.Doc.Text().PlainText(); got != "继续优化" {
		t.Fatalf("draft after accepting = %q", got)
	}
	if a.SuggestionText() != "" {
		t.Fatal("suggestion survived acceptance")
	}
}

// TestToolSpecsPlanMode 检查计划模式只保留非改动型工具。
func TestToolSpecsPlanMode(t *testing.T) {
	a := zzMoreToolsApp(t)
	all := a.ToolSpecs(false)
	planned := a.ToolSpecs(true)
	if len(planned) == 0 || len(planned) >= len(all) {
		t.Fatalf("planned=%d all=%d", len(planned), len(all))
	}
	for _, spec := range planned {
		if spec.Mutating {
			t.Errorf("plan mode kept mutating tool %q", spec.Name)
		}
	}
	names := make(map[string]bool, len(planned))
	for _, spec := range planned {
		names[spec.Name] = true
	}
	if names["bash"] || names["write_file"] {
		t.Fatalf("plan mode kept a mutating tool: %v", names)
	}
	if !names["read_file"] || !names["grep"] {
		t.Fatalf("plan mode dropped a read tool: %v", names)
	}
}

// TestTruncateMidRune 让截断点落在多字节字符中间，结果必须是合法
// UTF-8 并带说明。
func TestTruncateMidRune(t *testing.T) {
	long := strings.Repeat("中", ToolResultLimit)
	got := TruncateToolText(long)
	if !utf8.ValidString(got) {
		t.Fatal("truncated text is not valid UTF-8")
	}
	if !strings.Contains(got, "已截断") {
		t.Fatalf("missing truncation note: %q", got)
	}
	if len(got) > ToolResultLimit+64 {
		t.Fatalf("truncated length %d", len(got))
	}
}

// TestAddMCPArg 检查参数草稿：空输入不追加，带引号的值去引号后写进
// 服务器，输入框清空，JSON 视图同步刷新。
func TestAddMCPArg(t *testing.T) {
	a := zzMoreToolsApp(t)
	a.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	a.McpServers = []McpServerConfig{{Name: "demo", Enabled: true, Transport: "stdio", Command: "npx"}}
	srv := &a.McpServers[0]
	a.McpEditor = 0

	a.McpArgInput = "   "
	a.AddMCPArg(srv)
	if len(a.McpArgs) != 0 || len(srv.Args) != 0 {
		t.Fatalf("blank arg appended: args=%v srv=%+v", a.McpArgs, srv.Args)
	}

	a.McpArgInput = ` "--token=abc" `
	a.AddMCPArg(srv)
	if len(a.McpArgs) != 1 || a.McpArgs[0] != "--token=abc" {
		t.Fatalf("args = %v", a.McpArgs)
	}
	if a.McpArgInput != "" {
		t.Fatalf("input not cleared: %q", a.McpArgInput)
	}
	if len(srv.Args) != 1 || srv.Args[0] != "--token=abc" {
		t.Fatalf("server args = %v", srv.Args)
	}
	if !strings.Contains(a.McpJSONText, "--token=abc") {
		t.Fatalf("json not refreshed: %s", a.McpJSONText)
	}
	if _, err := os.Stat(a.ConfigFile); err != nil {
		t.Fatalf("config not saved: %v", err)
	}
}

// TestToolRiskBranches 覆盖风险分类的其余分支：skill/task/agent 视为
// 读，普通工具按路径内外区分。
func TestToolRiskBranches(t *testing.T) {
	a := zzMoreToolsApp(t)
	specOf := func(name string) ToolSpec {
		spec, ok := a.ToolSpecNamed(name)
		if !ok {
			t.Fatalf("spec %q missing", name)
		}
		return spec
	}
	if _, ok := a.ToolSpecNamed("没有这个工具"); ok {
		t.Fatal("unknown spec found")
	}
	for _, name := range []string{"skill", "task", "agent"} {
		if risk := a.ToolRiskOf(&ToolCall{Name: name}, specOf(name)); risk != RiskRead {
			t.Errorf("%s risk = %v", name, risk)
		}
	}
	if risk := a.ToolRiskOf(&ToolCall{Name: "list_dir", Arguments: `{"path":"."}`}, specOf("list_dir")); risk != RiskRead {
		t.Errorf("inside list_dir risk = %v", risk)
	}
	if risk := a.ToolRiskOf(&ToolCall{Name: "list_dir", Arguments: `{"path":"/etc"}`}, specOf("list_dir")); risk != RiskReadOutside {
		t.Errorf("outside list_dir risk = %v", risk)
	}
	if risk := a.ToolRiskOf(&ToolCall{Name: McpToolPrefix + "fs__read"}, specOf("list_dir")); risk != RiskMCP {
		t.Errorf("mcp risk = %v", risk)
	}
}

// TestExecuteToolMCPAndPanic 覆盖工具执行的 MCP 分派与 panic 兜底：
// 没有注册的 MCP 工具返回错误，工具内部 panic 变成错误结果而不是进程退出。
func TestExecuteToolMCPAndPanic(t *testing.T) {
	a := zzMoreToolsApp(t)
	a.Mcp = NewMCPManager(a.WorkspaceRoot, func() {})
	// 管理器没有暴露任何工具时，带前缀的名字查不到 schema，按未知工具
	// 报错，而不是去连接一个不存在的服务器。
	res := a.executeTool(context.Background(), &ToolCall{Name: "mcp__fs__read", Arguments: `{}`}, nil)
	if !res.IsError || !strings.Contains(res.Text, "未知工具") {
		t.Fatalf("unregistered MCP tool = %+v", res)
	}

	old := WebHTTPClient
	WebHTTPClient = nil
	defer func() { WebHTTPClient = old }()
	res = a.executeTool(context.Background(), &ToolCall{Name: "fetch", Arguments: `{"url":"https://example.com"}`}, nil)
	if !res.IsError || !strings.Contains(res.Text, "工具崩溃") {
		t.Fatalf("panic was not contained: %+v", res)
	}
}

// TestTaskToolBadArguments 检查 task 工具在参数非法与代理不存在时的
// 错误文本。
func TestTaskToolBadArguments(t *testing.T) {
	a := zzMoreToolsApp(t)
	if res := a.TaskTool(&ToolCall{Arguments: "{oops"}); !res.IsError || !strings.Contains(res.Text, "JSON") {
		t.Fatalf("task bad json = %+v", res)
	}
	if res := a.TaskTool(&ToolCall{Arguments: `{"agent":"没有这个代理","prompt":"做事"}`}); !res.IsError || !strings.Contains(res.Text, "没有子代理") {
		t.Fatalf("task unknown agent = %+v", res)
	}
}

// TestTerminalSessionBranches 覆盖终端会话在未导出路径上的分支：
// Ensure 启动失败留下错误、reset 关闭已有会话、Close 记录关闭错误。
func TestTerminalSessionBranches(t *testing.T) {
	// Ensure 在已有会话时不再启动。
	var existing TerminalSession
	existing.Term, _ = terminal.New(terminal.Options{Conn: &zzMoreFailingConn{}})
	if existing.Term == nil {
		t.Skip("终端库不可用")
	}
	before := existing.Term
	existing.Ensure(t.TempDir())
	if existing.Term != before {
		t.Fatal("Ensure replaced a running session")
	}
	existing.Close()

	// 带关闭错误的连接：Close 之后 Term 仍被清空，错误只进日志。
	conn := &zzMoreFailingConn{}
	term, err := terminal.New(terminal.Options{Conn: conn})
	if err != nil {
		t.Skipf("终端库不可用：%v", err)
	}
	s := TerminalSession{Term: term}
	s.reset()
	if s.Term != nil || s.Err != "" {
		t.Fatalf("reset state = %+v", s)
	}
	s.Term = term
	s.Close()
	if s.Term != nil {
		t.Fatal("close kept the terminal")
	}
}

// zzMoreFailingConn 的 Close 总是返回错误，用来走终端的关闭失败分支。
type zzMoreFailingConn struct{}

func (zzMoreFailingConn) Read(p []byte) (int, error)  { return 0, io.EOF }
func (zzMoreFailingConn) Write(p []byte) (int, error) { return len(p), nil }
func (zzMoreFailingConn) Close() error                { return errZZMoreClose }

var errZZMoreClose = errors.New("zz-more close failure")

// TestToolRiskFetch 检查 fetch 归类为网络风险，不按路径判断。
func TestToolRiskFetch(t *testing.T) {
	a := zzMoreToolsApp(t)
	spec, ok := a.ToolSpecNamed("fetch")
	if !ok {
		t.Fatal("fetch spec missing")
	}
	if risk := a.ToolRiskOf(&ToolCall{Name: "fetch", Arguments: `{"url":"https://example.com"}`}, spec); risk != RiskNetwork {
		t.Fatalf("fetch risk = %v", risk)
	}
	spec, ok = a.ToolSpecNamed("bash")
	if !ok {
		t.Fatal("bash spec missing")
	}
	if risk := a.ToolRiskOf(&ToolCall{Name: "bash", Arguments: `{"command":"ls"}`}, spec); risk != RiskExec {
		t.Fatalf("bash risk = %v", risk)
	}
}
