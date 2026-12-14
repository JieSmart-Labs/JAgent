package app_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The view runs without a window in tests.
func TestView(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	// 空会话显示落地页：时段问候、项目胶囊与分支名取代了原来的字标。
	if !tt.HasText(a.Greeting()) {
		t.Errorf("greeting %q missing, texts %q", a.Greeting(), tt.Texts())
	}
	if !tt.HasText(a.LandingProjectName()) {
		t.Errorf("project chip %q missing, texts %q", a.LandingProjectName(), tt.Texts())
	}
	if !tt.HasText("请求批准") {
		t.Errorf("texts %q", tt.Texts())
	}
	if !tt.HasText("Claude Opus 4.5") {
		t.Errorf("texts %q", tt.Texts())
	}
}
