package main

import "github.com/egoist/mygo/ui"

// selectionFilm 是选中行覆在模糊背景上的乳白薄膜。
func selectionFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(40, 44, 66, 0.45)
	}
	return ui.RGBA(255, 255, 255, 0.30)
}

// selectionTint 返回选中行叠加强调色的比例。
func selectionTint(t *ui.Theme) float32 {
	if t.Dark {
		return 0.22
	}
	return 0.20
}

// selectedPane 把选中行做成磨砂效果：背景在乳白薄膜下模糊，薄膜再染上强调
// 色，让选中项读起来像一块发亮的窗格而不是平涂色块，在侧栏玻璃和面板表面上
// 都成立。
func selectedPane(el ui.Element, t *ui.Theme) {
	el.Material(frostMaterial{blur: 16, films: []ui.Color{
		selectionFilm(t),
		t.Accent.Alpha(selectionTint(t)),
	}})
}
