//go:build visual

package app_test

import (
	"testing"

	"jagent/internal/app"
)

// TestVisualBubbleChip 看用户消息气泡里的会话引用是否也显示成「气泡 + 标题」。
func TestVisualBubbleChip(t *testing.T) {
	a, tt := newTester(t)
	store, err := app.OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a.ChatStore = store
	makeVisualConversation(t, a, "侧栏重构")
	a.LoadProjects()
	a.Chat = app.NewConversation()
	a.Chat.Add(app.ChatUser, "请用 $mygo 看 @main.go 再参考 #侧栏重构", app.ChatDone)
	a.Chat.Add(app.ChatAssistant, "好的，我看了那条会话。", app.ChatDone)
	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/bubble-chip-light.png")
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/bubble-chip-dark.png")
}
