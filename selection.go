package main

import "github.com/egoist/mygo/ui"

// selectionFilm is the milky film a chosen row carries over its blur.
func selectionFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(40, 44, 66, 0.45)
	}
	return ui.RGBA(255, 255, 255, 0.30)
}

// selectionTint is how much of the accent the chosen row takes.
func selectionTint(t *ui.Theme) float32 {
	if t.Dark {
		return 0.22
	}
	return 0.20
}

// selectedPane frosts a chosen row: the backdrop blurs under a milky film
// tinted with the accent, so the selection reads as a lit pane rather than
// a flat fill, both on the sidebar's glass and on a panel's surface.
func selectedPane(el ui.Element, t *ui.Theme) {
	el.Material(frostMaterial{blur: 16, films: []ui.Color{
		selectionFilm(t),
		t.Accent.Alpha(selectionTint(t)),
	}})
}
