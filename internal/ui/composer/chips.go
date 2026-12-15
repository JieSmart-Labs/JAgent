package composer

import (
	"hash/fnv"
	"strings"

	"jagent/internal/app"
	"jagent/internal/textutil"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// chipSpans 是编辑器 EditorOptions.Spans 的实现：把一帧里某个段落已经按
// 属性切好的 spans 再按引用切一次，让 @文件、$技能、#会话、/命令显示成
// 胶囊。文本本身不变，因此撤销、输入法组合与复制粘贴都不受影响。
//
// 主题在构建视图时捕获：这个钩子也会在帧外被调用（辅助功能的几何查询），
// 那时 c.Theme() 为 nil，现取会让绘制崩掉。
func chipSpans(t *ui.Theme, titles []string) func(int, richtext.ParagraphStyle, []ui.Span) []ui.Span {
	return func(_ int, _ richtext.ParagraphStyle, spans []ui.Span) []ui.Span {
		if len(spans) == 0 {
			return spans
		}
		// 只有纯正文段落需要重切；带链接、代码、附件或已有标记的段落原样
		// 返回，免得把别人的样式覆盖掉。
		if !plainParagraph(spans) {
			return spans
		}
		var text strings.Builder
		for _, s := range spans {
			text.WriteString(s.Text)
		}
		out := kit.MentionSpans(t, text.String(), titles)
		if len(out) == 1 && len(spans) == 1 {
			return spans
		}
		return out
	}
}

// plainParagraph 报告段落是否只是普通正文：没有链接、代码、附件与标记。
// ui.Span 不暴露链接与代码字段，带这两样的段落会由编辑器自己加上下划线与
// 代码底色，这里据这些可见特征判断，命中就整段跳过，不去动它的样式。
//
// 代价是：一段里只要用户手动加粗、斜体或设过字号，这一段就整体不画胶囊，
// 引用退回 TagStyle 的纯文字上色。宁可少画一次胶囊，也不把用户自己的格式
// 覆盖掉——胶囊是装饰，格式是用户的选择。
func plainParagraph(spans []ui.Span) bool {
	for _, s := range spans {
		if s.Underline || s.Strikethrough || s.Italic || s.Weight != 0 || s.Size != 0 ||
			s.ObjectWidth > 0 || s.Background.A > 0 || s.DottedUnderline || s.WavyUnderline {
			return false
		}
	}
	return true
}

// sessionTitlesVersion 把会话标题列表压成一个整数，作为 EditorOptions
// 的 SpansVersion：标题变了，段落要重新排版，胶囊边界才跟得上。
func sessionTitlesVersion(titles []string) int {
	h := fnv.New32a()
	for _, title := range titles {
		h.Write([]byte(title))
		h.Write([]byte{0})
	}
	return int(h.Sum32())
}

// chipTitleList 复制一份会话标题，供一帧内的绘制使用。
func chipTitleList(a *app.App) []string {
	titles := a.SessionTitles()
	if titles == nil {
		return nil
	}
	return append([]string(nil), titles...)
}

// tagStyle 给带标记的文本段补上颜色。补全插入的引用已经带了 Tag，主路径
// 由 chipSpans 画成胶囊；这里保证无论段落是否走了胶囊那条路，颜色都对得上。
func tagStyle(t *ui.Theme, tag string, s *ui.Span) {
	switch tag {
	case "Skill":
		s.Color = kit.MentionColor(t, textutil.TokenSkill)
	case "Agent", app.PluginTag:
		s.Color = kit.MentionColor(t, textutil.TokenAgent)
	case "file":
		s.Color = kit.MentionColor(t, textutil.TokenFile)
	case app.SessionTag:
		s.Color = kit.MentionColor(t, textutil.TokenSession)
	}
}
