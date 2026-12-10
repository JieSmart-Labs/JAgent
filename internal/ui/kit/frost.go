package kit

import (
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// 磨砂玻璃：背景在乳白薄膜和一圈细边下模糊，这是参考设计的材质，而不是
// 液态透镜那种弯曲边缘。薄膜由材质本身绘制，因此窗格不需要额外的子元素，
// 其内容仍是点击目标。

// FrostFilm 是磨砂窗格覆在模糊背景上的乳白薄层。
func FrostFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(24, 26, 42, 0.40)
	}
	return ui.RGBA(255, 255, 255, 0.22)
}

// FrostEdge 是磨砂窗格周围的一圈细边。
func FrostEdge(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.14)
	}
	return ui.RGBA(255, 255, 255, 0.72)
}

// DialogFilm 是对话框在窗格薄膜之外额外叠加的薄层：常驻屏幕的文字需要比
// 小窗格更浓一点，但又不能浓到让场景无法透过玻璃。
func DialogFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(22, 24, 38, 0.28)
	}
	return ui.RGBA(255, 255, 255, 0.30)
}

// FrostDialog 把对话框卡片做成磨砂效果：窗格薄膜加对话框薄膜，让文字在
// 透过玻璃显示的场景上清晰可读。投影与弹出层同一档，调用方不必再设。
func FrostDialog(el ui.Element, t *ui.Theme, blur float32) ui.Element {
	el = FloatShadow(el, t)
	return el.Material(FrostMaterial{blur: blur, films: []ui.Color{FrostFilm(t), DialogFilm(t)}}).
		Border(1, FrostEdge(t))
}

// FrostMaterial 用一次绘制完成磨砂玻璃：先把背景按 blur DIP 模糊，再在其上
// 叠加各层薄膜，全部限制在元素的圆角形状内。
//
// 它不读元素状态，因此挂上之后仍可继续调用 Key。需要随悬停、按压变色的磨砂
// 用 FrostStateMaterial。
type FrostMaterial struct {
	blur  float32
	films []ui.Color
}

// PaintMaterial 按模糊半径与薄膜顺序绘制磨砂材质。
func (m FrostMaterial) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	glass.Blur{Radius: m.blur}.PaintMaterial(p, box, radii)
	for _, film := range m.films {
		p.FillRadii(box, radii, film)
	}
}

// FrostStateMaterial 是会随元素状态叠色的磨砂。它在 BuildMaterial 里读
// Hovered 与 Pressed，而 ui.Element.Material 会立刻调用 BuildMaterial，因此
// 用它的元素必须先把 Key 设好：状态一旦读过再设 Key 会 panic。
type FrostStateMaterial struct {
	FrostMaterial
	hover ui.Color
	press ui.Color
}

// BuildMaterial 按元素此刻的按压与悬停状态补上染色薄膜。磨砂会把元素填充
// 改成材质，此后 Background 不再绘制（Element.Background 只在渐变填充时
// 重置回纯色），所以状态色只能走这里。
func (m FrostStateMaterial) BuildMaterial(e ui.Element) ui.Material {
	switch {
	case e.Pressed() && m.press.A > 0:
		m.films = append(append([]ui.Color(nil), m.films...), m.press)
	case e.Hovered() && m.hover.A > 0:
		m.films = append(append([]ui.Color(nil), m.films...), m.hover)
	}
	return m.FrostMaterial
}

// FrostSurface 给 el 套上磨砂材质和细边。
func FrostSurface(el ui.Element, t *ui.Theme, blur float32) ui.Element {
	return el.Material(FrostMaterial{blur: blur, films: []ui.Color{FrostFilm(t)}}).
		Border(1, FrostEdge(t))
}

// FrostTinted 是带固定底色的磨砂材质，供非交互的静态标签使用：底色与磨砂
// 一次画完，避免调用方在 Material 之后再调 Background（那不会绘制）。
func FrostTinted(t *ui.Theme, blur float32, tint ui.Color) FrostMaterial {
	films := []ui.Color{FrostFilm(t)}
	if tint.A > 0 {
		films = append(films, tint)
	}
	return FrostMaterial{blur: blur, films: films}
}

// FrostInteractive 给 el 套上会随状态变色的磨砂：常态叠 base（选中或打开
// 时的强调色底，可为零值），悬停叠 hover，按下叠 press。用于落在玻璃洞里
// 的控件——洞里没有玻璃打底，它们必须自带磨砂才看得出质感，而染色又不能
// 走 Background。
//
// 调用前必须已经设置 Key：状态色在 Material 时读取。
func FrostInteractive(el ui.Element, t *ui.Theme, blur float32, base, hover, press ui.Color) ui.Element {
	films := []ui.Color{FrostFilm(t)}
	if base.A > 0 {
		films = append(films, base)
	}
	return el.Material(FrostStateMaterial{
		FrostMaterial: FrostMaterial{blur: blur, films: films},
		hover:         hover,
		press:         press,
	}).Border(1, FrostEdge(t))
}

// Frost 把 el 做成磨砂窗格，并在其中执行 build 绘制内容。
func Frost(el ui.Element, t *ui.Theme, blur float32, build func()) {
	FrostSurface(el, t, blur)
	el.Children(build)
}

// FrostPanel 把弹出层面板做成磨砂效果，内容由调用方添加。投影在这里设，
// 因此所有弹出菜单与说明卡共用同一档。
func FrostPanel(panel ui.Element, t *ui.Theme, blur float32) {
	FrostSurface(FloatShadow(panel, t), t, blur)
}

// HoleGlassMaterial 是整窗磨砂玻璃：在窗口的圆角矩形里挖掉各个圆角洞，
// 只对剩下的玻璃面画模糊与薄膜。洞内不绘制材质，露出背后已经画好的场景。
// 洞超过窗口或用零尺寸时被忽略，零值不绘制任何东西。
type HoleGlassMaterial struct {
	Blur   float32
	Films  []ui.Color
	Holes  []ui.Rect
	Radius float32
}

// PaintMaterial 绘制带圆角洞的玻璃：整体模糊后在各洞位置挖空。
func (m HoleGlassMaterial) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	path := &ui.Path{}
	appendRoundRect(path, box, radii)
	for _, hole := range m.Holes {
		if hole.W <= 0 || hole.H <= 0 {
			continue
		}
		r := min(m.Radius, min(hole.W, hole.H)/2)
		appendRoundRect(path, hole, [4]float32{r, r, r, r})
	}
	path.FillRule(ui.EvenOdd)
	p.ClipPath(path, func() {
		glass.Blur{Radius: m.Blur}.PaintMaterial(p, box, radii)
		for _, film := range m.Films {
			p.FillRadii(box, radii, film)
		}
	})
}

// appendRoundRect 把圆角矩形按顺时针追加到路径；四个半径按左上、右上、
// 右下、左下排列。
func appendRoundRect(path *ui.Path, r ui.Rect, radii [4]float32) {
	tl, tr, br, bl := radii[0], radii[1], radii[2], radii[3]
	x, y, w, h := r.X, r.Y, r.W, r.H
	path.MoveTo(x+tl, y)
	path.LineTo(x+w-tr, y)
	if tr > 0 {
		path.QuadTo(x+w, y, x+w, y+tr)
	}
	path.LineTo(x+w, y+h-br)
	if br > 0 {
		path.QuadTo(x+w, y+h, x+w-br, y+h)
	}
	path.LineTo(x+bl, y+h)
	if bl > 0 {
		path.QuadTo(x, y+h, x, y+h-bl)
	}
	path.LineTo(x, y+tl)
	if tl > 0 {
		path.QuadTo(x, y, x+tl, y)
	}
	path.Close()
}
