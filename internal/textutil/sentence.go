package textutil

import (
	"strings"
	"unicode"
)

// minSentenceRunes 是单独成句的最小长度：比它短的片段（列表符号、单个
// 数字、孤立的标点）并入相邻句子，不单独朗读。
const minSentenceRunes = 2

// SplitSentences 把一段模型输出切成可以逐句朗读的片段。
//
// 它服务语音播报：流式正文到达后，每凑够一句就交给合成器，因此它只切出
// 「肯定完整」的句子，剩下的尾巴原样留在最后一项里，等后续文本补全。
// 切分规则：
//
//   - 中日韩句读（。！？；…）与换行是切点，中文里标点后面不空格也切；
//   - 拉丁句末标点（. ! ?）后面必须跟空白或到达末尾才切，避免把 1.5、
//     e.g.、文件名切断；
//   - 句末紧跟的收尾引号、右括号、右书名号算进这一句；
//   - 代码围栏（``` 与 ~~~）之内不切，整段原样保留；
//   - 短于 minSentenceRunes 的片段并入相邻句子，不单独占一句。
//
// 返回切好的片段，已去掉首尾空白；空输入返回 nil。最后一项可能是没有
// 结束标点的未完成尾巴，调用方据此判断是否还要继续喂文本。
func SplitSentences(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	runes := []rune(text)
	var out []string
	var cur []rune
	inFence := false
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if isFenceLine(runes, i) {
			// 围栏整行原样写进当前片段，不切：代码块让合成器读成符号串
			// 没有意义，但也不能吞掉，留着由调用方决定跳过。
			line, next := fenceLine(runes, i)
			cur = append(cur, line...)
			i = next - 1
			inFence = !inFence
			continue
		}
		if inFence {
			cur = append(cur, r)
			continue
		}
		cur = append(cur, r)
		if !isSentenceEnd(r) {
			continue
		}
		// 句末标点：吸收紧跟的收尾引号、右括号与右书名号。
		for i+1 < len(runes) && isClosingRune(runes[i+1]) {
			i++
			cur = append(cur, runes[i])
		}
		// 拉丁标点后必须跟空白或结束，否则是小数、缩写或文件名的一部分；
		// 中日韩标点没有这个约束。
		if isLatinEnd(r) && i+1 < len(runes) && !unicode.IsSpace(runes[i+1]) {
			continue
		}
		// e.g. 这类「单字母 + 点」是缩写，点后即使有空白也不切。
		if r == '.' && isSingleLetterWordEnd(runes, i) {
			continue
		}
		if s := strings.TrimSpace(string(cur)); s != "" {
			out = append(out, s)
		}
		cur = cur[:0]
		// 切点后连续的空白不再进入下一句。
		for i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
			i++
		}
	}
	if s := strings.TrimSpace(string(cur)); s != "" {
		out = append(out, s)
	}
	return mergeShortSentences(out)
}

// isSentenceEnd 报告一个 rune 是否句末标点。中文分号也切，因为朗读到
// 分号本来就要换气；逗号与顿号不切，那样会把一句话切成碎片。
func isSentenceEnd(r rune) bool {
	switch r {
	case '。', '！', '？', '；', '…', '!', '?', '.', '\n':
		return true
	}
	return false
}

// isLatinEnd 报告句末标点是否属于「后面要空格才算结束」的一类。
func isLatinEnd(r rune) bool { return r == '.' || r == '!' || r == '?' }

// isSingleLetterWordEnd 报告 i 处的点是否收尾一个点分缩写（e.g. 的 g、
// U.S. 的 S）。这类点后面即使有空白也不切断。只认「单字母段 + 前面
// 还有个点」，所以句末的单个字母词（如 "…than I."）仍按句号处理。
func isSingleLetterWordEnd(runes []rune, i int) bool {
	if i < 2 {
		return false
	}
	prev := runes[i-1]
	if !unicode.IsLetter(prev) || prev >= 0x80 {
		return false
	}
	// 词段到上一个点或空白为止；只有一个字母、且它前面是点，才算缩写。
	if i-2 < 0 {
		return false
	}
	before := runes[i-2]
	if before != '.' {
		return false
	}
	return true
}

// isClosingRune 报告一个 rune 是否是句末紧邻的收尾符号，应当归入前一句。
func isClosingRune(r rune) bool {
	switch r {
	case '"', '\'', '”', '’', '」', '』', '）', ')', '】', '》', ']':
		return true
	}
	return false
}

// isFenceLine 报告位置 i 是否处在代码围栏的行首，即整行以 ``` 或 ~~~ 开头。
func isFenceLine(runes []rune, i int) bool {
	if i > 0 && runes[i-1] != '\n' {
		return false
	}
	if i+2 >= len(runes) {
		return false
	}
	marker := runes[i]
	if marker != '`' && marker != '~' {
		return false
	}
	return runes[i+1] == marker && runes[i+2] == marker
}

// fenceLine 返回从 i 开始的整行（含换行）与下一行的下标。
func fenceLine(runes []rune, i int) ([]rune, int) {
	var line []rune
	for ; i < len(runes); i++ {
		line = append(line, runes[i])
		if runes[i] == '\n' {
			return line, i + 1
		}
	}
	return line, i
}

// mergeShortSentences 把过短的片段并入相邻句子：中间的并入前一句，句首
// 的并入后一句。只有一项时原样返回。
func mergeShortSentences(in []string) []string {
	if len(in) < 2 {
		return in
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if len([]rune(s)) < minSentenceRunes && len(out) > 0 {
			out[len(out)-1] = joinSpeech(out[len(out)-1], s)
			continue
		}
		out = append(out, s)
	}
	if len(out) > 1 && len([]rune(out[0])) < minSentenceRunes {
		out[1] = joinSpeech(out[0], out[1])
		out = out[1:]
	}
	return out
}

// joinSpeech 拼接两个片段。两侧都是 ASCII 时补一个空格，中日韩文本之间
// 直接相连，免得合成器在中间凭空读出一个停顿。
func joinSpeech(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	if isASCIIEnd(a) && isASCIIStart(b) {
		return a + " " + b
	}
	return a + b
}

// isASCIIEnd 报告字符串是否以 ASCII 字符结尾。
func isASCIIEnd(s string) bool {
	if s == "" {
		return false
	}
	r := []rune(s)
	return r[len(r)-1] < 0x80
}

// isASCIIStart 报告字符串是否以 ASCII 字符开头。
func isASCIIStart(s string) bool {
	if s == "" {
		return false
	}
	return []rune(s)[0] < 0x80
}

// streamingLongClauseRunes 是无句末标点长口语在逗号/顿号处折中切分的阈值。
// 采用“首次达到该长度并遇到停顿标点即切”的贪心策略，保证流式前缀单调稳定，
// 已切出的句子不会随后续 token 到达而发生边界偏移。
const streamingLongClauseRunes = 40

// SplitStreaming 把流式累积的模型全文切分为「已确定完整的句子」与「尚未收尾的尾巴」。
//
// 它服务语音通话的流式朗读：与 SplitSentences 不同，它绝不把尚未到达句末边界的
// 尾巴提前放进 complete，避免流式首个增量到达就被整句消费、后续字符被吞掉的问题。
//
// 切分规则：
//   - 代码围栏（``` 或 ~~~）内不切，未闭合围栏整体留在 pending 直到闭合或流结束；
//   - 中日韩句读（。！？；…）与换行立即成句；
//   - 拉丁句末标点（. ! ?）必须后跟空白才成句（末尾无空白时暂留 pending，防止把
//     流式中的 1.5、e.g. 或文件名提前切断）；
//   - 当前片段不含句末标点但有效长度已达 streamingLongClauseRunes 时，在遇到的第一个
//     逗号或顿号处折中切分，压低本地 TTS 首句等待延迟。
//
// 流式结束后调用方应将残留 pending 单独作为最后一句清洗朗读。
func SplitStreaming(full string) (complete []string, pending string) {
	trimmed := strings.TrimLeftFunc(full, unicode.IsSpace)
	if trimmed == "" {
		return nil, ""
	}
	runes := []rune(trimmed)
	var out []string
	var cur []rune
	inFence := false

	flushCur := func() {
		if s := strings.TrimSpace(string(cur)); s != "" {
			out = append(out, s)
		}
		cur = cur[:0]
	}

	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if isFenceLine(runes, i) {
			line, next := fenceLine(runes, i)
			cur = append(cur, line...)
			i = next - 1
			wasInFence := inFence
			inFence = !inFence
			// 代码围栏刚闭合且本行带换行时，把整段代码块作为独立边界切出，
			// 交由 CleanForSpeech 折叠为一句简短提示。
			if wasInFence && !inFence && next <= len(runes) && len(line) > 0 && line[len(line)-1] == '\n' {
				flushCur()
			}
			continue
		}
		if inFence {
			cur = append(cur, r)
			continue
		}
		cur = append(cur, r)

		// 长口语无句末标点时，在首次达阈值后的逗号/顿号处折中切分。
		if len(cur) >= streamingLongClauseRunes && isClausePause(runes, i) {
			flushCur()
			for i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
				i++
			}
			continue
		}

		if !isSentenceEnd(r) {
			continue
		}
		// 流式场景下，拉丁标点必须后面已有空白才能确认不是小数/缩写/文件名的前缀。
		if isLatinEnd(r) {
			j := i
			for j+1 < len(runes) && isClosingRune(runes[j+1]) {
				j++
			}
			if j+1 >= len(runes) || !unicode.IsSpace(runes[j+1]) {
				continue
			}
			if r == '.' && isSingleLetterWordEnd(runes, i) {
				continue
			}
			for i < j {
				i++
				cur = append(cur, runes[i])
			}
			flushCur()
			for i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
				i++
			}
			continue
		}
		// 中日韩句读与换行：吸收紧邻的收尾引号与右括号后立即成句。
		for i+1 < len(runes) && isClosingRune(runes[i+1]) {
			i++
			cur = append(cur, runes[i])
		}
		flushCur()
		for i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
			i++
		}
	}

	pending = strings.TrimSpace(string(cur))
	if len(out) == 0 {
		return nil, pending
	}
	return mergeShortSentences(out), pending
}

// isClausePause 报告位置 i 是否适合作为长口语折中切分的停顿标点。
func isClausePause(runes []rune, i int) bool {
	switch runes[i] {
	case '，', '、', '：':
		return true
	case ',', ':':
		return i+1 < len(runes) && unicode.IsSpace(runes[i+1])
	}
	return false
}

// speechCodePlaceholder 是代码围栏折叠后的口语提示。
const speechCodePlaceholder = "代码已显示在对话中。"

// CleanForSpeech 清洗一段待朗读的模型正文，去掉不适合直接念出的代码与 Markdown
// 装饰符号，保留自然口语内容。清洗后无可读内容时返回空串。
//
// 处理规则：
//   - 闭合与未闭合的代码围栏（``` / ~~~）均折叠为一句口语提示，连续多块只提示一次；
//   - 跳过 Markdown 表格分隔行（|---|---|）；
//   - 剥离标题井号、列表前缀、引用符、加粗/斜体星号与下划线、行内反引号；
//   - Markdown 链接 [标题](url) 仅保留标题；裸 http(s) URL 替换为「链接」；
//   - 含两段以上斜杠且长度超过 24 的路径缩成末段文件名。
func CleanForSpeech(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	var out []string
	inFence := false
	codeMentioned := false

	for _, raw := range lines {
		trim := strings.TrimSpace(raw)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			if !inFence {
				inFence = true
				if !codeMentioned {
					out = append(out, speechCodePlaceholder)
					codeMentioned = true
				}
			} else {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}
		if trim == "" || isMarkdownTableSep(trim) {
			continue
		}
		cleaned := cleanInlineMarkdown(trim)
		cleaned = strings.TrimSpace(cleaned)
		if cleaned != "" {
			out = append(out, cleaned)
		}
	}

	joined := strings.Join(out, " ")
	joined = collapseSpaces(joined)
	// 纯符号（无任何字母、数字或汉字）不送去朗读。
	if !hasSpeakableRune(joined) {
		return ""
	}
	return joined
}

// isMarkdownTableSep 报告一行是否是 Markdown 表格分隔线（如 |---|---|）。
func isMarkdownTableSep(line string) bool {
	if !strings.Contains(line, "-") {
		return false
	}
	for _, r := range line {
		switch r {
		case '|', '-', ':', ' ', '\t':
		default:
			return false
		}
	}
	return true
}

// cleanInlineMarkdown 清理单行内的 Markdown 装饰、链接、裸 URL 与超长路径。
func cleanInlineMarkdown(line string) string {
	// 去标题井号与引用前缀。
	line = strings.TrimLeft(line, "#> \t")
	// 去无序列表前缀（- / * / + 后跟空格）。
	if len(line) >= 2 && (line[0] == '-' || line[0] == '*' || line[0] == '+') && line[1] == ' ' {
		line = strings.TrimSpace(line[2:])
	}
	// 替换 Markdown 图片 ![alt](url) 与链接 [title](url) 为可读标题。
	line = stripMarkdownLinks(line)
	// 去掉表格竖线、反引号、粗斜体星号、删除线波浪号。
	replacer := strings.NewReplacer(
		"**", "",
		"__", "",
		"~~", "",
		"`", "",
		"*", "",
		"|", " ",
	)
	line = replacer.Replace(line)

	// 按空白扫描替换裸 URL 与超长路径。
	fields := strings.Fields(line)
	for i, tok := range fields {
		fields[i] = simplifySpeechToken(tok)
	}
	return strings.Join(fields, " ")
}

// stripMarkdownLinks 把 [text](url) 和 ![alt](url) 折叠成纯文本 text/alt。
func stripMarkdownLinks(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		img := s[i] == '!' && i+1 < len(s) && s[i+1] == '['
		if s[i] == '[' || img {
			openBracket := i
			if img {
				openBracket = i + 1
			}
			closeBracket := strings.IndexByte(s[openBracket+1:], ']')
			if closeBracket >= 0 {
				closeBracket += openBracket + 1
				if closeBracket+1 < len(s) && s[closeBracket+1] == '(' {
					closeParen := strings.IndexByte(s[closeBracket+2:], ')')
					if closeParen >= 0 {
						label := s[openBracket+1 : closeBracket]
						b.WriteString(label)
						i = closeBracket + 2 + closeParen + 1
						continue
					}
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// simplifySpeechToken 把裸 URL 换成「链接」，把超长路径缩为末段文件名。
func simplifySpeechToken(tok string) string {
	// 保留尾部标点。
	lead := ""
	trail := ""
	core := tok
	for len(core) > 0 {
		r := []rune(core)[0]
		if r == '(' || r == '（' || r == '"' || r == '“' || r == '\'' {
			lead += string(r)
			core = core[len(string(r)):]
		} else {
			break
		}
	}
	for len(core) > 0 {
		rs := []rune(core)
		last := rs[len(rs)-1]
		switch last {
		case '.', ',', ';', ':', '!', '?', ')', '）', '。', '，', '！', '？', '；', '"', '”', '\'':
			trail = string(last) + trail
			core = string(rs[:len(rs)-1])
		default:
			goto doneTrim
		}
	}
doneTrim:
	lower := strings.ToLower(core)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return lead + "链接" + trail
	}
	if len(core) > 24 && strings.Count(core, "/") >= 2 {
		trimmed := strings.TrimRight(core, "/")
		if slash := strings.LastIndexByte(trimmed, '/'); slash >= 0 && slash+1 < len(trimmed) {
			return lead + trimmed[slash+1:] + trail
		}
	}
	return tok
}

// collapseSpaces 把连续空白压成单个空格。
func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// hasSpeakableRune 报告字符串里是否包含至少一个可朗读的字母、数字或汉字。
func hasSpeakableRune(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}
