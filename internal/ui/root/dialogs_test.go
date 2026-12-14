package root

import (
	"testing"

	"jagent/internal/app"
	"jagent/internal/plugins"

	"github.com/egoist/mygo/ui"
)

// trustTester 渲染插件信任框本身，不带整棵视图：这两个对话框的行为与
// 主界面无关，单独渲染能精确控制帧。
func trustTester(a *app.App) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) { trustPluginDialog(a, c) }, 900, 600)
}

// TestTrustPluginDialogKeepsOpenAcrossFrames 是「弹框第一帧就被自动拒绝」的
// 回归测试。AlertDialogWith 在尚未作答时返回 -1；若把它当成「不运行」，
// 框会在画出的同一帧被关掉并落盘拒绝记录，用户永远看不到问题。
func TestTrustPluginDialogKeepsOpenAcrossFrames(t *testing.T) {
	a := trustApp(t)
	a.Plugins = []plugins.Plugin{{
		Name:  "demo",
		State: plugins.StateOK,
		Manifest: plugins.Manifest{
			Name:    "demo",
			Version: "1.0.0",
			Main:    "./main.js",
			Runtime: plugins.RuntimeNode,
		},
	}}
	a.TrustOpen = true
	a.TrustPlugin = "demo"

	tt := trustTester(a)
	// 连画三帧都不作答：框必须一直开着，也不能写拒绝记录。
	for i := 0; i < 3; i++ {
		tt.Frame()
		if !a.TrustOpen {
			t.Fatalf("第 %d 帧后信任框被关掉了（应等待用户作答）", i+1)
		}
	}
	if len(a.PluginDeclined) != 0 {
		t.Fatalf("未作答就写了拒绝记录：%v", a.PluginDeclined)
	}
	if len(a.PluginTrust) != 0 {
		t.Fatalf("未作答就写了信任记录：%v", a.PluginTrust)
	}
}

// TestTrustPluginDialogAllow 点「运行」后记录信任并关框。
func TestTrustPluginDialogAllow(t *testing.T) {
	a := trustApp(t)
	a.Plugins = []plugins.Plugin{{
		Name:  "demo",
		State: plugins.StateOK,
		Manifest: plugins.Manifest{
			Name:    "demo",
			Version: "1.0.0",
			Main:    "./main.js",
			Runtime: plugins.RuntimeNode,
		},
	}}
	a.TrustOpen = true
	a.TrustPlugin = "demo"

	tt := trustTester(a)
	tt.Frame()
	if err := tt.Click("运行"); err != nil {
		t.Fatalf("click 运行: %v (texts %q)", err, tt.Texts())
	}
	if a.TrustOpen {
		t.Fatal("点「运行」后信任框应关闭")
	}
	if len(a.PluginTrust) != 1 || a.PluginTrust[0] != "demo@1.0.0" {
		t.Fatalf("信任记录不对：%v", a.PluginTrust)
	}
	if len(a.PluginDeclined) != 0 {
		t.Fatalf("不该写拒绝记录：%v", a.PluginDeclined)
	}
}

// TestGrantDialogKeepsOpenAcrossFrames 是授权框的同一个回归：未作答时不能
// 自动按「不允许」处理。
func TestGrantDialogKeepsOpenAcrossFrames(t *testing.T) {
	a := trustApp(t)
	a.GrantOpen = true
	a.GrantPlugin = "demo"
	a.GrantName = plugins.GrantSessionsRead

	tt := ui.NewTester(func(c *ui.Context) { grantDialog(a, c) }, 900, 600)
	for i := 0; i < 3; i++ {
		tt.Frame()
		if !a.GrantOpen {
			t.Fatalf("第 %d 帧后授权框被关掉了（应等待用户作答）", i+1)
		}
	}
	if len(a.PluginGrantDeclined) != 0 {
		t.Fatalf("未作答就写了拒绝记录：%v", a.PluginGrantDeclined)
	}
}

// trustApp 造一个插件状态已清空的 App，供两个对话框测试使用。HOME 必须在
// NewApp 之前指向临时目录：NewApp 在构造期就按 home 扫描插件、技能、子代理
// 与 AGENTS.md，晚设会先读到真实的 ~/.jagent。
func trustApp(t *testing.T) *app.App {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := app.NewApp()
	a.HomeDir = home
	a.WorkspaceRoot = t.TempDir()
	a.Plugins = nil
	a.PluginTrust = nil
	a.PluginDeclined = nil
	a.PluginGrants = nil
	a.PluginGrantDeclined = nil
	return a
}
