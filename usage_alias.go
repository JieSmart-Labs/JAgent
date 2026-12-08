package main

import "jagent/internal/chat"

// usageInfo 与归一化函数定义在 internal/chat；这里保留短名给视图与协议层。
type usageInfo = chat.UsageInfo

func usageFromOpenAI(inputTokens, cachedTokens, outputTokens int) usageInfo {
	return chat.UsageFromOpenAI(inputTokens, cachedTokens, outputTokens)
}

func usageFromAnthropic(inputTokens, cacheReadTokens, cacheWriteTokens, outputTokens int) usageInfo {
	return chat.UsageFromAnthropic(inputTokens, cacheReadTokens, cacheWriteTokens, outputTokens)
}

func conversationUsage(conv *conversation) usageInfo {
	return chat.TotalUsage(conv)
}
