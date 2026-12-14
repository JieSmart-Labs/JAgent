//go:build live

package app_test

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestRailTerminalRunsInWorkspace 从视图块打开右栏终端，确认它在工作区
// 启动、能接收键盘输入，并且与底部终端是两个同时存在的独立会话。
func TestRailTerminalRunsInWorkspace(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir() + "/rail-marker"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.WorkspaceRoot = dir
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()

	click(t, tt, "展开右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	click(t, tt, "打开终端")
	tt.Frame()

	sess := &a.RailTabs[0].Term
	deadline := time.Now().Add(20 * time.Second)
	for sess.Term == nil && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		tt.Frame()
	}
	if sess.Term == nil {
		t.Fatalf("rail terminal did not start: %s", sess.Err)
	}
	defer sess.Close()
	tt.Frame()

	tt.Type("pwd")
	tt.Key(0, ui.KeyEnter)
	waitTerminalText(t, tt, sess.Term, "rail-marker")

	// 底部终端仍可独立打开，两个会话不是同一个 shell。
	a.TermOpen = true
	a.Term.Focus = true
	tt.Frame()
	for a.Term.Term == nil && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		tt.Frame()
	}
	if a.Term.Term == nil {
		t.Fatalf("bottom terminal did not start: %s", a.Term.Err)
	}
	defer a.Term.Close()
	if sess.Term == a.Term.Term {
		t.Fatalf("rail and bottom terminals share one session")
	}
}
