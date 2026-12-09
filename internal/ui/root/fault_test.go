package root

import (
	"testing"

	"jagent/internal/app"

	"github.com/egoist/mygo/ui"
)

// TestSafeViewShowsFaultPage 验证视图崩溃后改画兜底页：窗口不能因为一次
// panic 变成一片空白，用户还得知道日志在哪。
func TestSafeViewShowsFaultPage(t *testing.T) {
	a := app.NewApp()
	a.ViewFault = "index out of range [3]"
	tt := ui.NewTester(func(c *ui.Context) { safeView(a, c) }, 900, 600)
	tt.Frame()

	if !tt.HasText("界面出错了") {
		t.Fatalf("fallback page missing its title; texts %q", tt.Texts())
	}
	if !tt.HasText("index out of range [3]") {
		t.Fatalf("fallback page should show the fault detail; texts %q", tt.Texts())
	}
}
