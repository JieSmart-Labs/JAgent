package app_test

import (
	"context"
	"strings"
	"testing"
	"time"
)

// testProvider is a configured provider the Conversation can send to.
func testProvider() []ProviderConfig {
	return []ProviderConfig{{
		Name:     "Test",
		ID:       "test",
		Protocol: protocolOpenAIChat,
		APIKey:   "sk-test",
		Models: []ModelConfig{{
			Name:    "Test Model",
			ID:      "test-model",
			Context: 128000,
			Output:  4096,
			Efforts: []string{"低", "中", "高"},
		}},
	}}
}

// useTestProvider makes the app send to the fake provider.
func useTestProvider(a *App) {
	a.Providers = testProvider()
	a.Model = 0
}

// fakeStream returns a stream function that emits the given parts in
// order, recording the history it was given.
func fakeStream(history *[]ChatMessage, parts ...any) StreamFunc {
	return func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		if history != nil {
			*history = append([]ChatMessage(nil), req.History...)
		}
		for i := 0; i < len(parts); i += 2 {
			emit(StreamEvent{Kind: parts[i].(StreamEventKind), Text: parts[i+1].(string)})
		}
		return nil
	}
}

// TestChatEmptyStateShowsWorking 验证流式占位消息在第一帧就显示工作状态：
// 空助手消息不能再被 EnsureParts 补出空正文片段。
func TestChatEmptyStateShowsWorking(t *testing.T) {
	a, tt := newTester(t)
	a.Chat = NewConversation()
	a.Chat.Add(chatUser, "你好", chatDone)
	a.Chat.Add(chatAssistant, "", chatStreaming)

	tt.Frame()
	if !tt.HasText("先搓搓手，准备开工") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

// TestChatWorkingCarousel 验证工作文案按时间上下轮播，而不是停在第一句。
func TestChatWorkingCarousel(t *testing.T) {
	a, tt := newTester(t)
	a.Chat = NewConversation()
	a.Chat.Add(chatUser, "你好", chatDone)
	a.Chat.Add(chatAssistant, "", chatStreaming)

	tt.Frame()
	if !tt.HasText("先搓搓手，准备开工") {
		t.Fatalf("texts %q", tt.Texts())
	}
	tt.Advance(2500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("正在看看项目里有什么") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestChatSendStreams(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.Stream = fakeStream(nil, streamThinking, "先确认意图。", streamText, "你好，", streamText, "有什么可以帮你？")

	tt.Type("你好")
	click(t, tt, "发送")
	tt.Frame()

	if len(a.Chat.Messages) != 2 {
		t.Fatalf("messages %d", len(a.Chat.Messages))
	}
	user, reply := a.Chat.Messages[0], a.Chat.Messages[1]
	if user.Role != chatUser || user.Text != "你好" {
		t.Fatalf("user %+v", user)
	}
	if reply.Text != "你好，有什么可以帮你？" {
		t.Fatalf("reply %q", reply.Text)
	}
	if reply.Thinking != "先确认意图。" {
		t.Fatalf("thinking %q", reply.Thinking)
	}
	if reply.Status != chatDone {
		t.Fatalf("reply status %q", reply.Status)
	}
	// 思考默认收起，只有用户点开过才有展开记录。
	if len(reply.ThinkingOpen) != 0 {
		t.Fatalf("thinking should stay collapsed: %+v", reply.ThinkingOpen)
	}
	if a.Busy || a.Stopping {
		t.Fatalf("busy %v stopping %v", a.Busy, a.Stopping)
	}
	if got := a.Doc.Text().PlainText(); got != "" {
		t.Fatalf("draft %q", got)
	}
	if !tt.HasText("你好，有什么可以帮你？") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestChatNoProvider(t *testing.T) {
	_, tt := newTester(t)
	tt.Type("你好")
	click(t, tt, "发送")
	tt.Frame()

	if !tt.HasText("没有可用的模型提供商") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestChatHistoryIncludesTurns(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	var history []ChatMessage
	a.Stream = fakeStream(&history, streamText, "第一轮回复")

	tt.Type("第一问")
	click(t, tt, "发送")
	tt.Frame()
	if len(history) != 1 || history[0].Role != chatUser || history[0].Text != "第一问" {
		t.Fatalf("first history %+v", history)
	}

	tt.Type("第二问")
	if got := a.Doc.Text().PlainText(); got != "第二问" {
		t.Fatalf("draft before second send %q", got)
	}
	click(t, tt, "发送")
	tt.Frame()
	if len(history) != 3 {
		t.Fatalf("second history %+v", history)
	}
	if history[0].Text != "第一问" || history[1].Text != "第一轮回复" || history[2].Text != "第二问" {
		t.Fatalf("second history %+v", history)
	}
	if history[1].Role != chatAssistant {
		t.Fatalf("assistant role %q", history[1].Role)
	}
}

// TestChatWorkContainer 验证思考默认收起、折叠态只滚动展示最新一句，点开
// 后看到全文；新回合会收起旧回合的展开状态。
func TestChatWorkContainer(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	thinking := "先看清需求。\n再确认窗口尺寸。\n最后决定断点。"
	a.Stream = fakeStream(nil, streamThinking, thinking, streamText, "第一轮回复")

	tt.Type("第一问")
	click(t, tt, "发送")
	tt.Frame()
	first := a.Chat.Messages[1]
	if len(first.WorkOpen) != 0 || len(first.ThinkingOpen) != 0 {
		t.Fatal("work container is open by default")
	}
	// 折叠态只显示最后一句，前面两句不出现。
	if !tt.HasText("最后决定断点。") {
		t.Fatalf("collapsed thinking preview missing: %q", tt.Texts())
	}
	if tt.HasText("先看清需求。") {
		t.Fatalf("collapsed thinking leaked the full text: %q", tt.Texts())
	}
	// 段里只有一段思考：思考行就是折叠头，点它一次即展开。
	click(t, tt, "思考")
	tt.Frame()
	if len(first.ThinkingOpen) == 0 {
		t.Fatal("clicking the thinking row did not expand it")
	}
	if !tt.HasText("先看清需求。") {
		t.Fatalf("expanded thinking missing: %q", tt.Texts())
	}

	a.Stream = fakeStream(nil, streamThinking, "第二轮思考", streamText, "第二轮回复")
	click(t, tt, "消息输入")
	tt.Type("第二问")
	click(t, tt, "发送")
	tt.Frame()
	if len(first.ThinkingOpen) != 0 || len(first.WorkOpen) != 0 {
		t.Fatal("older work stayed open")
	}
	if m := a.Chat.Messages[3]; len(m.WorkOpen) != 0 || len(m.ThinkingOpen) != 0 {
		t.Fatal("latest work is open by default")
	}
}

func TestChatCopy(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "复制我", chatDone)
	var copied string
	a.Clipboard = func(text string) { copied = text }
	tt.Frame()

	click(t, tt, "复制")
	if copied != "复制我" {
		t.Fatalf("clipboard %q", copied)
	}
	tt.Frame()
	if a.CopiedKey == 0 || !a.Now.Before(a.CopiedAt) {
		t.Fatalf("copy confirmation key=%d at=%v now=%v", a.CopiedKey, a.CopiedAt, a.Now)
	}
}

func TestChatEditReplaces(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.Stream = fakeStream(nil, streamThinking, "想一想", streamText, "收到")

	tt.Type("原始消息")
	click(t, tt, "发送")
	tt.Frame()
	if len(a.Chat.Messages) != 2 {
		t.Fatalf("messages %d", len(a.Chat.Messages))
	}

	click(t, tt, "编辑")
	if got := a.Doc.Text().PlainText(); got != "原始消息" {
		t.Fatalf("draft %q", got)
	}
	if a.EditingKey == 0 {
		t.Fatal("editing key is zero")
	}
	tt.Frame()
	if !tt.HasText("编辑消息") {
		t.Fatalf("texts %q", tt.Texts())
	}

	tt.Type("，改一下")
	click(t, tt, "发送")
	tt.Frame()
	if len(a.Chat.Messages) != 2 {
		t.Fatalf("messages after edit %d", len(a.Chat.Messages))
	}
	if got := a.Chat.Messages[0].Text; got != "原始消息，改一下" {
		t.Fatalf("replaced text %q", got)
	}
	if a.EditingKey != 0 {
		t.Fatalf("editing key %d", a.EditingKey)
	}
	if tt.HasText("编辑消息") {
		t.Fatalf("edit badge stayed: %q", tt.Texts())
	}
}

// TestChatStreamPersistsEachDelta checks the reply is written as each
// token arrives, not on a timer or only at the end.
func TestChatStreamPersistsEachDelta(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	store := openTestStore(t)
	a.ChatStore = store

	var seen []string
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		emit(StreamEvent{Kind: streamText, Text: "甲"})
		seen = append(seen, storedAssistantText(t, store, a.Chat.ID))
		emit(StreamEvent{Kind: streamText, Text: "乙"})
		seen = append(seen, storedAssistantText(t, store, a.Chat.ID))
		return nil
	}

	tt.Type("你好")
	click(t, tt, "发送")
	tt.Frame()

	if len(seen) != 2 || seen[0] != "甲" || seen[1] != "甲乙" {
		t.Fatalf("stored during stream %q", seen)
	}
	if got := storedAssistantText(t, store, a.Chat.ID); got != "甲乙" {
		t.Fatalf("stored at end %q", got)
	}
}

// storedAssistantText reads the latest assistant text through the store's
// public API; loading does not change message text.
func storedAssistantText(t *testing.T, store *ChatStore, convID string) string {
	t.Helper()
	conv, err := store.ConversationByID(convID)
	if err != nil {
		t.Fatal(err)
	}
	if conv == nil {
		return ""
	}
	for i := len(conv.Messages) - 1; i >= 0; i-- {
		if conv.Messages[i].Role == chatAssistant {
			return conv.Messages[i].Text
		}
	}
	return ""
}

func TestChatFailedReply(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		return context.DeadlineExceeded
	}
	tt.Type("你好")
	click(t, tt, "发送")
	tt.Frame()

	reply := a.Chat.Messages[1]
	if reply.Status != chatFailed {
		t.Fatalf("status %q", reply.Status)
	}
	if !strings.Contains(reply.Error, "超时") {
		t.Fatalf("error %q", reply.Error)
	}
	if !tt.HasText("请求超时") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

// TestChatStoreUsesMemory keeps the store tests away from ~/.jagent.
func TestChatStoreUsesMemory(t *testing.T) {
	s, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.ListConversations(); err != nil {
		t.Fatalf("memory database: %v", err)
	}
}

// TestChatUsageShowsInContextRing streams a reply with usage and checks the
// ring's card totals.
func TestChatUsageShowsInContextRing(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		emit(StreamEvent{Kind: streamText, Text: "好"})
		emit(StreamEvent{Kind: streamUsage, Usage: UsageInfo{InputTokens: 40, OutputTokens: 20, CacheReadTokens: 60}})
		return nil
	}
	tt.Type("你好")
	click(t, tt, "发送")
	tt.Frame()

	want := UsageInfo{InputTokens: 40, OutputTokens: 20, CacheReadTokens: 60}
	if reply := a.Chat.Messages[1]; reply.Usage != want {
		t.Fatalf("reply usage %+v, want %+v", reply.Usage, want)
	}
	if err := tt.Click(contextLabel(a)); err != nil {
		t.Fatalf("ring: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("缓存命中") || !tt.HasText("命中 60 · 输入 100") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

// TestContextRingHoverShowsUsage checks the hover tip, the surface the
// user asked for.
func TestContextRingHoverShowsUsage(t *testing.T) {
	a, tt := newTester(t)
	a.Chat = NewConversation()
	m := a.Chat.Add(chatAssistant, "回复", chatDone)
	m.Usage = UsageInfo{InputTokens: 40, OutputTokens: 20, CacheReadTokens: 60}
	tt.Frame()

	rect, ok := tt.Find(contextLabel(a))
	if !ok {
		t.Fatalf("ring not found: %q", tt.Texts())
	}
	tt.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("命中 60 · 输入 100") {
		t.Fatalf("texts %q", tt.Texts())
	}
}
