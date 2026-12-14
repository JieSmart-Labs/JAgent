package app_test

import (
	"strings"
	"testing"
)

// 插件来源的消息在对话里按用户气泡渲染，并在上方加一行「来自插件 <名>」。
// 这里用整棵视图测试，确保分支挂在 ChatRow 的类型 switch 上，而不是只在
// 单独函数里成立。

// TestPluginMessageShowsSource 检查 plugin: 来源的消息带来源标注。
func TestPluginMessageShowsSource(t *testing.T) {
	a, tt := newTester(t)
	m := a.Chat.AddSourced(chatUser, "插件代发的提醒", chatDone, "plugin:demo")
	if m.Source != "plugin:demo" {
		t.Fatalf("source = %q", m.Source)
	}
	tt.Frame()
	if !tt.HasText("来自插件 demo") {
		t.Fatalf("缺少来源标注：%q", tt.Texts())
	}
	if !tt.HasText("插件代发的提醒") {
		t.Fatalf("正文没有渲染：%q", tt.Texts())
	}
}

// TestUserMessageHasNoPluginLabel 检查普通用户消息不出现来源标注，agent 汇报
// 也仍走自己的卡片。
func TestUserMessageHasNoPluginLabel(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "我自己写的", chatDone)
	tt.Frame()
	if tt.HasText("来自插件") {
		t.Fatalf("普通消息出现了来源标注：%q", tt.Texts())
	}
}

// TestPluginStatusCardRender 检查带状态前缀的插件消息渲染成状态卡：显示状态
// 标签、正文与可点链接，且不出复制/编辑按钮（这条记录由插件两阶段改写）。
func TestPluginStatusCardRender(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"running", "[进行中] 正在生成报告…", "生成中"},
		{"done", "[完成] 报告已生成 http://127.0.0.1:8123/a.html", "已完成"},
		{"failed", "[失败] 写入失败：权限不足", "失败"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTester(t)
			a.Chat.AddSourced(chatUser, tc.text, chatDone, "plugin:reply-report")
			tt.Frame()
			if !tt.HasText(tc.want) {
				t.Fatalf("缺少状态标签 %q：%q", tc.want, tt.Texts())
			}
			if !tt.HasText("来自插件 reply-report") {
				t.Fatalf("缺少来源标注：%q", tt.Texts())
			}
			// 状态卡不是用户气泡，不该出现复制与编辑。
			if tt.HasText("复制") || tt.HasText("编辑") {
				t.Fatalf("状态卡不该有复制/编辑按钮：%q", tt.Texts())
			}
		})
	}
}

// TestPluginStatusCardLink 检查完成态把 URL 单独画成链接文本，正文里不残留。
func TestPluginStatusCardLink(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.AddSourced(chatUser, "[完成] 报告已生成 http://127.0.0.1:8123/report.html", chatDone, "plugin:demo")
	tt.Frame()
	if !tt.HasText("报告已生成") {
		t.Fatalf("缺少说明文字：%q", tt.Texts())
	}
	if !tt.HasText("http://127.0.0.1:8123/report.html") {
		t.Fatalf("链接文本缺失：%q", tt.Texts())
	}
}

// TestGrantDialogCopy 检查授权框文案按 spec 第 9 节说明事实，标题分通道。
func TestGrantDialogCopy(t *testing.T) {
	title := PluginGrantTitle("demo", "sessions.read")
	if !strings.Contains(title, "读取会话") {
		t.Fatalf("title = %q", title)
	}
	msg := PluginGrantMessage("demo", "sessions.write")
	for _, want := range []string{"标注来自这个插件", "宿主提供的通道", "读写你所有会话"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("文案缺少 %q：%s", want, msg)
		}
	}
	notify := PluginGrantMessage("demo", "notifications")
	if !strings.Contains(notify, "条/分钟") || strings.Contains(notify, "读写你所有会话") {
		t.Fatalf("通知文案不对：%s", notify)
	}
}

// TestGrantDialogRender 检查授权框打开时渲染标题与两个按钮。
func TestGrantDialogRender(t *testing.T) {
	a, tt := newTester(t)
	a.GrantOpen = true
	a.GrantPlugin = "demo"
	a.GrantName = "sessions.read"
	a.GrantAnswer = make(chan bool, 1)
	tt.Frame()
	if !tt.HasText("允许「demo」读取会话？") {
		t.Fatalf("标题缺失：%q", tt.Texts())
	}
	if !tt.HasText("允许") || !tt.HasText("不允许") {
		t.Fatalf("按钮缺失：%q", tt.Texts())
	}
	// 视图线程里答复会关框并投递选择。
	a.ResolvePluginGrantChoice(true)
	if a.GrantOpen || a.GrantPlugin != "" || a.GrantName != "" {
		t.Fatalf("答复后弹框没有关闭")
	}
	select {
	case allowed := <-a.GrantAnswer:
		t.Fatalf("答复通道应已丢弃，收到 %v", allowed)
	default:
	}
}
