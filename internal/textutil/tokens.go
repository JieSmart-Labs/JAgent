package textutil

import (
	"strings"
	"unicode"
)

// TokenKind 是输入框里带前缀的引用类型。
type TokenKind int

const (
	// TokenCommand 是行内的斜杠命令，例如 /compact。
	TokenCommand TokenKind = iota + 1
	// TokenSkill 是被点名的技能，例如 $code-review。
	TokenSkill
	// TokenFile 是工作区文件引用，例如 @internal/app/main.go。
	TokenFile
	// TokenAgent 是被点名的子代理，例如 @explore。
	TokenAgent
	// TokenSession 是被引用的另一条会话，例如 #侧栏重构。
	TokenSession
)

// Token 是文本里一段带前缀的引用。Start 与 End 是 rune 下标，End 不含在
// 内；Start 指向前缀字符本身。Text 是整段原文，含前缀。
type Token struct {
	Kind  TokenKind
	Start int
	End   int
	Text  string
}

// Tokenize 把 s 切成带前缀的引用。titles 是已知会话标题，用于把 # 后带空格
// 的标题整段认出。前缀必须出现在行首、空白之后或常见的中文标点之后，避免
// 把邮箱、路径里的符号误认成引用。前缀后没有内容的词元（例如只打了一个 /）
// 不算引用，原样留在正文里。# 后不是已知标题也不算引用，这样打错的会话名
// 不会显示成胶囊。围栏代码块（``` 之间）里的内容一律不认，粘贴的代码不会
// 被误切。
func Tokenize(s string, titles []string) []Token {
	runes := []rune(s)
	var tokens []Token
	inFence := false
	lineStart := 0
	for i := 0; i < len(runes); {
		if i == lineStart {
			if isFence(runes, i) {
				inFence = !inFence
				i = fenceEnd(runes, i)
				lineStart = i
				continue
			}
		}
		if runes[i] == '\n' {
			lineStart = i + 1
			i++
			continue
		}
		if inFence {
			i++
			continue
		}
		if !isTokenStart(runes, i) {
			i++
			continue
		}
		kind, ok := kindOf(runes[i])
		if !ok {
			i++
			continue
		}
		end := tokenEnd(runes, i, kind, titles)
		if end <= i+1 {
			i++
			continue
		}
		tokens = append(tokens, Token{Kind: kind, Start: i, End: end, Text: string(runes[i:end])})
		i = end
	}
	return tokens
}

// isFence 报告 i 处是否是一行三个及以上的反引号。
func isFence(runes []rune, i int) bool {
	n := 0
	for i+n < len(runes) && runes[i+n] == '`' {
		n++
	}
	if n < 3 {
		return false
	}
	// 行内代码（两侧同一行还有内容）不算围栏：围栏必须是整行开头的一串
	// 反引号，行尾可以有语言名。
	for j := i + n; j < len(runes); j++ {
		if runes[j] == '\n' {
			return true
		}
	}
	return true
}

// fenceEnd 返回反引号串所在行之后的位置。
func fenceEnd(runes []rune, i int) int {
	for i < len(runes) && runes[i] != '\n' {
		i++
	}
	if i < len(runes) {
		i++
	}
	return i
}

// TokenAt 返回包含第 at 个 rune 的引用。at 为 len(runes) 时返回 false：
// 光标落在文本末尾不算在任何引用里。删除引用时用 Tokenize 的结果自行判断
// 光标是否贴着边界。
func TokenAt(s string, at int, titles []string) (Token, bool) {
	for _, tok := range Tokenize(s, titles) {
		if at >= tok.Start && at < tok.End {
			return tok, true
		}
	}
	return Token{}, false
}

// TokenKindName 返回引用类型的短名，供日志使用。
func TokenKindName(kind TokenKind) string {
	switch kind {
	case TokenCommand:
		return "command"
	case TokenSkill:
		return "skill"
	case TokenFile:
		return "file"
	case TokenAgent:
		return "agent"
	case TokenSession:
		return "session"
	}
	return "unknown"
}

// kindOf 返回前缀字符对应的引用类型。
func kindOf(r rune) (TokenKind, bool) {
	switch r {
	case '/':
		return TokenCommand, true
	case '$', '¥', '￥':
		return TokenSkill, true
	case '@':
		return TokenFile, true
	case '#':
		return TokenSession, true
	}
	return 0, false
}

// isTokenStart 报告 i 处能否开始一个引用：行首、空白之后，或括号与中文标点
// 之后。引用紧跟在中文字后面（例如「见@a.go」）也收，中文排版里不留空格。
func isTokenStart(runes []rune, i int) bool {
	if i == 0 {
		return true
	}
	prev := runes[i-1]
	if unicode.IsSpace(prev) || unicode.Is(unicode.Han, prev) {
		return true
	}
	switch prev {
	case '(', '（', '[', '【', '{', '「', '『', '《', '"', '\'', '`', '“', '‘', '，', '。', '；', '：', '、', '！', '？', ',', ';', ':', '!', '?':
		return true
	}
	return false
}

// tokenEnd 返回从 i 处前缀开始的词元结束下标。找不到合适边界时返回 i+1，
// 调用方据此把它当作普通字符。
func tokenEnd(runes []rune, i int, kind TokenKind, titles []string) int {
	switch kind {
	case TokenSession:
		// 只有与已知会话标题整体相同的 # 才算引用：打错的标题保持普通文字，
		// 用户一眼能看出没引用上，而不是看到一个查不到内容的胶囊。
		if end, ok := matchTitle(runes, i+1, titles); ok {
			return end
		}
		return i + 1
	case TokenSkill:
		// 技能名只含字母、数字与 ._-，后面直接接中文也不会被吞进来。
		end := i + 1
		for end < len(runes) && isSkillChar(runes[end]) {
			end++
		}
		return end
	}
	end := i + 1
	for end < len(runes) && !isTokenStop(runes[end]) {
		end++
	}
	return end
}

// matchTitle 把 # 后面的文本与已知标题按最长匹配比一遍。标题里有空格时，
// 只有整体匹配成功且后面紧跟边界才算引用，否则交给普通词元规则。
func matchTitle(runes []rune, start int, titles []string) (int, bool) {
	best := -1
	for _, title := range titles {
		title = strings.TrimSpace(title)
		if title == "" {
			continue
		}
		want := []rune(title)
		end := start + len(want)
		if end > len(runes) || string(runes[start:end]) != title {
			continue
		}
		if end < len(runes) && !isTokenStop(runes[end]) {
			continue
		}
		if best < 0 || end > best {
			best = end
		}
	}
	return best, best > 0
}

// isSkillChar 报告 r 能否出现在技能名里。
func isSkillChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-'
}

// isTokenStop 报告 r 结束一个引用：空白、中文标点与收尾括号。路径里的 / . -
// 不算停止符。
func isTokenStop(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '，', '。', '；', '：', '、', '！', '？', '）', '》', '」', '』', '】',
		',', ';', ':', '!', '?', ')', ']', '}', '>', '"', '\'':
		return true
	}
	return false
}
