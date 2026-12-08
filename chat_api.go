package main

import (
	"context"
	"strings"

	"jagent/internal/llm"
)

// 协议流式的类型与实现定义在 internal/llm；这里保留短名给视图与 agent。
type (
	streamEventKind = llm.EventKind
	streamEvent     = llm.Event
	streamRequest   = llm.Request
	streamFunc      = llm.Func
)

const (
	streamText          = llm.EventText
	streamThinking      = llm.EventThinking
	streamSignature     = llm.EventSignature
	streamRedacted      = llm.EventRedacted
	streamToolStart     = llm.EventToolStart
	streamToolArguments = llm.EventToolArguments
	streamRawItem       = llm.EventRawItem
	streamUsage         = llm.EventUsage
)

func streamProvider(ctx context.Context, req streamRequest, emit func(streamEvent)) error {
	return llm.Stream(ctx, req, emit)
}

// toolArguments 是调用携带的原始 JSON，空参数写 "{}"。
func toolArguments(call *toolCall) string {
	if strings.TrimSpace(call.Arguments) == "" {
		return "{}"
	}
	return call.Arguments
}
