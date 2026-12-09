package app

import (
	"strings"
	"testing"
)

// TestCleanSuggestion 验证模型输出的常见包装被去掉，无法预测与空答案
// 不进入输入框。
func TestCleanSuggestion(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  预测：继续优化\n这个功能  ", "继续优化 这个功能"},
		{"“再试一次”", "再试一次"},
		{`"解释一下刚才的改动"`, "解释一下刚才的改动"},
		{"Next message: run the tests", "run the tests"},
		{"无法预测", ""},
		{"（空）", ""},
		{"...", ""},
	}
	for _, c := range cases {
		if got := cleanSuggestion(c.in); got != c.want {
			t.Errorf("cleanSuggestion(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	long := strings.Repeat("长", suggestionMaxRunes+20)
	got := cleanSuggestion(long)
	runes := []rune(got)
	if len(runes) != suggestionMaxRunes+1 || runes[len(runes)-1] != '…' {
		t.Fatalf("long suggestion length %d", len(runes))
	}
}

// TestSuggestionHistoryShape 验证预测只取最近几轮、跳过本地与失败消息，
// 并合并相邻同角色，得到各协议都接受的交替历史。
func TestSuggestionHistoryShape(t *testing.T) {
	a := &App{Chat: NewConversation()}
	messages := []struct {
		role   ChatRole
		text   string
		status ChatStatus
	}{
		{ChatUser, "u1", ChatDone},
		{ChatAssistant, "a1", ChatDone},
		{ChatLocal, "帮助文本", ChatDone},
		{ChatUser, "u2", ChatDone},
		{ChatAssistant, "a2", ChatFailed},
		{ChatUser, "u3", ChatDone},
		{ChatAssistant, "a3", ChatDone},
		{ChatUser, "u4", ChatDone},
		{ChatAssistant, "a4", ChatDone},
	}
	for _, m := range messages {
		a.Chat.Add(m.role, m.text, m.status)
	}

	history, ok := a.suggestionHistory()
	if !ok {
		t.Fatal("no history")
	}
	if len(history) != 4 {
		t.Fatalf("history %+v", history)
	}
	for i, m := range history {
		want := ChatUser
		if i%2 == 1 {
			want = ChatAssistant
		}
		if m.Role != want {
			t.Fatalf("history[%d] role %q, want %q", i, m.Role, want)
		}
		if m.Role == ChatAssistant && len(m.Parts) == 0 {
			t.Fatalf("assistant history[%d] has no parts", i)
		}
	}
	if !strings.Contains(history[0].Text, "u2") || !strings.Contains(history[0].Text, "u3") {
		t.Fatalf("adjacent user turns not merged: %q", history[0].Text)
	}
}
