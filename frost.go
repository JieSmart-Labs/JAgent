package main

import (
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// Frosted glass: the backdrop blurs under a milky film with a hairline
// rim, the reference's material rather than the liquid lens' bent edges.
// The film is painted by the material itself, so a pane takes no extra
// child and its content stays the hit target.

// frostFilm is the milky sheet a frosted pane carries over its blur.
func frostFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(24, 26, 42, 0.40)
	}
	return ui.RGBA(255, 255, 255, 0.22)
}

// frostEdge is the hairline around a frosted pane.
func frostEdge(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.14)
	}
	return ui.RGBA(255, 255, 255, 0.72)
}

// dialogFilm is the extra film a dialog carries over the pane film: text
// that stays on screen needs a little more milk than a small pane, but not
// so much that the scene stops showing through the glass.
func dialogFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(22, 24, 38, 0.28)
	}
	return ui.RGBA(255, 255, 255, 0.30)
}

// frostDialog frosts a dialog's card: the pane film plus the dialog film,
// for text that reads over the scene showing through it.
func frostDialog(el ui.Element, t *ui.Theme, blur float32) ui.Element {
	return el.Material(frostMaterial{blur: blur, films: []ui.Color{frostFilm(t), dialogFilm(t)}}).
		Border(1, frostEdge(t))
}

// frostMaterial is frosted glass in one pass: the backdrop blurred by blur
// DIPs, then the films over it, inside the element's rounded shape.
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

// frostSurface gives el the frosted material and its hairline.
func frostSurface(el ui.Element, t *ui.Theme, blur float32) ui.Element {
	return el.Material(frostMaterial{blur: blur, films: []ui.Color{frostFilm(t)}}).
		Border(1, frostEdge(t))
}

// frost makes el a frosted pane and draws build on it.
func frost(el ui.Element, t *ui.Theme, blur float32, build func()) {
	frostSurface(el, t, blur)
	el.Children(build)
}

// frostPanel frosts a popover's panel, whose content the caller adds.
func frostPanel(panel ui.Element, t *ui.Theme, blur float32) {
	frostSurface(panel, t, blur)
}
