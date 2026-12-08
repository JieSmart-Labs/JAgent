package main

import "math"

// usageInfo is one request's or one turn's token usage, normalized across
// protocols. InputTokens is the input that missed the prompt cache; the
// cache fields are kept apart, so a provider that reports a cached subset
// (OpenAI) and one that reports separate counts (Anthropic) read the same.
type usageInfo struct {
	InputTokens      int `json:"input,omitempty"`
	OutputTokens     int `json:"output,omitempty"`
	CacheReadTokens  int `json:"cache_read,omitempty"`
	CacheWriteTokens int `json:"cache_write,omitempty"`
}

// add returns the sum of two usages, as a turn's tool rounds add up.
func (u usageInfo) add(v usageInfo) usageInfo {
	return usageInfo{
		InputTokens:      u.InputTokens + v.InputTokens,
		OutputTokens:     u.OutputTokens + v.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens + v.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + v.CacheWriteTokens,
	}
}

// totalInput is everything the request sent as context: new input plus what
// the prompt cache read and wrote.
func (u usageInfo) totalInput() int {
	return u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// hitPercent is the share of the input the prompt cache served. A request
// that reported no input reads as zero.
func (u usageInfo) hitPercent() int {
	total := u.totalInput()
	if total <= 0 {
		return 0
	}
	return int(math.Round(float64(u.CacheReadTokens) * 100 / float64(total)))
}

// isZero reports whether the provider reported nothing to show.
func (u usageInfo) isZero() bool {
	return u == usageInfo{}
}

// usageFromOpenAI normalizes OpenAI's usage, where the prompt token count
// includes the tokens the prompt cache served. DeepSeek reports the hit
// separately but still counts it in prompt_tokens, so the same subtraction
// applies.
func usageFromOpenAI(inputTokens, cachedTokens, outputTokens int) usageInfo {
	if cachedTokens < 0 {
		cachedTokens = 0
	}
	if cachedTokens > inputTokens {
		cachedTokens = inputTokens
	}
	return usageInfo{
		InputTokens:     inputTokens - cachedTokens,
		OutputTokens:    outputTokens,
		CacheReadTokens: cachedTokens,
	}
}

// usageFromAnthropic normalizes Anthropic's usage, where input_tokens is
// only the part the cache did not read or write.
func usageFromAnthropic(inputTokens, cacheReadTokens, cacheWriteTokens, outputTokens int) usageInfo {
	return usageInfo{
		InputTokens:      inputTokens,
		OutputTokens:     outputTokens,
		CacheReadTokens:  cacheReadTokens,
		CacheWriteTokens: cacheWriteTokens,
	}
}

// conversationUsage sums every assistant reply's usage, restored from the
// database with the messages.
func conversationUsage(conv *conversation) usageInfo {
	var total usageInfo
	if conv == nil {
		return total
	}
	for _, m := range conv.Messages {
		if m.Role == chatAssistant {
			total = total.add(m.Usage)
		}
	}
	return total
}
