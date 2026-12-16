package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

// zzMoreSuggestionServer 起一个本地 SSE 服务：handler 返回要写进流的文本。
// 只监听回环地址，测试结束即关闭。
func zzMoreSuggestionServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) StreamRequest {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(handler))
	t.Cleanup(srv.Close)
	return StreamRequest{Provider: ProviderConfig{
		Name: "P", ID: "p", Protocol: ProtocolOpenAIChat, BaseURL: srv.URL, APIKey: "k",
	}}
}

// zzMoreSSE 写一条 data 事件。
func zzMoreSSE(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = w.Write([]byte("data: " + body + "\n\n"))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// zzMoreSSEStatus 写一条带状态码的 data 事件，用于失败响应。
func zzMoreSSEStatus(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// TestCollectSuggestion 检查流式收集：跳过思考增量、攒够上限主动结束、
// 取消被当作正常截断，其他错误照常返回，并整理模型输出。
func TestCollectSuggestion(t *testing.T) {
	req := zzMoreSuggestionServer(t, func(w http.ResponseWriter, r *http.Request) {
		zzMoreSSE(w, `{"choices":[{"delta":{"reasoning_content":"思考"}}]}`)
		zzMoreSSE(w, `{"choices":[{"delta":{"content":"  预测：继续修改  "}}]}`)
		zzMoreSSE(w, "[DONE]")
	})
	text, err := CollectSuggestion(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if text != "继续修改" {
		t.Fatalf("collected %q", text)
	}

	// 超过上限时主动取消，取消错误不算失败，结果截到上限并带省略号。
	long := strings.Repeat("长", suggestionMaxRunes*2)
	req = zzMoreSuggestionServer(t, func(w http.ResponseWriter, r *http.Request) {
		zzMoreSSE(w, `{"choices":[{"delta":{"content":"`+long+`"}}]}`)
		<-r.Context().Done()
	})
	text, err = CollectSuggestion(context.Background(), req)
	if err != nil {
		t.Fatalf("capped stream error %v", err)
	}
	runes := []rune(text)
	if len(runes) != suggestionMaxRunes+1 || runes[len(runes)-1] != '…' {
		t.Fatalf("capped result %d runes", len(runes))
	}

	// 请求本身失败时把错误交回调用方。
	req = zzMoreSuggestionServer(t, func(w http.ResponseWriter, r *http.Request) {
		zzMoreSSEStatus(w, http.StatusInternalServerError, `{"error":{"message":"boom"}}`)
	})
	if _, err := CollectSuggestion(context.Background(), req); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("stream failure %v", err)
	}
}

// TestSuggestionHistoryBoundaries 检查没有会话、摘要点之前的内容被跳过、
// 空正文被跳过、超预算时停止，以及只剩助手轮时报告没有历史。
func TestSuggestionHistoryBoundaries(t *testing.T) {
	a := &App{}
	if _, ok := a.suggestionHistory(); ok {
		t.Fatal("nil chat reported history")
	}

	conv := NewConversation()
	oldUser := conv.Add(ChatUser, "很久以前", ChatDone)
	oldUser.ID = 1
	conv.Add(ChatAssistant, "很早的回答", ChatDone).ID = 2
	conv.SummaryAt = 2
	conv.Add(ChatAssistant, "   ", ChatDone)
	conv.Add(ChatUser, "新的问题", ChatDone)

	a.Chat = conv
	history, ok := a.suggestionHistory()
	if !ok {
		t.Fatal("no history for fresh turn")
	}
	if len(history) != 1 || history[0].Role != ChatUser || !strings.Contains(history[0].Text, "新的问题") {
		t.Fatalf("history %+v", history)
	}

	// 只有助手轮时，去掉开头非用户轮后为空。
	only := NewConversation()
	only.Add(ChatAssistant, "孤立的回答", ChatDone)
	a.Chat = only
	if _, ok := a.suggestionHistory(); ok {
		t.Fatal("assistant-only history reported usable")
	}

	// 单条超预算的消息仍会被收下（首条不因预算被丢），并保留末尾片段。
	big := NewConversation()
	big.Add(ChatUser, strings.Repeat("长", suggestionHistoryRunes+10), ChatDone)
	a.Chat = big
	history, ok = a.suggestionHistory()
	if !ok || len(history) != 1 {
		t.Fatalf("oversized first message dropped: %+v ok=%v", history, ok)
	}
	wantTail := "…" + strings.Repeat("长", suggestionMessageRunes)
	if !strings.Contains(history[0].Text, wantTail) || strings.Contains(history[0].Text, strings.Repeat("长", suggestionMessageRunes+1)) {
		t.Fatalf("oversized message truncation mismatch: len=%d", len([]rune(history[0].Text)))
	}

	// 预算耗尽后停止追加更早的消息。
	many := NewConversation()
	for i := 0; i < 4; i++ {
		many.Add(ChatUser, strings.Repeat("字", suggestionMessageRunes), ChatDone)
		many.Add(ChatAssistant, strings.Repeat("答", suggestionMessageRunes), ChatDone)
	}
	a.Chat = many
	history, ok = a.suggestionHistory()
	if !ok {
		t.Fatal("no history for long chat")
	}
	total := 0
	for _, m := range history {
		total += len([]rune(m.Text))
	}
	if total > suggestionHistoryRunes {
		t.Fatalf("history total %d over budget %d", total, suggestionHistoryRunes)
	}
}

// TestTruncateSuggestionText 检查短文本原样返回，长文本保留末尾并加
// 前缀省略号。
func TestTruncateSuggestionText(t *testing.T) {
	if got := truncateSuggestionText("短的", 10); got != "短的" {
		t.Fatalf("short text %q", got)
	}
	got := truncateSuggestionText("abcdef", 3)
	if got != "…def" {
		t.Fatalf("truncated text %q", got)
	}
}

// TestSuggestionVisibleGuards 检查不显示的几类状态：附件、子代理会话、
// 忙碌、编辑中，以及预测不属于当前会话或回合。
func TestSuggestionVisibleGuards(t *testing.T) {
	base := func() *App {
		a := &App{
			Doc:         richtext.NewDocument(richtext.NewText("")),
			Chat:        NewConversation(),
			SuggestNext: true,
			suggestion:  "下一步",
		}
		a.suggestionChat = a.Chat.ID
		a.suggestionEpoch = a.ChatEpoch
		return a
	}

	a := base()
	if !a.SuggestionVisible() || a.SuggestionText() != "下一步" {
		t.Fatalf("baseline not visible: %+v", a)
	}
	if a.SuggestionPending() {
		t.Fatal("idle suggestion reported pending")
	}

	a.Attachments = []Attachment{{Name: "x"}}
	if a.SuggestionVisible() {
		t.Fatal("attachment did not hide the suggestion")
	}
	a.Attachments = nil

	a.Busy = true
	if a.SuggestionVisible() {
		t.Fatal("busy did not hide the suggestion")
	}
	a.Busy = false

	a.EditingKey = 3
	if a.SuggestionVisible() {
		t.Fatal("editing did not hide the suggestion")
	}
	a.EditingKey = 0

	a.Chat.ParentID = "parent"
	if a.SuggestionVisible() {
		t.Fatal("subagent Conversation showed a suggestion")
	}
	a.Chat.ParentID = ""

	a.Doc.SetText(richtext.NewText("草稿"))
	if a.SuggestionVisible() {
		t.Fatal("draft did not hide the suggestion")
	}
	a.Doc.SetText(richtext.NewText(""))
	if !a.SuggestionVisible() {
		t.Fatal("cleared draft hid the suggestion")
	}

	a.ChatEpoch = 8
	if a.SuggestionVisible() {
		t.Fatal("stale epoch showed a suggestion")
	}
	a.ChatEpoch = 0
	a.suggestionChat = "other"
	if a.SuggestionVisible() {
		t.Fatal("stale Conversation showed a suggestion")
	}
}

// TestSuggestionPendingText 检查生成中的预测显示为 pending 且不可采纳。
func TestSuggestionPendingText(t *testing.T) {
	a := &App{
		Doc:               richtext.NewDocument(richtext.NewText("")),
		Chat:              NewConversation(),
		SuggestNext:       true,
		suggestionPending: true,
	}
	a.suggestionChat = a.Chat.ID
	a.suggestionEpoch = a.ChatEpoch

	if !a.SuggestionPending() {
		t.Fatal("pending not reported")
	}
	if got := a.SuggestionText(); got != "" {
		t.Fatalf("pending text %q", got)
	}
	if a.AcceptSuggestion() {
		t.Fatal("pending suggestion accepted")
	}
}

// TestAcceptSuggestionNoDoc 检查没有文档时不采纳预测。
func TestAcceptSuggestionNoDoc(t *testing.T) {
	a := &App{Chat: NewConversation(), Doc: nil}
	if a.AcceptSuggestion() {
		t.Fatal("accepted without a document")
	}
}

// TestSuggestLatest 检查重新开启预测时立即补一条：没有会话、忙碌、
// 子代理会话、没有完成回复都不生成，最后一条完成的助手回复会被采用。
func TestSuggestLatest(t *testing.T) {
	noop := func(ctx context.Context, req StreamRequest) (string, error) { return "下一步", nil }

	// startSuggestion 需要可用模型才会走到 Predict；给一个最小的提供商。
	providers := []ProviderConfig{{
		Name: "P", ID: "p", Protocol: ProtocolOpenAIChat,
		Models: []ModelConfig{{Name: "M", ID: "m", Output: 1024}},
	}}

	a := &App{Chat: nil, SuggestNext: true, Predict: noop, Providers: providers}
	a.suggestLatest()

	conv := NewConversation()
	conv.Add(ChatUser, "问题", ChatDone)
	conv.Add(ChatAssistant, "回答", ChatDone)
	a.Chat = conv
	a.Busy = true
	a.suggestLatest()
	if a.suggestionPending {
		t.Fatal("busy app started a prediction")
	}
	a.Busy = false

	conv.ParentID = "parent"
	a.suggestLatest()
	if a.suggestionPending {
		t.Fatal("subagent Conversation started a prediction")
	}
	conv.ParentID = ""

	// 回复都没完成，不生成。
	a.Chat = NewConversation()
	a.Chat.Add(ChatUser, "问题", ChatDone)
	a.Chat.Add(ChatAssistant, "进行中", ChatStreaming)
	a.suggestLatest()
	if a.suggestion != "" || a.suggestionPending {
		t.Fatalf("pending reply produced %q pending=%v", a.suggestion, a.suggestionPending)
	}

	a.Chat.Add(ChatAssistant, "   ", ChatDone)
	a.Chat.Add(ChatAssistant, "", ChatDone)
	a.suggestLatest()
	if a.suggestion != "" || a.suggestionPending {
		t.Fatalf("blank reply produced %q pending=%v", a.suggestion, a.suggestionPending)
	}

	a.Chat.Add(ChatAssistant, "完成的回答", ChatDone)
	a.suggestLatest()
	if a.suggestion != "下一步" {
		t.Fatalf("suggestion %q", a.suggestion)
	}
	if a.suggestionPending {
		t.Fatal("suggestion left pending")
	}
}

// TestStartSuggestionGuards 检查启动预测的拒绝条件：关闭开关、没有
// 生成器、没有会话、消息不是完成的回复、没有提供商、没有可用历史。
func TestStartSuggestionGuards(t *testing.T) {
	ok := func(ctx context.Context, req StreamRequest) (string, error) { return "下一步", nil }
	newApp := func() *App {
		a := &App{
			Doc:         richtext.NewDocument(richtext.NewText("")),
			Chat:        NewConversation(),
			SuggestNext: true,
			Predict:     ok,
		}
		a.Providers = []ProviderConfig{{
			Name: "P", ID: "p", Protocol: ProtocolOpenAIChat,
			Models: []ModelConfig{{Name: "M", ID: "m", Output: 4096}},
		}}
		a.Chat.Add(ChatUser, "问题", ChatDone)
		a.Chat.Add(ChatAssistant, "回答", ChatDone)
		return a
	}
	m := func(a *App) *ChatMessage { return a.Chat.Messages[len(a.Chat.Messages)-1] }

	a := newApp()
	a.SuggestNext = false
	a.startSuggestion(m(a))
	if a.suggestionPending {
		t.Fatal("disabled setting started a prediction")
	}

	a = newApp()
	a.Predict = nil
	a.startSuggestion(m(a))
	if a.suggestionPending {
		t.Fatal("nil Predict started a prediction")
	}

	a = newApp()
	a.Chat = nil
	a.startSuggestion(&ChatMessage{Status: ChatDone, Text: "回答"})
	if a.suggestionPending {
		t.Fatal("nil Conversation started a prediction")
	}

	a = newApp()
	a.startSuggestion(nil)
	if a.suggestionPending {
		t.Fatal("nil message started a prediction")
	}

	a = newApp()
	a.startSuggestion(&ChatMessage{Status: ChatStreaming, Text: "进行中"})
	if a.suggestionPending {
		t.Fatal("unfinished message started a prediction")
	}

	a = newApp()
	a.startSuggestion(&ChatMessage{Status: ChatDone, Text: "  "})
	if a.suggestionPending {
		t.Fatal("blank message started a prediction")
	}

	a = newApp()
	a.Providers = nil
	a.startSuggestion(m(a))
	if a.suggestionPending {
		t.Fatal("missing provider started a prediction")
	}

	// 历史只有助手轮，没有可用的用户轮。
	a = newApp()
	only := NewConversation()
	only.Add(ChatAssistant, "孤立回答", ChatDone)
	a.Chat = only
	a.startSuggestion(only.Messages[0])
	if a.suggestionPending {
		t.Fatal("assistant-only history started a prediction")
	}
}

// TestStartSuggestionFailureAndEmpty 检查预测失败与空结果都只清理
// pending，不写入可采纳文本，且输出预算被压到 1024。
func TestStartSuggestionFailureAndEmpty(t *testing.T) {
	newApp := func(predict PredictFunc) *App {
		a := &App{
			Doc:         richtext.NewDocument(richtext.NewText("")),
			Chat:        NewConversation(),
			SuggestNext: true,
			Predict:     predict,
		}
		a.Providers = []ProviderConfig{{
			Name: "P", ID: "p", Protocol: ProtocolOpenAIChat,
			Models: []ModelConfig{{Name: "M", ID: "m", Output: 4096}},
		}}
		a.Chat.Add(ChatUser, "问题", ChatDone)
		a.Chat.Add(ChatAssistant, "回答", ChatDone)
		return a
	}

	var gotOutput int
	a := newApp(func(ctx context.Context, req StreamRequest) (string, error) {
		gotOutput = req.Model.Output
		return "", errors.New("boom")
	})
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	a.startSuggestion(last)
	if gotOutput != 1024 {
		t.Fatalf("prediction output budget %d", gotOutput)
	}
	if a.suggestionPending || a.suggestion != "" || a.suggestionCancel != nil {
		t.Fatalf("failure left state: pending=%v text=%q", a.suggestionPending, a.suggestion)
	}

	a = newApp(func(ctx context.Context, req StreamRequest) (string, error) {
		return "", nil
	})
	last = a.Chat.Messages[len(a.Chat.Messages)-1]
	a.startSuggestion(last)
	if a.suggestionPending || a.suggestion != "" {
		t.Fatalf("empty result left state: pending=%v text=%q", a.suggestionPending, a.suggestion)
	}
}

// TestStartSuggestionStaleResult 检查旧序号的预测结果回来时不写回。
func TestStartSuggestionStaleResult(t *testing.T) {
	a := &App{
		Doc:         richtext.NewDocument(richtext.NewText("")),
		Chat:        NewConversation(),
		SuggestNext: true,
	}
	a.Providers = []ProviderConfig{{
		Name: "P", ID: "p", Protocol: ProtocolOpenAIChat,
		Models: []ModelConfig{{Name: "M", ID: "m"}},
	}}
	a.Chat.Add(ChatUser, "问题", ChatDone)
	a.Chat.Add(ChatAssistant, "回答", ChatDone)
	// 生成过程中又清空了一次预测（如切换会话），旧序号的结果必须被丢掉。
	a.Predict = func(ctx context.Context, req StreamRequest) (string, error) {
		a.clearSuggestion()
		return "过期的预测", nil
	}
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	a.startSuggestion(last)
	if a.suggestion != "" || a.suggestionPending {
		t.Fatalf("stale result written: %q pending=%v", a.suggestion, a.suggestionPending)
	}
}
