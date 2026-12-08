package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The view runs without a window in tests.
func TestView(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	if !tt.HasText("JAgent") {
		t.Errorf("texts %q", tt.Texts())
	}
	if !tt.HasText("请求批准") {
		t.Errorf("texts %q", tt.Texts())
	}
	if !tt.HasText("Claude Opus 4.5") {
		t.Errorf("texts %q", tt.Texts())
	}
}
