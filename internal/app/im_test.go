package app

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"jagent/internal/chat"
	"jagent/internal/config"
	"jagent/internal/im"
	"jagent/internal/llm"
)

// fakeIMAdapter 是测试用的通道适配器：记录发出的回复，默认阻塞收件循环。
type fakeIMAdapter struct {
	mu      sync.Mutex
	sent    []im.Outbound
	release chan struct{}
}

// Platform 实现 im.Adapter。
func (f *fakeIMAdapter) Platform() im.Platform { return im.PlatformTelegram }

// Start 实现 im.Adapter：阻塞到 ctx 结束，由测试直接调 handle 推消息。
func (f *fakeIMAdapter) Start(ctx context.Context, out chan<- im.Inbound) error {
	select {
	case <-ctx.Done():
	case <-f.release:
	}
	return nil
}

// Send 实现 im.Adapter。
func (f *fakeIMAdapter) Send(_ context.Context, msg im.Outbound) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, msg)
	return nil
}

// lastSent 返回最近一条发出的回复。
func (f *fakeIMAdapter) lastSent() (im.Outbound, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) == 0 {
		return im.Outbound{}, false
	}
	return f.sent[len(f.sent)-1], true
}

// newIMTestApp 构造一个带临时库与假模型的 App，供 IM 回合测试用。
func newIMTestApp(t *testing.T) (*App, *fakeIMAdapter) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := NewApp()
	a.HomeDir = home
	a.WorkspaceRoot = t.TempDir()
	a.Providers = []config.Provider{{
		ID:       "test",
		Name:     "测试",
		Protocol: config.ProtocolOpenAIChat,
		APIKey:   "k",
		Models:   []config.Model{{ID: "m", Name: "m"}},
	}}
	a.Model = 0
	a.Level = 0
	a.SuggestNext = false
	a.Clipboard = func(string) {}

	// 假模型：第一轮返回固定文本，不调用工具。
	a.Stream = func(ctx context.Context, req llm.Request, emit func(llm.Event)) error {
		emit(llm.Event{Kind: llm.EventText, Text: "这是通道回复"})
		emit(llm.Event{Kind: llm.EventUsage, Usage: chat.UsageInfo{OutputTokens: 4}})
		return nil
	}

	store, err := OpenChatStore(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a.ChatStore = store

	adapter := &fakeIMAdapter{release: make(chan struct{})}
	a.IM = im.NewManager(nil)
	// 让 Manager 认得这个适配器，reply 才能取到。
	a.IM.RegisterForTest("主 Bot", adapter)
	t.Cleanup(func() { close(adapter.release) })
	return a, adapter
}

// TestIMBridgeTurnProducesReply 验证消息进来跑完回合后，回复发回聊天，
// 且用户消息标成 im: 来源。
func TestIMBridgeTurnProducesReply(t *testing.T) {
	a, adapter := newIMTestApp(t)
	bridge := newIMBridge(a)

	in := im.Inbound{
		Platform:  im.PlatformTelegram,
		Account:   "主 Bot",
		ChatID:    "42",
		UserID:    "42",
		UserName:  "小明",
		Text:      "你好",
		MessageID: "7",
		At:        time.Now(),
	}
	bridge.runTurn(in)

	sent, ok := adapter.lastSent()
	if !ok {
		t.Fatal("没有发出回复")
	}
	if sent.ChatID != "42" {
		t.Fatalf("回复目标 = %q", sent.ChatID)
	}
	if !strings.Contains(sent.Text, "这是通道回复") {
		t.Fatalf("回复正文 = %q", sent.Text)
	}

	// 会话里的用户消息必须标成 im: 来源，而且能进模型历史。
	conv, err := bridge.conversationFor(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(conv.Messages) < 2 {
		t.Fatalf("消息数 = %d", len(conv.Messages))
	}
	if conv.Messages[0].Source != "im:telegram" {
		t.Fatalf("来源 = %q", conv.Messages[0].Source)
	}
	history := imHistory(conv)
	if len(history) != 2 {
		t.Fatalf("历史条数 = %d，期望 2", len(history))
	}
	if history[0].Text != "你好" {
		t.Fatalf("历史首条 = %q", history[0].Text)
	}
}

// TestIMBridgeReusesConversation 验证同一聊天复用同一条会话。
func TestIMBridgeReusesConversation(t *testing.T) {
	a, _ := newIMTestApp(t)
	bridge := newIMBridge(a)
	in := im.Inbound{Platform: im.PlatformTelegram, Account: "主 Bot", ChatID: "42", UserID: "42", UserName: "小明", Text: "a", At: time.Now()}

	first, err := bridge.conversationFor(in)
	if err != nil {
		t.Fatal(err)
	}
	second, err := bridge.conversationFor(in)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID {
		t.Fatalf("会话没有复用：%s vs %s", first.ID, second.ID)
	}

	// 换个聊天要新建。
	other := in
	other.ChatID = "99"
	other.UserName = "小红"
	third, err := bridge.conversationFor(other)
	if err != nil {
		t.Fatal(err)
	}
	if third.ID == first.ID {
		t.Fatal("不同聊天不该复用同一会话")
	}
}

// TestIMToolSpecsReadOnly 验证 IM 工具集裁掉了写盘与命令类工具。
func TestIMToolSpecsReadOnly(t *testing.T) {
	a, _ := newIMTestApp(t)
	specs := a.imToolSpecs(true)
	if len(specs) == 0 {
		t.Fatal("只读工具集不能为空（至少应有读文件之类）")
	}
	for _, spec := range specs {
		risk := a.ToolRiskOf(&ToolCall{Name: spec.Name}, spec)
		if needsApprovalForIM(risk) {
			t.Errorf("工具 %s 的风险 %v 不该出现在 IM 工具集里", spec.Name, risk)
		}
	}
	// 确认写文件类工具确实被排除了。
	for _, spec := range specs {
		if spec.Name == "write_file" || spec.Name == "bash" || spec.Name == "edit_file" {
			t.Errorf("危险工具 %s 不该下发", spec.Name)
		}
	}
}

// TestIMBridgeWithoutProvider 验证没有模型时回复一条明确提示而不是静默失败。
func TestIMBridgeWithoutProvider(t *testing.T) {
	a, adapter := newIMTestApp(t)
	a.Providers = nil
	a.Model = 0
	bridge := newIMBridge(a)
	bridge.runTurn(im.Inbound{
		Platform: im.PlatformTelegram, Account: "主 Bot", ChatID: "42",
		UserID: "42", Text: "在吗", At: time.Now(),
	})
	sent, ok := adapter.lastSent()
	if !ok {
		t.Fatal("没有发出提示")
	}
	if !strings.Contains(sent.Text, "模型") {
		t.Fatalf("提示文案 = %q", sent.Text)
	}
}

// TestIMConversationTitle 验证标题稳定可找回。
func TestIMConversationTitle(t *testing.T) {
	in := im.Inbound{Platform: im.PlatformWeixin, Account: "微信主号", UserName: "爱丽丝", ChatID: "wxid_a"}
	got := imConversationTitle(in)
	if !strings.Contains(got, "微信") || !strings.Contains(got, "微信主号") || !strings.Contains(got, "爱丽丝") {
		t.Fatalf("标题 = %q", got)
	}
	// 没有昵称时退回 chat id。
	in.UserName = ""
	if got := imConversationTitle(in); !strings.Contains(got, "wxid_a") {
		t.Fatalf("无昵称标题 = %q", got)
	}
}

// TestFinishIMMessage 覆盖三种收尾状态。
func TestFinishIMMessage(t *testing.T) {
	cases := []struct {
		err    error
		status ChatStatus
	}{
		{nil, ChatDone},
		{context.Canceled, ChatStopped},
		{context.DeadlineExceeded, ChatStopped},
	}
	for _, c := range cases {
		m := &ChatMessage{Role: ChatAssistant, Text: "x"}
		finishIMMessage(m, c.err)
		if m.Status != c.status {
			t.Errorf("err=%v status=%q，期望 %q", c.err, m.Status, c.status)
		}
	}
	m := &ChatMessage{Role: ChatAssistant, Text: "x"}
	finishIMMessage(m, errTestPlain)
	if m.Status != ChatFailed || m.Error == "" {
		t.Fatalf("普通错误 status=%q error=%q", m.Status, m.Error)
	}
}

// TestIMHistoryFiltersIncomplete 验证进行中与空消息不进历史。
func TestIMHistoryFiltersIncomplete(t *testing.T) {
	conv := NewConversation()
	conv.Add(ChatUser, "完整", ChatDone)
	streaming := conv.Add(ChatAssistant, "半截", ChatStreaming)
	_ = streaming
	conv.Add(ChatAssistant, "   ", ChatDone)
	conv.Add(ChatLocal, "本地提示", ChatDone)

	history := imHistory(conv)
	if len(history) != 1 {
		t.Fatalf("历史条数 = %d，期望只留 1 条完整用户消息", len(history))
	}
	if history[0].Text != "完整" {
		t.Fatalf("历史 = %q", history[0].Text)
	}
}

// errTestPlain 是测试用的普通错误。
var errTestPlain = errPlain{}

// errPlain 实现 error。
type errPlain struct{}

// Error 实现 error。
func (errPlain) Error() string { return "普通错误" }
