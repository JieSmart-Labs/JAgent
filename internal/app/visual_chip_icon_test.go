//go:build visual

package app_test

import (
	"testing"

	"jagent/internal/app"
)

// TestVisualChipIcon 看会话引用是否显示成「气泡 + 标题」，以及删除后颜色是否恢复。
func TestVisualChipIcon(t *testing.T) {
	a, tt := newTester(t)
	store, err := app.OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a.ChatStore = store
	makeVisualConversation(t, a, "侧栏重构")
	a.LoadProjects()

	tt.SetDark(false)
	tt.Type("请用 $mygo 看 @main.go 再参考 #侧栏重构 与 /compact")
	tt.Frame()
	saveShot(t, tt, "/tmp/chipicon-1-light.png")

	tt.SetDark(true)
	tt.Frame()
	saveShot(t, tt, "/tmp/chipicon-2-dark.png")

	// 删掉会话引用后打字，文字应是正文色而不是引用色。
	tt.SetDark(false)
	a.Doc.SetSelection(0, a.Doc.Text().Len())
	a.Doc.SetText(a.Doc.Text().Delete(0, a.Doc.Text().Len()))
	tt.Frame()
	tt.Type("删完之后的普通文字")
	tt.Frame()
	saveShot(t, tt, "/tmp/chipicon-3-after-delete.png")
}
