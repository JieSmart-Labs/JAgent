package chat

import "math"

// UsageInfo 是一次请求或一轮对话的 token 用量，已跨协议归一化。
// InputTokens 是没有命中提示缓存的输入；缓存字段单独保存，使 OpenAI 的
// "缓存是输入子集"与 Anthropic 的"缓存单独计数"读法一致。
type UsageInfo struct {
	InputTokens      int `json:"input,omitempty"`
	OutputTokens     int `json:"output,omitempty"`
	CacheReadTokens  int `json:"cache_read,omitempty"`
	CacheWriteTokens int `json:"cache_write,omitempty"`
}

// Add 返回两次用量之和，用于一轮里多个工具轮次的累加。
func (u UsageInfo) Add(v UsageInfo) UsageInfo {
	return UsageInfo{
		InputTokens:      u.InputTokens + v.InputTokens,
		OutputTokens:     u.OutputTokens + v.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens + v.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + v.CacheWriteTokens,
	}
}

// TotalInput 是请求作为上下文发送的全部输入：新输入加上提示缓存读写的
// 部分。
func (u UsageInfo) TotalInput() int {
	return u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// HitPercent 是提示缓存提供的输入占比。没有输入的报告读作零。
func (u UsageInfo) HitPercent() int {
	total := u.TotalInput()
	if total <= 0 {
		return 0
	}
	return int(math.Round(float64(u.CacheReadTokens) * 100 / float64(total)))
}

// IsZero 报告提供商是否没有报告任何可显示的用量。
func (u UsageInfo) IsZero() bool {
	return u == UsageInfo{}
}

// UsageFromOpenAI 归一化 OpenAI 的用量：prompt token 数包含缓存命中的
// token。DeepSeek 单独报告命中数但仍计入 prompt_tokens，所以同样相减。
func UsageFromOpenAI(inputTokens, cachedTokens, outputTokens int) UsageInfo {
	if cachedTokens < 0 {
		cachedTokens = 0
	}
	if cachedTokens > inputTokens {
		cachedTokens = inputTokens
	}
	return UsageInfo{
		InputTokens:     inputTokens - cachedTokens,
		OutputTokens:    outputTokens,
		CacheReadTokens: cachedTokens,
	}
}

// UsageFromAnthropic 归一化 Anthropic 的用量：input_tokens 只是缓存没有
// 读写的那部分。
func UsageFromAnthropic(inputTokens, cacheReadTokens, cacheWriteTokens, outputTokens int) UsageInfo {
	return UsageInfo{
		InputTokens:      inputTokens,
		OutputTokens:     outputTokens,
		CacheReadTokens:  cacheReadTokens,
		CacheWriteTokens: cacheWriteTokens,
	}
}

// TotalUsage 汇总一条会话里每条助手回复的用量，用于显示会话总量。
func TotalUsage(conv *Conversation) UsageInfo {
	var total UsageInfo
	if conv == nil {
		return total
	}
	for _, m := range conv.Messages {
		if m.Role == RoleAssistant {
			total = total.Add(m.Usage)
		}
	}
	return total
}
