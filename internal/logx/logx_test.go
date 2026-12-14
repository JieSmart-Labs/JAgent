package logx

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestLevelFilter(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(newHandler(&buf, LevelNotice))
	l.Log(context.Background(), LevelInfo, "chat: hidden")
	l.Log(context.Background(), LevelNotice, "chat: shown")

	out := buf.String()
	if strings.Contains(out, "hidden") {
		t.Fatalf("level 4 passed a level 5 filter: %q", out)
	}
	if !strings.Contains(out, "shown") || !strings.Contains(out, "level=L5") {
		t.Fatalf("level 5 line missing: %q", out)
	}
}

func TestSetupAt(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Windows 没有 POSIX 的文件权限位，下面的 0600 断言无从成立。
		t.Skip("POSIX file mode is not reported on Windows")
	}
	path := filepath.Join(t.TempDir(), logFileName)
	old := logger
	if err := setupAt(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mu.Lock()
		logger = old
		mu.Unlock()
	})

	Logf(LevelNotice, "logx-test", "hello %s", "world")

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("mode %o, want 0600", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "logx-test: hello world") {
		t.Fatalf("log %q", data)
	}
}

func TestRotate(t *testing.T) {
	path := filepath.Join(t.TempDir(), logFileName)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxLogSize + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()

	rotate(path)

	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("rotated file missing: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("live file survived rotate: %v", err)
	}
}

func TestSafeURL(t *testing.T) {
	cases := map[string]string{
		"https://user:secret@example.com/v1/models?api_key=secret": "https://example.com/v1/models?api_key=REDACTED",
		"https://example.com/chat":                                 "https://example.com/chat",
		"://bad":                                                   "://bad",
	}
	for raw, want := range cases {
		if got := SafeURL(raw); got != want {
			t.Errorf("SafeURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestSafeError(t *testing.T) {
	got := SafeError(errors.New("boom\nsecond\tline\x00"))
	if strings.ContainsAny(got, "\n\t\x00") {
		t.Fatalf("control characters survived: %q", got)
	}
	if !strings.Contains(got, "boom second line") {
		t.Fatalf("message changed: %q", got)
	}
	if SafeError(nil) != "" {
		t.Fatal("nil error should be empty")
	}
	long := strings.Repeat("x", 400)
	if got := SafeError(errors.New(long)); len(got) > errorMaxSize+len("…") {
		t.Fatalf("error not truncated: %d", len(got))
	}
}

func TestSafePath(t *testing.T) {
	// 读 os.UserHomeDir 就必须把 HOME 指到临时目录，否则这条断言会依赖跑测
	// 试那台机器上真实的家目录。
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := SafePath(filepath.Join(home, "x", "y")); got != "~/x/y" {
		t.Fatalf("SafePath = %q", got)
	}
	if got := SafePath("/tmp/x"); got != "/tmp/x" {
		t.Fatalf("outside path changed: %q", got)
	}
}

func TestConcurrentWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), logFileName)
	useLogger(t, path)

	const n = 40
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			Logf(LevelNotice, "concurrent", "line %d", i)
		}(i)
	}
	wg.Wait()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != n {
		t.Fatalf("lines %d, want %d", len(lines), n)
	}
	for _, line := range lines {
		if !strings.Contains(line, "concurrent: line ") {
			t.Fatalf("interleaved line %q", line)
		}
	}
}

// useLogger 把全局 logger 指向 path 的文件，并在测试结束时恢复。
func useLogger(t *testing.T, path string) {
	t.Helper()
	old := logger
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	logger = slog.New(newHandler(f, LevelNotice))
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		logger = old
		mu.Unlock()
		f.Close()
	})
}
