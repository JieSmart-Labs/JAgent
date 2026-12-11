package kit

import "github.com/egoist/mygo/ui"

// 胶囊选项卡：与 SlidingSegmented 同一套分段语义，但当前项不是轨道里画出来
// 的指示块，而是一块浮在轨道上的磨砂胶囊。胶囊由 SlidingPane 绘制，切换时滑
// 向新的分段。

const (
	pillSegHeight  = float32(28) // 轨道高度
	pillSegPad     = float32(2)  // 轨道内边距，胶囊随之内缩
	pillSegGap     = float32(2)  // 分段间距
	pillSegTextPad = float32(6)  // 分段文字与胶囊边缘的间距
)

// PillSegmented 是落在磨砂面上的胶囊选项卡：轨道套一层很淡的乳白底把两项
// 包在一起，选中项再叠一块滑动的磨砂胶囊浮在这层底上。分段仍由
// SegmentedBase 提供，键盘与读屏语义不变。
func PillSegmented(c *ui.Context, key string, selected *int, labels ...string) ui.Element {
	t := c.Theme()
	parts := ui.SegmentedBase(c.Key(key), selected, len(labels))
	track := parts.Track
	if len(labels) == 0 {
		return track
	}
	// 轨道也取全圆：它的高度只比分段高两个内边距，圆角若按固定阶梯取，两端
	// 会和胶囊、分段的圆角对不上，收口处露出一圈多余的轨道角。
	track.Height(pillSegHeight).Padding(pillSegPad).Gap(pillSegGap).
		Radius(RadiusPill(pillSegHeight)).AlignItems(ui.Stretch)
	// 包裹底只是薄膜与细边，不是磨砂：轨道下已经是一层磨砂玻璃，再模糊一次
	// 会把胶囊与底的关系压平，未选中项也就看不出是在同一块控件里。
	track.Background(pillTrackFilm(t)).Border(1, pillTrackEdge(t))

	// 轨道宽度取自上一帧布局：首帧还没有，先请求下一帧，避免胶囊按零宽度
	// 算出一个贴在左端的小块。
	if box := track.LayoutBounds(); box.W > 0 && box.H > 0 {
		n := float32(len(labels))
		w := (box.W - 2*pillSegPad - pillSegGap*(n-1)) / n
		track = SlidingPane(c, track, key+"/pill", PaneHorizontal, PaneRect{
			X: pillSegPad + float32(*selected)*(w+pillSegGap),
			Y: pillSegPad,
			W: w,
			H: box.H - 2*pillSegPad,
		})
	} else {
		c.Invalidate()
	}

	// 分段必须在 track 的构建上下文里创建，才会成为它的子元素。
	track.Children(func() {
		segH := pillSegHeight - 2*pillSegPad
		for i, label := range labels {
			seg := parts.Segment(i)
			// 圆角与胶囊同一形状：未选中项悬停时浮出一颗浅灰胶囊，与选中项
			// 那颗磨砂胶囊是同一个轮廓，只是没有高光描边。
			seg.Grow(1).Height(segH).
				Padding(0, pillSegTextPad).
				Radius(RadiusPill(segH)).Center().Cursor(ui.CursorPointer)
			// 只有未选中的分段画悬停底：选中项那块位置属于胶囊，再画一层会
			// 把它盖住。
			if i != *selected {
				seg.Background(HoverFilmTint(seg, t, ui.Color{}))
			}
			color := t.TextMuted
			if i == *selected || seg.Hovered() {
				color = t.Text
			}
			label := label
			seg.Children(func() {
				ui.Text(c, label).FontSize(TextSmall).FontWeight(500).
					TextColor(color).SingleLine()
			})
		}
	})
	return track
}

// pillTrackFilm 是选项卡包裹底的颜色：比胶囊的乳白膜淡一档，让胶囊浮在它上
// 面而不是与它齐平。
func pillTrackFilm(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.05)
	}
	return ui.RGBA(255, 255, 255, 0.16)
}

// pillTrackEdge 是包裹底的细边，比胶囊的亮边淡得多，只用来收住边界。
func pillTrackEdge(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.06)
	}
	return ui.RGBA(255, 255, 255, 0.34)
}
