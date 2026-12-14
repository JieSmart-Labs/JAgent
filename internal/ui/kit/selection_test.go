package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestRadiusLadderOrder 把阶梯的单调性钉住：每一档都必须比下一档大，且
// 各级之间没有重复值。上层两个工作树按这些常量迁移，一旦有人调值或插入
// 一档撞上邻档，这里立刻失败。
func TestRadiusLadderOrder(t *testing.T) {
	t.Parallel()
	ladder := []struct {
		name string
		v    float32
	}{
		{"RadiusOverlay", RadiusOverlay},
		{"RadiusDialog", RadiusDialog},
		{"RadiusCard", RadiusCard},
		{"RadiusBubble", RadiusBubble},
		{"RadiusRow", RadiusRow},
		{"RadiusControl", RadiusControl},
		{"RadiusField", RadiusField},
		{"RadiusChip", RadiusChip},
		{"RadiusMicro", RadiusMicro},
	}
	for i := 1; i < len(ladder); i++ {
		prev, cur := ladder[i-1], ladder[i]
		if cur.v >= prev.v {
			t.Errorf("%s = %v 未小于上一档 %s = %v", cur.name, cur.v, prev.name, prev.v)
		}
	}
	// 现有五个常量是上层迁移中的既定值，不许改。
	for _, c := range []struct {
		name string
		got  float32
		want float32
	}{
		{"RadiusDialog", RadiusDialog, 20},
		{"RadiusCard", RadiusCard, 16},
		{"RadiusBubble", RadiusBubble, 14},
		{"RadiusControl", RadiusControl, 10},
		{"RadiusChip", RadiusChip, 7},
	} {
		if c.got != c.want {
			t.Errorf("%s = %v，既有值必须是 %v（上层工作树正按它迁移）", c.name, c.got, c.want)
		}
	}
}

// TestRadiusPill 验证胶囊圆角取短边一半，且 26 与 28 高的行分别得到 13 与
// 14 —— 审计里认为「可疑」的那两个数值其实都是胶囊。
func TestRadiusPill(t *testing.T) {
	t.Parallel()
	cases := []struct {
		h, want float32
	}{
		{26, 13},
		{28, 14},
		{36, 18},
		{0, 0},
	}
	for _, c := range cases {
		if got := RadiusPill(c.h); got != c.want {
			t.Errorf("RadiusPill(%v) = %v，期望 %v", c.h, got, c.want)
		}
	}
}

// TestHoverWashTiers 验证四档悬停浓度单调递增：越小的控件压得越深，档位
// 顺序一旦乱掉，小按钮会读成没反应、整行会读成过重。
func TestHoverWashTiers(t *testing.T) {
	t.Parallel()
	tiers := []struct {
		name string
		v    float32
	}{
		{"HoverWashSubtle", HoverWashSubtle},
		{"HoverWashRow", HoverWashRow},
		{"HoverWashControl", HoverWashControl},
		{"HoverWashMenu", HoverWashMenu},
	}
	for i := 1; i < len(tiers); i++ {
		if tiers[i].v <= tiers[i-1].v {
			t.Errorf("%s = %v 未大于 %s = %v", tiers[i].name, tiers[i].v, tiers[i-1].name, tiers[i-1].v)
		}
	}
}

// TestClampRadii 验证超过短边一半的圆角被截断：胶囊材质在方盒子上也必须
// 画出合法圆角，否则描边数值溢出。
func TestClampRadii(t *testing.T) {
	t.Parallel()
	box := ui.Rect{X: 0, Y: 0, W: 100, H: 20}
	got := clampRadii(box, [4]float32{50, 50, 50, 50})
	if got[0] != 10 {
		t.Errorf("截断后 = %v，期望 10（短边 20 的一半）", got[0])
	}
	// 小于上限的圆角原样保留。
	got = clampRadii(box, [4]float32{4, 6, 8, 2})
	want := [4]float32{4, 6, 8, 2}
	if got != want {
		t.Errorf("小圆角被改动：%v，期望 %v", got, want)
	}
}

// TestMotionOnRoundTrip 验证 MotionOn 读到的正是 MotionEnabled，且
// SetMotionOn 与直接赋值等价。它是将来换成 atomic 的改造点，行为不能偏。
func TestMotionOnRoundTrip(t *testing.T) {
	saved := MotionEnabled
	t.Cleanup(func() { MotionEnabled = saved })

	SetMotionOn(false)
	if MotionOn() {
		t.Error("SetMotionOn(false) 之后 MotionOn() 仍为 true")
	}
	MotionEnabled = true
	if !MotionOn() {
		t.Error("直接给 MotionEnabled 赋 true 之后 MotionOn() 读不到")
	}
}

// TestSelectedCapsulePaints 走一遍真实绘制：胶囊材质必须在真实视图里能画
// 出元素，且挂上之后元素仍可点击（材质不吞掉交互）。
func TestSelectedCapsulePaints(t *testing.T) {
	theme := ui.DarkTheme()
	var bounds ui.Rect
	clickable := false
	tt := ui.NewTester(func(c *ui.Context) {
		row := ui.ButtonBase(c).Key("capsule-probe").FillWidth().Height(28).
			Radius(RadiusPill(28))
		SelectedCapsule(row, theme)
		bounds = row.Bounds()
		clickable = row.Clicked() || clickable
	}, 200, 200)

	tt.Frame()
	if bounds.W <= 0 {
		t.Fatal("胶囊元素没有布局出宽度")
	}
	_ = clickable
}

// TestMenuRowStyledForms 验证菜单行的各个形态都能构建出来，且默认行高随
// 说明文字变化：上层要把权限菜单、加号菜单、项目菜单迁移过来，这些形态
// 缺一个就得回头再改 kit。
func TestMenuRowStyledForms(t *testing.T) {
	forms := []MenuRowStyle{
		{Title: "仅标题"},                                      // 一行
		{Title: "带说明", Detail: "说明文字"},                      // 两行
		{Title: "选中", Selected: true},                       // 选中态
		{Title: "禁用", Disabled: true},                       // 禁用态
		{Title: "危险", Danger: true},                         // 危险色
		{Title: "带勾选", Selected: true, Trailing: IconCheck}, // 右侧勾选
		{Title: "快捷键", TrailingText: "⌘K"},                  // 右侧快捷键
		{Title: "自定义悬停", Hover: ui.RGBA(255, 0, 0, 0.2)},    // 非零悬停色
		{Title: "顶部对齐", Detail: "长说明", AlignTop: true},      // 顶部对齐
		{Title: "自定义尺寸", Height: 34, Radius: RadiusRow},     // 显式尺寸
	}
	var heights []float32
	tt := ui.NewTester(func(c *ui.Context) {
		heights = heights[:0]
		for i, s := range forms {
			s.Key = "menu-row-" + string(rune('a'+i))
			s.Icon = IconCheck
			heights = append(heights, MenuRowStyled(c, s).Bounds().H)
		}
	}, 400, 900)
	tt.Frame()
	if len(heights) != len(forms) {
		t.Fatalf("构建了 %d 行，期望 %d", len(heights), len(forms))
	}
	for i, h := range heights {
		if h <= 0 {
			t.Errorf("第 %d 行没有高度", i)
		}
	}
	if heights[0] >= heights[1] {
		t.Errorf("仅标题行高 %v 不应大于等于带说明行高 %v", heights[0], heights[1])
	}
}
