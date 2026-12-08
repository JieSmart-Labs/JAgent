//go:build live

package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// waitTerminalText frames the view until the shell printed want.
func waitTerminalText(t *testing.T, tt *ui.Tester, term *terminal.Terminal, want string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(term.Text(), want) {
			return
		}
		time.Sleep(50 * time.Millisecond)
		tt.Frame()
	}
	t.Fatalf("terminal text missing %q: %q", want, term.Text())
}

// TestTerminalRunsInWorkspace starts a real shell in the active folder,
// reads the folder back, then switches the workspace and checks that a
// new shell starts there. It needs the Ghostty library, so it runs only
// with -tags live.
func TestTerminalRunsInWorkspace(t *testing.T) {
	first := t.TempDir() + "/workspace-marker"
	second := t.TempDir() + "/other-marker"
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	a := newApp()
	a.workspaceRoot = first
	a.termOpen = true
	a.term.focus = true
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()

	deadline := time.Now().Add(20 * time.Second)
	for a.term.term == nil && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		tt.Frame()
	}
	if a.term.term == nil {
		t.Fatalf("terminal did not start: %s", a.term.err)
	}
	defer a.term.close()

	// Type through the view, not the API: this checks the terminal takes
	// the keyboard focus as the panel opens.
	tt.Type("pwd")
	tt.Key(0, ui.KeyEnter)
	waitTerminalText(t, tt, a.term.term, "workspace-marker")
	time.Sleep(150 * time.Millisecond)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-terminal-live.png")

	// A workspace switch closes the old shell; the next frame starts a new
	// one in the new folder.
	old := a.term.term
	a.setWorkspace(second, false)
	tt.Frame()
	if a.term.term == nil || a.term.term == old {
		t.Fatalf("terminal did not restart: term=%p old=%p err=%s", a.term.term, old, a.term.err)
	}
	a.term.term.Send([]byte("pwd\r"))
	waitTerminalText(t, tt, a.term.term, "other-marker")
}
