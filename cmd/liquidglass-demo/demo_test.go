package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDemoViewRendersAllModes(t *testing.T) {
	st := newDemoState()
	tt := ui.NewTester(func(c *ui.Context) {
		demoView(st, c)
	}, 1360, 820)

	// 1. 暗色 Liquid Glass 对话页
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()

	// 2. 展开右侧栏、终端、设置弹窗
	st.railOpen = true
	st.termOpen = true
	st.settings = true
	tt.Frame()

	// 3. 切换浅色 + 水晶档位 + 落地页
	st.settings = false
	st.railOpen = false
	st.termOpen = false
	st.clarity = clarityClear
	st.landing = true
	tt.SetDark(false)
	tt.Frame()

	// 4. 切换回当前磨砂对照模式
	st.mode = modeFrost
	st.landing = false
	tt.Frame()

	// 5. 发送模拟消息
	st.draft = "测试液态玻璃"
	st.sendMock()
	tt.Frame()
	if len(st.messages) != 8 {
		t.Fatalf("expected 8 messages after sendMock, got %d", len(st.messages))
	}
}
