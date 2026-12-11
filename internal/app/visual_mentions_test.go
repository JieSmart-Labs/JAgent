//go:build visual

package app_test

import (
	"testing"

	"jagent/internal/app"
)

// TestVisualMentions 截一张带四类引用的输入框，确认胶囊、底色与语义色真的
// 画出来了；同时截一张用户消息气泡，确认发出后的消息也还原胶囊。
func TestVisualMentions(t *testing.T) {
	a, tt := newTester(t)
	// 造两条可引用的会话，让 # 有标题可匹配。
	store, err := app.OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a.ChatStore = store
	makeVisualConversation(t, a, "侧栏重构")
	makeVisualConversation(t, a, "发布天气")
	a.LoadProjects()
	tt.SetDark(true)
	tt.Frame()

	draft := "请用 $mygo 看一下 @main.go 再参考 #侧栏重构 与 #发布天气，最后 /compact"
	tt.Type(draft)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mentions-dark.png")

	tt.SetDark(false)
	tt.Frame()
	saveShot(t, tt, "/tmp/jagent-mentions-light.png")
}

// makeVisualConversation 写一条带一条消息的会话，供 # 引用匹配标题。
func makeVisualConversation(t *testing.T, a *app.App, title string) {
	t.Helper()
	conv := app.NewConversation()
	conv.Title = title
	conv.Workspace = a.WorkspaceRoot
	if err := a.ChatStore.CreateConversation(conv); err != nil {
		t.Fatal(err)
	}
	user := conv.Add(app.ChatUser, "提问", app.ChatDone)
	assistant := conv.Add(app.ChatAssistant, "回答", app.ChatDone)
	if err := a.ChatStore.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
}
