package app

import (
	"context"
	"strings"
	"testing"
)

// zzMoreCmdChat 构造一条带一对问答的会话。
func zzMoreCmdChat() *Conversation {
	conv := NewConversation()
	conv.Add(ChatUser, "问题", ChatDone)
	conv.Add(ChatAssistant, "回答", ChatDone)
	return conv
}

// TestCompactTranscript 检查记录里跳过本地提示与失败消息、分别标注
// 用户与助手，并把工具调用写成带参数与结果的片段。
func TestCompactTranscript(t *testing.T) {
	a := &App{Chat: nil}
	if got := a.compactTranscript(); got != "" {
		t.Fatalf("nil chat transcript %q", got)
	}

	conv := NewConversation()
	conv.Add(ChatUser, "用户问题", ChatDone)
	conv.Add(ChatLocal, "本地提示", ChatDone)
	conv.Add(ChatAssistant, "失败的回复", ChatFailed)
	assistant := conv.Add(ChatAssistant, "助手回答", ChatDone)
	assistant.Parts = []ChatPart{
		{Kind: PartTool, Tool: &ToolCall{Name: "bash", Arguments: `{"command":"ls"}`, Result: "main.go"}},
		{Kind: PartTool, Tool: &ToolCall{Name: "read_file", Arguments: "{}"}},
		{Kind: PartText, Text: "正文"},
	}
	a.Chat = conv

	got := a.compactTranscript()
	for _, want := range []string{"用户：用户问题", "助手：助手回答", "[工具 bash {\"command\":\"ls\"} → main.go]"} {
		if !strings.Contains(got, want) {
			t.Fatalf("transcript missing %q: %q", want, got)
		}
	}
	if strings.Contains(got, "本地提示") || strings.Contains(got, "失败的回复") {
		t.Fatalf("transcript kept skipped rows: %q", got)
	}
	if strings.Contains(got, "read_file") {
		t.Fatalf("transcript kept a tool without a result: %q", got)
	}
	if strings.HasPrefix(got, "\n") || strings.HasSuffix(got, "\n") {
		t.Fatalf("transcript not trimmed: %q", got)
	}

	// 超长正文截断到上限，并带省略号。
	long := strings.Repeat("长", 6050)
	conv2 := NewConversation()
	conv2.Add(ChatUser, long, ChatDone)
	a.Chat = conv2
	got = a.compactTranscript()
	if !strings.Contains(got, strings.Repeat("长", 6000)+"…") {
		t.Fatalf("long transcript not truncated at 6000 runes: %d runes", len([]rune(got)))
	}
}

// TestFinishCompactAbandonedConversation 检查结果到达时会话已经切换
// 时直接丢弃全局收尾，只把结果写进它自己的会话。
func TestFinishCompactAbandonedConversation(t *testing.T) {
	a := &App{Chat: NewConversation(), Busy: true, Stopping: true}
	other := NewConversation()
	canceled := false
	a.StreamCancel = func() { canceled = true }
	m := &ChatMessage{Role: ChatLocal, Status: ChatStreaming}
	a.finishCompact(other, m, 12, "摘要", nil)
	if !a.Busy || !a.Stopping {
		t.Fatalf("mismatched finish must leave busy flags alone: busy=%v stopping=%v", a.Busy, a.Stopping)
	}
	if canceled || a.StreamCancel == nil {
		t.Fatal("mismatched finish must not cancel the new conversation's stream")
	}
	if a.Chat.Summary != "" || a.Chat.SummaryAt != 0 {
		t.Fatalf("abandoned summary written to the foreground chat: %q at %d", a.Chat.Summary, a.Chat.SummaryAt)
	}
	// 后台会话自己的摘要仍然写回。
	if other.Summary != "摘要" || other.SummaryAt != 12 {
		t.Fatalf("background summary = %q at %d", other.Summary, other.SummaryAt)
	}
	if m.Status != ChatDone {
		t.Fatalf("background message status = %v", m.Status)
	}
	a.StreamCancel = nil
}

// TestFinishCompactSummaryBranches 检查摘要为空、错误与成功三条收尾
// 路径写回的消息状态。
func TestFinishCompactSummaryBranches(t *testing.T) {
	// 生产路径在发起压缩时一定把 StreamMsg 指向这条占位消息，收尾靠它
	// 判断「这一流是否还属于本次压缩」。测试要照做，否则会被当成已在后台
	// 收尾的会话。
	a := &App{Chat: zzMoreCmdChat()}
	a.Busy = true
	m := a.Chat.Add(ChatLocal, "正在压缩上下文…", ChatStreaming)
	a.StreamMsg = m

	a.finishCompact(a.Chat, m, 1, "   ", nil)
	if m.Status != ChatFailed || m.Error != "模型没有返回摘要。" {
		t.Fatalf("empty summary %+v", m)
	}

	a.Busy = true
	m2 := a.Chat.Add(ChatLocal, "正在压缩上下文…", ChatStreaming)
	a.StreamMsg = m2
	a.finishCompact(a.Chat, m2, 1, "", errZZMore("boom"))
	if m2.Status != ChatFailed || m2.Error != "压缩失败：boom" {
		t.Fatalf("failed summary %+v", m2)
	}

	a.Busy = true
	m3 := a.Chat.Add(ChatLocal, "正在压缩上下文…", ChatStreaming)
	a.StreamMsg = m3
	a.finishCompact(a.Chat, m3, 2, "  压缩后的摘要  ", nil)
	if m3.Status != ChatDone || !strings.Contains(m3.Text, "已压缩此前对话") || !strings.Contains(m3.Text, "压缩后的摘要") {
		t.Fatalf("done summary %+v", m3)
	}
	if a.Chat.Summary != "压缩后的摘要" || a.Chat.SummaryAt != 2 {
		t.Fatalf("summary state %q at %d", a.Chat.Summary, a.Chat.SummaryAt)
	}
	if a.Busy || a.Stopping {
		t.Fatalf("busy=%v stopping=%v", a.Busy, a.Stopping)
	}
}

// errZZMore 是一个可读的错误值，避免为此引入 fmt。
type errZZMore string

func (e errZZMore) Error() string { return string(e) }

// zzMoreClosedStore 返回一个已关闭的内存库，用来制造写入失败。
func zzMoreClosedStore(t *testing.T) *ChatStore {
	t.Helper()
	store, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	return store
}

// TestFinishCompactStoreFailures 检查 store 在写入摘要时失败，错误停在
// ChatError 上而收尾不被中断。
func TestFinishCompactStoreFailures(t *testing.T) {
	a := &App{Chat: zzMoreCmdChat(), ChatStore: zzMoreClosedStore(t)}
	a.Busy = true
	m := a.Chat.Add(ChatLocal, "正在压缩上下文…", ChatStreaming)
	a.StreamMsg = m

	a.finishCompact(a.Chat, m, 1, "摘要", nil)
	if a.ChatError == "" {
		t.Fatal("store failure not surfaced")
	}
	if a.Chat.Summary != "摘要" || m.Status != ChatDone {
		t.Fatalf("summary %q status %q", a.Chat.Summary, m.Status)
	}
	if a.StreamMsg != nil || a.Busy {
		t.Fatalf("stream state %v busy=%v", a.StreamMsg, a.Busy)
	}
}

// TestStartCompactStoreFailure 检查写入「正在压缩」进度行时 store 失败，
// 错误可见，请求仍继续并写完摘要；思考增量不进入摘要。
func TestStartCompactStoreFailure(t *testing.T) {
	a := &App{
		Chat:      zzMoreCmdChat(),
		Level:     1,
		ChatStore: zzMoreClosedStore(t),
	}
	a.Providers = []ProviderConfig{{
		Name:     "P",
		ID:       "p",
		Protocol: ProtocolOpenAIChat,
		Models:   []ModelConfig{{Name: "M", ID: "m", Output: 2048, Efforts: []string{"低", "中"}}},
	}}
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		if req.System != compactSystemPrompt {
			t.Errorf("compact system prompt = %q", req.System)
		}
		if len(req.Tools) != 0 {
			t.Errorf("compact carried %d tools", len(req.Tools))
		}
		if req.Level != 0 || !req.NoThinking || !req.DisableCache {
			t.Errorf("compact level=%d noThinking=%v disableCache=%v", req.Level, req.NoThinking, req.DisableCache)
		}
		if len(req.History) != 1 || req.History[0].Role != ChatUser {
			t.Errorf("compact history %+v", req.History)
		}
		emit(StreamEvent{Kind: StreamThinking, Text: "思考不进摘要"})
		emit(StreamEvent{Kind: StreamText, Text: "摘要正文"})
		return nil
	}

	a.startCompact()
	if a.Busy || a.Stopping {
		t.Fatalf("busy=%v stopping=%v", a.Busy, a.Stopping)
	}
	if a.ChatError == "" {
		t.Fatal("store failure not surfaced")
	}
	if a.Chat.Summary != "摘要正文" {
		t.Fatalf("summary %q", a.Chat.Summary)
	}
	if a.StreamCancel != nil {
		t.Fatal("stream cancel left installed")
	}
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	if last.Status != ChatDone || !strings.Contains(last.Text, "摘要正文") {
		t.Fatalf("compact row %+v", last)
	}
}
