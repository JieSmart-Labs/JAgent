package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// testProvider is a configured provider the conversation can send to.
func testProvider() []providerConfig {
	return []providerConfig{{
		Name:     "Test",
		ID:       "test",
		Protocol: protocolOpenAIChat,
		APIKey:   "sk-test",
		Models: []modelConfig{{
			Name:    "Test Model",
			ID:      "test-model",
			Context: 128000,
			Output:  4096,
			Efforts: []string{"低", "中", "高"},
		}},
	}}
}

// useTestProvider makes the app send to the fake provider.
func useTestProvider(a *app) {
	a.providers = testProvider()
	a.model = 0
}

// fakeStream returns a stream function that emits the given parts in
// order, recording the history it was given.
func fakeStream(history *[]chatMessage, parts ...any) streamFunc {
	return func(ctx context.Context, req streamRequest, emit func(streamEvent)) error {
		if history != nil {
			*history = append([]chatMessage(nil), req.History...)
		}
		for i := 0; i < len(parts); i += 2 {
			emit(streamEvent{Kind: parts[i].(streamEventKind), Text: parts[i+1].(string)})
		}
		return nil
	}
}

func TestChatSendStreams(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.stream = fakeStream(nil, streamThinking, "先确认意图。", streamText, "你好，", streamText, "有什么可以帮你？")

	tt.Type("你好")
	click(t, tt, "发送")
	tt.Frame()

	if len(a.chat.Messages) != 2 {
		t.Fatalf("messages %d", len(a.chat.Messages))
	}
	user, reply := a.chat.Messages[0], a.chat.Messages[1]
	if user.Role != chatUser || user.Text != "你好" {
		t.Fatalf("user %+v", user)
	}
	if reply.Text != "你好，有什么可以帮你？" {
		t.Fatalf("reply %q", reply.Text)
	}
	if reply.Thinking != "先确认意图。" {
		t.Fatalf("thinking %q", reply.Thinking)
	}
	if reply.Status != chatDone || !reply.thinkingOpen {
		t.Fatalf("reply status %q open %v", reply.Status, reply.thinkingOpen)
	}
	if a.busy || a.stopping {
		t.Fatalf("busy %v stopping %v", a.busy, a.stopping)
	}
	if got := a.doc.Text().PlainText(); got != "" {
		t.Fatalf("draft %q", got)
	}
	if !tt.HasText("你好，有什么可以帮你？") {
		t.Fatalf("texts %q", tt.Texts())
	}
	if !tt.HasText("复制") || !tt.HasText("编辑") {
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
	var history []chatMessage
	a.stream = fakeStream(&history, streamText, "第一轮回复")

	tt.Type("第一问")
	click(t, tt, "发送")
	tt.Frame()
	if len(history) != 1 || history[0].Role != chatUser || history[0].Text != "第一问" {
		t.Fatalf("first history %+v", history)
	}

	tt.Type("第二问")
	if got := a.doc.Text().PlainText(); got != "第二问" {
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

func TestChatThinkingCollapses(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.stream = fakeStream(nil, streamThinking, "第一轮思考", streamText, "第一轮回复")

	tt.Type("第一问")
	click(t, tt, "发送")
	tt.Frame()
	first := a.chat.Messages[1]
	if !first.thinkingOpen {
		t.Fatal("first thinking is shut")
	}

	a.stream = fakeStream(nil, streamThinking, "第二轮思考", streamText, "第二轮回复")
	tt.Type("第二问")
	click(t, tt, "发送")
	tt.Frame()
	if len(a.chat.Messages) < 4 {
		t.Fatalf("messages %d after second send", len(a.chat.Messages))
	}
	second := a.chat.Messages[3]
	if first.thinkingOpen {
		t.Fatal("older thinking stayed open")
	}
	if !second.thinkingOpen {
		t.Fatal("latest thinking is shut")
	}
	tt.Frame()
	if !tt.HasText("思考过程") {
		t.Fatalf("texts %q", tt.Texts())
	}

	click(t, tt, "思考过程")
	if !first.thinkingOpen {
		t.Fatal("clicking the fold did not open it")
	}
	if m := a.chat.Messages[3]; !m.thinkingOpen {
		t.Fatal("clicking the first fold changed the latest")
	}
}

func TestChatCopy(t *testing.T) {
	a, tt := newTester(t)
	a.chat.add(chatUser, "复制我", chatDone)
	var copied string
	a.clipboard = func(text string) { copied = text }
	tt.Frame()

	click(t, tt, "复制")
	if copied != "复制我" {
		t.Fatalf("clipboard %q", copied)
	}
	tt.Frame()
	if !tt.HasText("已复制") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestChatEditReplaces(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.stream = fakeStream(nil, streamThinking, "想一想", streamText, "收到")

	tt.Type("原始消息")
	click(t, tt, "发送")
	tt.Frame()
	if len(a.chat.Messages) != 2 {
		t.Fatalf("messages %d", len(a.chat.Messages))
	}

	click(t, tt, "编辑")
	if got := a.doc.Text().PlainText(); got != "原始消息" {
		t.Fatalf("draft %q", got)
	}
	if a.editingKey == 0 {
		t.Fatal("editing key is zero")
	}
	tt.Frame()
	if !tt.HasText("编辑消息") {
		t.Fatalf("texts %q", tt.Texts())
	}

	tt.Type("，改一下")
	click(t, tt, "发送")
	tt.Frame()
	if len(a.chat.Messages) != 2 {
		t.Fatalf("messages after edit %d", len(a.chat.Messages))
	}
	if got := a.chat.Messages[0].Text; got != "原始消息，改一下" {
		t.Fatalf("replaced text %q", got)
	}
	if a.editingKey != 0 {
		t.Fatalf("editing key %d", a.editingKey)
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
	a.chatStore = store

	var seen []string
	a.stream = func(ctx context.Context, req streamRequest, emit func(streamEvent)) error {
		emit(streamEvent{Kind: streamText, Text: "甲"})
		seen = append(seen, storedAssistantText(t, store, a.chat.ID))
		emit(streamEvent{Kind: streamText, Text: "乙"})
		seen = append(seen, storedAssistantText(t, store, a.chat.ID))
		return nil
	}

	tt.Type("你好")
	click(t, tt, "发送")
	tt.Frame()

	if len(seen) != 2 || seen[0] != "甲" || seen[1] != "甲乙" {
		t.Fatalf("stored during stream %q", seen)
	}
	if got := storedAssistantText(t, store, a.chat.ID); got != "甲乙" {
		t.Fatalf("stored at end %q", got)
	}
}

// storedAssistantText reads the latest assistant text straight from the
// database, without the load-time repair that marks streams stopped.
func storedAssistantText(t *testing.T, store *chatStore, convID string) string {
	t.Helper()
	rows, err := store.db.Query(context.Background(),
		`SELECT text FROM messages WHERE conversation_id = ? AND role = 'assistant' ORDER BY id DESC LIMIT 1`, convID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows.Values) == 0 {
		return ""
	}
	return asString(rows.Values[0][0])
}

func TestChatFailedReply(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.stream = func(ctx context.Context, req streamRequest, emit func(streamEvent)) error {
		return context.DeadlineExceeded
	}
	tt.Type("你好")
	click(t, tt, "发送")
	tt.Frame()

	reply := a.chat.Messages[1]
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
	s, err := openChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if _, err := s.db.Query(context.Background(), `SELECT 1`); err != nil {
		t.Fatalf("memory database: %v", err)
	}
}

// TestChatUsageShowsInContextRing streams a reply with usage and checks the
// ring's card totals.
func TestChatUsageShowsInContextRing(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.stream = func(ctx context.Context, req streamRequest, emit func(streamEvent)) error {
		emit(streamEvent{Kind: streamText, Text: "好"})
		emit(streamEvent{Kind: streamUsage, Usage: usageInfo{InputTokens: 40, OutputTokens: 20, CacheReadTokens: 60}})
		return nil
	}
	tt.Type("你好")
	click(t, tt, "发送")
	tt.Frame()

	want := usageInfo{InputTokens: 40, OutputTokens: 20, CacheReadTokens: 60}
	if reply := a.chat.Messages[1]; reply.Usage != want {
		t.Fatalf("reply usage %+v, want %+v", reply.Usage, want)
	}
	if err := tt.Click("Context 0%"); err != nil {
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
	a.chat = newConversation()
	m := a.chat.add(chatAssistant, "回复", chatDone)
	m.Usage = usageInfo{InputTokens: 40, OutputTokens: 20, CacheReadTokens: 60}
	tt.Frame()

	rect, ok := tt.Find("Context 0%")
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
