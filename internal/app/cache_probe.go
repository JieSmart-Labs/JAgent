package app

import (
	"jagent/internal/config"
	"jagent/internal/logx"
)

// cacheSilentRounds 是判定“端点不回报缓存”所需的连续请求数。同一会话里
// 第二轮起复用同一前缀，若端点支持提示缓存，请求很快就会带来缓存读或写；
// 连续这么多次都是零，只能说明它不回报这些字段。
const cacheSilentRounds = 3

// cacheHintSending 报告这个协议是否在请求里携带了提示缓存标记。只有带了
// 标记却一直拿不到缓存用量，才值得提示用户；OpenAI 两个协议靠上游自动前缀
// 缓存，不带显式标记，不参与这个判断。
func cacheHintSending(protocol string) bool {
	return protocol == config.ProtocolAnthropicMessages
}

// observeCache 用一轮的用量更新“端点是否回报缓存”的判断。usage 是本轮的
// 增量用量，不是整个回合的累计值。
//
// 计数跨回合累计、按端点与模型分开：换到另一个端点时重新开始，否则会把
// 前一个端点的零命中算到后一个头上。命中或写入了缓存就清零。
func (a *App) observeCache(protocol, providerID, modelID string, usage UsageInfo) {
	if usage.TotalInput() > 0 {
		a.LastRequestInput = usage.TotalInput()
	}
	if !cacheHintSending(protocol) {
		a.CacheMissStreak, a.CacheSilent = 0, false
		a.CacheProbeKey = ""
		return
	}
	key := providerID + "/" + modelID
	if key != a.CacheProbeKey {
		a.CacheProbeKey = key
		a.CacheMissStreak, a.CacheSilent = 0, false
	}
	if usage.TotalInput() <= 0 || usage.CacheReadTokens > 0 || usage.CacheWriteTokens > 0 {
		a.CacheMissStreak = 0
		a.CacheSilent = false
		return
	}
	a.CacheMissStreak++
	if a.CacheMissStreak < cacheSilentRounds {
		return
	}
	if a.CacheSilent {
		return
	}
	a.CacheSilent = true
	logx.Warnf("chat", "endpoint reports no cache usage after %d requests; prompt caching likely unsupported input=%d",
		a.CacheMissStreak, usage.InputTokens)
}

// logRound 把一轮的缓存用量写成一行。等级 5，默认阈值下可见：命中率是
// 判断上游是否真的在缓存的主要依据，不该埋在调试日志里。
func logRound(round int, protocol string, usage UsageInfo) {
	if usage.TotalInput() <= 0 && usage.OutputTokens <= 0 {
		return
	}
	logx.Noticef("chat", "round %d cache protocol=%s input=%d read=%d write=%d hit=%d%% output=%d",
		round, config.ProtocolLabel(protocol), usage.InputTokens, usage.CacheReadTokens,
		usage.CacheWriteTokens, usage.HitPercent(), usage.OutputTokens)
}
