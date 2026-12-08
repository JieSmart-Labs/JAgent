package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// toolTestApp is a bare app with a workspace, enough for the file tools.
func toolTestApp(t *testing.T) (*app, string) {
	t.Helper()
	root := t.TempDir()
	return &app{workspaceRoot: root}, root
}

func TestReadFileTool(t *testing.T) {
	a, root := toolTestApp(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("一\n二\n三\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := a.readFileTool(&toolCall{Arguments: `{"path":"a.txt"}`})
	if res.IsError {
		t.Fatal(res.Text)
	}
	for _, want := range []string{"a.txt", "1: 一", "2: 二", "3: 三"} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("missing %q in %q", want, res.Text)
		}
	}
	res = a.readFileTool(&toolCall{Arguments: `{"path":"a.txt","offset":1,"limit":1}`})
	if res.IsError || !strings.Contains(res.Text, "2: 二") || strings.Contains(res.Text, "1: 一") {
		t.Fatalf("offset result %q", res.Text)
	}
}

func TestWriteAndEditFileTools(t *testing.T) {
	a, root := toolTestApp(t)
	res := a.writeFileTool(&toolCall{Arguments: `{"path":"dir/a.txt","content":"hello world"}`})
	if res.IsError {
		t.Fatal(res.Text)
	}
	data, err := os.ReadFile(filepath.Join(root, "dir", "a.txt"))
	if err != nil || string(data) != "hello world" {
		t.Fatalf("file %q err %v", data, err)
	}

	res = a.editFileTool(&toolCall{Arguments: `{"path":"dir/a.txt","old_string":"world","new_string":"world!"}`})
	if res.IsError || !strings.Contains(res.Text, "替换 1 处") {
		t.Fatalf("edit %q", res.Text)
	}
	data, _ = os.ReadFile(filepath.Join(root, "dir", "a.txt"))
	if string(data) != "hello world!" {
		t.Fatalf("file after edit %q", data)
	}

	// A second identical occurrence makes an unqualified edit fail.
	a.writeFileTool(&toolCall{Arguments: `{"path":"dup.txt","content":"x x"}`})
	res = a.editFileTool(&toolCall{Arguments: `{"path":"dup.txt","old_string":"x","new_string":"y"}`})
	if !res.IsError || !strings.Contains(res.Text, "2 次") {
		t.Fatalf("duplicate edit %q", res.Text)
	}
	res = a.editFileTool(&toolCall{Arguments: `{"path":"dup.txt","old_string":"x","new_string":"y","replace_all":true}`})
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
	if res := a.readFileTool(&toolCall{Arguments: `{"path":"bin"}`}); !res.IsError {
		t.Fatalf("binary read %q", res.Text)
	}
	if res := a.readFileTool(&toolCall{Arguments: `{"path":"."}`}); !res.IsError {
		t.Fatalf("directory read %q", res.Text)
	}
}

func TestListGlobGrepTools(t *testing.T) {
	a, root := toolTestApp(t)
	os.MkdirAll(filepath.Join(root, "pkg", "sub"), 0o755)
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n// TODO one\n"), 0o644)
	os.WriteFile(filepath.Join(root, "pkg", "sub", "x.go"), []byte("package sub\n// todo two\n"), 0o644)
	os.WriteFile(filepath.Join(root, "README.md"), []byte("# hi\n"), 0o644)

	res := a.listDirTool(&toolCall{Arguments: `{}`})
	if res.IsError || !strings.Contains(res.Text, "pkg/") || !strings.Contains(res.Text, "main.go") {
		t.Fatalf("list %q", res.Text)
	}

	res = a.globTool(&toolCall{Arguments: `{"pattern":"**/*.go"}`})
	if res.IsError || !strings.Contains(res.Text, "main.go") || !strings.Contains(res.Text, "pkg/sub/x.go") {
		t.Fatalf("glob %q", res.Text)
	}

	res = a.grepTool(&toolCall{Arguments: `{"pattern":"TODO","ignore_case":true}`})
	if res.IsError || !strings.Contains(res.Text, "main.go:2") || !strings.Contains(res.Text, "pkg/sub/x.go:2") {
		t.Fatalf("grep %q", res.Text)
	}
	res = a.grepTool(&toolCall{Arguments: `{"pattern":"TODO","glob":"**/*.md"}`})
	if res.IsError || !strings.Contains(res.Text, "0 处") {
		t.Fatalf("grep glob %q", res.Text)
	}
}

func TestBashTool(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("pwd is a Unix command")
	}
	a, root := toolTestApp(t)
	res := a.bashTool(context.Background(), &toolCall{Arguments: `{"command":"pwd"}`})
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
	res = a.bashTool(context.Background(), &toolCall{Arguments: `{"command":"exit 3"}`})
	if res.IsError || !strings.Contains(res.Text, "(exit 3)") {
		t.Fatalf("exit code %q", res.Text)
	}
	res = a.bashTool(context.Background(), &toolCall{Arguments: `{"command":""}`})
	if !res.IsError {
		t.Fatalf("empty command %q", res.Text)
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
	res := a.fetchTool(context.Background(), &toolCall{Arguments: `{"url":"` + server.URL + `"}`})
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
	if res := a.fetchTool(context.Background(), &toolCall{Arguments: `{"url":"file:///etc/passwd"}`}); !res.IsError {
		t.Fatalf("file url %q", res.Text)
	}
}

func TestToolRiskAndApproval(t *testing.T) {
	a, _ := toolTestApp(t)
	read := &toolCall{Name: "read_file", Arguments: `{"path":"a.txt"}`}
	outside := &toolCall{Name: "read_file", Arguments: `{"path":"/etc/hosts"}`}
	write := &toolCall{Name: "write_file", Arguments: `{"path":"a.txt"}`}
	writeOut := &toolCall{Name: "write_file", Arguments: `{"path":"/tmp/a.txt"}`}
	bashSafe := &toolCall{Name: "bash", Arguments: `{"command":"echo hi"}`}
	bashRisky := &toolCall{Name: "bash", Arguments: `{"command":"rm -rf x"}`}
	fetch := &toolCall{Name: "fetch", Arguments: `{"url":"https://example.com"}`}
	mcp := &toolCall{Name: mcpToolPrefix + "srv__tool"}
	specOf := func(name string) toolSpec { s, _ := a.toolSpecNamed(name); return s }

	if a.toolRiskOf(read, specOf("read_file")) != riskRead {
		t.Fatal("inside read risk")
	}
	if a.toolRiskOf(outside, specOf("read_file")) != riskReadOutside {
		t.Fatal("outside read risk")
	}
	if a.toolRiskOf(write, specOf("write_file")) != riskWrite {
		t.Fatal("inside write risk")
	}
	if a.toolRiskOf(writeOut, specOf("write_file")) != riskWriteOutside {
		t.Fatal("outside write risk")
	}

	cases := []struct {
		name string
		mode int
		risk toolRisk
		spec toolSpec
		call *toolCall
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
		{"mcp auto", permissionAuto, riskMCP, toolSpec{Destructive: false}, mcp, false},
		{"mcp destructive auto", permissionAuto, riskMCP, toolSpec{Destructive: true}, mcp, true},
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
	if _, inside := a.resolveToolPath("link/secret"); inside {
		t.Fatal("symlink escape counted as inside")
	}
	if _, inside := a.resolveToolPath("link/new-file"); inside {
		t.Fatal("new file through a symlink counted as inside")
	}
	if _, inside := a.resolveToolPath("plain.txt"); !inside {
		t.Fatal("plain workspace path counted as outside")
	}
}
