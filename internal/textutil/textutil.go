// Package textutil 提供预览与日志用的字符串截断，按 rune 边界保证不切坏
// UTF-8。
package textutil

import "unicode/utf8"

// TruncateRunes 把字符串截到 n 个 rune，用于单行预览。
func TruncateRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// TruncateUTF8 把字符串截到 n 字节以内的 rune 边界，用于内容上限。
func TruncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
