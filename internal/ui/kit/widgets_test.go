package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestToneColor 验证语义色档位映射到主题的同名颜色，避免视图各包再写死
// 十六进制值。
func TestToneColor(t *testing.T) {
	t.Parallel()
	theme := ui.DarkTheme()
	cases := []struct {
		tone Tone
		want ui.Color
	}{
		{ToneDanger, theme.Danger},
		{ToneWarning, theme.Warning},
		{ToneSuccess, theme.Success},
		{ToneNeutral, theme.TextMuted},
	}
	for _, c := range cases {
		if got := ToneColor(theme, c.tone); got != c.want {
			t.Errorf("ToneColor(%d) = %+v，期望 %+v", c.tone, got, c.want)
		}
	}
}

// TestFrostTintedFilms 验证底色为磨砂多加一层膜，零透明度则不叠：静态标签
// 靠这一层表达“差异”这类状态，而 Material 之后调 Background 不会绘制。
func TestFrostTintedFilms(t *testing.T) {
	t.Parallel()
	theme := ui.DarkTheme()

	plain := FrostTinted(theme, 20, ui.Color{})
	if len(plain.films) == 0 {
		t.Fatal("磨砂至少要有一层乳白薄膜")
	}
	tinted := FrostTinted(theme, 20, ui.RGBA(255, 0, 0, 0.2))
	if len(tinted.films) != len(plain.films)+1 {
		t.Fatalf("带底色层数 = %d，期望 %d", len(tinted.films), len(plain.films)+1)
	}
}

// TestFrostInteractiveHoverStains 验证悬停真的会多画一层染色。
//
// 磨砂会把元素填充改成材质，调用方再调 Background 不会绘制，所以右栏标签、
// 新建按钮、状态胶囊的悬停反馈只能由 BuildMaterial 叠膜。这里在视图构建的
// 同一帧里把材质交给 ui.Element.Material 走一遍真实路径，读回它挑出的层数。
func TestFrostInteractiveHoverStains(t *testing.T) {
	theme := ui.DarkTheme()
	hover := ui.RGBA(255, 0, 0, 0.3)
	base := len(FrostTinted(theme, 20, ui.Color{}).films)

	var outside, inside int
	seen := 0
	tt := ui.NewTester(func(c *ui.Context) {
		box := ui.Box(c).Size(80, 80).Key("probe")
		// 与 FrostInteractive 相同：把带状态的材质交给 Material。
		box.Material(FrostStateMaterial{
			FrostMaterial: FrostTinted(theme, 20, ui.Color{}),
			hover:         hover,
		})
		// 绘制前的同一帧里问一次，此时 box 仍有效。
		m := FrostStateMaterial{
			FrostMaterial: FrostTinted(theme, 20, ui.Color{}),
			hover:         hover,
		}
		n := len(m.BuildMaterial(box).(FrostMaterial).films)
		seen++
		if seen == 1 {
			outside = n
		} else {
			inside = n
		}
	}, 200, 200)

	// 第一帧指针在元素外。
	tt.Move(190, 190)
	tt.Frame()
	// 第二帧指针落在元素上。
	tt.Move(40, 40)
	tt.Frame()

	if outside != base {
		t.Fatalf("指针在元素外时层数 = %d，期望 %d", outside, base)
	}
	if inside != base+1 {
		t.Fatalf("悬停层数 = %d，期望 %d（悬停染色没有生效）", inside, base+1)
	}
}
