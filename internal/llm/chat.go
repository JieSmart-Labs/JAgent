// Package llm 把对话历史转换成各提供商的请求，并解析流式回复。
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"jagent/internal/chat"
	"jagent/internal/config"
	"jagent/internal/logx"
	"jagent/internal/sse"
	"jagent/internal/tool"
)

// EventKind 标识回调收到的一块回复内容。
type EventKind int

const (
	// EventText 是正文增量。
	EventText EventKind = iota
	// EventThinking 是推理增量。
	EventThinking
	// EventSignature 携带 Anthropic thinking 块的签名。
	EventSignature
	// EventRedacted 携带 Anthropic redacted_thinking 块的数据。
	EventRedacted
	// EventToolStart 在 Index 处开启一轮工具调用。
	EventToolStart
	// EventToolArguments 追加该调用的 JSON 参数。
	EventToolArguments
	// EventRawItem 是保留下来供重放的提供商输出项，例如 OpenAI
	// Responses 的 reasoning 项。
	EventRawItem
	// EventUsage 在每轮结束时携带提供商的 token 用量。
	EventUsage
)

// Event 是提供商回复中的一块内容。
type Event struct {
	Kind   EventKind
	Text   string
	Index  int
	ID     string
	ItemID string
	Name   string
	Raw    json.RawMessage
	Usage  chat.UsageInfo
}

// Request 描述一次模型调用：问哪个提供商、说什么，以及模型可用的工具。
type Request struct {
	Provider config.Provider
	Model    config.Model
	Level    int
	System   string
	History  []chat.Message
	Tools    []tool.Spec
	// CacheKey 为 OpenAI 的提示缓存路由标识会话。固定键让重复请求落到
	// 持有缓存的服务器。
	CacheKey string
	// DisableCache 为一次性辅助请求（/compact、下一句预测）关闭提示缓存断点，
	// 避免白付缓存写入溢价。
	DisableCache bool
	// NoThinking 显式关闭扩展思考/高强度推理，供压缩、预测与语音闲聊通道使用。
	NoThinking bool
}

// Func 向提供商发送请求，并在回复到达时逐块交给 emit。停止按钮取消时
// 返回 context.Canceled；其他错误来自提供商或传输层。
type Func func(ctx context.Context, req Request, emit func(Event)) error

// chatHTTPClient 承载流式回复。它不设总超时：推理模型可能思考数分钟，
// 由请求的 context 控制时限。
var chatHTTPClient = &http.Client{}

// Stream 按提供商配置的协议流式发送请求。
func Stream(ctx context.Context, req Request, emit func(Event)) error {
	switch req.Provider.Protocol {
	case config.ProtocolAnthropicMessages:
		return streamAnthropic(ctx, req, emit)
	case config.ProtocolOpenAIResponses:
		return streamOpenAIResponses(ctx, req, emit)
	default:
		return streamOpenAIChat(ctx, req, emit)
	}
}

// emitUsage 在流上报告一次请求的 token 用量并记录汇总；回复内容不写日志。
func emitUsage(emit func(Event), protocol, model string, u chat.UsageInfo) {
	if u.IsZero() {
		return
	}
	emit(Event{Kind: EventUsage, Usage: u})
	logx.Infof("chat", "%s stream model=%q usage input=%d cache_read=%d cache_write=%d output=%d",
		protocol, model, u.InputTokens, u.CacheReadTokens, u.CacheWriteTokens, u.OutputTokens)
}

// streamOpenAIChat 读取 Chat Completions 的 server-sent events：正文在
// delta.content，推理在 reasoning_content 或 reasoning，函数调用在
// delta.tool_calls。
func streamOpenAIChat(ctx context.Context, req Request, emit func(Event)) error {
	p := req.Provider
	m := req.Model
	logx.Infof("chat", "%s stream model=%q base=%s messages=%d tools=%d",
		config.ProtocolLabel(p.Protocol), m.ID, logx.SafeURL(config.ProviderBaseURL(p)), len(req.History), len(req.Tools))
	payload := map[string]any{
		"model":    strings.TrimSpace(m.ID),
		"stream":   true,
		"messages": openAIChatMessages(req),
		// 只有请求要求时，流式用量才会出现在最后一个空 choices 块里。
		"stream_options": map[string]any{"include_usage": true},
	}
	if !req.DisableCache {
		if key := strings.TrimSpace(req.CacheKey); key != "" && supportsOpenAIPromptCacheKey(p) {
			// 固定键让重复请求落到持有提示缓存的服务器（仅向 OpenAI 官方端点发送，避免兼容网关报 400/422）。
			payload["prompt_cache_key"] = key
		}
	}
	if req.NoThinking && m.Output > 0 {
		if reasoningFamily(m.ID) {
			payload["max_completion_tokens"] = m.Output
		} else {
			payload["max_tokens"] = m.Output
		}
	}
	if reasoningFamily(m.ID) {
		if req.NoThinking {
			payload["reasoning_effort"] = openAIMinEffort(m.ID)
		} else {
			payload["reasoning_effort"] = openAIReasoningEffort(req.Level)
		}
	}
	if tools := openAIChatTools(req.Tools); len(tools) > 0 {
		payload["tools"] = tools
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	httpReq, err := ProviderRequest(p, http.MethodPost, config.ProviderBaseURL(p)+"/chat/completions", body)
	if err != nil {
		logx.Warnf("chat", "%s stream model=%q: %v", config.ProtocolLabel(p.Protocol), m.ID, logx.SafeError(err))
		return err
	}
	httpReq = httpReq.WithContext(ctx)
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Cache-Control", "no-cache")
	resp, err := chatStreamDo(httpReq)
	if err != nil {
		logx.Warnf("chat", "%s stream model=%q: %v", config.ProtocolLabel(p.Protocol), m.ID, logx.SafeError(err))
		return err
	}
	defer resp.Body.Close()

	started := map[int]bool{}
	var usage chat.UsageInfo
	err = sse.Read(resp.Body, func(event string, data []byte) error {
		if string(data) == "[DONE]" {
			return sse.ErrStreamDone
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
			usage = chat.UsageFromOpenAI(chunk.Usage.PromptTokens, cached, chunk.Usage.CompletionTokens)
		}
		for _, choice := range chunk.Choices {
			if reasoning := firstNonEmpty(choice.Delta.ReasoningContent, choice.Delta.Reasoning); reasoning != "" {
				emit(Event{Kind: EventThinking, Text: reasoning})
			}
			if choice.Delta.Content != "" {
				emit(Event{Kind: EventText, Text: choice.Delta.Content})
			}
			for _, call := range choice.Delta.ToolCalls {
				if !started[call.Index] && (call.ID != "" || call.Function.Name != "") {
					started[call.Index] = true
					emit(Event{Kind: EventToolStart, Index: call.Index, ID: call.ID, Name: call.Function.Name})
				}
				if call.Function.Arguments != "" {
					emit(Event{Kind: EventToolArguments, Index: call.Index, Text: call.Function.Arguments})
				}
			}
		}
		return nil
	})
	emitUsage(emit, config.ProtocolLabel(p.Protocol), m.ID, usage)
	if errors.Is(err, sse.ErrStreamDone) {
		logx.Infof("chat", "%s stream model=%q done", config.ProtocolLabel(p.Protocol), m.ID)
		return nil
	}
	if err != nil {
		logx.Warnf("chat", "%s stream model=%q: %v", config.ProtocolLabel(p.Protocol), m.ID, logx.SafeError(err))
		return err
	}
	logx.Infof("chat", "%s stream model=%q done", config.ProtocolLabel(p.Protocol), m.ID)
	return nil
}

// streamOpenAIResponses 读取 Responses API 的事件：输出文本、推理摘要、
// 函数调用参数，以及保留到下一轮的 reasoning 项。
func streamOpenAIResponses(ctx context.Context, req Request, emit func(Event)) error {
	p := req.Provider
	m := req.Model
	logx.Infof("chat", "%s stream model=%q base=%s messages=%d tools=%d",
		config.ProtocolLabel(p.Protocol), m.ID, logx.SafeURL(config.ProviderBaseURL(p)), len(req.History), len(req.Tools))
	payload := map[string]any{
		"model":  strings.TrimSpace(m.ID),
		"stream": true,
		"input":  responseInputItems(req.History),
	}
	if !req.DisableCache {
		if key := strings.TrimSpace(req.CacheKey); key != "" {
			// 固定键让重复请求落到持有提示缓存的服务器。
			payload["prompt_cache_key"] = key
		}
	}
	if req.NoThinking && m.Output > 0 {
		payload["max_output_tokens"] = m.Output
	}
	if strings.TrimSpace(req.System) != "" {
		payload["instructions"] = req.System
	}
	if tools := responseTools(req.Tools); len(tools) > 0 {
		payload["tools"] = tools
	}
	if reasoningFamily(m.ID) {
		if req.NoThinking {
			payload["reasoning"] = map[string]any{"effort": openAIMinEffort(m.ID)}
		} else {
			// 摘要用于界面展示；对不公开原始推理的模型，原文是加密的。
			payload["reasoning"] = map[string]any{
				"effort":  openAIReasoningEffort(req.Level),
				"summary": "auto",
			}
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	httpReq, err := ProviderRequest(p, http.MethodPost, config.ProviderBaseURL(p)+"/responses", body)
	if err != nil {
		logx.Warnf("chat", "%s stream model=%q: %v", config.ProtocolLabel(p.Protocol), m.ID, logx.SafeError(err))
		return err
	}
	httpReq = httpReq.WithContext(ctx)
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Cache-Control", "no-cache")
	resp, err := chatStreamDo(httpReq)
	if err != nil {
		logx.Warnf("chat", "%s stream model=%q: %v", config.ProtocolLabel(p.Protocol), m.ID, logx.SafeError(err))
		return err
	}
	defer resp.Body.Close()

	started := map[int]bool{}
	sawDelta := map[int]bool{}
	var usage chat.UsageInfo
	err = sse.Read(resp.Body, func(event string, data []byte) error {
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
				emit(Event{Kind: EventText, Text: payload.Delta})
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			if payload.Delta != "" {
				emit(Event{Kind: EventThinking, Text: payload.Delta})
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
				emit(Event{
					Kind:   EventToolStart,
					Index:  payload.OutputIndex,
					ID:     item.CallID,
					ItemID: item.ID,
					Name:   item.Name,
				})
			}
		case "response.function_call_arguments.delta":
			sawDelta[payload.OutputIndex] = true
			if payload.Delta != "" {
				emit(Event{Kind: EventToolArguments, Index: payload.OutputIndex, Text: payload.Delta})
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
					emit(Event{
						Kind:   EventToolStart,
						Index:  payload.OutputIndex,
						ID:     item.CallID,
						ItemID: item.ID,
						Name:   item.Name,
					})
				}
				if !sawDelta[payload.OutputIndex] && item.Arguments != "" {
					emit(Event{Kind: EventToolArguments, Index: payload.OutputIndex, Text: item.Arguments})
				}
			case "reasoning":
				// 整项保留，包括加密内容，以便工具调用轮次原样回传。
				if len(payload.Item) > 0 {
					emit(Event{Kind: EventRawItem, Raw: payload.Item})
				}
			}
		case "response.completed":
			if u := payload.Response.Usage; u != nil {
				cached := 0
				if u.InputTokensDetails != nil {
					cached = u.InputTokensDetails.CachedTokens
				}
				usage = chat.UsageFromOpenAI(u.InputTokens, cached, u.OutputTokens)
			}
			return sse.ErrStreamDone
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
	emitUsage(emit, config.ProtocolLabel(p.Protocol), m.ID, usage)
	if errors.Is(err, sse.ErrStreamDone) {
		logx.Infof("chat", "%s stream model=%q done", config.ProtocolLabel(p.Protocol), m.ID)
		return nil
	}
	if err != nil {
		logx.Warnf("chat", "%s stream model=%q: %v", config.ProtocolLabel(p.Protocol), m.ID, logx.SafeError(err))
		return err
	}
	logx.Infof("chat", "%s stream model=%q done", config.ProtocolLabel(p.Protocol), m.ID)
	return nil
}

// streamAnthropic 读取 Claude Messages 的事件：文本、思考和工具调用都以
// 同一流中的内容块到达。只有支持扩展思考的模型，且历史中仍有有效签名
// 可回传时才请求思考。
func streamAnthropic(ctx context.Context, req Request, emit func(Event)) error {
	p := req.Provider
	m := req.Model
	maxTokens := m.Output
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	budget := 0
	if !req.NoThinking {
		budget = anthropicThinkingBudget(m.ID, req.Level, maxTokens)
		if budget > 0 && !anthropicCanThink(req.History) {
			budget = 0
		}
	}
	logx.Infof("chat", "%s stream model=%q base=%s messages=%d max_tokens=%d thinking_budget=%d tools=%d",
		config.ProtocolLabel(p.Protocol), m.ID, logx.SafeURL(config.ProviderBaseURL(p)), len(req.History), maxTokens, budget, len(req.Tools))
	messages := anthropicMessages(req.History)
	if !req.DisableCache {
		cacheAnthropicLastMessage(messages)
	}
	payload := map[string]any{
		"model":      strings.TrimSpace(m.ID),
		"max_tokens": maxTokens,
		"stream":     true,
		"messages":   messages,
	}
	if strings.TrimSpace(req.System) != "" {
		if req.DisableCache {
			payload["system"] = req.System
		} else {
			payload["system"] = []map[string]any{{
				"type":          "text",
				"text":          req.System,
				"cache_control": map[string]any{"type": "ephemeral"},
			}}
		}
	}
	if tools := anthropicTools(req.Tools); len(tools) > 0 {
		if !req.DisableCache {
			tools[len(tools)-1]["cache_control"] = map[string]any{"type": "ephemeral"}
		}
		payload["tools"] = tools
	}
	if budget > 0 {
		payload["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	httpReq, err := ProviderRequest(p, http.MethodPost, config.ProviderBaseURL(p)+"/messages", body)
	if err != nil {
		logx.Warnf("chat", "%s stream model=%q: %v", config.ProtocolLabel(p.Protocol), m.ID, logx.SafeError(err))
		return err
	}
	httpReq = httpReq.WithContext(ctx)
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Cache-Control", "no-cache")
	resp, err := chatStreamDo(httpReq)
	if err != nil {
		logx.Warnf("chat", "%s stream model=%q: %v", config.ProtocolLabel(p.Protocol), m.ID, logx.SafeError(err))
		return err
	}
	defer resp.Body.Close()

	type wireUsage struct {
		InputTokens              int `json:"input_tokens"`
		OutputTokens             int `json:"output_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	}
	var usage chat.UsageInfo
	err = sse.Read(resp.Body, func(event string, data []byte) error {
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
			usage = chat.UsageFromAnthropic(u.InputTokens, u.CacheReadInputTokens, u.CacheCreationInputTokens, 0)
		case "message_delta":
			if payload.Usage.OutputTokens > 0 {
				usage.OutputTokens = payload.Usage.OutputTokens
			}
		case "content_block_start":
			switch payload.Content.Type {
			case "tool_use":
				emit(Event{Kind: EventToolStart, Index: payload.Index, ID: payload.Content.ID, Name: payload.Content.Name})
			case "redacted_thinking":
				emit(Event{Kind: EventRedacted, Index: payload.Index, Text: payload.Content.Data})
			}
		case "content_block_delta":
			switch payload.Delta.Type {
			case "text_delta":
				if payload.Delta.Text != "" {
					emit(Event{Kind: EventText, Text: payload.Delta.Text})
				}
			case "thinking_delta":
				if payload.Delta.Thinking != "" {
					emit(Event{Kind: EventThinking, Text: payload.Delta.Thinking})
				}
			case "signature_delta":
				if payload.Delta.Signature != "" {
					emit(Event{Kind: EventSignature, Index: payload.Index, Text: payload.Delta.Signature})
				}
			case "input_json_delta":
				if payload.Delta.PartialJSON != "" {
					emit(Event{Kind: EventToolArguments, Index: payload.Index, Text: payload.Delta.PartialJSON})
				}
			}
		case "message_stop":
			return sse.ErrStreamDone
		case "error":
			if payload.Error.Message != "" {
				return errors.New(payload.Error.Message)
			}
			return errors.New("模型回复失败")
		}
		return nil
	})
	emitUsage(emit, config.ProtocolLabel(p.Protocol), m.ID, usage)
	if errors.Is(err, sse.ErrStreamDone) {
		logx.Infof("chat", "%s stream model=%q done", config.ProtocolLabel(p.Protocol), m.ID)
		return nil
	}
	if err != nil {
		logx.Warnf("chat", "%s stream model=%q: %v", config.ProtocolLabel(p.Protocol), m.ID, logx.SafeError(err))
		return err
	}
	logx.Infof("chat", "%s stream model=%q done", config.ProtocolLabel(p.Protocol), m.ID)
	return nil
}

// imageDataURL 把一张图片拼成 data URL：Chat Completions 与 Responses 都
// 用这种形式传内联图片，不再额外上传。
func imageDataURL(img chat.Image) string {
	return "data:" + img.Media + ";base64," + img.Data
}

// openAIChatImageParts 把带图的一轮转成 Chat Completions 的内容块：先文本，
// 后每张图片一个 image_url 块。没有文字的纯图片消息只带图片块。
func openAIChatImageParts(m chat.Message) []map[string]any {
	parts := make([]map[string]any, 0, len(m.Images)+1)
	if text := strings.TrimSpace(m.Text); text != "" {
		parts = append(parts, map[string]any{"type": "text", "text": m.Text})
	}
	for _, img := range m.Images {
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": imageDataURL(img)},
		})
	}
	return parts
}

// responseImageParts 把带图的一轮转成 Responses 的输入内容块。Responses 把
// 文字块叫 input_text、图片块叫 input_image，图片同样用 data URL。
func responseImageParts(m chat.Message) []map[string]any {
	parts := make([]map[string]any, 0, len(m.Images)+1)
	if text := strings.TrimSpace(m.Text); text != "" {
		parts = append(parts, map[string]any{"type": "input_text", "text": m.Text})
	}
	for _, img := range m.Images {
		parts = append(parts, map[string]any{
			"type":      "input_image",
			"image_url": imageDataURL(img),
		})
	}
	return parts
}

// anthropicImageBlocks 把带图的一轮转成 Messages 的内容块。Anthropic 的图片
// 块用 source.base64 携带正文，与另外两个协议的 data URL 不同。
func anthropicImageBlocks(m chat.Message) []map[string]any {
	blocks := make([]map[string]any, 0, len(m.Images)+1)
	if text := strings.TrimSpace(m.Text); text != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": m.Text})
	}
	for _, img := range m.Images {
		blocks = append(blocks, map[string]any{
			"type": "image",
			"source": map[string]any{
				"type":       "base64",
				"media_type": img.Media,
				"data":       img.Data,
			},
		})
	}
	return blocks
}

// openAIChatMessages 把对话转成 Chat Completions 消息：system 轮、用户
// 正文，以及每个助手轮次的调用和对应结果。
func openAIChatMessages(req Request) []map[string]any {
	out := make([]map[string]any, 0, len(req.History)+1)
	if strings.TrimSpace(req.System) != "" {
		role := "system"
		if reasoningFamily(req.Model.ID) {
			// OpenAI 的推理系列接受 developer 指令。
			role = "developer"
		}
		out = append(out, map[string]any{"role": role, "content": req.System})
	}
	for _, m := range req.History {
		switch m.Role {
		case chat.RoleUser:
			// 带图的一轮要发成内容块数组；纯文本保持字符串，兼容只收
			// 字符串的用户消息的端点。
			if len(m.Images) > 0 {
				out = append(out, map[string]any{"role": "user", "content": openAIChatImageParts(m)})
				continue
			}
			out = append(out, map[string]any{"role": "user", "content": m.Text})
		case chat.RoleAssistant:
			for _, group := range roundGroups(&m) {
				var text strings.Builder
				var calls []map[string]any
				for _, part := range group {
					switch part.Kind {
					case chat.PartText:
						text.WriteString(part.Text)
					case chat.PartTool:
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

// responseInputItems 把对话转成 Responses 的输入项。
func responseInputItems(history []chat.Message) []any {
	out := make([]any, 0, len(history))
	for _, m := range history {
		switch m.Role {
		case chat.RoleUser:
			if len(m.Images) > 0 {
				out = append(out, map[string]any{"role": "user", "content": responseImageParts(m)})
				continue
			}
			out = append(out, map[string]any{"role": "user", "content": m.Text})
		case chat.RoleAssistant:
			for _, group := range roundGroups(&m) {
				var text strings.Builder
				var calls []*chat.ToolCall
				for _, part := range group {
					switch part.Kind {
					case chat.PartText:
						text.WriteString(part.Text)
					case chat.PartRaw:
						if len(part.Raw) > 0 {
							out = append(out, json.RawMessage(part.Raw))
						}
					case chat.PartTool:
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

// anthropicMessages 把对话转成 Messages 轮次：助手轮次携带 thinking、
// text 和 tool_use 块；工具结果由 user 轮回复。
func anthropicMessages(history []chat.Message) []map[string]any {
	out := make([]map[string]any, 0, len(history)*2)
	for _, m := range history {
		switch m.Role {
		case chat.RoleUser:
			if len(m.Images) > 0 {
				out = append(out, map[string]any{"role": "user", "content": anthropicImageBlocks(m)})
				continue
			}
			out = append(out, map[string]any{"role": "user", "content": m.Text})
		case chat.RoleAssistant:
			for _, group := range roundGroups(&m) {
				var blocks []map[string]any
				var calls []*chat.ToolCall
				for _, part := range group {
					switch part.Kind {
					case chat.PartThinking:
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
					case chat.PartText:
						if part.Text != "" {
							blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
						}
					case chat.PartTool:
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
						if call.IsError || call.Status == chat.ToolRejected {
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

// cacheAnthropicLastMessage 在最后一条消息的最后一个内容块上设置提示缓存
// 断点，让下一次请求能从缓存读取整个前缀（工具、系统提示和各轮对话）。
// system 保持纯字符串：消息末尾的断点同样覆盖它，只接受字符串形式的
// 端点也仍可工作。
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

// roundGroups 按产生顺序把消息的片段拆成各轮次。
func roundGroups(m *chat.Message) [][]chat.Part {
	var groups [][]chat.Part
	for _, part := range m.Parts {
		if len(groups) == 0 || groups[len(groups)-1][0].Round != part.Round {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], part)
	}
	return groups
}

// doneTool 返回结果已就绪、可以回传的调用。流中断的调用会被略过，
// 保证各协议的调用与结果配对规则不被破坏。
func doneTool(part chat.Part) (*chat.ToolCall, bool) {
	if part.Kind != chat.PartTool || part.Tool == nil || part.Tool.Name == "" || part.Tool.ID == "" {
		return nil, false
	}
	if part.Tool.Result == "" {
		return nil, false
	}
	return part.Tool, true
}

// toolArguments 返回调用携带的原始 JSON 字符串，为空时返回 "{}"。
func toolArguments(call *chat.ToolCall) string {
	if strings.TrimSpace(call.Arguments) == "" {
		return "{}"
	}
	return call.Arguments
}

// toolInput 把调用参数解码成 Anthropic 期望的对象；解码失败时返回空对象。
func toolInput(call *chat.ToolCall) any {
	var input any = map[string]any{}
	if err := json.Unmarshal([]byte(toolArguments(call)), &input); err != nil {
		return map[string]any{}
	}
	return input
}

// openAIChatTools 构造 Chat Completions 的工具列表。
func openAIChatTools(specs []tool.Spec) []map[string]any {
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

// responseTools 构造 Responses 的工具列表。
func responseTools(specs []tool.Spec) []map[string]any {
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

// anthropicTools 构造 Messages 的工具列表。
func anthropicTools(specs []tool.Spec) []map[string]any {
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

// anthropicCanThink 报告历史中最后一个助手轮次能否在启用思考时重放。
// 旧对话可能只存了思考文本而没有签名，API 会拒绝这种历史；这类对话
// 不带思考继续聊天。
func anthropicCanThink(history []chat.Message) bool {
	for i := len(history) - 1; i >= 0; i-- {
		m := &history[i]
		if m.Role != chat.RoleAssistant {
			continue
		}
		for _, part := range m.Parts {
			if part.Kind != chat.PartThinking {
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

// chatStreamDo 发送流式请求；响应失败时读取提供商的错误信息。
func chatStreamDo(req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := chatHTTPClient.Do(req)
	if err != nil {
		logx.Warnf("chat", "%s %s failed: %v", req.Method, logx.SafeURL(req.URL.String()), logx.SafeError(err))
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		text := providerErrorText(resp.Status, body)
		logx.Warnf("chat", "%s %s -> %s: %s", req.Method, logx.SafeURL(req.URL.String()), resp.Status, logx.SafeText(text, 300))
		return nil, fmt.Errorf("%s", text)
	}
	logx.Verbosef("chat", "%s %s -> %s in %v", req.Method, logx.SafeURL(req.URL.String()), resp.Status, time.Since(start))
	return resp, nil
}

// anthropicThinkingBudget 返回支持扩展思考的 Claude 模型的思考预算；
// 模型不支持或输出预算太小无法分配时返回零。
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

// anthropicThinkingModel 报告模型 ID 是否指向支持扩展思考的 Claude 模型。
// 应用没有逐模型的能力标记，因此只识别带该能力的模型名，其余模型不带
// 思考请求。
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

// reasoningFamily 报告模型 ID 是否属于 Responses 请求可带推理摘要的系列。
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

// supportsOpenAIPromptCacheKey 报告该提供商是否应发送 OpenAI 专属的 prompt_cache_key。
// 第三方 OpenAI 兼容网关往往严格校验未知字段，发送该字段可能返回 HTTP 400/422。
func supportsOpenAIPromptCacheKey(p config.Provider) bool {
	if strings.EqualFold(strings.TrimSpace(p.ID), "openai") {
		return true
	}
	u, err := url.Parse(config.ProviderBaseURL(p))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "api.openai.com" || strings.HasSuffix(host, ".openai.com")
}

// openAIMinEffort 返回一次性辅助调用（关闭思考）使用的最低 reasoning_effort。
func openAIMinEffort(modelID string) string {
	id := strings.ToLower(modelID)
	if strings.Contains(id, "gpt-5") || strings.Contains(id, "gpt5") {
		return "minimal"
	}
	return "low"
}

// openAIReasoningEffort 把内部推理档位映射到 OpenAI reasoning_effort。
func openAIReasoningEffort(level int) string {
	if level <= 0 {
		return "low"
	}
	if level == 1 {
		return "medium"
	}
	return "high"
}
