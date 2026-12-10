package app

import (
	"hash/fnv"
	"time"
)

// 空会话落地页的大标题按时段分档，每档多句备选。分档按本地时间的小时数，
// 深夜与凌晨分开，因为这两段想说的话不一样。
type greetingSlot struct {
	from, to int      // 覆盖的小时数，左闭右开
	lines    []string // 该时段的备选文案
}

var greetingSlots = []greetingSlot{
	{0, 5, []string{
		"凌晨了，别熬太晚",
		"这个点还醒着，在想什么呢",
		"夜深了，先说一句再睡",
	}},
	{5, 9, []string{
		"早上好，开启充满活力的一天",
		"早，今天想先做点什么",
		"早安，趁脑子清醒聊两句",
	}},
	{9, 11, []string{
		"上午好，今天有什么想法",
		"上午，正是做事的好时候",
		"上午好，说说看要做什么",
	}},
	{11, 13, []string{
		"中午好，先吃饭再想",
		"午间，随便聊聊也行",
		"中午好，歇一会儿再开工",
	}},
	{13, 18, []string{
		"下午好，又有新的想法了",
		"下午，来点灵感",
		"下午好，今天进展如何",
	}},
	{18, 23, []string{
		"晚上好，今天有什么收获",
		"晚上，安静的时候适合想事情",
		"晚上好，还想再做点什么",
	}},
	{23, 24, []string{
		"很晚了，聊两句就休息吧",
		"夜深了，还有没说完的吗",
	}},
}

// greetingFor 返回 hour 所在时段里的一条文案。pick 决定取第几条，调用方用
// 会话 ID 派生它，让同一条会话始终显示同一句、不同会话换着来。
func greetingFor(hour, pick int) string {
	slot := greetingSlots[len(greetingSlots)-1]
	for _, s := range greetingSlots {
		if hour >= s.from && hour < s.to {
			slot = s
			break
		}
	}
	return slot.lines[pick%len(slot.lines)]
}

// Greeting 是空会话落地页的大标题：按时段与会话选一句。同一条会话在同一
// 时段内始终是同一句，换会话或跨过时段边界才会变，因此它不会逐帧跳动，
// 也不需要存状态。
func (a *App) Greeting() string {
	now := a.Now
	if now.IsZero() {
		now = time.Now()
	}
	id := ""
	if a.Chat != nil {
		id = a.Chat.ID
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return greetingFor(now.Hour(), int(h.Sum32()))
}
