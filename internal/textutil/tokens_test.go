package textutil

import "testing"

func TestTokenizePrefixes(t *testing.T) {
	titles := []string{"侧栏重构", "发布天气"}
	cases := []struct {
		text string
		want []Token
	}{
		{
			text: "请用 $code-review 看一下 @internal/app/main.go 再参考 #侧栏重构",
			want: []Token{
				{Kind: TokenSkill, Text: "$code-review"},
				{Kind: TokenFile, Text: "@internal/app/main.go"},
				{Kind: TokenSession, Text: "#侧栏重构"},
			},
		},
		{
			// 带空格的标题整段认出。
			text: "#发布天气 说今天下雪",
			want: []Token{{Kind: TokenSession, Text: "#发布天气"}},
		},
		{
			// 行内命令。
			text: "先 /compact 再继续",
			want: []Token{{Kind: TokenCommand, Text: "/compact"}},
		},
		{
			// 邮箱里的 @ 不算引用；孤立的 / 也不算。
			text: "写信给 a@b.com，再说 / 与 $ 这两个符号",
			want: nil,
		},
		{
			// 中文后面紧跟引用也收。
			text: "看这个@a.go",
			want: []Token{{Kind: TokenFile, Text: "@a.go"}},
		},
		{
			// 未知标题的 # 保持普通文字。
			text: "#不存在 的会话",
			want: nil,
		},
		{
			// 围栏代码块里的内容不认。
			text: "```go\n// @不是引用 $也不是\n```\n正文 @real.go",
			want: []Token{{Kind: TokenFile, Text: "@real.go"}},
		},
	}
	for _, tc := range cases {
		got := Tokenize(tc.text, titles)
		if len(got) != len(tc.want) {
			t.Fatalf("%q: got %d tokens %+v, want %d", tc.text, len(got), got, len(tc.want))
		}
		for i := range got {
			if got[i].Kind != tc.want[i].Kind || got[i].Text != tc.want[i].Text {
				t.Fatalf("%q: token %d = %+v, want %+v", tc.text, i, got[i], tc.want[i])
			}
			// 下标必须能切回原文。
			runes := []rune(tc.text)
			if string(runes[got[i].Start:got[i].End]) != got[i].Text {
				t.Fatalf("%q: token %d offsets %d..%d do not slice to %q", tc.text, i, got[i].Start, got[i].End, got[i].Text)
			}
		}
	}
}

func TestTokenizeLongestTitle(t *testing.T) {
	// 短标题是长标题的前缀时，取最长的那个。
	titles := []string{"侧栏", "侧栏重构"}
	got := Tokenize("#侧栏重构 的胶囊", titles)
	if len(got) != 1 || got[0].Text != "#侧栏重构" {
		t.Fatalf("got %+v, want the longest title", got)
	}
}

func TestTokenAtBoundaries(t *testing.T) {
	titles := []string{"侧栏重构"}
	text := "参考 #侧栏重构 的改动"
	// 0..5 是「参考 #侧」前的正文；#侧栏重构 占 rune 3..8。
	tok, ok := TokenAt(text, 3, titles)
	if !ok || tok.Kind != TokenSession {
		t.Fatalf("caret at start = %+v %v", tok, ok)
	}
	if _, ok := TokenAt(text, 8, titles); ok {
		t.Fatal("caret right after the token must not count")
	}
	if _, ok := TokenAt(text, 2, titles); ok {
		t.Fatal("caret before the token must not count")
	}
}

func TestTokenKindName(t *testing.T) {
	for kind, want := range map[TokenKind]string{
		TokenCommand:  "command",
		TokenSkill:    "skill",
		TokenFile:     "file",
		TokenAgent:    "agent",
		TokenSession:  "session",
		TokenKind(99): "unknown",
	} {
		if got := TokenKindName(kind); got != want {
			t.Fatalf("TokenKindName(%d) = %q, want %q", kind, got, want)
		}
	}
}
