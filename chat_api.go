package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// streamEventKind tells a provider callback what a piece of a reply is.
type streamEventKind int

const (
	// streamText and streamThinking are prose and reasoning deltas.
	streamText streamEventKind = iota
	streamThinking
	// streamSignature carries an Anthropic thinking block's signature.
	streamSignature
	// streamRedacted carries an Anthropic redacted_thinking block's data.
	streamRedacted
	// streamToolStart opens a tool call at Index in the round.
	streamToolStart
	// streamToolArguments appends to that call's JSON arguments.
	streamToolArguments
	// streamRawItem is a provider output item kept for replay, such as
	// OpenAI Responses reasoning.
	streamRawItem
	// streamUsage carries a request's token usage once the provider
	// reports it, at the end of the round.
	streamUsage
)

// streamEvent is one piece of a provider's answer.
type streamEvent struct {
	Kind   streamEventKind
	Text   string
	Index  int
	ID     string
	ItemID string
	Name   string
	Raw    json.RawMessage
	Usage  usageInfo
}

// streamRequest is one model call: who to ask, what to say, and which tools
// the model may use.
type streamRequest struct {
	Provider providerConfig
	Model    modelConfig
	Level    int
	System   string
	History  []chatMessage
	Tools    []toolSpec
	// CacheKey names the conversation for OpenAI's prompt-cache routing. A
	// stable key lets repeated requests land on the server that holds the
	// cache.
	CacheKey string
}

// streamFunc sends a request to a provider and hands its reply to emit as
// it arrives. It returns context.Canceled when the stop button cancels it,
// and any other error as the provider's or the transport's.
type streamFunc func(ctx context.Context, req streamRequest, emit func(streamEvent)) error

// chatHTTPClient carries streaming replies. It has no overall timeout:
// a reasoning model may think for minutes, and the request's context
// bounds it instead.
var chatHTTPClient = &http.Client{}

// errStreamDone ends a stream at the provider's terminal event, so a
// server that leaves the connection open after it cannot hold the reply.
var errStreamDone = errors.New("stream done")

// streamProvider speaks the protocol a provider is configured for.
func streamProvider(ctx context.Context, req streamRequest, emit func(streamEvent)) error {
	switch req.Provider.Protocol {
	case protocolAnthropicMessages:
		return streamAnthropic(ctx, req, emit)
	case protocolOpenAIResponses:
		return streamOpenAIResponses(ctx, req, emit)
	default:
		return streamOpenAIChat(ctx, req, emit)
	}
}

// emitUsage reports one request's token usage on the stream and logs its
// totals; the reply's content is never logged.
func emitUsage(emit func(streamEvent), protocol, model string, u usageInfo) {
	if u.isZero() {
		return
	}
	emit(streamEvent{Kind: streamUsage, Usage: u})
	log.Printf("chat: %s stream model=%q usage input=%d cache_read=%d cache_write=%d output=%d",
		protocol, model, u.InputTokens, u.CacheReadTokens, u.CacheWriteTokens, u.OutputTokens)
}

// streamOpenAIChat reads Chat Completions' server-sent events: content in
// delta.content, reasoning in reasoning_content or reasoning, and function
// calls in delta.tool_calls.
func streamOpenAIChat(ctx context.Context, req streamRequest, emit func(streamEvent)) error {
	p := req.Provider
	m := req.Model
	log.Printf("chat: %s stream model=%q base=%s messages=%d tools=%d",
		protocolLabel(p.Protocol), m.ID, providerBaseURL(p), len(req.History), len(req.Tools))
	payload := map[string]any{
		"model":    strings.TrimSpace(m.ID),
		"stream":   true,
		"messages": openAIChatMessages(req),
		// Streamed usage arrives in a final empty-choices chunk only when
		// the request asks for it.
		"stream_options": map[string]any{"include_usage": true},
	}
	if key := strings.TrimSpace(req.CacheKey); key != "" {
		// A stable key routes repeated requests to the server holding the
		// prompt cache.
		payload["prompt_cache_key"] = key
	}
	if tools := openAIChatTools(req.Tools); len(tools) > 0 {
		payload["tools"] = tools
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	httpReq, err := providerRequest(p, http.MethodPost, providerBaseURL(p)+"/chat/completions", body)
	if err != nil {
		log.Printf("chat: %s stream model=%q: %v", protocolLabel(p.Protocol), m.ID, err)
		return err
	}
	httpReq = httpReq.WithContext(ctx)
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Cache-Control", "no-cache")
	resp, err := chatStreamDo(httpReq)
	if err != nil {
		log.Printf("chat: %s stream model=%q: %v", protocolLabel(p.Protocol), m.ID, err)
		return err
	}
	defer resp.Body.Close()

	started := map[int]bool{}
	var usage usageInfo
	err = readSSE(resp.Body, func(event string, data []byte) error {
		if string(data) == "[DONE]" {
			return errStreamDone
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens         int `json:"prompt_tokens"`
				CompletionTokens     int `json:"completion_tokens"`
				CachedTokens         int `json:"cached_tokens"`
				PromptCacheHitTokens int `json:"prompt_cache_hit_tokens"`
				PromptTokensDetails  *struct {
					CachedTokens int `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
			} `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(data, &chunk); err != nil {
			return fmt.Errorf("解析流式回复：%w", err)
		}
		if chunk.Error.Message != "" {
			return errors.New(chunk.Error.Message)
		}
		if chunk.Usage != nil {
			cached := chunk.Usage.CachedTokens
			if details := chunk.Usage.PromptTokensDetails; details != nil && details.CachedTokens > 0 {
				cached = details.CachedTokens
			} else if chunk.Usage.PromptCacheHitTokens > 0 {
				cached = chunk.Usage.PromptCacheHitTokens
			}
			usage = usageFromOpenAI(chunk.Usage.PromptTokens, cached, chunk.Usage.CompletionTokens)
		}
		for _, choice := range chunk.Choices {
			if reasoning := firstNonEmpty(choice.Delta.ReasoningContent, choice.Delta.Reasoning); reasoning != "" {
				emit(streamEvent{Kind: streamThinking, Text: reasoning})
			}
			if choice.Delta.Content != "" {
				emit(streamEvent{Kind: streamText, Text: choice.Delta.Content})
			}
			for _, call := range choice.Delta.ToolCalls {
				if !started[call.Index] && (call.ID != "" || call.Function.Name != "") {
					started[call.Index] = true
					emit(streamEvent{Kind: streamToolStart, Index: call.Index, ID: call.ID, Name: call.Function.Name})
				}
				if call.Function.Arguments != "" {
					emit(streamEvent{Kind: streamToolArguments, Index: call.Index, Text: call.Function.Arguments})
				}
			}
		}
		return nil
	})
	emitUsage(emit, protocolLabel(p.Protocol), m.ID, usage)
	if errors.Is(err, errStreamDone) {
		log.Printf("chat: %s stream model=%q done", protocolLabel(p.Protocol), m.ID)
		return nil
	}
	if err != nil {
		log.Printf("chat: %s stream model=%q: %v", protocolLabel(p.Protocol), m.ID, err)
		return err
	}
	log.Printf("chat: %s stream model=%q done", protocolLabel(p.Protocol), m.ID)
	return nil
}

// streamOpenAIResponses reads the Responses API's events: output text,
// reasoning summaries, function-call arguments, and reasoning items kept
// for the next round.
func streamOpenAIResponses(ctx context.Context, req streamRequest, emit func(streamEvent)) error {
	p := req.Provider
	m := req.Model
	log.Printf("chat: %s stream model=%q base=%s messages=%d tools=%d",
		protocolLabel(p.Protocol), m.ID, providerBaseURL(p), len(req.History), len(req.Tools))
	payload := map[string]any{
		"model":  strings.TrimSpace(m.ID),
		"stream": true,
		"input":  responseInputItems(req.History),
	}
	if key := strings.TrimSpace(req.CacheKey); key != "" {
		// A stable key routes repeated requests to the server holding the
		// prompt cache.
		payload["prompt_cache_key"] = key
	}
	if strings.TrimSpace(req.System) != "" {
		payload["instructions"] = req.System
	}
	if tools := responseTools(req.Tools); len(tools) > 0 {
		payload["tools"] = tools
	}
	if reasoningFamily(m.ID) {
		// Summaries are what the transcript shows; the raw reasoning is
		// encrypted for models that do not publish it.
		payload["reasoning"] = map[string]any{"summary": "auto"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	httpReq, err := providerRequest(p, http.MethodPost, providerBaseURL(p)+"/responses", body)
	if err != nil {
		log.Printf("chat: %s stream model=%q: %v", protocolLabel(p.Protocol), m.ID, err)
		return err
	}
	httpReq = httpReq.WithContext(ctx)
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Cache-Control", "no-cache")
	resp, err := chatStreamDo(httpReq)
	if err != nil {
		log.Printf("chat: %s stream model=%q: %v", protocolLabel(p.Protocol), m.ID, err)
		return err
	}
	defer resp.Body.Close()

	started := map[int]bool{}
	sawDelta := map[int]bool{}
	var usage usageInfo
	err = readSSE(resp.Body, func(event string, data []byte) error {
		var payload struct {
			Type        string          `json:"type"`
			Delta       string          `json:"delta"`
			ItemID      string          `json:"item_id"`
			OutputIndex int             `json:"output_index"`
			Item        json.RawMessage `json:"item"`
			Error       *struct {
				Message string `json:"message"`
			} `json:"error"`
			Response struct {
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
				Usage *struct {
					InputTokens        int `json:"input_tokens"`
					OutputTokens       int `json:"output_tokens"`
					InputTokensDetails *struct {
						CachedTokens int `json:"cached_tokens"`
					} `json:"input_tokens_details"`
				} `json:"usage"`
			} `json:"response"`
		}
		if err := json.Unmarshal(data, &payload); err != nil {
			return fmt.Errorf("解析流式回复：%w", err)
		}
		kind := payload.Type
		if kind == "" {
			kind = event
		}
		switch kind {
		case "response.output_text.delta":
			if payload.Delta != "" {
				emit(streamEvent{Kind: streamText, Text: payload.Delta})
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			if payload.Delta != "" {
				emit(streamEvent{Kind: streamThinking, Text: payload.Delta})
			}
		case "response.output_item.added":
			var item struct {
				Type   string `json:"type"`
				ID     string `json:"id"`
				CallID string `json:"call_id"`
				Name   string `json:"name"`
			}
			_ = json.Unmarshal(payload.Item, &item)
			if item.Type == "function_call" {
				started[payload.OutputIndex] = true
				emit(streamEvent{
					Kind:   streamToolStart,
					Index:  payload.OutputIndex,
					ID:     item.CallID,
					ItemID: item.ID,
					Name:   item.Name,
				})
			}
		case "response.function_call_arguments.delta":
			sawDelta[payload.OutputIndex] = true
			if payload.Delta != "" {
				emit(streamEvent{Kind: streamToolArguments, Index: payload.OutputIndex, Text: payload.Delta})
			}
		case "response.output_item.done":
			var item struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				CallID    string `json:"call_id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			}
			_ = json.Unmarshal(payload.Item, &item)
			switch item.Type {
			case "function_call":
				if !started[payload.OutputIndex] {
					started[payload.OutputIndex] = true
					emit(streamEvent{
						Kind:   streamToolStart,
						Index:  payload.OutputIndex,
						ID:     item.CallID,
						ItemID: item.ID,
						Name:   item.Name,
					})
				}
				if !sawDelta[payload.OutputIndex] && item.Arguments != "" {
					emit(streamEvent{Kind: streamToolArguments, Index: payload.OutputIndex, Text: item.Arguments})
				}
			case "reasoning":
				// Keep the whole item, encrypted content included, so a
				// tool-use round can send it back.
				if len(payload.Item) > 0 {
					emit(streamEvent{Kind: streamRawItem, Raw: payload.Item})
				}
			}
		case "response.completed":
			if u := payload.Response.Usage; u != nil {
				cached := 0
				if u.InputTokensDetails != nil {
					cached = u.InputTokensDetails.CachedTokens
				}
				usage = usageFromOpenAI(u.InputTokens, cached, u.OutputTokens)
			}
			return errStreamDone
		case "response.failed":
			if payload.Response.Error != nil && payload.Response.Error.Message != "" {
				return errors.New(payload.Response.Error.Message)
			}
			return errors.New("模型回复失败")
		case "error":
			if payload.Error != nil && payload.Error.Message != "" {
				return errors.New(payload.Error.Message)
			}
			return errors.New("模型回复失败")
		}
		return nil
	})
	emitUsage(emit, protocolLabel(p.Protocol), m.ID, usage)
	if errors.Is(err, errStreamDone) {
		log.Printf("chat: %s stream model=%q done", protocolLabel(p.Protocol), m.ID)
		return nil
	}
	if err != nil {
		log.Printf("chat: %s stream model=%q: %v", protocolLabel(p.Protocol), m.ID, err)
		return err
	}
	log.Printf("chat: %s stream model=%q done", protocolLabel(p.Protocol), m.ID)
	return nil
}

// streamAnthropic reads Claude Messages' events, where text, thinking and
// tool calls arrive as blocks of the same stream. Thinking is only requested
// from models that support extended thinking and when the history still
// carries valid signatures to send back.
func streamAnthropic(ctx context.Context, req streamRequest, emit func(streamEvent)) error {
	p := req.Provider
	m := req.Model
	maxTokens := m.Output
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	budget := anthropicThinkingBudget(m.ID, req.Level, maxTokens)
	if budget > 0 && !anthropicCanThink(req.History) {
		budget = 0
	}
	log.Printf("chat: %s stream model=%q base=%s messages=%d max_tokens=%d thinking_budget=%d tools=%d",
		protocolLabel(p.Protocol), m.ID, providerBaseURL(p), len(req.History), maxTokens, budget, len(req.Tools))
	messages := anthropicMessages(req.History)
	cacheAnthropicLastMessage(messages)
	payload := map[string]any{
		"model":      strings.TrimSpace(m.ID),
		"max_tokens": maxTokens,
		"stream":     true,
		"messages":   messages,
	}
	if strings.TrimSpace(req.System) != "" {
		payload["system"] = req.System
	}
	if tools := anthropicTools(req.Tools); len(tools) > 0 {
		payload["tools"] = tools
	}
	if budget > 0 {
		payload["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	httpReq, err := providerRequest(p, http.MethodPost, providerBaseURL(p)+"/messages", body)
	if err != nil {
		log.Printf("chat: %s stream model=%q: %v", protocolLabel(p.Protocol), m.ID, err)
		return err
	}
	httpReq = httpReq.WithContext(ctx)
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Cache-Control", "no-cache")
	resp, err := chatStreamDo(httpReq)
	if err != nil {
		log.Printf("chat: %s stream model=%q: %v", protocolLabel(p.Protocol), m.ID, err)
		return err
	}
	defer resp.Body.Close()

	type wireUsage struct {
		InputTokens              int `json:"input_tokens"`
		OutputTokens             int `json:"output_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	}
	var usage usageInfo
	err = readSSE(resp.Body, func(event string, data []byte) error {
		var payload struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Content struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
				Data string `json:"data"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
			Message struct {
				Usage wireUsage `json:"usage"`
			} `json:"message"`
			Usage wireUsage `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(data, &payload); err != nil {
			return fmt.Errorf("解析流式回复：%w", err)
		}
		switch payload.Type {
		case "message_start":
			u := payload.Message.Usage
			usage = usageFromAnthropic(u.InputTokens, u.CacheReadInputTokens, u.CacheCreationInputTokens, 0)
		case "message_delta":
			if payload.Usage.OutputTokens > 0 {
				usage.OutputTokens = payload.Usage.OutputTokens
			}
		case "content_block_start":
			switch payload.Content.Type {
			case "tool_use":
				emit(streamEvent{Kind: streamToolStart, Index: payload.Index, ID: payload.Content.ID, Name: payload.Content.Name})
			case "redacted_thinking":
				emit(streamEvent{Kind: streamRedacted, Index: payload.Index, Text: payload.Content.Data})
			}
		case "content_block_delta":
			switch payload.Delta.Type {
			case "text_delta":
				if payload.Delta.Text != "" {
					emit(streamEvent{Kind: streamText, Text: payload.Delta.Text})
				}
			case "thinking_delta":
				if payload.Delta.Thinking != "" {
					emit(streamEvent{Kind: streamThinking, Text: payload.Delta.Thinking})
				}
			case "signature_delta":
				if payload.Delta.Signature != "" {
					emit(streamEvent{Kind: streamSignature, Index: payload.Index, Text: payload.Delta.Signature})
				}
			case "input_json_delta":
				if payload.Delta.PartialJSON != "" {
					emit(streamEvent{Kind: streamToolArguments, Index: payload.Index, Text: payload.Delta.PartialJSON})
				}
			}
		case "message_stop":
			return errStreamDone
		case "error":
			if payload.Error.Message != "" {
				return errors.New(payload.Error.Message)
			}
			return errors.New("模型回复失败")
		}
		return nil
	})
	emitUsage(emit, protocolLabel(p.Protocol), m.ID, usage)
	if errors.Is(err, errStreamDone) {
		log.Printf("chat: %s stream model=%q done", protocolLabel(p.Protocol), m.ID)
		return nil
	}
	if err != nil {
		log.Printf("chat: %s stream model=%q: %v", protocolLabel(p.Protocol), m.ID, err)
		return err
	}
	log.Printf("chat: %s stream model=%q done", protocolLabel(p.Protocol), m.ID)
	return nil
}

// openAIChatMessages turns the conversation into Chat Completions messages:
// a system turn, user prose, and each assistant round with its calls
// followed by their results.
func openAIChatMessages(req streamRequest) []map[string]any {
	out := make([]map[string]any, 0, len(req.History)+1)
	if strings.TrimSpace(req.System) != "" {
		role := "system"
		if reasoningFamily(req.Model.ID) {
			// OpenAI's reasoning families take developer instructions.
			role = "developer"
		}
		out = append(out, map[string]any{"role": role, "content": req.System})
	}
	for _, m := range req.History {
		switch m.Role {
		case chatUser:
			out = append(out, map[string]any{"role": "user", "content": m.Text})
		case chatAssistant:
			for _, group := range roundGroups(&m) {
				var text strings.Builder
				var calls []map[string]any
				for _, part := range group {
					switch part.Kind {
					case partText:
						text.WriteString(part.Text)
					case partTool:
						if call, ok := doneTool(part); ok {
							calls = append(calls, map[string]any{
								"id":   call.ID,
								"type": "function",
								"function": map[string]any{
									"name":      call.Name,
									"arguments": toolArguments(call),
								},
							})
						}
					}
				}
				if text.Len() == 0 && len(calls) == 0 {
					continue
				}
				message := map[string]any{"role": "assistant", "content": text.String()}
				if len(calls) > 0 {
					message["tool_calls"] = calls
				}
				out = append(out, message)
				for _, part := range group {
					if call, ok := doneTool(part); ok {
						out = append(out, map[string]any{
							"role":         "tool",
							"tool_call_id": call.ID,
							"content":      call.Result,
						})
					}
				}
			}
		}
	}
	return out
}

// responseInputItems turns the conversation into Responses input items.
func responseInputItems(history []chatMessage) []any {
	out := make([]any, 0, len(history))
	for _, m := range history {
		switch m.Role {
		case chatUser:
			out = append(out, map[string]any{"role": "user", "content": m.Text})
		case chatAssistant:
			for _, group := range roundGroups(&m) {
				var text strings.Builder
				var calls []*toolCall
				for _, part := range group {
					switch part.Kind {
					case partText:
						text.WriteString(part.Text)
					case partRaw:
						if len(part.Raw) > 0 {
							out = append(out, json.RawMessage(part.Raw))
						}
					case partTool:
						if call, ok := doneTool(part); ok {
							calls = append(calls, call)
						}
					}
				}
				if text.Len() > 0 {
					out = append(out, map[string]any{"role": "assistant", "content": text.String()})
				}
				for _, call := range calls {
					item := map[string]any{
						"type":      "function_call",
						"call_id":   call.ID,
						"name":      call.Name,
						"arguments": toolArguments(call),
					}
					if call.ItemID != "" {
						item["id"] = call.ItemID
					}
					out = append(out, item)
				}
				for _, call := range calls {
					out = append(out, map[string]any{
						"type":    "function_call_output",
						"call_id": call.ID,
						"output":  call.Result,
					})
				}
			}
		}
	}
	return out
}

// anthropicMessages turns the conversation into Messages turns: assistant
// rounds carry thinking, text and tool_use blocks; tool results answer them
// from a user turn.
func anthropicMessages(history []chatMessage) []map[string]any {
	out := make([]map[string]any, 0, len(history)*2)
	for _, m := range history {
		switch m.Role {
		case chatUser:
			out = append(out, map[string]any{"role": "user", "content": m.Text})
		case chatAssistant:
			for _, group := range roundGroups(&m) {
				var blocks []map[string]any
				var calls []*toolCall
				for _, part := range group {
					switch part.Kind {
					case partThinking:
						if part.Redacted {
							if part.Text != "" {
								blocks = append(blocks, map[string]any{"type": "redacted_thinking", "data": part.Text})
							}
							continue
						}
						if part.Text == "" || part.Signature == "" {
							continue
						}
						blocks = append(blocks, map[string]any{
							"type":      "thinking",
							"thinking":  part.Text,
							"signature": part.Signature,
						})
					case partText:
						if part.Text != "" {
							blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
						}
					case partTool:
						if call, ok := doneTool(part); ok {
							calls = append(calls, call)
							blocks = append(blocks, map[string]any{
								"type":  "tool_use",
								"id":    call.ID,
								"name":  call.Name,
								"input": toolInput(call),
							})
						}
					}
				}
				if len(blocks) == 0 {
					continue
				}
				out = append(out, map[string]any{"role": "assistant", "content": blocks})
				if len(calls) > 0 {
					results := make([]map[string]any, 0, len(calls))
					for _, call := range calls {
						block := map[string]any{
							"type":        "tool_result",
							"tool_use_id": call.ID,
							"content":     call.Result,
						}
						if call.IsError || call.Status == toolRejected {
							block["is_error"] = true
						}
						results = append(results, block)
					}
					out = append(out, map[string]any{"role": "user", "content": results})
				}
			}
		}
	}
	return out
}

// cacheAnthropicLastMessage puts a prompt-cache breakpoint on the last
// content block of the last message, so the next request can read the whole
// prefix (tools, system and turns) from the cache. The system stays a plain
// string: a breakpoint at the end of the messages covers it all the same,
// and endpoints that only accept the string form keep working.
func cacheAnthropicLastMessage(messages []map[string]any) {
	if len(messages) == 0 {
		return
	}
	last := messages[len(messages)-1]
	breakpoint := map[string]any{"type": "ephemeral"}
	switch content := last["content"].(type) {
	case string:
		if strings.TrimSpace(content) == "" {
			return
		}
		last["content"] = []map[string]any{{
			"type":          "text",
			"text":          content,
			"cache_control": breakpoint,
		}}
	case []map[string]any:
		if len(content) == 0 {
			return
		}
		content[len(content)-1]["cache_control"] = breakpoint
	}
}

// roundGroups splits a message's parts into the rounds that produced them.
func roundGroups(m *chatMessage) [][]chatPart {
	var groups [][]chatPart
	for _, part := range m.Parts {
		if len(groups) == 0 || groups[len(groups)-1][0].Round != part.Round {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], part)
	}
	return groups
}

// doneTool returns a call whose result is ready to send back. A call cut off
// mid-stream is left out, so every protocol keeps its pairing rules intact.
func doneTool(part chatPart) (*toolCall, bool) {
	if part.Kind != partTool || part.Tool == nil || part.Tool.Name == "" || part.Tool.ID == "" {
		return nil, false
	}
	if part.Tool.Result == "" {
		return nil, false
	}
	return part.Tool, true
}

// toolArguments is the raw JSON string a call carries, "{}" when empty.
func toolArguments(call *toolCall) string {
	if strings.TrimSpace(call.Arguments) == "" {
		return "{}"
	}
	return call.Arguments
}

// toolInput decodes a call's arguments into the object Anthropic expects.
func toolInput(call *toolCall) any {
	var input any = map[string]any{}
	if err := json.Unmarshal([]byte(toolArguments(call)), &input); err != nil {
		return map[string]any{}
	}
	return input
}

// openAIChatTools is the Chat Completions tool list.
func openAIChatTools(specs []toolSpec) []map[string]any {
	tools := make([]map[string]any, 0, len(specs))
	for _, spec := range specs {
		tools = append(tools, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        spec.Name,
				"description": spec.Description,
				"parameters":  spec.InputSchema,
			},
		})
	}
	return tools
}

// responseTools is the Responses tool list.
func responseTools(specs []toolSpec) []map[string]any {
	tools := make([]map[string]any, 0, len(specs))
	for _, spec := range specs {
		tools = append(tools, map[string]any{
			"type":        "function",
			"name":        spec.Name,
			"description": spec.Description,
			"parameters":  spec.InputSchema,
		})
	}
	return tools
}

// anthropicTools is the Messages tool list.
func anthropicTools(specs []toolSpec) []map[string]any {
	tools := make([]map[string]any, 0, len(specs))
	for _, spec := range specs {
		tools = append(tools, map[string]any{
			"name":         spec.Name,
			"description":  spec.Description,
			"input_schema": spec.InputSchema,
		})
	}
	return tools
}

// anthropicCanThink reports whether the history's last assistant turn can be
// replayed with thinking enabled. Older conversations stored thinking text
// without a signature, and the API rejects that; they chat without thinking.
func anthropicCanThink(history []chatMessage) bool {
	for i := len(history) - 1; i >= 0; i-- {
		m := &history[i]
		if m.Role != chatAssistant {
			continue
		}
		for _, part := range m.Parts {
			if part.Kind != partThinking {
				continue
			}
			if part.Redacted && part.Text != "" {
				continue
			}
			if part.Text != "" && part.Signature == "" {
				return false
			}
		}
		return true
	}
	return true
}

// chatStreamDo sends a streaming request and reads the provider's error
// envelope when it answers with a failure.
func chatStreamDo(req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := chatHTTPClient.Do(req)
	if err != nil {
		log.Printf("chat: %s %s failed: %v", req.Method, req.URL, err)
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		text := providerErrorText(resp.Status, body)
		log.Printf("chat: %s %s -> %s: %s", req.Method, req.URL, resp.Status, text)
		return nil, fmt.Errorf("%s", text)
	}
	log.Printf("chat: %s %s -> %s in %v", req.Method, req.URL, resp.Status, time.Since(start))
	return resp, nil
}

// readSSE reads server-sent events: an event name and its data lines up
// to a blank line. Unknown fields are ignored, as the protocol says.
func readSSE(r io.Reader, handle func(event string, data []byte) error) error {
	return readSSEWithID(r, func(event, id string, data []byte) error {
		return handle(event, data)
	})
}

// readSSEWithID also reports each event's id, which MCP's resumable streams
// use as a cursor.
func readSSEWithID(r io.Reader, handle func(event, id string, data []byte) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	var event, id string
	var data strings.Builder
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if data.Len() > 0 {
				if err := handle(event, id, []byte(data.String())); err != nil {
					return err
				}
				data.Reset()
			}
			event = ""
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			event = value
		case "id":
			id = value
		case "data":
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(value)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if data.Len() > 0 {
		return handle(event, id, []byte(data.String()))
	}
	return nil
}

// anthropicThinkingBudget returns the thinking budget for a Claude model
// that supports extended thinking, or zero for one that does not or has
// too small an output budget to share.
func anthropicThinkingBudget(modelID string, level, maxTokens int) int {
	if !anthropicThinkingModel(modelID) || maxTokens < 2048 {
		return 0
	}
	budgets := []int{1024, 2048, 4096, 8192}
	if level < 0 {
		level = 0
	}
	if level >= len(budgets) {
		level = len(budgets) - 1
	}
	budget := budgets[level]
	if limit := maxTokens / 2; budget > limit {
		budget = limit
	}
	if budget < 1024 {
		return 0
	}
	return budget
}

// anthropicThinkingModel reports whether a model id names a Claude model
// with extended thinking. The app has no per-model capability flag, so
// the names that carry it are recognized and anything else chats without
// a thinking request.
func anthropicThinkingModel(modelID string) bool {
	id := strings.ToLower(modelID)
	if !strings.Contains(id, "claude") {
		return false
	}
	switch {
	case strings.Contains(id, "3-7"):
		return true
	case strings.Contains(id, "-4-"), strings.Contains(id, "4-5"), strings.Contains(id, "4.5"),
		strings.Contains(id, "4-1"), strings.Contains(id, "4.1"):
		return true
	}
	return false
}

// reasoningFamily reports whether a model id names a family whose
// Responses requests take a reasoning summary.
func reasoningFamily(modelID string) bool {
	id := strings.ToLower(modelID)
	switch {
	case strings.Contains(id, "gpt-5"), strings.Contains(id, "gpt5"):
		return true
	case strings.Contains(id, "o1"), strings.Contains(id, "o3"), strings.Contains(id, "o4"):
		return true
	}
	return false
}
