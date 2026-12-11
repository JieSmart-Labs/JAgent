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
