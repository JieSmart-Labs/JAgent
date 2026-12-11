package plugins

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// 通知通道的限流上限，数值来自 spec 第 6.1 节与任务的 E4。两个上限都按
// 插件单独计数：一个插件刷屏不应影响另一个插件。
const (
	// NotifyPerMinute 是每个插件一分钟内最多能发起的通知条数。
	NotifyPerMinute = 1
	// NotifyPerDay 是每个插件 24 小时内最多能发起的通知条数。
	NotifyPerDay = 20
)

// notifyWindow 是「天」的统计口径：滚动 24 小时，而不是自然日。这样插件
// 无法在零点前后各发 20 条绕过限制，也不需要处理时区。
const notifyWindow = 24 * time.Hour

// NotifyLimiter 按插件记录成功放行的通知时间戳，用来实施通知通道限流。
//
// 零值不可用，必须用 NewNotifyLimiter 构造。并发安全：所有方法都可以被
// 多个 goroutine 同时调用。
type NotifyLimiter struct {
	mu   sync.Mutex
	sent map[string][]time.Time
}

// NewNotifyLimiter 返回一个空的限流器；所有插件都有完整的配额。
func NewNotifyLimiter() *NotifyLimiter {
	return &NotifyLimiter{sent: make(map[string][]time.Time)}
}

// Allow 判断插件这次通知是否放行，now 是判定用的当前时间，由调用方传入以
// 便测试与宿主统一时间源。放行返回 (true, "")，并被记录为一次发送；拒绝
// 返回 (false, 原因)，原因可直接展示给用户。
//
// 判定顺序：先清掉超过 24 小时的历史记录，再看当日条数，最后看最近一分钟。
// 先判日上限是刻意的：额度用完时「今天已发满 20 条」比「一分钟内只能发一条」
// 更接近真实原因，也不会让插件误以为等一分钟就能继续。
func (l *NotifyLimiter) Allow(plugin string, now time.Time) (bool, string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-notifyWindow)
	recent := l.sent[plugin][:0]
	for _, ts := range l.sent[plugin] {
		if ts.After(cutoff) {
			recent = append(recent, ts)
		}
	}
	if len(recent) == 0 {
		delete(l.sent, plugin)
	} else {
		l.sent[plugin] = recent
	}

	if len(recent) >= NotifyPerDay {
		return false, fmt.Sprintf("插件 %s 的通知已达上限（%d 条/天），这条被丢弃", plugin, NotifyPerDay)
	}
	minuteAgo := now.Add(-time.Minute)
	for _, ts := range recent {
		if ts.After(minuteAgo) {
			return false, fmt.Sprintf("插件 %s 的通知过于频繁（%d 条/分钟），这条被丢弃", plugin, NotifyPerMinute)
		}
	}

	l.sent[plugin] = append(recent, now)
	return true, ""
}

// FormatNotification 给系统通知标题加上「<插件> · 」前缀，让用户一眼看出
// 这条通知来自插件而不是宿主。标题为空时用正文首行兜底；正文首行也为空时
// 退回「通知」二字，保证标题永不为空。
//
// 返回加好前缀的标题与原样保留的正文。正文不做截断：首行被用进标题后仍
// 留在正文里，系统通知的展开态与正文一致。
func FormatNotification(plugin, title, body string) (string, string) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = strings.TrimSpace(firstLine(body))
	}
	if title == "" {
		title = "通知"
	}
	return strings.TrimSpace(plugin) + " · " + title, body
}

// firstLine 返回 s 的第一个非空行，供空标题兜底。带 \r 的 Windows 换行也
// 一并处理。
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line != "" {
			return line
		}
	}
	return ""
}
