package plugins

import (
	"context"
	"fmt"
	"strings"
	"time"

	"jagent/internal/logx"
)

// hook/run 的决策值。空响应按 allow 处理，未知值同样降级为 allow：宿主
// 不能因为插件写错一个字符串就阻断用户的回合。
const (
	HookDecisionAllow = "allow"
	HookDecisionAsk   = "ask"
	HookDecisionDeny  = "deny"
)

// HookOutcome 是插件对一次 hook 的答复。它只影响当次决策，不写进会话
// 历史。
type HookOutcome struct {
	// Decision 是 allow / ask / deny 之一；插件没给决策时为 allow。
	Decision string
	// Text 是改写后的文本，PostToolUse / PostToolUseFailure 用它替换工具
	// 结果；其他事件忽略。
	Text string
	// Continue 为真表示 Stop 事件要求再跑一轮；其他事件忽略。
	Continue bool
}

// Hooks 是宿主与一个插件进程之间的 hook 通道。它只负责发请求与解析答复，
// 收紧规则与超时聚合在 app 层。
type Hooks struct {
	proc *Process
}

// NewHooks 在一个插件进程上建立 hook 通道；进程未启动也可以先创建，Run
// 时会报错。
func NewHooks(proc *Process) *Hooks {
	return &Hooks{proc: proc}
}

// Run 请插件处理一次 hook。params 是事件名、原样载荷与剩余毫秒数；插件
// 返回的决策非法或为空时按 allow 处理。进程未运行或连接为空时返回中文
// 错误，不 panic。
func (h *Hooks) Run(ctx context.Context, event HookEvent, payload any) (HookOutcome, error) {
	if h == nil || h.proc == nil {
		return HookOutcome{}, fmt.Errorf("插件未运行，无法处理 %s 事件", event)
	}
	transport := h.proc.Transport()
	if transport == nil {
		return HookOutcome{}, fmt.Errorf("插件 %s 未运行，无法处理 %s 事件", h.proc.plugin.Name, event)
	}
	var deadlineMs int64
	if deadline, ok := ctx.Deadline(); ok {
		deadlineMs = time.Until(deadline).Milliseconds()
		if deadlineMs < 0 {
			deadlineMs = 0
		}
	}
	params := map[string]any{
		"event":      string(event),
		"payload":    payload,
		"deadlineMs": deadlineMs,
	}
	var result struct {
		Decision string `json:"decision"`
		Text     string `json:"text"`
		Continue bool   `json:"continue"`
	}
	logx.Verbosef("plugin", "%s hook/run %s", h.proc.plugin.Name, event)
	if err := h.proc.Transport().Request(ctx, "hook/run", params, &result); err != nil {
		logx.Warnf("plugin", "%s hook/run %s failed: %s", h.proc.plugin.Name, event, logx.SafeError(err))
		return HookOutcome{}, fmt.Errorf("插件 %s 处理 %s 事件失败：%w", h.proc.plugin.Name, event, err)
	}
	outcome := HookOutcome{
		Decision: normalizeHookDecision(result.Decision),
		Text:     result.Text,
		Continue: result.Continue,
	}
	if trim := strings.ToLower(strings.TrimSpace(result.Decision)); outcome.Decision == HookDecisionAllow && trim != "" && trim != HookDecisionAllow {
		logx.Warnf("plugin", "%s hook/run %s returned unknown decision %q, treated as allow",
			h.proc.plugin.Name, event, logx.SafeText(result.Decision, 40))
	}
	return outcome, nil
}

// normalizeHookDecision 把插件给的决策收敛到三个合法值；空值与未知值都按
// allow 处理。
func normalizeHookDecision(decision string) string {
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "", HookDecisionAllow:
		return HookDecisionAllow
	case HookDecisionAsk:
		return HookDecisionAsk
	case HookDecisionDeny:
		return HookDecisionDeny
	default:
		return HookDecisionAllow
	}
}
