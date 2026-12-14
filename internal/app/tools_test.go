package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// toolTestApp is a bare app with a workspace, enough for the file tools.
func toolTestApp(t *testing.T) (*App, string) {
	t.Helper()
	root := t.TempDir()
	return &App{WorkspaceRoot: root}, root
}

// TestSkillToolCall 验证目录名 skill 能被执行分派命中；大小写不一致时
// 会得到“这个工具还没有实现”。
func TestSkillToolCall(t *testing.T) {
	a, tt := newTester(t)
	if len(a.Skills) == 0 {
		t.Skip("测试工作区没有技能")
	}
	useTestProvider(a)
	a.Permission = permissionFull
	args, err := json.Marshal(map[string]string{"name": a.Skills[0].Name})
	if err != nil {
		t.Fatal(err)
	}
	rounds := 0
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		rounds++
		if rounds == 1 {
			emitToolCall(emit, 0, "call_1", "skill", string(args))
			return nil
		}
		emit(StreamEvent{Kind: streamText, Text: "技能已加载。"})
		return nil
	}

	tt.Type("加载技能")
	click(t, tt, "发送")
	tt.Frame()

	reply := a.Chat.Messages[1]
	tool := reply.ToolPart(0, 0)
	if tool == nil {
		t.Fatalf("tool part missing: %+v", reply.Parts)
	}
	if tool.IsError || tool.Status != toolDone {
		t.Fatalf("tool %+v", tool)
	}
	if strings.Contains(tool.Result, "还没有实现") || strings.TrimSpace(tool.Result) == "" {
		t.Fatalf("tool result %q", tool.Result)
	}
}

// TestEditFileDiff 验证编辑成功后带回写入前后的文本，且只用于界面展示。
func TestEditFileDiff(t *testing.T) {
	a, root := toolTestApp(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("一\n二\n三\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := a.EditFileTool(&ToolCall{Arguments: `{"path":"a.txt","old_string":"二","new_string":"两"}`})
	if res.IsError {
		t.Fatal(res.Text)
	}
	if res.DiffOld != "一\n二\n三\n" || res.DiffNew != "一\n两\n三\n" {
		t.Fatalf("diff %q -> %q", res.DiffOld, res.DiffNew)
	}
}

// TestWriteFileDiff 验证覆盖已有文件时带回旧内容，新建文件时旧内容为空。
func TestWriteFileDiff(t *testing.T) {
	a, root := toolTestApp(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("旧"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := a.WriteFileTool(&ToolCall{Arguments: `{"path":"a.txt","content":"新"}`})
	if res.IsError {
		t.Fatal(res.Text)
	}
	if res.DiffOld != "旧" || res.DiffNew != "新" {
		t.Fatalf("overwrite diff %q -> %q", res.DiffOld, res.DiffNew)
	}
	res = a.WriteFileTool(&ToolCall{Arguments: `{"path":"b.txt","content":"全新"}`})
	if res.IsError {
		t.Fatal(res.Text)
	}
	if res.DiffOld != "" || res.DiffNew != "全新" {
		t.Fatalf("create diff %q -> %q", res.DiffOld, res.DiffNew)
	}
}

func TestReadFileTool(t *testing.T) {
	a, root := toolTestApp(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("一\n二\n三\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := a.ReadFileTool(&ToolCall{Arguments: `{"path":"a.txt"}`})
	if res.IsError {
		t.Fatal(res.Text)
	}
	for _, want := range []string{"a.txt", "1: 一", "2: 二", "3: 三"} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("missing %q in %q", want, res.Text)
		}
	}
	res = a.ReadFileTool(&ToolCall{Arguments: `{"path":"a.txt","offset":1,"limit":1}`})
	if res.IsError || !strings.Contains(res.Text, "2: 二") || strings.Contains(res.Text, "1: 一") {
		t.Fatalf("offset result %q", res.Text)
	}
}

func TestWriteAndEditFileTools(t *testing.T) {
	a, root := toolTestApp(t)
	res := a.WriteFileTool(&ToolCall{Arguments: `{"path":"dir/a.txt","content":"hello world"}`})
	if res.IsError {
		t.Fatal(res.Text)
	}
	data, err := os.ReadFile(filepath.Join(root, "dir", "a.txt"))
	if err != nil || string(data) != "hello world" {
		t.Fatalf("file %q err %v", data, err)
	}

	res = a.EditFileTool(&ToolCall{Arguments: `{"path":"dir/a.txt","old_string":"world","new_string":"world!"}`})
	if res.IsError || !strings.Contains(res.Text, "替换 1 处") {
		t.Fatalf("edit %q", res.Text)
	}
	data, _ = os.ReadFile(filepath.Join(root, "dir", "a.txt"))
	if string(data) != "hello world!" {
		t.Fatalf("file after edit %q", data)
	}

	// A second identical occurrence makes an unqualified edit fail.
	a.WriteFileTool(&ToolCall{Arguments: `{"path":"dup.txt","content":"x x"}`})
	res = a.EditFileTool(&ToolCall{Arguments: `{"path":"dup.txt","old_string":"x","new_string":"y"}`})
	if !res.IsError || !strings.Contains(res.Text, "2 次") {
		t.Fatalf("duplicate edit %q", res.Text)
	}
	res = a.EditFileTool(&ToolCall{Arguments: `{"path":"dup.txt","old_string":"x","new_string":"y","replace_all":true}`})
	if res.IsError {
		t.Fatalf("replace all %q", res.Text)
	}
	data, _ = os.ReadFile(filepath.Join(root, "dup.txt"))
	if string(data) != "y y" {
		t.Fatalf("file after replace all %q", data)
	}
}

func TestReadFileToolRejectsBinaryAndDirectories(t *testing.T) {
	a, root := toolTestApp(t)
	if err := os.WriteFile(filepath.Join(root, "bin"), []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	if res := a.ReadFileTool(&ToolCall{Arguments: `{"path":"bin"}`}); !res.IsError {
		t.Fatalf("binary read %q", res.Text)
	}
	if res := a.ReadFileTool(&ToolCall{Arguments: `{"path":"."}`}); !res.IsError {
		t.Fatalf("directory read %q", res.Text)
	}
}

func TestListGlobGrepTools(t *testing.T) {
	a, root := toolTestApp(t)
	os.MkdirAll(filepath.Join(root, "pkg", "sub"), 0o755)
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n// TODO one\n"), 0o644)
	os.WriteFile(filepath.Join(root, "pkg", "sub", "x.go"), []byte("package sub\n// todo two\n"), 0o644)
	os.WriteFile(filepath.Join(root, "README.md"), []byte("# hi\n"), 0o644)

	res := a.ListDirTool(&ToolCall{Arguments: `{}`})
	if res.IsError || !strings.Contains(res.Text, "pkg/") || !strings.Contains(res.Text, "main.go") {
		t.Fatalf("list %q", res.Text)
	}

	res = a.GlobTool(&ToolCall{Arguments: `{"pattern":"**/*.go"}`})
	if res.IsError || !strings.Contains(res.Text, "main.go") || !strings.Contains(res.Text, "pkg/sub/x.go") {
		t.Fatalf("glob %q", res.Text)
	}

	res = a.GrepTool(&ToolCall{Arguments: `{"pattern":"TODO","ignore_case":true}`})
	if res.IsError || !strings.Contains(res.Text, "main.go:2") || !strings.Contains(res.Text, "pkg/sub/x.go:2") {
		t.Fatalf("grep %q", res.Text)
	}
	res = a.GrepTool(&ToolCall{Arguments: `{"pattern":"TODO","glob":"**/*.md"}`})
	if res.IsError || !strings.Contains(res.Text, "0 处") {
		t.Fatalf("grep glob %q", res.Text)
	}
}

func TestBashTool(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("pwd is a Unix command")
	}
	a, root := toolTestApp(t)
	res := a.BashTool(context.Background(), &ToolCall{Arguments: `{"command":"pwd"}`})
	if res.IsError {
		t.Fatal(res.Text)
	}
	if !strings.Contains(res.Text, "(exit 0)") {
		t.Fatalf("exit line %q", res.Text)
	}
	// pwd may resolve symlinks, so compare the base name.
	if !strings.Contains(res.Text, filepath.Base(root)) {
		t.Fatalf("pwd output %q (root %s)", res.Text, root)
	}
	res = a.BashTool(context.Background(), &ToolCall{Arguments: `{"command":"exit 3"}`})
	if res.IsError || !strings.Contains(res.Text, "(exit 3)") {
		t.Fatalf("exit code %q", res.Text)
	}
	res = a.BashTool(context.Background(), &ToolCall{Arguments: `{"command":""}`})
	if !res.IsError {
		t.Fatalf("empty command %q", res.Text)
	}
}

// TestBashToolMarksTimeout 验证跑满超时的命令带 TimedOut 标记，普通命令与
// 非零退出都不带。这个标记决定它会不会进输入卡上方的状态胶囊：长跑命令
// 主线程不会等它跑完，不该被当成一次已完成的工作。
func TestBashToolMarksTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sleep is a Unix command")
	}
	a, _ := toolTestApp(t)
	res := a.BashTool(context.Background(), &ToolCall{Arguments: `{"command":"sleep 5","timeout_ms":300}`})
	if !res.TimedOut {
		t.Fatalf("timed-out command not marked: %q", res.Text)
	}
	if !strings.Contains(res.Text, "命令超时") {
		t.Fatalf("missing timeout text: %q", res.Text)
	}

	res = a.BashTool(context.Background(), &ToolCall{Arguments: `{"command":"true"}`})
	if res.TimedOut {
		t.Fatalf("short command wrongly marked timed out: %q", res.Text)
	}

	res = a.BashTool(context.Background(), &ToolCall{Arguments: `{"command":"exit 3"}`})
	if res.TimedOut {
		t.Fatalf("non-zero exit wrongly marked timed out: %q", res.Text)
	}
}

func TestFetchTool(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><html><head><style>x{}</style></head><body><h1>标题</h1><script>bad()</script><p>正文</p></body></html>`))
	}))
	defer server.Close()
	old := webHTTPClient
	webHTTPClient = server.Client()
	defer func() { webHTTPClient = old }()

	a, _ := toolTestApp(t)
	res := a.FetchTool(context.Background(), &ToolCall{Arguments: `{"url":"` + server.URL + `"}`})
	if res.IsError {
		t.Fatal(res.Text)
	}
	for _, want := range []string{"200 OK", "标题", "正文"} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("missing %q in %q", want, res.Text)
		}
	}
	for _, bad := range []string{"<h1>", "bad()", "x{}"} {
		if strings.Contains(res.Text, bad) {
			t.Fatalf("html leaked %q in %q", bad, res.Text)
		}
	}
	if res := a.FetchTool(context.Background(), &ToolCall{Arguments: `{"url":"file:///etc/passwd"}`}); !res.IsError {
		t.Fatalf("file url %q", res.Text)
	}
}

func TestToolRiskAndApproval(t *testing.T) {
	a, _ := toolTestApp(t)
	read := &ToolCall{Name: "read_file", Arguments: `{"path":"a.txt"}`}
	outside := &ToolCall{Name: "read_file", Arguments: `{"path":"/etc/hosts"}`}
	write := &ToolCall{Name: "write_file", Arguments: `{"path":"a.txt"}`}
	writeOut := &ToolCall{Name: "write_file", Arguments: `{"path":"/tmp/a.txt"}`}
	bashSafe := &ToolCall{Name: "bash", Arguments: `{"command":"echo hi"}`}
	bashRisky := &ToolCall{Name: "bash", Arguments: `{"command":"rm -rf x"}`}
	fetch := &ToolCall{Name: "fetch", Arguments: `{"url":"https://example.com"}`}
	mcp := &ToolCall{Name: mcpToolPrefix + "srv__tool"}
	specOf := func(name string) ToolSpec { s, _ := a.ToolSpecNamed(name); return s }

	if a.ToolRiskOf(read, specOf("read_file")) != riskRead {
		t.Fatal("inside read risk")
	}
	if a.ToolRiskOf(outside, specOf("read_file")) != riskReadOutside {
		t.Fatal("outside read risk")
	}
	if a.ToolRiskOf(write, specOf("write_file")) != riskWrite {
		t.Fatal("inside write risk")
	}
	if a.ToolRiskOf(writeOut, specOf("write_file")) != riskWriteOutside {
		t.Fatal("outside write risk")
	}
	// 待办只是记录清单，不碰机器，任何权限模式下都不询问。
	if a.ToolRiskOf(&ToolCall{Name: "todo_write", Arguments: `{"todos":[]}`}, specOf("todo_write")) != riskRead {
		t.Fatal("todo_write risk")
	}

	cases := []struct {
		name string
		mode int
		risk ToolRisk
		spec ToolSpec
		call *ToolCall
		want bool
	}{
		{"inside read auto", permissionAsk, riskRead, specOf("read_file"), read, false},
		{"inside write ask", permissionAsk, riskWrite, specOf("write_file"), write, false},
		{"outside read ask", permissionAsk, riskReadOutside, specOf("read_file"), outside, true},
		{"outside write auto", permissionAuto, riskWriteOutside, specOf("write_file"), writeOut, true},
		{"bash ask", permissionAsk, riskExec, specOf("bash"), bashSafe, true},
		{"bash auto safe", permissionAuto, riskExec, specOf("bash"), bashSafe, false},
		{"bash auto risky", permissionAuto, riskExec, specOf("bash"), bashRisky, true},
		{"fetch ask", permissionAsk, riskNetwork, specOf("fetch"), fetch, true},
		{"fetch auto", permissionAuto, riskNetwork, specOf("fetch"), fetch, false},
		{"mcp ask", permissionAsk, riskMCP, specOf("read_file"), mcp, true},
		{"mcp auto", permissionAuto, riskMCP, ToolSpec{Destructive: false}, mcp, false},
		{"mcp destructive auto", permissionAuto, riskMCP, ToolSpec{Destructive: true}, mcp, true},
		{"full", permissionFull, riskExec, specOf("bash"), bashRisky, false},
	}
	for _, tc := range cases {
		if got := needsApproval(tc.mode, tc.risk, tc.spec, tc.call); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
	if approvalKey(bashRisky) != "bash:rm" {
		t.Fatalf("bash key %q", approvalKey(bashRisky))
	}
	if approvalKey(fetch) != "fetch:example.com" {
		t.Fatalf("fetch key %q", approvalKey(fetch))
	}
}

func TestGlobRegexp(t *testing.T) {
	cases := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"**/*.go", "main.go", true},
		{"**/*.go", "pkg/a/b.go", true},
		{"*.go", "main.go", true},
		{"*.go", "pkg/a.go", false},
		{"pkg/*.go", "pkg/a.go", true},
		{"pkg/*.go", "pkg/sub/a.go", false},
	}
	for _, tc := range cases {
		re, err := globRegexp(tc.pattern)
		if err != nil {
			t.Fatal(err)
		}
		if got := re.MatchString(tc.path); got != tc.want {
			t.Errorf("%q vs %q: got %v want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}

func TestTruncateToolText(t *testing.T) {
	short := "短"
	if got := truncateToolText(short); got != short {
		t.Fatalf("short %q", got)
	}
	long := strings.Repeat("a", toolResultLimit+10)
	got := truncateToolText(long)
	if len(got) > toolResultLimit+64 || !strings.Contains(got, "已截断") {
		t.Fatalf("long len %d", len(got))
	}
}

func TestToolPathSymlinkEscape(t *testing.T) {
	a, root := toolTestApp(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if _, inside := a.ResolveToolPath("link/secret"); inside {
		t.Fatal("symlink escape counted as inside")
	}
	if _, inside := a.ResolveToolPath("link/new-file"); inside {
		t.Fatal("new file through a symlink counted as inside")
	}
	if _, inside := a.ResolveToolPath("plain.txt"); !inside {
		t.Fatal("plain workspace path counted as outside")
	}
}

// TestTodoWriteTool 验证待办工具的校验与回显：合法清单报完成数，状态不在
// 三档、缺 content 或参数不是 JSON 都作为错误结果交回模型。
func TestTodoWriteTool(t *testing.T) {
	a, _ := newTester(t)
	ok := a.TodoWriteTool(&ToolCall{Name: "todo_write", Arguments: `{"todos":[
		{"content":"读代码","status":"done"},
		{"content":"重写","status":"active"},
		{"content":"收尾","status":"pending"}]}`})
	if ok.IsError || !strings.Contains(ok.Text, "1/3") {
		t.Fatalf("valid list: %+v", ok)
	}
	empty := a.TodoWriteTool(&ToolCall{Name: "todo_write", Arguments: `{"todos":[]}`})
	if empty.IsError || !strings.Contains(empty.Text, "清空") {
		t.Fatalf("empty list: %+v", empty)
	}
	for _, args := range []string{
		`{"todos":[{"content":"x","status":"doing"}]}`,
		`{"todos":[{"content":"","status":"done"}]}`,
		`not json`,
	} {
		if res := a.TodoWriteTool(&ToolCall{Name: "todo_write", Arguments: args}); !res.IsError {
			t.Fatalf("%s accepted: %+v", args, res)
		}
	}
}
