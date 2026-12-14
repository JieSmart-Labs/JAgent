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
