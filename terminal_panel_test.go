package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTerminalPanelErrorState keeps the panel's chrome testable without
// starting a shell: a preset error draws the header, the message and the
// close action.
func TestTerminalPanelErrorState(t *testing.T) {
	a := newApp()
	a.term.err = "缺少 libghostty-vt"
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()
	if tt.HasText("终端不可用") {
		t.Fatalf("panel should start closed: %q", tt.Texts())
	}

	click(t, tt, "终端")
	tt.Frame()
	if !a.termOpen {
		t.Fatalf("termOpen false")
	}
	for _, want := range []string{"终端不可用", "缺少 libghostty-vt", "关闭终端"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}

	click(t, tt, "关闭终端")
	tt.Frame()
	if a.termOpen {
		t.Fatalf("termOpen still true")
	}
}
