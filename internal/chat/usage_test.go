package chat

import "testing"

func TestUsageHitPercent(t *testing.T) {
	cases := []struct {
		name string
		u    UsageInfo
		want int
	}{
		{"empty", UsageInfo{}, 0},
		{"no cache", UsageInfo{InputTokens: 100, OutputTokens: 10}, 0},
		{"half", UsageInfo{InputTokens: 50, CacheReadTokens: 50}, 50},
		{"read with write", UsageInfo{InputTokens: 40, CacheReadTokens: 40, CacheWriteTokens: 20}, 40},
		{"write only", UsageInfo{CacheWriteTokens: 100}, 0},
		{"full", UsageInfo{CacheReadTokens: 100}, 100},
	}
	for _, tc := range cases {
		if got := tc.u.HitPercent(); got != tc.want {
			t.Errorf("%s: hitPercent %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestUsageFromOpenAI checks the cached subset is removed from the prompt
// count, and a provider reporting more cached than prompt tokens clamps.
func TestUsageFromOpenAI(t *testing.T) {
	got := UsageFromOpenAI(100, 80, 20)
	want := UsageInfo{InputTokens: 20, OutputTokens: 20, CacheReadTokens: 80}
	if got != want {
		t.Fatalf("usage %+v, want %+v", got, want)
	}
	got = UsageFromOpenAI(100, 120, 20)
	want = UsageInfo{OutputTokens: 20, CacheReadTokens: 100}
	if got != want {
		t.Fatalf("clamped usage %+v, want %+v", got, want)
	}
}

func TestConversationUsage(t *testing.T) {
	conv := &Conversation{Messages: []*Message{
		{Role: RoleUser, Usage: UsageInfo{InputTokens: 1000}},
		{Role: RoleAssistant, Usage: UsageInfo{InputTokens: 10, CacheReadTokens: 90}},
		{Role: RoleAssistant, Usage: UsageInfo{OutputTokens: 5, CacheWriteTokens: 20}},
	}}
	got := TotalUsage(conv)
	want := UsageInfo{InputTokens: 10, OutputTokens: 5, CacheReadTokens: 90, CacheWriteTokens: 20}
	if got != want {
		t.Fatalf("usage %+v, want %+v", got, want)
	}
}
