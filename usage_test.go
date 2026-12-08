package main

import "testing"

func TestUsageHitPercent(t *testing.T) {
	cases := []struct {
		name string
		u    usageInfo
		want int
	}{
		{"empty", usageInfo{}, 0},
		{"no cache", usageInfo{InputTokens: 100, OutputTokens: 10}, 0},
		{"half", usageInfo{InputTokens: 50, CacheReadTokens: 50}, 50},
		{"read with write", usageInfo{InputTokens: 40, CacheReadTokens: 40, CacheWriteTokens: 20}, 40},
		{"write only", usageInfo{CacheWriteTokens: 100}, 0},
		{"full", usageInfo{CacheReadTokens: 100}, 100},
	}
	for _, tc := range cases {
		if got := tc.u.hitPercent(); got != tc.want {
			t.Errorf("%s: hitPercent %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestUsageFromOpenAI checks the cached subset is removed from the prompt
// count, and a provider reporting more cached than prompt tokens clamps.
func TestUsageFromOpenAI(t *testing.T) {
	got := usageFromOpenAI(100, 80, 20)
	want := usageInfo{InputTokens: 20, OutputTokens: 20, CacheReadTokens: 80}
	if got != want {
		t.Fatalf("usage %+v, want %+v", got, want)
	}
	got = usageFromOpenAI(100, 120, 20)
	want = usageInfo{OutputTokens: 20, CacheReadTokens: 100}
	if got != want {
		t.Fatalf("clamped usage %+v, want %+v", got, want)
	}
}

func TestConversationUsage(t *testing.T) {
	conv := &conversation{Messages: []*chatMessage{
		{Role: chatUser, Usage: usageInfo{InputTokens: 1000}},
		{Role: chatAssistant, Usage: usageInfo{InputTokens: 10, CacheReadTokens: 90}},
		{Role: chatAssistant, Usage: usageInfo{OutputTokens: 5, CacheWriteTokens: 20}},
	}}
	got := conversationUsage(conv)
	want := usageInfo{InputTokens: 10, OutputTokens: 5, CacheReadTokens: 90, CacheWriteTokens: 20}
	if got != want {
		t.Fatalf("usage %+v, want %+v", got, want)
	}
}
