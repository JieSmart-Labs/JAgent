package app

import "jagent/internal/chat"

// UsageInfo 与归一化函数定义在 internal/chat；这里保留短名给视图与协议层。
type UsageInfo = chat.UsageInfo

func usageFromOpenAI(inputTokens, cachedTokens, outputTokens int) UsageInfo {
	return chat.UsageFromOpenAI(inputTokens, cachedTokens, outputTokens)
}

func usageFromAnthropic(inputTokens, cacheReadTokens, cacheWriteTokens, outputTokens int) UsageInfo {
	return chat.UsageFromAnthropic(inputTokens, cacheReadTokens, cacheWriteTokens, outputTokens)
}

// ConversationUsage 汇总一条会话的 token 用量。
func ConversationUsage(conv *Conversation) UsageInfo {
	return chat.TotalUsage(conv)
}
