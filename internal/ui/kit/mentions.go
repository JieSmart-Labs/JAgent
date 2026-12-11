package kit

import (
	"jagent/internal/textutil"

	"github.com/egoist/mygo/ui"
)

// 引用胶囊的尺寸。胶囊只改绘制，不动文本：复制出来仍是 @a.go 与 #标题，
// 粘回输入框或别的编辑器都能还原成同样的引用。
const (
	MentionRadius   = float32(6)
	MentionPaddingX = float32(5)
	MentionPaddingY = float32(1)
	// MentionIconRoom 是会话引用胶囊左侧给气泡图标留的宽度；调用方在那儿
	// 画图标，读起来就是「气泡 + 标题」而不是「#标题」。
	MentionIconRoom = float32(15)
	// MentionIconSize 是那个图标的边长，也是消息气泡里内联对象的边长。
	MentionIconSize = float32(12)
)

// MentionColor 返回引用类型对应的文字色。深色外观取更浅的一档，让胶囊从
// 夜色玻璃上跳出来；命令用中性次要色，技能、文件各占一个冷色，子代理与
// 会话用品牌玫瑰色。
//
// t 可以是 nil：编辑器的样式钩子会在帧外被调用（辅助功能的几何查询），那
// 时没有主题。此时返回零值颜色，让调用方或编辑器用自身的文字色。
func MentionColor(t *ui.Theme, kind textutil.TokenKind) ui.Color {
	if t == nil {
		return ui.Color{}
	}
	switch kind {
	case textutil.TokenFile:
		if t.Dark {
			return ui.Hex("#5eead4")
		}
		return ui.Hex("#0d9488")
	case textutil.TokenSkill:
		if t.Dark {
			return ui.Hex("#7dd3fc")
		}
		return ui.Hex("#0284c7")
	case textutil.TokenSession, textutil.TokenAgent:
		return BrandAccent(t)
	}
	return t.TextMuted
}

// MentionBackground 返回胶囊底色：文字色压到很淡的一层，保持毛玻璃面干净。
func MentionBackground(color ui.Color, dark bool) ui.Color {
	if dark {
		return color.Alpha(0.18)
	}
	return color.Alpha(0.12)
}

// MentionSpans 把一段纯文本按引用切成 spans：命中的 @文件、$技能、#会话、
// /命令带圆角底色，其余是普通正文色。titles 是已知会话标题，用于把 # 后带
// 空格的标题整段认出。没有命中时返回与原文相同的一段。
//
// t 可以是 nil：编辑器的 span 钩子会在帧外被调用（例如辅助功能的几何查询），
// 那时上下文没有主题。此时返回一段不设色的纯文本，让编辑器用自身的文字色。
func MentionSpans(t *ui.Theme, text string, titles []string) []ui.Span {
	tokens := textutil.Tokenize(text, titles)
	if len(tokens) == 0 || t == nil {
		spans := []ui.Span{{Text: text}}
		if t != nil {
			spans[0].Color = t.Text
		}
		return spans
	}
	runes := []rune(text)
	spans := make([]ui.Span, 0, len(tokens)*2+1)
	at := 0
	for _, tok := range tokens {
		if tok.Start > at {
			spans = append(spans, ui.Span{Text: string(runes[at:tok.Start]), Color: t.Text})
		}
		color := MentionColor(t, tok.Kind)
		span := ui.Span{
			Text:       tok.Text,
			Color:      color,
			Weight:     500,
			Background: MentionBackground(color, t.Dark),
			Radius:     MentionRadius,
			PaddingX:   MentionPaddingX,
			PaddingY:   MentionPaddingY,
		}
		if tok.Kind == textutil.TokenSession {
			// 会话引用显示成「气泡 + 标题」：前缀字符换成同样多的一个空格，
			// rune 数不变，光标与选区映射不受影响；左侧留出图标位，图标由
			// 视图画在这块留白上。文本本身仍是 `#标题`，复制粘贴照旧。
			span.Text = " " + string([]rune(tok.Text)[1:])
			span.PaddingStart = MentionIconRoom
			// 那格空格的框给内联对象用：消息气泡靠 DrawObjects 把图标画上去。
			span.ObjectWidth = MentionIconSize
			span.ObjectHeight = MentionIconSize
		}
		spans = append(spans, span)
		at = tok.End
	}
	if at < len(runes) {
		spans = append(spans, ui.Span{Text: string(runes[at:]), Color: t.Text})
	}
	return spans
}

// HasMention 报告文本里是否有任何引用。调用方据此决定走富文本还是普通文本，
// 让没有引用的消息保持原来的渲染路径。
func HasMention(text string, titles []string) bool {
	return len(textutil.Tokenize(text, titles)) > 0
}
