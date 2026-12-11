package plugins

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// baseTime 是所有通知测试的固定起点，不读真实时钟，也不 Sleep。
var baseTime = time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC)

func TestNotifyLimiterPerMinute(t *testing.T) {
	l := NewNotifyLimiter()

	ok, reason := l.Allow("demo", baseTime)
	if !ok || reason != "" {
		t.Fatalf("第 1 条应放行，得到 ok=%v reason=%q", ok, reason)
	}

	ok, reason = l.Allow("demo", baseTime.Add(30*time.Second))
	if ok {
		t.Fatal("同一分钟内第 2 条应被拒绝")
	}
	if !strings.Contains(reason, "频繁") {
		t.Fatalf("拒绝原因 = %q，想要提到过于频繁", reason)
	}

	// 第 1 条恰好过去一分钟之外才重新放行。
	if ok, _ := l.Allow("demo", baseTime.Add(time.Minute)); !ok {
		t.Fatal("满一分钟后应重新放行")
	}
}

func TestNotifyLimiterPerDay(t *testing.T) {
	l := NewNotifyLimiter()
	plugin := "demo"

	// 每 2 分钟发一条，20 条正好覆盖 40 分钟；每条都跨过分钟上限。
	for i := 0; i < NotifyPerDay; i++ {
		at := baseTime.Add(time.Duration(i) * 2 * time.Minute)
		ok, reason := l.Allow(plugin, at)
		if !ok {
			t.Fatalf("第 %d 条应放行，被拒绝：%q", i+1, reason)
		}
	}

	// 第 21 条：跨过分钟上限，但当日额度已满。
	at := baseTime.Add(time.Duration(NotifyPerDay) * 2 * time.Minute)
	ok, reason := l.Allow(plugin, at)
	if ok {
		t.Fatal("第 21 条当日应被拒绝")
	}
	if !strings.Contains(reason, "上限") {
		t.Fatalf("拒绝原因 = %q，想要提到每日上限", reason)
	}

	// 次日（滚动 24 小时后）恢复。此时最早的记录已滑出窗口。
	next := at.Add(notifyWindow)
	if ok, _ := l.Allow(plugin, next); !ok {
		t.Fatal("次日应恢复放行")
	}
}

func TestNotifyLimiterDayWindowIsRolling(t *testing.T) {
	l := NewNotifyLimiter()
	// 每小时一条打满 20 条，跨度 19 小时。
	for i := 0; i < NotifyPerDay; i++ {
		at := baseTime.Add(time.Duration(i) * time.Hour)
		if ok, reason := l.Allow("demo", at); !ok {
			t.Fatalf("第 %d 条应放行，被拒绝：%q", i+1, reason)
		}
	}
	// 第 1 条记录的 24 小时后，窗口里只剩 19 条，应放行一条。
	at := baseTime.Add(notifyWindow + time.Second)
	if ok, reason := l.Allow("demo", at); !ok {
		t.Fatalf("滚动窗口释放一条额度后应放行，被拒绝：%q", reason)
	}
	// 补满 20 条后，下一条应按日上限拒绝。
	if ok, reason := l.Allow("demo", at.Add(2*time.Minute)); ok {
		t.Fatal("补满 20 条后应再次被拒绝")
	} else if !strings.Contains(reason, "上限") {
		t.Fatalf("拒绝原因 = %q，想要提到每日上限", reason)
	}
}

func TestNotifyLimiterPerPlugin(t *testing.T) {
	l := NewNotifyLimiter()
	if ok, _ := l.Allow("a", baseTime); !ok {
		t.Fatal("插件 a 第 1 条应放行")
	}
	if ok, _ := l.Allow("a", baseTime.Add(time.Second)); ok {
		t.Fatal("插件 a 第 2 条应被拒绝")
	}
	// 插件 b 有自己的计数，不受 a 影响。
	if ok, _ := l.Allow("b", baseTime.Add(time.Second)); !ok {
		t.Fatal("插件 b 第 1 条应放行")
	}
	if ok, _ := l.Allow("c", baseTime); !ok {
		t.Fatal("插件 c 第 1 条应放行")
	}
}

func TestNotifyLimiterPrunesOldEntries(t *testing.T) {
	l := NewNotifyLimiter()
	if ok, _ := l.Allow("demo", baseTime); !ok {
		t.Fatal("第 1 条应放行")
	}
	// 一天之后，旧记录被清掉，条目数回到 1。
	l.Allow("demo", baseTime.Add(notifyWindow+time.Second))

	l.mu.Lock()
	sent := len(l.sent["demo"])
	l.mu.Unlock()
	if sent != 1 {
		t.Fatalf("窗口外的记录应被清掉，剩余 %d 条", sent)
	}
}

func TestNotifyLimiterConcurrentUse(t *testing.T) {
	l := NewNotifyLimiter()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				l.Allow("demo", baseTime.Add(time.Duration(i*50+j)*time.Minute))
			}
		}(i)
	}
	wg.Wait()
}

func TestFormatNotification(t *testing.T) {
	cases := []struct {
		name      string
		plugin    string
		title     string
		body      string
		wantTitle string
		wantBody  string
	}{
		{
			name:      "正常标题",
			plugin:    "demo",
			title:     "构建完成",
			body:      "3 个任务通过",
			wantTitle: "demo · 构建完成",
			wantBody:  "3 个任务通过",
		},
		{
			name:      "标题两端空白被裁剪",
			plugin:    "demo",
			title:     "  构建完成 \n",
			body:      "正文",
			wantTitle: "demo · 构建完成",
			wantBody:  "正文",
		},
		{
			name:      "空标题用正文首行兜底",
			plugin:    "demo",
			title:     "",
			body:      "第一行\n第二行",
			wantTitle: "demo · 第一行",
			wantBody:  "第一行\n第二行",
		},
		{
			name:      "正文前有空白行",
			plugin:    "demo",
			title:     "   ",
			body:      "\n\n  第一行  \r\n第二行",
			wantTitle: "demo · 第一行",
			wantBody:  "\n\n  第一行  \r\n第二行",
		},
		{
			name:      "标题与正文都为空",
			plugin:    "demo",
			title:     "",
			body:      "",
			wantTitle: "demo · 通知",
			wantBody:  "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			title, body := FormatNotification(tc.plugin, tc.title, tc.body)
			if title != tc.wantTitle {
				t.Fatalf("标题 = %q，想要 %q", title, tc.wantTitle)
			}
			if body != tc.wantBody {
				t.Fatalf("正文 = %q，想要 %q", body, tc.wantBody)
			}
		})
	}
}
