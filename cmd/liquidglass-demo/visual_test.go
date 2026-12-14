//go:build visual

package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func saveDemoShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("LIQUID_SHOT_DIR")
	if dir == "" {
		dir = "/tmp"
	}
	path := filepath.Join(dir, name)
	img := tt.Image()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", path, err)
	}
}

func TestVisualLiquidGlassDemo(t *testing.T) {
	st := newDemoState()
	tt := ui.NewTester(func(c *ui.Context) {
		demoView(st, c)
	}, 1360, 820)

	// 暗色 Liquid Glass 对话页
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()
	saveDemoShot(t, tt, "liquid-dark-chat.png")

	// 亮色 Liquid Glass 对话页 + 右侧栏
	st.railOpen = true
	tt.SetDark(false)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	saveDemoShot(t, tt, "liquid-light-rail.png")

	// 暗色 Liquid Glass 设置弹窗
	st.railOpen = false
	st.settings = true
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	saveDemoShot(t, tt, "liquid-dark-settings.png")

	// 暗色 Liquid Glass 落地页
	st.settings = false
	st.landing = true
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()
	saveDemoShot(t, tt, "liquid-dark-landing.png")

	// 暗色 当前磨砂对照
	st.landing = false
	st.mode = modeFrost
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()
	saveDemoShot(t, tt, "frost-dark-chat.png")
}
