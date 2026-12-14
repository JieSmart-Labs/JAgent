package app_test

import (
	"testing"
	"time"
)

// TestIMSettingsView 检查设置 → 消息通道分区能渲染空态与已配置的通道，
// 并显示连接状态。
func TestIMSettingsView(t *testing.T) {
	a, tt := newTester(t)
	a.IMChannels = []IMChannelConfig{
		{Name: "主 Bot", Kind: "telegram", Enabled: true, Token: "x"},
		{Name: "微信", Kind: "weixin", Enabled: false},
	}

	a.OpenSettingsTab(settingsIM)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{"消息通道", "主 Bot", "微信", "Telegram", "添加通道"} {
		if !tt.HasText(want) {
			t.Fatalf("消息通道分区缺少 %q，实际文本 %q", want, tt.Texts())
		}
	}
}

// TestIMSettingsAddChannel 检查「添加通道」会追加一条并进入编辑。
func TestIMSettingsAddChannel(t *testing.T) {
	a, tt := newTester(t)
	a.OpenSettingsTab(settingsIM)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if len(a.IMChannels) != 0 {
		t.Fatalf("初始不该有通道：%+v", a.IMChannels)
	}
	if err := tt.Click("添加通道"); err != nil {
		t.Fatalf("点不到添加通道：%v（文本 %q）", err, tt.Texts())
	}
	if len(a.IMChannels) != 1 {
		t.Fatalf("加完通道数 = %d", len(a.IMChannels))
	}
	if a.IMChannels[0].Kind != "telegram" {
		t.Fatalf("默认平台 = %q", a.IMChannels[0].Kind)
	}
	if a.IMEditIndex != 0 {
		t.Fatalf("编辑下标 = %d", a.IMEditIndex)
	}
}

// TestIMSettingsEmptyState 检查没有通道时的空态提示。
func TestIMSettingsEmptyState(t *testing.T) {
	a, tt := newTester(t)
	a.OpenSettingsTab(settingsIM)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("还没有通道") {
		t.Fatalf("缺少空态提示：%q", tt.Texts())
	}
}
