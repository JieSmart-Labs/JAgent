package app_test

import (
	"context"
	"testing"
)

// TestChatSendCarriesCacheKey 验证发往提供商的请求带会话 ID 作为缓存路由键。
// 这是 OpenAI 两个协议命中提示缓存的前提，缺了它每次请求都会被当成新前缀。
func TestChatSendCarriesCacheKey(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	var got string
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		got = req.CacheKey
		emit(StreamEvent{Kind: streamText, Text: "好的"})
		return nil
	}
	tt.Type("你好")
	click(t, tt, "发送")
	tt.Frame()

	if a.Chat == nil || a.Chat.ID == "" {
		t.Fatal("conversation should be created")
	}
	if got != a.Chat.ID {
		t.Fatalf("CacheKey = %q, want the conversation ID %q", got, a.Chat.ID)
	}
}
