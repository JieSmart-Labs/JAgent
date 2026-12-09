package rail

import (
	"testing"

	"jagent/internal/app"
)

// stubMeasure 按字符数给宽度：一个字符 8 点，够区分长短标题。
func stubMeasure(label string) float32 {
	return float32(len([]rune(label))) * 8
}

func sum(widths []float32) float32 {
	var total float32
	for _, w := range widths {
		total += w
	}
	return total
}

// TestTabWidthsFollowsLabels 验证短标题的标签就是窄的，长文件名更宽，而不是
// 不管标题多短都撑到上限。
func TestTabWidthsFollowsLabels(t *testing.T) {
	widths := tabWidths([]string{"终端", "main.go", "conversation_detail.go"}, stubMeasure, 400)
	if len(widths) != 3 {
		t.Fatalf("got %d widths, want 3", len(widths))
	}
	if !(widths[0] < widths[1] && widths[1] < widths[2]) {
		t.Fatalf("widths should grow with label length, got %v", widths)
	}
	if widths[0] >= railTabMaxWidth {
		t.Fatalf("short label should stay well under the cap, got %v", widths[0])
	}
	if widths[2] > railTabMaxWidth {
		t.Fatalf("long label should clamp at the cap, got %v", widths[2])
	}
}

// TestTabWidthsFitByContent 验证标签区够宽时只按内容占位，不把整条栏撑满。
func TestTabWidthsFitByContent(t *testing.T) {
	widths := tabWidths([]string{"终端", "新标签页"}, stubMeasure, 600)
	if total := sum(widths); total >= 600 {
		t.Fatalf("content-sized tabs should leave room free, total %v of 600", total)
	}
}

// TestTabWidthsShrinkToFit 验证可用宽度不足时一起收窄，且不窄于下限。
func TestTabWidthsShrinkToFit(t *testing.T) {
	labels := []string{"conversation_detail.go", "another_long_file_name.go", "main.go"}
	// 三个标签的下限之和是 railTabMinWidth×3；给得刚好比它宽一点，收缩后
	// 仍应放得下。
	const available = 3*railTabMinWidth + 6
	widths := tabWidths(labels, stubMeasure, available)
	for i, w := range widths {
		if w < railTabMinWidth {
			t.Fatalf("tab %d width %v below the floor %v", i, w, railTabMinWidth)
		}
	}
	if total := sum(widths); total > available+0.01 {
		t.Fatalf("tabs should fit %v, total %v", available, total)
	}
}

// TestTabMinWidthFitsCloseButton 验证下限容得下图标、关闭钮、内边距与间距：
// 比 railTabChrome 窄就会把关闭钮挤出胶囊。
func TestTabMinWidthFitsCloseButton(t *testing.T) {
	if railTabMinWidth < railTabChrome {
		t.Fatalf("min width %v is narrower than the chrome %v; the close button would be squeezed out",
			railTabMinWidth, railTabChrome)
	}
}

// TestTabWidthLeavesTextSlack 验证单个标签分给文字的宽度比实测值略宽：
// 恰好相等时亚像素误差就会触发省略号，哪怕整条栏都空着。
func TestTabWidthLeavesTextSlack(t *testing.T) {
	labels := []string{"终端"}
	widths := tabWidths(labels, stubMeasure, 400)
	if got, want := widths[0]-railTabChrome, stubMeasure(labels[0]); got <= want {
		t.Fatalf("text room %v, measured %v: no slack, the label would ellipsize", got, want)
	}
}

// TestTabWidthsExtremeNarrow 验证宽度小到连下限都放不下时不panic，全部停在下限，
// 交给外层裁剪。
func TestTabWidthsExtremeNarrow(t *testing.T) {
	widths := tabWidths([]string{"a", "b", "c", "d"}, stubMeasure, 10)
	if len(widths) != 4 {
		t.Fatalf("got %d widths, want 4", len(widths))
	}
	for i, w := range widths {
		if w != railTabMinWidth {
			t.Fatalf("tab %d width %v, want floor %v", i, w, railTabMinWidth)
		}
	}
}

// TestTabWidthsEmpty 验证没有标签时返回空切片而不是 panic。
func TestTabWidthsEmpty(t *testing.T) {
	if got := tabWidths(nil, stubMeasure, 300); len(got) != 0 {
		t.Fatalf("got %v, want empty", got)
	}
}

// TestRailBarRoomExcludesColumnPadding 验证可用宽度扣掉了外层内边距与 ＋，
// 这是 ＋ 被挤出右边界的那个修正。
func TestRailBarRoomExcludesColumnPadding(t *testing.T) {
	room := railBarRoom(500, 2)
	want := float32(500) - railColumnPadding - railPlusSize - tabGap - float32(app.RailTabRightInset)
	if diff := room - want; diff > 0.01 || diff < -0.01 {
		t.Fatalf("room = %v, want %v", room, want)
	}
	if railBarRoom(20, 3) != 0 {
		t.Fatalf("narrow bar should clamp to 0")
	}
}
