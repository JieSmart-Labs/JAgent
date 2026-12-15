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

func TestSplitStreamingTokenByTokenNoDrop(t *testing.T) {
	// 回归 B1：逐 token 流式喂入，只有完整句进入 complete，尾巴留在 pending，
	// 合并最终 flush 后与原文逐句一致、零漏字零重复。
	steps := []string{
		"你",
		"你好",
		"你好，今天天气",
		"你好，今天天气真不错。",
		"你好，今天天气真不错。晚上",
		"你好，今天天气真不错。晚上想吃什么",
	}
	var spoken []string
	queued := 0
	var lastPending string
	for _, full := range steps {
		complete, pending := SplitStreaming(full)
		lastPending = pending
		if len(complete) > queued {
			spoken = append(spoken, complete[queued:]...)
			queued = len(complete)
		}
	}
	if lastPending != "" {
		spoken = append(spoken, lastPending)
	}
	want := []string{"你好，今天天气真不错。", "晚上想吃什么"}
	if !reflect.DeepEqual(spoken, want) {
		t.Fatalf("spoken = %q, want %q", spoken, want)
	}
}

func TestSplitStreamingLatinWaitsForSpace(t *testing.T) {
	// 流式末尾拉丁句号在见到空白之前不能提前切，防止切断 1.5 或 e.g.。
	if c, p := SplitStreaming("Version 1."); len(c) != 0 || p != "Version 1." {
		t.Fatalf("mid-decimal split: c=%q p=%q", c, p)
	}
	if c, p := SplitStreaming("Done. Next"); !reflect.DeepEqual(c, []string{"Done."}) || p != "Next" {
		t.Fatalf("latin with space: c=%q p=%q", c, p)
	}
	if c, p := SplitStreaming("Try e.g. this"); len(c) != 0 || p != "Try e.g. this" {
		t.Fatalf("abbr must not split: c=%q p=%q", c, p)
	}
}

func TestSplitStreamingLongClauseCommaSplitIsStable(t *testing.T) {
	// 超过 40 runes 且无句末标点时，在逗号处折中切出，且后续增量不改变前一句边界。
	part1 := "这是一段非常非常长的口语解释而且前面一直没有出现句末标点只是为了让字数超过四十个汉字，"
	c1, p1 := SplitStreaming(part1 + "后面还在继续说")
	if len(c1) != 1 || c1[0] != part1 || p1 != "后面还在继续说" {
		t.Fatalf("first long split: c=%q p=%q", c1, p1)
	}
	c2, p2 := SplitStreaming(part1 + "后面还在继续说，并且又来了一个逗号。")
	if len(c2) != 2 || c2[0] != part1 || p2 != "" {
		t.Fatalf("second long split drifted: c=%q p=%q", c2, p2)
	}
}

func TestSplitStreamingUnclosedFenceStaysPending(t *testing.T) {
	c, p := SplitStreaming("看下面代码。\n```go\nfmt.Println(\"hi.\")")
	if !reflect.DeepEqual(c, []string{"看下面代码。"}) {
		t.Fatalf("complete = %q", c)
	}
	if p == "" {
		t.Fatal("unclosed fence must stay in pending")
	}
}

func TestCleanForSpeech(t *testing.T) {
	// 闭合代码围栏
	got := CleanForSpeech("先看实现。\n```go\nfunc main() {}\n```\n搞定了。")
	if got != "先看实现。 代码已显示在对话中。 搞定了。" {
		t.Fatalf("closed fence = %q", got)
	}
	// 未闭合代码围栏（回归 H-7）
	got = CleanForSpeech("正在输出代码。\n```python\nprint(123)")
	if got != "正在输出代码。 代码已显示在对话中。" {
		t.Fatalf("unclosed fence = %q", got)
	}
	// Markdown 装饰、链接、裸 URL、超长路径、表格分隔行
	got = CleanForSpeech("## **重要提示**\n| 列1 | 列2 |\n|---|---|\n请看 [文档](https://example.com/a) 和 https://foo.bar/baz 以及 /Users/alice/projects/my-repo/internal/app/call_engine.go。")
	want := "重要提示 列1 列2 请看 文档 和 链接 以及 call_engine.go。"
	if got != want {
		t.Fatalf("markdown clean = %q, want %q", got, want)
	}
	// 纯符号返回空串
	if got := CleanForSpeech("```   \n---\n***"); got != "" && got != speechCodePlaceholder {
		t.Fatalf("unexpected symbols: %q", got)
	}
	if got := CleanForSpeech("--- *** |||"); got != "" {
		t.Fatalf("pure punctuation = %q, want empty", got)
	}
}
