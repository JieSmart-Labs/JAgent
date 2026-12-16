package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"jagent/internal/chat"
	"jagent/internal/config"
	"jagent/internal/sse"
	"jagent/internal/tool"
)

// streamTestProvider points a provider at a test server.
func streamTestProvider(protocol, baseURL string) config.Provider {
	return config.Provider{
		Name:     "Test",
		ID:       "test",
		Protocol: protocol,
		BaseURL:  baseURL,
		APIKey:   "sk-test",
	}
}

func streamTestModel(id string) config.Model {
	return config.Model{Name: id, ID: id, Context: 200000, Output: 8192, Efforts: []string{"低", "中", "高", "极高"}}
}

func streamTestRequest(protocol, baseURL, model string, history []chat.Message) Request {
	return Request{
		Provider: streamTestProvider(protocol, baseURL),
		Model:    streamTestModel(model),
		Level:    2,
		History:  history,
	}
}

// eventSink collects a stream's events for an assertion.
type eventSink struct {
	text      strings.Builder
	thinking  strings.Builder
	signature strings.Builder
	starts    []Event
	args      map[int]string
	raw       [][]byte
	usage     chat.UsageInfo
}

func newEventSink() *eventSink {
	return &eventSink{args: map[int]string{}}
}

func (s *eventSink) emit(ev Event) {
	switch ev.Kind {
	case EventText:
		s.text.WriteString(ev.Text)
	case EventThinking:
		s.thinking.WriteString(ev.Text)
	case EventSignature:
		s.signature.WriteString(ev.Text)
	case EventToolStart:
		s.starts = append(s.starts, ev)
	case EventToolArguments:
		s.args[ev.Index] += ev.Text
	case EventRawItem:
		s.raw = append(s.raw, append([]byte(nil), ev.Raw...))
	case EventUsage:
		s.usage = s.usage.Add(ev.Usage)
	}
}

// writeEvents writes SSE events, each with its data and a blank line.
func writeEvents(w http.ResponseWriter, events ...string) {
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	for _, event := range events {
		io.WriteString(w, event)
		if flusher != nil {
			flusher.Flush()
		}
	}
}

func TestStreamOpenAIChat(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path %q", r.URL.Path)
		}
		var payload struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("payload: %v", err)
		}
		if !payload.Stream || payload.Model != "test-model" {
			t.Errorf("payload %+v", payload)
		}
		if len(payload.Messages) != 1 || payload.Messages[0].Content != "你好" {
			t.Errorf("messages %+v", payload.Messages)
		}
		writeEvents(w,
			"data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"想一想\"}}]}\n\n",
			"data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n",
			"data: {\"choices\":[{\"delta\":{\"content\":\"！\"}}]}\n\n",
			"data: [DONE]\n\n",
		)
	}))
	defer server.Close()

	sink := newEventSink()
	err := streamOpenAIChat(context.Background(),
		streamTestRequest(config.ProtocolOpenAIChat, server.URL, "test-model",
			[]chat.Message{{Role: chat.RoleUser, Text: "你好"}}),
		sink.emit)
	if err != nil {
		t.Fatal(err)
	}
	if sink.text.String() != "你好！" {
		t.Fatalf("text %q", sink.text.String())
	}
	if sink.thinking.String() != "想一想" {
		t.Fatalf("thinking %q", sink.thinking.String())
	}
}

// TestStreamOpenAIChatUsage checks the cache request knobs and the usage
// chunk that reports the cached subset.
func TestStreamOpenAIChatUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			StreamOptions struct {
				IncludeUsage bool `json:"include_usage"`
			} `json:"stream_options"`
			PromptCacheKey string `json:"prompt_cache_key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("payload: %v", err)
		}
		if !payload.StreamOptions.IncludeUsage {
			t.Errorf("stream_options %+v", payload.StreamOptions)
		}
		if payload.PromptCacheKey != "conv-1" {
			t.Errorf("prompt_cache_key %q", payload.PromptCacheKey)
		}
		writeEvents(w,
			"data: {\"choices\":[{\"delta\":{\"content\":\"好\"}}]}\n\n",
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":20,\"prompt_tokens_details\":{\"cached_tokens\":80}}}\n\n",
			"data: [DONE]\n\n",
		)
	}))
	defer server.Close()

	sink := newEventSink()
	req := streamTestRequest(config.ProtocolOpenAIChat, server.URL, "test-model",
		[]chat.Message{{Role: chat.RoleUser, Text: "你好"}})
	req.Provider.ID = "openai"
	req.CacheKey = "conv-1"
	if err := streamOpenAIChat(context.Background(), req, sink.emit); err != nil {
		t.Fatal(err)
	}
	want := chat.UsageInfo{InputTokens: 20, OutputTokens: 20, CacheReadTokens: 80}
	if sink.usage != want {
		t.Fatalf("usage %+v, want %+v", sink.usage, want)
	}
}

// TestStreamOpenAIChatUsageDeepSeek checks the hit field DeepSeek reports
// instead of prompt_tokens_details.
func TestStreamOpenAIChatUsageDeepSeek(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeEvents(w,
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":10,\"prompt_cache_hit_tokens\":60}}\n\n",
			"data: [DONE]\n\n",
		)
	}))
	defer server.Close()

	sink := newEventSink()
	err := streamOpenAIChat(context.Background(),
		streamTestRequest(config.ProtocolOpenAIChat, server.URL, "deepseek-chat",
			[]chat.Message{{Role: chat.RoleUser, Text: "你好"}}),
		sink.emit)
	if err != nil {
		t.Fatal(err)
	}
	want := chat.UsageInfo{InputTokens: 40, OutputTokens: 10, CacheReadTokens: 60}
	if sink.usage != want {
		t.Fatalf("usage %+v, want %+v", sink.usage, want)
	}
}

func TestStreamOpenAIChatToolCalls(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Tools []struct {
				Type     string `json:"type"`
				Function struct {
					Name       string         `json:"name"`
					Parameters map[string]any `json:"parameters"`
				} `json:"function"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("payload: %v", err)
		}
		if len(payload.Tools) != 1 || payload.Tools[0].Function.Name != "read_file" {
			t.Errorf("tools %+v", payload.Tools)
		}
		writeEvents(w,
			"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{\\\"pa\"}}]}}]}\n\n",
			"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"th\\\":\\\"README.md\\\"}\"}}]}}]}\n\n",
			"data: [DONE]\n\n",
		)
	}))
	defer server.Close()

	sink := newEventSink()
	req := streamTestRequest(config.ProtocolOpenAIChat, server.URL, "test-model",
		[]chat.Message{{Role: chat.RoleUser, Text: "读一下"}})
	req.Tools = []tool.Spec{{Name: "read_file", Description: "read", InputSchema: tool.ObjectSchema(map[string]any{"path": tool.StringProperty("path")}, "path")}}
	if err := streamOpenAIChat(context.Background(), req, sink.emit); err != nil {
		t.Fatal(err)
	}
	if len(sink.starts) != 1 || sink.starts[0].ID != "call_1" || sink.starts[0].Name != "read_file" {
		t.Fatalf("starts %+v", sink.starts)
	}
	if got := sink.args[0]; got != `{"path":"README.md"}` {
		t.Fatalf("args %q", got)
	}
}

func TestStreamOpenAIResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			t.Errorf("path %q", r.URL.Path)
		}
		var payload struct {
			Stream    bool `json:"stream"`
			Reasoning struct {
				Summary string `json:"summary"`
			} `json:"reasoning"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("payload: %v", err)
		}
		if !payload.Stream || payload.Reasoning.Summary != "auto" {
			t.Errorf("payload %+v", payload)
		}
		writeEvents(w,
			"event: response.reasoning_summary_text.delta\n"+
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"摘要\"}\n\n",
			"event: response.output_text.delta\n"+
				"data: {\"type\":\"response.output_text.delta\",\"delta\":\"正文\"}\n\n",
			"event: response.completed\n"+
				"data: {\"type\":\"response.completed\"}\n\n",
		)
	}))
	defer server.Close()

	sink := newEventSink()
	err := streamOpenAIResponses(context.Background(),
		streamTestRequest(config.ProtocolOpenAIResponses, server.URL, "gpt-5.2",
			[]chat.Message{{Role: chat.RoleUser, Text: "你好"}}),
		sink.emit)
	if err != nil {
		t.Fatal(err)
	}
	if sink.text.String() != "正文" || sink.thinking.String() != "摘要" {
		t.Fatalf("text %q thinking %q", sink.text.String(), sink.thinking.String())
	}
}

// TestStreamOpenAIResponsesUsage checks prompt-cache routing and the usage
// carried by response.completed.
func TestStreamOpenAIResponsesUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			PromptCacheKey string `json:"prompt_cache_key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("payload: %v", err)
		}
		if payload.PromptCacheKey != "conv-1" {
			t.Errorf("prompt_cache_key %q", payload.PromptCacheKey)
		}
		writeEvents(w,
			"event: response.output_text.delta\n"+
				"data: {\"type\":\"response.output_text.delta\",\"delta\":\"好\"}\n\n",
			"event: response.completed\n"+
				"data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":100,\"output_tokens\":30,\"input_tokens_details\":{\"cached_tokens\":70}}}}\n\n",
		)
	}))
	defer server.Close()

	sink := newEventSink()
	req := streamTestRequest(config.ProtocolOpenAIResponses, server.URL, "gpt-5.2",
		[]chat.Message{{Role: chat.RoleUser, Text: "你好"}})
	req.CacheKey = "conv-1"
	if err := streamOpenAIResponses(context.Background(), req, sink.emit); err != nil {
		t.Fatal(err)
	}
	want := chat.UsageInfo{InputTokens: 30, OutputTokens: 30, CacheReadTokens: 70}
	if sink.usage != want {
		t.Fatalf("usage %+v, want %+v", sink.usage, want)
	}
}

func TestStreamOpenAIResponsesFunctionCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeEvents(w,
			"event: response.output_item.added\n"+
				"data: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"function_call\",\"id\":\"fc_1\",\"call_id\":\"call_1\",\"name\":\"bash\",\"arguments\":\"\"}}\n\n",
			"event: response.function_call_arguments.delta\n"+
				"data: {\"type\":\"response.function_call_arguments.delta\",\"output_index\":0,\"item_id\":\"fc_1\",\"delta\":\"{\\\"command\\\":\\\"git status\\\"}\"}\n\n",
			"event: response.completed\n"+
				"data: {\"type\":\"response.completed\"}\n\n",
		)
	}))
	defer server.Close()

	sink := newEventSink()
	if err := streamOpenAIResponses(context.Background(),
		streamTestRequest(config.ProtocolOpenAIResponses, server.URL, "gpt-5.2",
			[]chat.Message{{Role: chat.RoleUser, Text: "看看 git"}}),
		sink.emit); err != nil {
		t.Fatal(err)
	}
	if len(sink.starts) != 1 || sink.starts[0].ID != "call_1" || sink.starts[0].ItemID != "fc_1" {
		t.Fatalf("starts %+v", sink.starts)
	}
	if sink.args[0] != `{"command":"git status"}` {
		t.Fatalf("args %q", sink.args[0])
	}
}

func TestStreamAnthropic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/messages" {
			t.Errorf("path %q", r.URL.Path)
		}
		var payload struct {
			MaxTokens int `json:"max_tokens"`
			Thinking  struct {
				Type   string `json:"type"`
				Budget int    `json:"budget_tokens"`
			} `json:"thinking"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("payload: %v", err)
		}
		if payload.Thinking.Type != "enabled" || payload.Thinking.Budget <= 0 {
			t.Errorf("thinking %+v", payload.Thinking)
		}
		if payload.MaxTokens <= payload.Thinking.Budget {
			t.Errorf("max_tokens %d, budget %d", payload.MaxTokens, payload.Thinking.Budget)
		}
		writeEvents(w,
			"event: content_block_start\n"+
				"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\"}}\n\n",
			"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"内\"}}\n\n",
			"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"sig\"}}\n\n",
			"event: content_block_stop\n"+
				"data: {\"type\":\"content_block_stop\",\"index\":0}\n\n",
			"event: content_block_start\n"+
				"data: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"text\"}}\n\n",
			"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"外\"}}\n\n",
			"event: message_stop\n"+
				"data: {\"type\":\"message_stop\"}\n\n",
		)
	}))
	defer server.Close()

	sink := newEventSink()
	err := streamAnthropic(context.Background(),
		streamTestRequest(config.ProtocolAnthropicMessages, server.URL, "claude-sonnet-4-5",
			[]chat.Message{{Role: chat.RoleUser, Text: "你好"}}),
		sink.emit)
	if err != nil {
		t.Fatal(err)
	}
	if sink.text.String() != "外" || sink.thinking.String() != "内" {
		t.Fatalf("text %q thinking %q", sink.text.String(), sink.thinking.String())
	}
	if sink.signature.String() != "sig" {
		t.Fatalf("signature %q", sink.signature.String())
	}
}

// TestStreamAnthropicUsage checks the cache breakpoint on the last message
// and the cache fields carried by message_start and message_delta.
func TestStreamAnthropicUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			System []struct {
				Type         string `json:"type"`
				Text         string `json:"text"`
				CacheControl struct {
					Type string `json:"type"`
				} `json:"cache_control"`
			} `json:"system"`
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("payload: %v", err)
		}
		if len(payload.System) != 1 || payload.System[0].Text != "系统" || payload.System[0].CacheControl.Type != "ephemeral" {
			t.Errorf("system %+v", payload.System)
		}
		if len(payload.Messages) != 1 {
			t.Fatalf("messages %+v", payload.Messages)
		}
		var blocks []struct {
			Type         string `json:"type"`
			Text         string `json:"text"`
			CacheControl struct {
				Type string `json:"type"`
			} `json:"cache_control"`
		}
		if err := json.Unmarshal(payload.Messages[0].Content, &blocks); err != nil {
			t.Errorf("content: %v", err)
		}
		if len(blocks) != 1 || blocks[0].Type != "text" || blocks[0].Text != "你好" ||
			blocks[0].CacheControl.Type != "ephemeral" {
			t.Errorf("cache breakpoint %s", payload.Messages[0].Content)
		}
		writeEvents(w,
			"event: message_start\n"+
				"data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":100,\"cache_creation_input_tokens\":10,\"cache_read_input_tokens\":60,\"output_tokens\":1}}}\n\n",
			"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"好\"}}\n\n",
			"event: message_delta\n"+
				"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":25}}\n\n",
			"event: message_stop\n"+
				"data: {\"type\":\"message_stop\"}\n\n",
		)
	}))
	defer server.Close()

	sink := newEventSink()
	req := streamTestRequest(config.ProtocolAnthropicMessages, server.URL, "claude-sonnet-4-5",
		[]chat.Message{{Role: chat.RoleUser, Text: "你好"}})
	req.System = "系统"
	if err := streamAnthropic(context.Background(), req, sink.emit); err != nil {
		t.Fatal(err)
	}
	want := chat.UsageInfo{InputTokens: 100, OutputTokens: 25, CacheReadTokens: 60, CacheWriteTokens: 10}
	if sink.usage != want {
		t.Fatalf("usage %+v, want %+v", sink.usage, want)
	}
}

// TestCacheAnthropicLastMessage checks the breakpoint lands on a tool
// result turn too, where the last content is already block-based.
func TestCacheAnthropicLastMessage(t *testing.T) {
	messages := []map[string]any{{
		"role": "user",
		"content": []map[string]any{
			{"type": "tool_result", "tool_use_id": "call_1", "content": "结果"},
		},
	}}
	cacheAnthropicLastMessage(messages)
	blocks := messages[0]["content"].([]map[string]any)
	control, ok := blocks[0]["cache_control"].(map[string]any)
	if !ok || control["type"] != "ephemeral" {
		t.Fatalf("cache_control %+v", blocks[0]["cache_control"])
	}
}

func TestStreamAnthropicToolUse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Tools []struct {
				Name         string         `json:"name"`
				InputSchema  map[string]any `json:"input_schema"`
				CacheControl struct {
					Type string `json:"type"`
				} `json:"cache_control"`
			} `json:"tools"`
			System []struct {
				Text string `json:"text"`
			} `json:"system"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("payload: %v", err)
		}
		if len(payload.Tools) != 1 || payload.Tools[0].Name != "grep" || payload.Tools[0].CacheControl.Type != "ephemeral" {
			t.Errorf("tools %+v", payload.Tools)
		}
		if len(payload.System) != 1 || payload.System[0].Text != "系统" {
			t.Errorf("system %+v", payload.System)
		}
		writeEvents(w,
			"event: content_block_start\n"+
				"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_1\",\"name\":\"grep\",\"input\":{}}}\n\n",
			"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"pattern\\\":\\\"TODO\\\"}\"}}\n\n",
			"event: content_block_stop\n"+
				"data: {\"type\":\"content_block_stop\",\"index\":0}\n\n",
			"event: message_stop\n"+
				"data: {\"type\":\"message_stop\"}\n\n",
		)
	}))
	defer server.Close()

	sink := newEventSink()
	req := streamTestRequest(config.ProtocolAnthropicMessages, server.URL, "claude-sonnet-4-5",
		[]chat.Message{{Role: chat.RoleUser, Text: "找 TODO"}})
	req.System = "系统"
	req.Tools = []tool.Spec{{Name: "grep", Description: "grep", InputSchema: tool.ObjectSchema(map[string]any{"pattern": tool.StringProperty("pattern")}, "pattern")}}
	if err := streamAnthropic(context.Background(), req, sink.emit); err != nil {
		t.Fatal(err)
	}
	if len(sink.starts) != 1 || sink.starts[0].ID != "toolu_1" || sink.starts[0].Name != "grep" {
		t.Fatalf("starts %+v", sink.starts)
	}
	if sink.args[0] != `{"pattern":"TODO"}` {
		t.Fatalf("args %q", sink.args[0])
	}
}

func TestStreamProviderError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"invalid key"}}`)
	}))
	defer server.Close()

	err := streamOpenAIChat(context.Background(),
		streamTestRequest(config.ProtocolOpenAIChat, server.URL, "test-model", nil),
		func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "invalid key") {
		t.Fatalf("error %v", err)
	}
}

func TestStreamStopsAtDone(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeEvents(w, "data: [DONE]\n\n")
		// A provider that leaves the connection open after DONE must not
		// hold the reply.
		<-r.Context().Done()
	}))
	defer server.Close()

	done := make(chan error, 1)
	go func() {
		done <- streamOpenAIChat(context.Background(),
			streamTestRequest(config.ProtocolOpenAIChat, server.URL, "test-model", nil),
			func(Event) {})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not stop at [DONE]")
	}
}

func TestStreamCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeEvents(w, "data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n")
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()
	err := streamOpenAIChat(ctx,
		streamTestRequest(config.ProtocolOpenAIChat, server.URL, "test-model", nil),
		func(Event) {})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v", err)
	}
}

func TestReadSSE(t *testing.T) {
	input := ": keep-alive\nevent: chunk\nid: 7\ndata: one\ndata: two\n\n"
	var event, id, data string
	if err := sse.ReadWithID(strings.NewReader(input), func(e, i string, d []byte) error {
		event, id, data = e, i, string(d)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if event != "chunk" || id != "7" || data != "one\ntwo" {
		t.Fatalf("event %q id %q data %q", event, id, data)
	}
}

func TestAnthropicThinkingBudget(t *testing.T) {
	if got := anthropicThinkingBudget("claude-sonnet-4-5", 2, 8192); got != 4096 {
		t.Fatalf("modern budget %d", got)
	}
	if got := anthropicThinkingBudget("claude-3-5-sonnet", 2, 8192); got != 0 {
		t.Fatalf("old model budget %d", got)
	}
	if got := anthropicThinkingBudget("gpt-5.2", 2, 8192); got != 0 {
		t.Fatalf("non-Claude budget %d", got)
	}
	if got := anthropicThinkingBudget("claude-opus-4-5", 3, 4096); got != 2048 {
		t.Fatalf("clamped budget %d", got)
	}
	if got := anthropicThinkingBudget("claude-opus-4-5", 3, 1024); got != 0 {
		t.Fatalf("small budget %d", got)
	}
}

// TestHistoryEncoders checks the three protocols get the tool round they
// need: assistant calls, then their results, with Anthropic's thinking
// signature kept.
func TestHistoryEncoders(t *testing.T) {
	history := []chat.Message{
		{Role: chat.RoleUser, Text: "读 README"},
		{Role: chat.RoleAssistant, Status: chat.StatusDone, Parts: []chat.Part{
			{Kind: chat.PartThinking, Round: 0, Text: "先读", Signature: "sig"},
			{Kind: chat.PartText, Round: 0, Text: "我读一下。"},
			{Kind: chat.PartTool, Round: 0, Tool: &chat.ToolCall{ID: "call_1", Name: "read_file", Arguments: `{"path":"README.md"}`, Result: "内容", Status: chat.ToolDone,
				DiffOld: "DIFF-OLD-SENTINEL", DiffNew: "DIFF-NEW-SENTINEL"}},
			{Kind: chat.PartText, Round: 1, Text: "读完了。"},
		}},
	}
	req := Request{System: "系统", History: history}

	chat := openAIChatMessages(req)
	if chat[0]["role"] != "system" {
		t.Fatalf("system %+v", chat[0])
	}
	assistant := chat[2]
	calls, ok := assistant["tool_calls"].([]map[string]any)
	if !ok || len(calls) != 1 {
		t.Fatalf("tool_calls %+v", assistant)
	}
	if chat[3]["role"] != "tool" || chat[3]["tool_call_id"] != "call_1" || chat[3]["content"] != "内容" {
		t.Fatalf("tool message %+v", chat[3])
	}
	if chat[4]["content"] != "读完了。" {
		t.Fatalf("final text %+v", chat[4])
	}

	responses := responseInputItems(history)
	if len(responses) < 4 {
		t.Fatalf("responses %+v", responses)
	}
	foundCall := false
	foundOutput := false
	for _, item := range responses {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		switch m["type"] {
		case "function_call":
			foundCall = true
		case "function_call_output":
			foundOutput = true
		}
	}
	if !foundCall || !foundOutput {
		t.Fatalf("responses missing call/output: %+v", responses)
	}

	anthropic := anthropicMessages(history)
	if len(anthropic) != 4 {
		t.Fatalf("anthropic turns %+v", anthropic)
	}
	blocks, ok := anthropic[1]["content"].([]map[string]any)
	if !ok || len(blocks) != 3 {
		t.Fatalf("assistant blocks %+v", anthropic[1])
	}
	if blocks[0]["type"] != "thinking" || blocks[0]["signature"] != "sig" {
		t.Fatalf("thinking block %+v", blocks[0])
	}
	if blocks[2]["type"] != "tool_use" || blocks[2]["id"] != "call_1" {
		t.Fatalf("tool_use block %+v", blocks[2])
	}
	results, ok := anthropic[2]["content"].([]map[string]any)
	if !ok || len(results) != 1 || results[0]["tool_use_id"] != "call_1" {
		t.Fatalf("tool results %+v", anthropic[2])
	}

	// 差异文本只供界面显示，任何协议都不能把它带进请求。
	for name, payload := range map[string]any{
		"openai-chat": chat,
		"openai-resp": responses,
		"anthropic":   anthropic,
	} {
		flat := fmt.Sprintf("%v", payload)
		if strings.Contains(flat, "DIFF-OLD-SENTINEL") || strings.Contains(flat, "DIFF-NEW-SENTINEL") {
			t.Fatalf("%s leaked the diff: %s", name, flat)
		}
	}
}

// TestHistoryEncodersImages checks each protocol carries a user's image the
// way its API reads it: a data URL for Chat Completions and Responses, and
// a base64 source block for Messages. A message of images alone still
// reaches the model.
func TestHistoryEncodersImages(t *testing.T) {
	history := []chat.Message{
		{Role: chat.RoleUser, Text: "这是什么", Images: []chat.Image{
			{Name: "a.png", Media: "image/png", Data: "QUJD"},
		}},
		{Role: chat.RoleUser, Images: []chat.Image{
			{Media: "image/jpeg", Data: "REVG"},
		}},
	}

	chat := openAIChatMessages(Request{History: history})
	blocks, ok := chat[0]["content"].([]map[string]any)
	if !ok || len(blocks) != 2 {
		t.Fatalf("chat content %+v", chat[0])
	}
	if blocks[0]["type"] != "text" || blocks[0]["text"] != "这是什么" {
		t.Fatalf("chat text block %+v", blocks[0])
	}
	imageURL, ok := blocks[1]["image_url"].(map[string]any)
	if !ok || imageURL["url"] != "data:image/png;base64,QUJD" {
		t.Fatalf("chat image block %+v", blocks[1])
	}
	if only, ok := chat[1]["content"].([]map[string]any); !ok || len(only) != 1 || only[0]["type"] != "image_url" {
		t.Fatalf("image-only chat turn %+v", chat[1])
	}

	responses := responseInputItems(history)
	first, ok := responses[0].(map[string]any)
	if !ok {
		t.Fatalf("responses item %+v", responses[0])
	}
	rblocks, ok := first["content"].([]map[string]any)
	if !ok || len(rblocks) != 2 {
		t.Fatalf("responses content %+v", first)
	}
	if rblocks[0]["type"] != "input_text" || rblocks[1]["type"] != "input_image" {
		t.Fatalf("responses blocks %+v", rblocks)
	}
	if rblocks[1]["image_url"] != "data:image/png;base64,QUJD" {
		t.Fatalf("responses image %+v", rblocks[1])
	}

	anthropic := anthropicMessages(history)
	ablocks, ok := anthropic[0]["content"].([]map[string]any)
	if !ok || len(ablocks) != 2 {
		t.Fatalf("anthropic content %+v", anthropic[0])
	}
	img := ablocks[1]
	source, ok := img["source"].(map[string]any)
	if img["type"] != "image" || !ok {
		t.Fatalf("anthropic image block %+v", img)
	}
	if source["type"] != "base64" || source["media_type"] != "image/png" || source["data"] != "QUJD" {
		t.Fatalf("anthropic source %+v", source)
	}
	if only, ok := anthropic[1]["content"].([]map[string]any); !ok || len(only) != 1 || only[0]["type"] != "image" {
		t.Fatalf("image-only anthropic turn %+v", anthropic[1])
	}
}
