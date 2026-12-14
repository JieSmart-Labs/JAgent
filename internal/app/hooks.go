package app

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"jagent/internal/logx"
	"jagent/internal/plugins"
)

// hookDefaultTimeout 是单个插件处理一次 hook 的上限。超时按 allow 继续，
// 不能因为一个插件卡住让整个回合不可用。App.HookTimeout 可以覆盖它，测试
// 用它把 5 秒缩短。
const hookDefaultTimeout = 5 * time.Second

// hookTotalBudget 是整条 hook 链的合计上限。runHooks 串行调用多个插件，
// 只限单次超时的话，N 个卡住的插件会把调用方拖住 N×5 秒；Send 由输入框在
// 主线程调用，这个值直接决定界面最长冻结时间，因此与单 hook 上限取同一档。
// 实际预算取 min(hookTimeout(), hookTotalBudget)，测试缩短 HookTimeout 时
// 总预算跟着缩短。
const hookTotalBudget = 5 * time.Second

// hookMinRemaining 是继续调用下一个插件所需的最小剩余预算。整链预算快用完
// 时剩下的几毫秒不可能让插件做出有效判断，直接按预算耗尽处理，不发一个必然
// 立刻超时的请求；这也让「第二个插件被跳过」可复现，而不是取决于计时抖动。
const hookMinRemaining = 50 * time.Millisecond

// hookPayloadLimit 是单个字符串进 hook 载荷的上限。工具输出、用户输入这类
// 内容只给插件看开头，避免把整份数据送出进程。
const hookPayloadLimit = 8 << 10

// hookTruncatedMark 追加在被裁剪的载荷字符串末尾，让插件知道内容不完整。
const hookTruncatedMark = "（已截断至 8KB）"

// hookRedactedMark 替换载荷里的凭据值。
const hookRedactedMark = "（已隐藏）"

// hookStopContinueLimit 是 Stop 事件要求继续的次数上限；第 4 次起忽略。
const hookStopContinueLimit = 3

// hookTarget 是一次 hook 调用的目标：插件名与它的 hook 通道。
type hookTarget struct {
	name  string
	hooks *plugins.Hooks
}

// runHooks 串行调用当前在跑且清单声明了该事件的插件，返回聚合结论。
// initial 是调用方给的初始决策（例如需要审批时传 ask），聚合只能收紧不能
// 放宽。没有插件声明该事件时直接返回 initial，不发任何请求。
//
// 整条链共享 hookTotalBudget（与单 hook 上限取较小值）：预算耗尽后剩余插件
// 视为 allow 并 warn。调用方可能在主线程上（Send），这条上限就是界面最长
// 冻结时间。
func (a *App) runHooks(ctx context.Context, event plugins.HookEvent, initial string, payload any) plugins.HookOutcome {
	state := newHookState(initial)
	targets := a.hookTargets(event)
	if len(targets) == 0 {
		return state.outcome()
	}
	payload = truncateHookPayload(payload)
	single := a.hookTimeout()
	budget := single
	if hookTotalBudget < budget {
		budget = hookTotalBudget
	}
	chainCtx, chainCancel := context.WithTimeout(ctx, budget)
	defer chainCancel()
	started := time.Now()
	attempted := 0
	for _, target := range targets {
		if ctx.Err() != nil {
			logx.Verbosef("plugin", "%s hook %s skipped: turn cancelled", target.name, event)
			break
		}
		timeout := single
		if deadline, ok := chainCtx.Deadline(); ok {
			remaining := time.Until(deadline)
			if remaining < timeout {
				timeout = remaining
			}
		}
		if timeout <= 0 || timeout < hookMinRemaining {
			logx.Warnf("plugin", "hook %s budget exhausted after %s, remaining plugins skipped",
				event, time.Since(started).Round(time.Millisecond))
			break
		}
		hookCtx, cancel := context.WithTimeout(chainCtx, timeout)
		outcome, err := target.hooks.Run(hookCtx, event, payload)
		cancel()
		attempted++
		if err != nil {
			// 超时、进程退出、协议错误都按 allow 继续：hook 不能让回合卡死。
			logx.Warnf("plugin", "%s hook %s failed, treated as allow: %s", target.name, event, logx.SafeError(err))
			continue
		}
		if state.apply(target.name, outcome) {
			logx.Noticef("plugin", "%s hook %s denied", target.name, event)
			return state.outcome()
		}
	}
	logx.Verbosef("plugin", "hook %s decision=%s from %d/%d plugin(s)", event, state.decision, attempted, len(targets))
	return state.outcome()
}

// hookTimeout 返回单次 hook 的等待上限。
func (a *App) hookTimeout() time.Duration {
	if a.HookTimeout > 0 {
		return a.HookTimeout
	}
	return hookDefaultTimeout
}

// hookTargets 取声明了该事件并在跑的插件，顺序与发现顺序（PluginProcs）
// 一致。先查事件位图做快速返回：没有插件声明任何 hook 时，连主线程屏障都
// 不做。位图只在主线程随进程表重建，可能比实际状态新一点，真正的成员与
// 「在跑」判定仍在屏障内完成。
func (a *App) hookTargets(event plugins.HookEvent) []hookTarget {
	if a.pluginHookMask.Load()&hookMaskBit(event) == 0 {
		return nil
	}
	var targets []hookTarget
	a.onMainSync(func() {
		for _, rt := range a.PluginProcs {
			if rt.hooks == nil || rt.proc == nil || rt.proc.State() != plugins.ProcRunning {
				continue
			}
			if !hookDeclared(rt.plugin.Manifest.Hooks, event) {
				continue
			}
			targets = append(targets, hookTarget{name: rt.plugin.Name, hooks: rt.hooks})
		}
	})
	return targets
}

// refreshPluginHookMask 按进程表重算声明的事件位图。只在主线程、PluginProcs
// 变动之后调用；位图只用于「有没有可能」判断，不要求精确到进程状态。
func (a *App) refreshPluginHookMask() {
	var mask uint32
	for _, rt := range a.PluginProcs {
		for _, name := range rt.plugin.Manifest.Hooks {
			mask |= hookMaskBit(plugins.HookEvent(name))
		}
	}
	a.pluginHookMask.Store(mask)
}

// hookMaskBit 返回事件在位图里对应的位；未知事件返回 0，位上不会出现。
func hookMaskBit(event plugins.HookEvent) uint32 {
	for i, known := range plugins.HookEvents {
		if known == event {
			return 1 << uint(i)
		}
	}
	return 0
}

// hookDeclared 报告清单里的 hooks 是否含这个事件。
func hookDeclared(hooks []string, event plugins.HookEvent) bool {
	for _, name := range hooks {
		if name == string(event) {
			return true
		}
	}
	return false
}

// hookState 在串行调用中累积聚合结论。决策按 allow < ask < deny 取最严；
// Text 取第一个非空值（deny 的文本优先，用于给出拒绝原因）；Continue 只要
// 有一个为真就是真。
type hookState struct {
	decision string
	text     string
	cont     bool
}

// newHookState 用调用方给的初始决策开一次聚合；空串按 allow。
func newHookState(initial string) *hookState {
	return &hookState{decision: normalizeHookDecision(initial)}
}

// apply 合并一个插件的答复，返回是否已经 deny（调用方据此停止后续调用）。
func (s *hookState) apply(plugin string, outcome plugins.HookOutcome) bool {
	next := normalizeHookDecision(outcome.Decision)
	if hookDecisionRank(next) < hookDecisionRank(s.decision) {
		// 只能收紧：插件试图放宽时忽略并留痕，这正是「deny 不能改成 allow」。
		logx.Warnf("plugin", "%s hook tried to relax decision %s -> %s, ignored", plugin, s.decision, next)
	} else if hookDecisionRank(next) > hookDecisionRank(s.decision) {
		s.decision = next
	}
	if text := strings.TrimSpace(outcome.Text); text != "" && (s.text == "" || next == plugins.HookDecisionDeny) {
		s.text = outcome.Text
	}
	if outcome.Continue {
		s.cont = true
	}
	return s.decision == plugins.HookDecisionDeny
}

// outcome 把聚合状态转成公开结论。
func (s *hookState) outcome() plugins.HookOutcome {
	return plugins.HookOutcome{Decision: s.decision, Text: s.text, Continue: s.cont}
}

// normalizeHookDecision 把决策收敛到 allow / ask / deny；空串与未知值按
// allow。
func normalizeHookDecision(decision string) string {
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case plugins.HookDecisionAsk:
		return plugins.HookDecisionAsk
	case plugins.HookDecisionDeny:
		return plugins.HookDecisionDeny
	default:
		return plugins.HookDecisionAllow
	}
}

// hookDecisionRank 给决策排序：allow 最宽、deny 最严。未知值按 allow。
func hookDecisionRank(decision string) int {
	switch normalizeHookDecision(decision) {
	case plugins.HookDecisionDeny:
		return 2
	case plugins.HookDecisionAsk:
		return 1
	default:
		return 0
	}
}

// hookInitialDecision 把「本来要不要问」翻成聚合的初始档：需要审批时从 ask
// 起，否则从 allow 起。插件只能在这个基础上收紧。
func hookInitialDecision(needsApproval bool) string {
	if needsApproval {
		return plugins.HookDecisionAsk
	}
	return plugins.HookDecisionAllow
}

// truncateHookPayload 把载荷里的长字符串裁到 8KB 并追加中文标记。只处理
// 字符串、map[string]any 与 []any 三种结构，其他值原样返回。字符串同时
// 走一遍凭据抹除。
func truncateHookPayload(payload any) any {
	switch value := payload.(type) {
	case string:
		return truncateHookText(redactHookText(value))
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			out[key] = truncateHookPayload(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = truncateHookPayload(item)
		}
		return out
	default:
		return payload
	}
}

// truncateHookText 按字节上限截断字符串，并保证不切开一个 rune；被截断时
// 追加标记。
func truncateHookText(text string) string {
	if len(text) <= hookPayloadLimit {
		return text
	}
	cut := hookPayloadLimit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + hookTruncatedMark
}

// hookSecretPattern 匹配常见的凭据写法：Authorization 头的值，以及 sk- 前缀
// 的密钥。载荷来自工具输出或用户输入，可能夹带这些内容，出宿主机之前先按
// 样式抹掉。
var hookSecretPattern = regexp.MustCompile(`(?i)(authorization\s*:\s*[^\r\n]+)|\bsk-[A-Za-z0-9_-]{8,}\b`)

// redactHookText 抹掉一段自由文本里像凭据的片段。它只是兜底：结构化参数的
// 键名匹配在 redactHookArguments 里做。
func redactHookText(text string) string {
	if text == "" {
		return text
	}
	return hookSecretPattern.ReplaceAllString(text, hookRedactedMark)
}

// toolHookPayload 构造工具事件的载荷：只放工具名、参数 JSON、工作区路径与
// 结果或错误文本。参数里的凭据字段会被隐藏，长文本由 truncateHookPayload 裁
// 到 8KB；会话历史正文不在这里出现。
//
// 成功与失败用不同的键：成功结果进 result，失败原因进 error。两处共用 error
// 会让插件分不清这次调用到底成功还是失败——PostToolUse 与 PostToolUseFailure
// 是不同事件，但载荷本身也必须自洽。errText 为空表示成功。
func (a *App) toolHookPayload(call *ToolCall, errText string) map[string]any {
	payload := map[string]any{
		"tool":      call.Name,
		"arguments": redactHookArguments(ToolArguments(call)),
		"workspace": a.WorkspaceRoot,
	}
	if errText != "" {
		payload["error"] = errText
	}
	return payload
}

// toolHookResultPayload 构造一次成功工具调用的载荷：输出放在 result 键下。
func (a *App) toolHookResultPayload(call *ToolCall, result string) map[string]any {
	payload := map[string]any{
		"tool":      call.Name,
		"arguments": redactHookArguments(ToolArguments(call)),
		"workspace": a.WorkspaceRoot,
		"result":    result,
	}
	return payload
}

// sessionHookPayload 构造会话事件的载荷：只有工作区与会话标识，没有任何
// 消息正文。
func (a *App) sessionHookPayload(conversationID string) map[string]any {
	return map[string]any{
		"workspace":    a.WorkspaceRoot,
		"conversation": conversationID,
	}
}

// promptHookPayload 构造 UserPromptSubmit 的载荷：用户这一条输入（按 8KB
// 裁剪）与工作区。
func (a *App) promptHookPayload(prompt string) map[string]any {
	return map[string]any{
		"prompt":    truncateHookText(prompt),
		"workspace": a.WorkspaceRoot,
	}
}

// sensitiveHookKeys 是参数 JSON 里需要隐藏的键，全部小写比较。命中时值被
// 替换为固定文本，键本身保留，插件仍能看出工具收到了哪些参数。
var sensitiveHookKeys = map[string]bool{
	"authorization": true,
	"api_key":       true,
	"api-key":       true,
	"apikey":        true,
	"x-api-key":     true,
	"token":         true,
	"access_token":  true,
	"secret":        true,
	"password":      true,
}

// redactHookArguments 隐藏参数 JSON 里的凭据字段并重新编码；不是合法 JSON
// 时返回固定的错误说明，绝不把原文交给插件。
func redactHookArguments(arguments string) string {
	var value any
	if err := json.Unmarshal([]byte(arguments), &value); err != nil {
		return "（参数不是合法 JSON）"
	}
	body, err := json.Marshal(redactHookValue(value))
	if err != nil {
		return "（参数无法编码）"
	}
	return string(body)
}

// redactHookValue 递归遍历 JSON 值，把敏感键的值替换为隐藏标记。
func redactHookValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if sensitiveHookKeys[strings.ToLower(strings.TrimSpace(key))] {
				out[key] = hookRedactedMark
				continue
			}
			out[key] = redactHookValue(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = redactHookValue(item)
		}
		return out
	default:
		return value
	}
}
