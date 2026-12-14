package textutil

import (
	"reflect"
	"testing"
)

func TestSplitSentencesChinese(t *testing.T) {
	got := SplitSentences("我先读一下文件。然后修改配置。最后跑测试。")
	want := []string{"我先读一下文件。", "然后修改配置。", "最后跑测试。"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSplitSentencesLatinRequiresSpace(t *testing.T) {
	// 1.5 与 e.g. 里的点后面没有空白，不能切开。
	got := SplitSentences("The value is 1.5 units. Try e.g. this one. Done!")
	want := []string{"The value is 1.5 units.", "Try e.g. this one.", "Done!"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSplitSentencesKeepsUnfinishedTail(t *testing.T) {
	got := SplitSentences("先说一句完整的。这一句还没")
	want := []string{"先说一句完整的。", "这一句还没"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSplitSentencesSkipsCodeFence(t *testing.T) {
	text := "看这段代码。\n```go\nfmt.Println(\"a.b\")\n```\n它打印一句话。"
	got := SplitSentences(text)
	for _, s := range got {
		if s == "fmt.Println(\"a.b\")" {
			t.Fatalf("code body must not be split out: %q", got)
		}
	}
	if len(got) < 2 {
		t.Fatalf("want at least the two prose sentences, got %q", got)
	}
	if want := "看这段代码。"; got[0] != want {
		t.Fatalf("first sentence = %q, want %q", got[0], want)
	}
}

func TestSplitSentencesMergesShortFragments(t *testing.T) {
	got := SplitSentences("一。\n二。\n三。")
	// 「一。」只有两个 rune（1 与句号），按阈值保留；更短的单字标点并入。
	if len(got) != 3 {
		t.Fatalf("got %q, want three items", got)
	}
	got = SplitSentences("这是第一句。\n！\n这是第三句。")
	for _, s := range got {
		if s == "！" {
			t.Fatalf("lone punctuation must merge: %q", got)
		}
	}
}

func TestSplitSentencesAbsorbsClosingQuotes(t *testing.T) {
	got := SplitSentences(`他说「好了。」然后走了。`)
	want := []string{"他说「好了。」", "然后走了。"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSplitSentencesEmpty(t *testing.T) {
	if got := SplitSentences("   \n\t "); got != nil {
		t.Fatalf("got %q, want nil", got)
	}
}

func TestSplitSentencesNoPunctuationLongText(t *testing.T) {
	// 没有标点时必须原样返回一项，不能丢内容。
	text := "这是一段没有任何标点的很长的文字需要完整保留下来"
	got := SplitSentences(text)
	if len(got) != 1 || got[0] != text {
		t.Fatalf("got %q, want single item %q", got, text)
	}
}

func TestSplitSentencesCJKPunctuationWithoutSpace(t *testing.T) {
	// 中文标点后直接接字也要切（不像拉丁标点那样要求空格）。
	got := SplitSentences("好的。我来做。")
	want := []string{"好的。", "我来做。"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSplitSentencesNewlineIsBoundary(t *testing.T) {
	got := SplitSentences("第一行\n第二行")
	if len(got) < 2 {
		t.Fatalf("newline must split, got %q", got)
	}
}
