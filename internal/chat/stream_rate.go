package chat

import "time"

// 流式生成速度的统计口径。
//
// 提供商只在每轮结束时报告用量，流式过程中拿不到真实 token 数，因此流式
// 期间的速率按到达的正文字符数估算：一个汉字约等于一个 token，英文按约
// 四字符一个 token 折算。轮次结束后改用该轮的输出 token 与实测耗时计算
// 平均值，那个数是真的。两者在界面上用同一个单位显示，注释里说清来源。
const (
	// bytesPerLatinToken 是英文（ASCII）正文折算 token 时每多少个字符算一个。
	bytesPerLatinToken = 4
)

// StreamRate 返回这条消息的生成速率，单位是每秒 token。
//
// 流式中用累计正文估算，now 是当前时刻；已结束且提供商报告了输出用量时
// 用真实值。没有任何可计算的起点或内容时返回 0 与 false，调用方据此不画。
func (m *Message) StreamRate(now time.Time) (float64, bool) {
	if m.StreamStartedAt.IsZero() {
		return 0, false
	}
	end := m.StreamEndedAt
	if end.IsZero() {
		end = now
	}
	elapsed := end.Sub(m.StreamStartedAt)
	if elapsed <= 0 {
		return 0, false
	}
	seconds := elapsed.Seconds()
	if m.StreamEndedAt.IsZero() {
		if m.StreamTokens == 0 {
			return 0, false
		}
		return float64(m.StreamTokens) / seconds, true
	}
	if out := m.Usage.OutputTokens; out > 0 {
		return float64(out) / seconds, true
	}
	if m.StreamTokens == 0 {
		return 0, false
	}
	return float64(m.StreamTokens) / seconds, true
}

// AddStreamText 记录一段到达的正文，用于估算流式速率。只统计正文，思考
// 不计入：两者速度差很多，混在一起会让数字失去意义。
func (m *Message) AddStreamText(text string) {
	if text == "" {
		return
	}
	if m.StreamStartedAt.IsZero() {
		m.StreamStartedAt = time.Now()
	}
	m.StreamTokens += approxTokens(text)
}

// MarkStreamEnd 记下流结束的时刻。结束之后速率改用真实用量计算。
func (m *Message) MarkStreamEnd() {
	if m.StreamStartedAt.IsZero() || !m.StreamEndedAt.IsZero() {
		return
	}
	m.StreamEndedAt = time.Now()
}

// approxTokens 按字符类型折算 token：ASCII 四字符一个，其余（汉字、假名
// 等）一字符一个。这是估算，只用于流式过程中的即时显示。
func approxTokens(text string) int {
	ascii, other := 0, 0
	for _, r := range text {
		if r < 0x80 {
			ascii++
			continue
		}
		other++
	}
	tokens := other + ascii/bytesPerLatinToken
	if tokens == 0 && ascii > 0 {
		return 1
	}
	return tokens
}
