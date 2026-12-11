package chat

import (
	"testing"
	"time"
)

// TestApproxTokens 覆盖 token 折算：汉字一字符一个，ASCII 四字符一个，
// 少于四个 ASCII 字符时仍算一个——否则纯英文短句永远显示 0。
func TestApproxTokens(t *testing.T) {
	cases := []struct {
		text string
		want int
	}{
		{"", 0},
		{"你好世界", 4},
		{"abcd", 1},
		{"abcdefgh", 2},
		{"abc", 1},
		{"你好ab", 2}, // 两个汉字加两个 ASCII，ASCII 不足四个不计
	}
	for _, c := range cases {
		if got := approxTokens(c.text); got != c.want {
			t.Fatalf("approxTokens(%q) = %d, want %d", c.text, got, c.want)
		}
	}
}

// TestStreamRateLive 覆盖流式中的估算：起点是首段到达时刻，速率按累计
// token 除以到现在的耗时。没有起点时返回 false，调用方不画。
func TestStreamRateLive(t *testing.T) {
	var m Message
	if _, ok := m.StreamRate(time.Now()); ok {
		t.Fatal("rate without start should not be available")
	}
	m.AddStreamText("你好世界") // 4 tokens
	m.StreamStartedAt = time.Now().Add(-2 * time.Second)
	rate, ok := m.StreamRate(time.Now())
	if !ok || rate < 1.5 || rate > 2.5 {
		t.Fatalf("rate = %v ok=%v, want about 2", rate, ok)
	}
	// 没有正文的思考不计入：这里没有加过任何正文增量时速率不可用。
	var empty Message
	empty.StreamStartedAt = time.Now().Add(-time.Second)
	if _, ok := empty.StreamRate(time.Now()); ok {
		t.Fatal("empty stream should report no rate")
	}
}

// TestStreamRateFinished 覆盖结束后的真实值：优先用提供商报告的输出
// 用量，缺失时才退回估算。
func TestStreamRateFinished(t *testing.T) {
	var m Message
	m.AddStreamText("你好世界")
	m.StreamStartedAt = time.Now().Add(-2 * time.Second)
	m.MarkStreamEnd()
	m.MarkStreamEnd() // 第二次不改终点
	if m.StreamEndedAt.IsZero() {
		t.Fatal("end should be marked")
	}
	rate, ok := m.StreamRate(time.Now())
	if !ok || rate < 1.5 || rate > 2.5 {
		t.Fatalf("estimated rate = %v ok=%v, want about 2", rate, ok)
	}
	m.Usage.OutputTokens = 10
	rate, ok = m.StreamRate(time.Now())
	if !ok || rate < 4.5 || rate > 5.5 {
		t.Fatalf("real rate = %v ok=%v, want about 5", rate, ok)
	}
}
