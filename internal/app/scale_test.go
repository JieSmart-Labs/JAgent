package app_test

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

// nearScale 比较两个缩放档位，避免浮点取整带来的末位误差。
func nearScale(got, want float32) bool { return math.Abs(float64(got-want)) < 0.001 }

// TestDeriveUIScaleByResolution 覆盖三种典型屏：设计基准 1080P 取 1，2K 与 4K
// 按逻辑宽度等比放大，界面元素的物理尺寸保持一致。
func TestDeriveUIScaleByResolution(t *testing.T) {
	cases := []struct {
		name string
		work float32
		want float32
	}{
		{"1080P 基准", 1920, 1},
		{"2K", 2560, 1.35},
		{"4K", 3840, 2},
		{"5K", 5120, 2.5},              // 超出上限，截到 2.5
		{"MacBook 内置屏", 1512, 0.8},     // 比基准窄，夹到下限 1
		{"1080P@150% 的逻辑宽", 1280, 0.7}, // 同上，系统已放大过，不再叠一层
		{"取不到显示器", 0, 1},
		{"负数宽度", -100, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.want
			// 比值小于 1 的一律被夹到 MinUIScale。
			if want < 1 {
				want = 1
			}
			if got := DeriveUIScale(tc.work); !nearScale(got, want) {
				t.Fatalf("DeriveUIScale(%v) = %v, want %v", tc.work, got, want)
			}
		})
	}
}

// TestResolveUIScaleHonorsChoice 验证用户显式选的档位优先于自动推导，越界值
// 被夹回区间。
func TestResolveUIScaleHonorsChoice(t *testing.T) {
	if got := ResolveUIScale(1.5, 1920); !nearScale(got, 1.5) {
		t.Fatalf("choice 1.5 on 1080P = %v, want 1.5", got)
	}
	if got := ResolveUIScale(0, 3840); !nearScale(got, 2) {
		t.Fatalf("auto on 4K = %v, want 2", got)
	}
	if got := ResolveUIScale(9, 1920); !nearScale(got, MaxUIScale) {
		t.Fatalf("over-max choice = %v, want %v", got, MaxUIScale)
	}
	if got := ResolveUIScale(-3, 1920); !nearScale(got, 1) {
		t.Fatalf("negative choice = %v, want 1", got)
	}
}

// TestWindowSizeScalesFromDesign 验证窗口尺寸按缩放线性放大、最小尺寸同样
// 跟着走，并在屏幕放不下时以工作区为准。
func TestWindowSizeScalesFromDesign(t *testing.T) {
	work := mygo.Rectangle{Width: 1920, Height: 1040}

	w, h, minW, minH := WindowSize(1, work)
	if w != WindowWidth || h != WindowHeight {
		t.Fatalf("100%% window = %dx%d, want %dx%d", w, h, WindowWidth, WindowHeight)
	}
	if minW != MinWindowWidth || minH != MinWindowHeight {
		t.Fatalf("100%% min = %dx%d, want %dx%d", minW, minH, MinWindowWidth, MinWindowHeight)
	}

	// 4K 上放大到 2 倍：内容尺寸不变，窗口与下限都翻倍。
	big := mygo.Rectangle{Width: 3840, Height: 2160}
	w, h, minW, minH = WindowSize(2, big)
	if w != WindowWidth*2 || h != WindowHeight*2 {
		t.Fatalf("200%% window = %dx%d, want %dx%d", w, h, WindowWidth*2, WindowHeight*2)
	}
	if minW != MinWindowWidth*2 || minH != MinWindowHeight*2 {
		t.Fatalf("200%% min = %dx%d, want %dx%d", minW, minH, MinWindowWidth*2, MinWindowHeight*2)
	}
}

// TestWindowSizeFitsWorkArea 验证窗口不会被放到屏幕外：内容尺寸超出工作区
// 时按工作区收窄，最小尺寸也压低到屏幕放得下的范围。
func TestWindowSizeFitsWorkArea(t *testing.T) {
	// 1280 宽的屏放 2 倍界面：设计尺寸 2720 远超工作区，只能按屏缩。
	work := mygo.Rectangle{Width: 1200, Height: 800}
	w, h, minW, minH := WindowSize(2, work)
	if w > work.Width || h > work.Height {
		t.Fatalf("window = %dx%d exceeds work area %dx%d", w, h, work.Width, work.Height)
	}
	if minW >= w+1 {
		t.Fatalf("min width %d leaves no room to resize a %d window", minW, w)
	}
	if minH >= h+1 {
		t.Fatalf("min height %d leaves no room to resize a %d window", minH, h)
	}
}

// TestUIScaleIndexRoundTrip 验证滑杆下标与档位互相还原：下标 0 是自动，
// 1..len 对应各手动档位，两个方向互为反函数。
func TestUIScaleIndexRoundTrip(t *testing.T) {
	opts := UIScaleOptions()
	if opts[0] != "自动（跟随屏幕）" {
		t.Fatalf("first option = %q, want auto", opts[0])
	}
	for i := 1; i < len(opts); i++ {
		z := UIScaleOfIndex(i)
		if z <= 0 {
			t.Fatalf("index %d did not map to a scale", i)
		}
		if got := UIScaleIndexOf(z); got != i {
			t.Fatalf("UIScaleIndexOf(%v) = %d, want %d", z, got, i)
		}
		if got := UIScaleLabel(z); got != opts[i] {
			t.Fatalf("UIScaleLabel(%v) = %q, want %q", z, got, opts[i])
		}
	}
	if got := UIScaleOfIndex(0); got != 0 {
		t.Fatalf("auto index mapped to %v, want 0", got)
	}
	// 越界下标按自动处理，避免升级后卡在不存在的档位。
	if got := UIScaleOfIndex(len(opts)); got != 0 {
		t.Fatalf("out-of-range index mapped to %v, want 0", got)
	}
	if got := UIScaleIndexOf(1.33); got != 0 {
		t.Fatalf("unknown scale mapped to index %d, want 0", got)
	}
}

// TestSettingsRoundTripUIZoom 验证 ui_zoom 的两态：没保存过是自动（nil），
// 保存过能原样读回。
func TestSettingsRoundTripUIZoom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")

	// 没保存过：UIZoom 保持 nil，调用方据此走自动推导。
	if got := ReadSettings(path).UIZoom; got != nil {
		t.Fatalf("missing file UIZoom = %v, want nil", *got)
	}

	zoom := float32(1.5)
	WriteSettings(path, AppSettings{Theme: "dark", UIZoom: &zoom})
	got := ReadSettings(path).UIZoom
	if got == nil || !nearScale(*got, 1.5) {
		t.Fatalf("saved UIZoom = %v, want 1.5", got)
	}
}

// TestSetUIScaleUpdatesState 验证档位落到 App 上：自动档跟随缓存的屏幕宽度，
// 手动档原样采用，越界值夹回区间，且只有手动档写进偏好。
func TestSetUIScaleUpdatesState(t *testing.T) {
	a, _ := newTester(t)
	a.ScreenWork = mygo.Rectangle{Width: 3840, Height: 2160}
	// 偏好要落盘给断言看；newTester 只隔离 HOME，不设这个文件。
	a.SettingsFile = filepath.Join(t.TempDir(), "settings.json")

	// 自动：4K 屏按比例推到 2，且不写偏好（换屏还要重新推导）。
	a.SetUIScale(0)
	if !nearScale(a.UIScale, 2) {
		t.Fatalf("auto scale on 4K = %v, want 2", a.UIScale)
	}
	if a.UIScaleChoice != 0 {
		t.Fatalf("auto choice = %v, want 0", a.UIScaleChoice)
	}
	if ReadSettings(a.SettingsFile).UIZoom != nil {
		t.Fatal("auto should not persist a ui_zoom")
	}

	// 手动选 1.5：状态与偏好都记下来。
	a.SetUIScale(1.5)
	if !nearScale(a.UIScale, 1.5) || !nearScale(a.UIScaleChoice, 1.5) {
		t.Fatalf("manual scale = %v choice = %v, want 1.5", a.UIScale, a.UIScaleChoice)
	}
	saved := ReadSettings(a.SettingsFile).UIZoom
	if saved == nil || !nearScale(*saved, 1.5) {
		t.Fatalf("saved ui_zoom = %v, want 1.5", saved)
	}

	// 越界值夹到上限。
	a.SetUIScale(9)
	if !nearScale(a.UIScale, MaxUIScale) {
		t.Fatalf("over-max scale = %v, want %v", a.UIScale, MaxUIScale)
	}
}

// TestAppearanceTabShowsUIScaleRow 验证设置的外观分区真的渲染出「界面缩放」
// 一行，滑杆停在当前档位上。
func TestAppearanceTabShowsUIScaleRow(t *testing.T) {
	a, tt := newTester(t)
	a.OpenSettingsTab(SettingsAppearance)
	tt.Frame()
	if _, ok := tt.Find("界面缩放"); !ok {
		t.Fatalf("appearance tab has no 界面缩放 row (texts %q)", tt.Texts())
	}
	if a.UIScalePick != 0 {
		t.Fatalf("pick = %d, want auto index 0", a.UIScalePick)
	}

	a.SetUIScale(1.5)
	a.SyncUIScalePick()
	if want := UIScaleIndexOf(1.5); a.UIScalePick != want {
		t.Fatalf("pick = %d, want %d (150%%)", a.UIScalePick, want)
	}
	// 滑杆的最高档必须到 250%：这正是下拉框做不到的那一档。
	if top := UIScaleOfIndex(len(UIScaleOptions()) - 1); top != MaxUIScale {
		t.Fatalf("top slider index = %v, want MaxUIScale %v", top, MaxUIScale)
	}
}
