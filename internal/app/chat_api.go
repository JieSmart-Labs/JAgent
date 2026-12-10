package app

import (
	"context"
	"strings"

	"jagent/internal/llm"
)

// 协议流式的类型与实现定义在 internal/llm；这里保留短名给视图与 agent。
type (
	StreamEventKind = llm.EventKind
	StreamEvent     = llm.Event
	StreamRequest   = llm.Request
	StreamFunc      = llm.Func
)

const (
	StreamText          = llm.EventText
	StreamThinking      = llm.EventThinking
	StreamSignature     = llm.EventSignature
	StreamRedacted      = llm.EventRedacted
	StreamToolStart     = llm.EventToolStart
	StreamToolArguments = llm.EventToolArguments
	StreamRawItem       = llm.EventRawItem
	StreamUsage         = llm.EventUsage
)

// StreamProvider 把请求交给 llm 的流式实现，并逐事件回调 emit。
func StreamProvider(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
	return llm.Stream(ctx, req, emit)
}

// ToolArguments 是调用携带的原始 JSON，空参数写 "{}"。
func ToolArguments(call *ToolCall) string {
	if strings.TrimSpace(call.Arguments) == "" {
		return "{}"
	}
	return call.Arguments
}
