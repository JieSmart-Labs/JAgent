package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"jagent/internal/chat"
	"jagent/internal/plugins"
)

// sessions/update 与 metrics 的单元测试。两阶段进度依赖前者：插件先 send
// 拿 messageId，完成后改用同一 id 原地更新。这里覆盖「谁能改」「改哪条」与
// 「指标怎么算」。

// sendPluginMessage 用插件身份写一条消息并返回 messageId。
func sendPluginMessage(t *testing.T, a *App, plugin, convID, text string) int64 {
	t.Helper()
	p := pluginWithGrants(plugin, plugins.GrantSessionsWrite)
	params, err := json.Marshal(map[string]any{"id": convID, "text": text})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := a.handlePluginChannel(context.Background(), p, "sessions/send", params)
	if err != nil {
		t.Fatalf("sessions/send: %v", err)
	}
	result, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("sessions/send 返回值类型 %T", raw)
	}
	id, ok := result["messageId"].(int64)
	if !ok || id <= 0 {
		t.Fatalf("sessions/send 没有返回 messageId：%#v", result)
	}
	return id
}

// updatePluginMessage 用插件身份改写一条消息。
func updatePluginMessage(t *testing.T, a *App, plugin, convID string, messageID int64, text string) (any, error) {
	t.Helper()
	p := pluginWithGrants(plugin, plugins.GrantSessionsWrite)
	params, err := json.Marshal(map[string]any{
		"id":        convID,
		"messageId": messageID,
		"text":      text,
	})
	if err != nil {
		t.Fatal(err)
	}
	return a.handlePluginChannel(context.Background(), p, "sessions/update", params)
}

// TestSessionsSendReturnsMessageID 检查 send 先把消息落库并回传主键，
// update 才能据此原地改写。
func TestSessionsSendReturnsMessageID(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	a.Chat = NewConversation()
	if err := a.ChatStore.CreateConversation(a.Chat); err != nil {
		t.Fatal(err)
	}

	id := sendPluginMessage(t, a, "demo", a.Chat.ID, "[进行中] 正在生成报告…")
	if _, err := updatePluginMessage(t, a, "demo", a.Chat.ID, id, "[完成] 报告已生成 http://127.0.0.1:1234/a.html"); err != nil {
		t.Fatalf("sessions/update: %v", err)
	}

	// 内存里立刻可见。
	if got := a.Chat.Messages[0].Text; !strings.HasPrefix(got, "[完成]") {
		t.Fatalf("内存正文没有更新：%q", got)
	}
	// 也落库了。
	reloaded, err := a.ChatStore.ConversationByID(a.Chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Messages[0].Text; !strings.HasPrefix(got, "[完成]") {
		t.Fatalf("库里的正文没有更新：%q", got)
	}
}

// TestSessionsUpdateRejectsForeignMessage 检查插件不能改别的插件写的消息。
func TestSessionsUpdateRejectsForeignMessage(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	a.Chat = NewConversation()
	if err := a.ChatStore.CreateConversation(a.Chat); err != nil {
		t.Fatal(err)
	}
	id := sendPluginMessage(t, a, "owner", a.Chat.ID, "原始正文")

	_, err := updatePluginMessage(t, a, "intruder", a.Chat.ID, id, "被篡改了")
	if err == nil {
		t.Fatal("别的插件改成功了，应当被拒绝")
	}
	channelErr, ok := err.(*pluginChannelError)
	if !ok || channelErr.Code() != "not_owner" {
		t.Fatalf("拒绝码 = %v", err)
	}
	if text := a.Chat.Messages[0].Text; text != "原始正文" {
		t.Fatalf("正文被改动了：%q", text)
	}
}

// TestSessionsUpdateRejectsUserMessage 检查插件不能改用户自己的消息。
func TestSessionsUpdateRejectsUserMessage(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	a.Chat = NewConversation()
	if err := a.ChatStore.CreateConversation(a.Chat); err != nil {
		t.Fatal(err)
	}
	user := a.Chat.Add(ChatUser, "我自己说的话", ChatDone)
	if err := a.ChatStore.AppendMessage(a.Chat, user); err != nil {
		t.Fatal(err)
	}

	if _, err := updatePluginMessage(t, a, "demo", a.Chat.ID, user.ID, "改成别的话"); err == nil {
		t.Fatal("用户消息被插件改了，应当被拒绝")
	}
	if text := a.Chat.Messages[0].Text; text != "我自己说的话" {
		t.Fatalf("用户正文被改动了：%q", text)
	}
}

// TestSessionsUpdateRejectsUnknownMessage 检查不存在的 messageId 报找不到。
func TestSessionsUpdateRejectsUnknownMessage(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	a.Chat = NewConversation()
	if err := a.ChatStore.CreateConversation(a.Chat); err != nil {
		t.Fatal(err)
	}
	if _, err := updatePluginMessage(t, a, "demo", a.Chat.ID, 9999, "无主正文"); err == nil {
		t.Fatal("不存在的消息被更新了，应当报错")
	}
}

// TestSessionsUpdateShelved 检查会话不在前台时改库同样生效，且仍校验来源。
func TestSessionsUpdateShelved(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	conv := NewConversation()
	if err := a.ChatStore.CreateConversation(conv); err != nil {
		t.Fatal(err)
	}
	// 直接写库造一条插件消息，模拟「会话不在前台」。
	msg := &ChatMessage{Role: ChatUser, Text: "[进行中] 稍后更新", Status: ChatDone, Source: "plugin:demo"}
	shelf := &Conversation{ID: conv.ID}
	if err := a.ChatStore.AppendMessage(shelf, msg); err != nil {
		t.Fatal(err)
	}

	if _, err := updatePluginMessage(t, a, "demo", conv.ID, msg.ID, "[完成] 已更新"); err != nil {
		t.Fatalf("shelved 更新失败：%v", err)
	}
	reloaded, err := a.ChatStore.ConversationByID(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Messages[0].Text; got != "[完成] 已更新" {
		t.Fatalf("库里的正文 = %q", got)
	}

	// 换一个插件名再改同一条，必须被拒绝。
	if _, err := updatePluginMessage(t, a, "other", conv.ID, msg.ID, "篡改"); err == nil {
		t.Fatal("别的插件改成功了，应当被拒绝")
	}
}

// TestSessionMetrics 检查指标从消息结构正确反推：token 取最后一条助手消息，
// 轮数与工具数从 Parts 算。
func TestSessionMetrics(t *testing.T) {
	conv := NewConversation()
	user := conv.Add(ChatUser, "问", ChatDone)
	_ = user
	assistant := conv.Add(ChatAssistant, "答", ChatDone)
	assistant.Usage = UsageInfo{InputTokens: 100, CacheReadTokens: 900, OutputTokens: 50}
	// 两轮：第一轮一次工具调用，第二轮正文。
	assistant.Parts = []chat.Part{
		{Kind: chat.PartText, Round: 0, Text: "先看看"},
		{Kind: chat.PartTool, Round: 0, Tool: &chat.ToolCall{Name: "read"}},
		{Kind: chat.PartTool, Round: 0, Tool: &chat.ToolCall{Name: "grep"}},
		{Kind: chat.PartText, Round: 1, Text: "结论"},
	}

	m := buildSessionMetrics(conv, 42)
	if m.ContextPercent != 42 {
		t.Fatalf("contextPercent = %d", m.ContextPercent)
	}
	if m.InputTokens != 1000 || m.OutputTokens != 50 {
		t.Fatalf("本轮用量 = %d/%d", m.InputTokens, m.OutputTokens)
	}
	if m.CacheHitPercent != 90 {
		t.Fatalf("缓存命中 = %d", m.CacheHitPercent)
	}
	if m.Rounds != 2 {
		t.Fatalf("轮数 = %d, want 2", m.Rounds)
	}
	if m.ToolCalls != 2 {
		t.Fatalf("工具数 = %d, want 2", m.ToolCalls)
	}
	if m.SessionInput != 1000 || m.SessionOutput != 50 {
		t.Fatalf("会话累计 = %d/%d", m.SessionInput, m.SessionOutput)
	}
}

// TestSessionMetricsEmpty 检查没有助手消息时指标为零，不编数字。
func TestSessionMetricsEmpty(t *testing.T) {
	conv := NewConversation()
	conv.Add(ChatUser, "只有提问", ChatDone)
	m := buildSessionMetrics(conv, 0)
	if m.InputTokens != 0 || m.OutputTokens != 0 || m.Rounds != 0 || m.ToolCalls != 0 {
		t.Fatalf("空会话指标 = %+v", m)
	}
}

// TestSessionsReadIncludesMetrics 检查 sessions/read 对前台会话返回指标，
// 对不在前台的会话不返回（那些数字对不上号）。
func TestSessionsReadIncludesMetrics(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	a.Chat = NewConversation()
	if err := a.ChatStore.CreateConversation(a.Chat); err != nil {
		t.Fatal(err)
	}
	user := a.Chat.Add(ChatUser, "问", ChatDone)
	if err := a.ChatStore.AppendMessage(a.Chat, user); err != nil {
		t.Fatal(err)
	}
	assistant := a.Chat.Add(ChatAssistant, "答", ChatDone)
	assistant.Usage = UsageInfo{InputTokens: 200, OutputTokens: 30}
	assistant.Parts = []chat.Part{{Kind: chat.PartText, Round: 0, Text: "答"}}
	if err := a.ChatStore.AppendMessage(a.Chat, assistant); err != nil {
		t.Fatal(err)
	}

	p := pluginWithGrants("demo", plugins.GrantSessionsRead)
	params, _ := json.Marshal(map[string]any{"id": a.Chat.ID})
	raw, err := a.handlePluginChannel(context.Background(), p, "sessions/read", params)
	if err != nil {
		t.Fatal(err)
	}
	detail, ok := raw.(pluginSessionDetail)
	if !ok {
		t.Fatalf("返回值类型 %T", raw)
	}
	if detail.Metrics == nil {
		t.Fatal("前台会话应当有指标")
	}
	if detail.Metrics.InputTokens != 200 || detail.Metrics.OutputTokens != 30 {
		t.Fatalf("指标 = %+v", detail.Metrics)
	}

	// 另一个不在前台的会话：没有指标。
	other := NewConversation()
	if err := a.ChatStore.CreateConversation(other); err != nil {
		t.Fatal(err)
	}
	params, _ = json.Marshal(map[string]any{"id": other.ID})
	raw, err = a.handlePluginChannel(context.Background(), p, "sessions/read", params)
	if err != nil {
		t.Fatal(err)
	}
	if otherDetail := raw.(pluginSessionDetail); otherDetail.Metrics != nil {
		t.Fatalf("非前台会话不该有指标：%+v", otherDetail.Metrics)
	}
}
