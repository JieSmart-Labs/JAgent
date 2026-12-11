package composer

import (
	"strings"

	"jagent/internal/app"
	"jagent/internal/textutil"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// chipLeader 是会话引用胶囊左侧留给气泡图标的宽度：图标边长加上与标题的
// 间隙。胶囊用 PaddingStart 在文字前留出这块地方，图标随后画在这里。
const (
	chipIconSize = float32(12)
	chipLeader   = chipIconSize + 3
)

// chipIconRun 是一个要在编辑器内容上画气泡图标的位置，坐标相对编辑器元素
// 的左上角，已含滚动。
type chipIconRun struct {
	x, y float32
	// lineH 是这一行的高度，图标在行内垂直居中。
	lineH float32
}

// chipIconRuns 用编辑器自己报告的段落位置（Document.VisibleParagraphs）与
// 每段重排出的字宽，算出每个会话引用前缀的位置。
//
// 段落顶部由编辑器给，含滚动；段内偏移由同一字体、同一宽度的排版算出，
// 只覆盖段内没有软换行的情形——会话引用出现在一行之内的开头或中间，
// 一旦段落被软换行折成多行，这一段的图标就不画，宁可少画也不画错。
func chipIconRuns(a *app.App, width float32) []chipIconRun {
	if a.Doc == nil || width <= 0 {
		return nil
	}
	boxes := a.Doc.VisibleParagraphs()
	if len(boxes) == 0 {
		return nil
	}
	titles := chipTitleList(a)
	font := ui.Font{Size: kit.TextBody, LineHeight: 1.5}
	lines := strings.Split(a.Doc.Text().PlainText(), "\n")
	var runs []chipIconRun
	for _, box := range boxes {
		if box.Index < 0 || box.Index >= len(lines) {
			continue
		}
		line := lines[box.Index]
		tokens := textutil.Tokenize(line, titles)
		if len(tokens) == 0 {
			continue
		}
		layout := ui.ShapeRichText([]ui.Span{{Text: line}}, font, width)
		_, lineH := layout.Size()
		if lineH <= 0 {
			lineH = box.Height
		}
		// 被软换行折开的段落：行数不止一行就不画这里的图标，位置无法从
		// 单行排版推出。
		if lineH > 0 && box.Height > lineH*1.5 {
			continue
		}
		for _, tok := range tokens {
			if tok.Kind != textutil.TokenSession {
				continue
			}
			r := layout.CaretAt(ui.TextCaretPosition{Index: tok.Start})
			runs = append(runs, chipIconRun{x: r.X, y: box.Top, lineH: lineH})
		}
	}
	return runs
}

// drawChipIcons 在编辑器内容之上画会话引用的气泡图标，画在胶囊左侧由
// PaddingStart 留出的位置。颜色随胶囊文字色，深浅两套由主题给。
func drawChipIcons(runs []chipIconRun, color ui.Color) func(p *ui.Painter, r ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		if len(runs) == 0 {
			return
		}
		icon := kit.IconImage(kit.IconMessageSquareDot, color)
		for _, run := range runs {
			size := min(chipIconSize, max(run.lineH*0.68, 8))
			// left 1 是 PaddingStart 里图标前的小间隙。
			x := r.X + run.x + 1
			y := r.Y + run.y + (run.lineH-size)/2
			p.Image(icon, ui.Rect{X: x, Y: y, W: size, H: size}, ui.Contain)
		}
	}
}
