package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jagent/internal/chat"
	"jagent/internal/execenv"
)

// TestResolvePath 覆盖工作区内、工作区外、空路径与软链接逃逸四种情况。
// 软链接一条在 Windows 上跳过：创建它需要额外权限，且本仓库的平台测试
// 约定就是这么处理的。
func TestResolvePath(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	abs, inside := ResolvePath(root, "a.txt")
	if !inside || abs != filepath.Join(root, "a.txt") {
		t.Fatalf("inside file = %q %v", abs, inside)
	}

	// 空路径按当前目录处理，仍算工作区内。
	abs, inside = ResolvePath(root, "  ")
	if !inside || abs != filepath.Clean(root) {
		t.Fatalf("empty path = %q %v", abs, inside)
	}

	// 越界路径报告 false，但仍返回解析后的绝对路径。
	if _, inside := ResolvePath(root, "../escape"); inside {
		t.Fatal("parent path counted as inside")
	}
	if _, inside := ResolvePath(root, filepath.Join(outside, "x")); inside {
		t.Fatal("absolute outside path counted as inside")
	}

	// root 为空时一律报告 false。
	if _, inside := ResolvePath("", "a.txt"); inside {
		t.Fatal("empty root counted as inside")
	}

	if execenv.IsWindows() {
		return
	}
	link := filepath.Join(root, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, inside := ResolvePath(root, "escape/x.txt"); inside {
		t.Fatal("symlink escape counted as inside")
	}
}

// TestDisplayPath 验证工作区内显示相对路径、工作区外显示绝对路径。
func TestDisplayPath(t *testing.T) {
	root := t.TempDir()
	if got := DisplayPath(root, filepath.Join(root, "pkg", "a.go")); got != "pkg/a.go" {
		t.Fatalf("inside = %q", got)
	}
	outside := filepath.Join(t.TempDir(), "b.go")
	if got := DisplayPath(root, outside); got != outside {
		t.Fatalf("outside = %q", got)
	}
	if got := DisplayPath("", outside); got != outside {
		t.Fatalf("no root = %q", got)
	}
}

// TestParseTodos 覆盖三档状态、空白裁剪与两类非法输入。
func TestParseTodos(t *testing.T) {
	todos, err := ParseTodos(`{"todos":[{"content":"写代码","status":" active "},{"content":"测试","status":"done"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(todos) != 2 || todos[0].Status != TodoActive || todos[1].Content != "测试" {
		t.Fatalf("todos = %+v", todos)
	}

	// 空参数等价于空清单，不算错误。
	if todos, err := ParseTodos(""); err != nil || len(todos) != 0 {
		t.Fatalf("empty = %+v %v", todos, err)
	}

	if _, err := ParseTodos(`{"todos":[{"content":"x","status":"blocked"}]}`); err == nil {
		t.Fatal("invalid status accepted")
	}
	if _, err := ParseTodos(`{"todos":[{"content":" ","status":"done"}]}`); err == nil {
		t.Fatal("empty content accepted")
	}
	if _, err := ParseTodos("not json"); err == nil {
		t.Fatal("invalid json accepted")
	}
}

// TestTodoWrite 验证结果文案里的完成计数与空清单提示。
func TestTodoWrite(t *testing.T) {
	res := TodoWrite(&chat.ToolCall{Name: "todo_write", Arguments: `{"todos":[
		{"content":"a","status":"done"},
		{"content":"b","status":"active"}]}`})
	if res.IsError || !strings.Contains(res.Text, "1/2") {
		t.Fatalf("result = %+v", res)
	}

	res = TodoWrite(&chat.ToolCall{Name: "todo_write", Arguments: `{"todos":[]}`})
	if res.IsError || !strings.Contains(res.Text, "清空") {
		t.Fatalf("empty result = %+v", res)
	}

	res = TodoWrite(&chat.ToolCall{Name: "todo_write", Arguments: `{"todos":[{"content":"a","status":"nope"}]}`})
	if !res.IsError {
		t.Fatalf("invalid status should fail: %+v", res)
	}
}

// TestBashMissingCommand 验证缺参数在起进程之前就被拒绝。
func TestBashMissingCommand(t *testing.T) {
	res := Bash(context.Background(), t.TempDir(), &chat.ToolCall{Name: "bash", Arguments: `{}`})
	if !res.IsError || !strings.Contains(res.Text, "command") {
		t.Fatalf("result = %+v", res)
	}
}

// TestShellCommand 验证平台选择：Windows 走 cmd /c，其余走 /bin/sh -c。
func TestShellCommand(t *testing.T) {
	shell, args := shellCommand("echo hi")
	if execenv.IsWindows() {
		if shell != "cmd" || len(args) != 2 || args[0] != "/c" {
			t.Fatalf("windows shell = %q %v", shell, args)
		}
		return
	}
	if shell != "/bin/sh" || len(args) != 2 || args[0] != "-c" || args[1] != "echo hi" {
		t.Fatalf("unix shell = %q %v", shell, args)
	}
}

// TestLimitedWriter 验证超出上限的部分被丢弃并留下截断说明。
func TestLimitedWriter(t *testing.T) {
	w := &limitedWriter{limit: 4}
	if n, err := w.Write([]byte("abcdef")); err != nil || n != 6 {
		t.Fatalf("write = %d %v", n, err)
	}
	if got := w.String(); !strings.HasPrefix(got, "abcd") || !strings.Contains(got, "截断") {
		t.Fatalf("output = %q", got)
	}
}
