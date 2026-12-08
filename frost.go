package main

import (
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// 磨砂玻璃：背景在乳白薄膜和一圈细边下模糊，这是参考设计的材质，而不是
// 液态透镜那种弯曲边缘。薄膜由材质本身绘制，因此窗格不需要额外的子元素，
// 其内容仍是点击目标。

// frostFilm 是磨砂窗格覆在模糊背景上的乳白薄层。
func frostFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(24, 26, 42, 0.40)
	}
	return ui.RGBA(255, 255, 255, 0.22)
}

// frostEdge 是磨砂窗格周围的一圈细边。
func frostEdge(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.14)
	}
	return ui.RGBA(255, 255, 255, 0.72)
}

// dialogFilm 是对话框在窗格薄膜之外额外叠加的薄层：常驻屏幕的文字需要比
// 小窗格更浓一点，但又不能浓到让场景无法透过玻璃。
func dialogFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(22, 24, 38, 0.28)
	}
	return ui.RGBA(255, 255, 255, 0.30)
}

// frostDialog 把对话框卡片做成磨砂效果：窗格薄膜加对话框薄膜，让文字在
// 透过玻璃显示的场景上清晰可读。
func frostDialog(el ui.Element, t *ui.Theme, blur float32) ui.Element {
	return el.Material(frostMaterial{blur: blur, films: []ui.Color{frostFilm(t), dialogFilm(t)}}).
		Border(1, frostEdge(t))
}

// frostMaterial 用一次绘制完成磨砂玻璃：先把背景按 blur DIP 模糊，再在其上
// 叠加各层薄膜，全部限制在元素的圆角形状内。
type frostMaterial struct {
	blur  float32
	films []ui.Color
}

func (m frostMaterial) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	glass.Blur{Radius: m.blur}.PaintMaterial(p, box, radii)
	for _, film := range m.films {
		p.FillRadii(box, radii, film)
	}
}

// frostSurface 给 el 套上磨砂材质和细边。
func frostSurface(el ui.Element, t *ui.Theme, blur float32) ui.Element {
	return el.Material(frostMaterial{blur: blur, films: []ui.Color{frostFilm(t)}}).
		Border(1, frostEdge(t))
}

// frost 把 el 做成磨砂窗格，并在其中执行 build 绘制内容。
func frost(el ui.Element, t *ui.Theme, blur float32, build func()) {
	frostSurface(el, t, blur)
	el.Children(build)
}

// frostPanel 把弹出层面板做成磨砂效果，内容由调用方添加。
func frostPanel(panel ui.Element, t *ui.Theme, blur float32) {
	frostSurface(panel, t, blur)
}

// holeGlassMaterial 是整窗磨砂玻璃：在窗口的圆角矩形里挖掉各个圆角洞，
// 只对剩下的玻璃面画模糊与薄膜。洞内不绘制材质，露出背后已经画好的场景。
// 洞超过窗口或用零尺寸时被忽略，零值不绘制任何东西。
type holeGlassMaterial struct {
	blur   float32
	films  []ui.Color
	holes  []ui.Rect
	radius float32
}

func (m holeGlassMaterial) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	path := &ui.Path{}
	appendRoundRect(path, box, radii)
	for _, hole := range m.holes {
		if hole.W <= 0 || hole.H <= 0 {
			continue
		}
		r := min(m.radius, min(hole.W, hole.H)/2)
		appendRoundRect(path, hole, [4]float32{r, r, r, r})
	}
	path.FillRule(ui.EvenOdd)
	p.ClipPath(path, func() {
		glass.Blur{Radius: m.blur}.PaintMaterial(p, box, radii)
		for _, film := range m.films {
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
