package chat

import (
	"strings"
	"testing"
)

// TestRequestHistoryKeepsImages 验证带图的用户轮次即使没有文字也进入历史，
// 并且图片随历史一起传给请求侧。
func TestRequestHistoryKeepsImages(t *testing.T) {
	conv := NewConversation()
	conv.Add(RoleUser, "第一问", StatusDone)
	conv.Add(RoleAssistant, "第一答", StatusDone)
	// 纯图片：没有文字，模型仍应看到它。
	imageOnly := conv.Add(RoleUser, "", StatusDone)
	imageOnly.Images = []Image{{Name: "a.png", Media: "image/png", Data: "QUJD"}}
	// 既没有文字也没有图片的消息仍然跳过。
	conv.Add(RoleUser, "   ", StatusDone)

	history := RequestHistory(conv, nil)
	if len(history) != 3 {
		t.Fatalf("history = %d, want 3", len(history))
	}
	last := history[len(history)-1]
	if last.Role != RoleUser || len(last.Images) != 1 || last.Images[0].Data != "QUJD" {
		t.Fatalf("image turn = %+v", last)
	}
}

// TestCloneMessageCopiesImages 验证克隆会复制图片切片：请求在后台读历史时，
// 视图改原消息不会穿透到请求里。
func TestCloneMessageCopiesImages(t *testing.T) {
	m := &Message{Role: RoleUser, Images: []Image{{Media: "image/png", Data: "QUJD"}}}
	c := CloneMessage(m)
	c.Images[0].Data = "changed"
	if m.Images[0].Data != "QUJD" {
		t.Fatalf("clone shared the image slice: %+v", m.Images)
	}
}

// TestRequestHistorySkipsPluginMessages 验证插件写入的会话消息不进请求历史：
// 它角色是 user，但表达的是宿主状态，模型不该把它当成用户发言。
// 子代理汇报（Source 为 "agent"）仍按用户消息进历史。
func TestRequestHistorySkipsPluginMessages(t *testing.T) {
	conv := NewConversation()
	conv.Add(RoleUser, "第一问", StatusDone)
	conv.Add(RoleAssistant, "第一答", StatusDone)
	conv.AddSourced(RoleUser, "[完成] 报告已生成 http://127.0.0.1:1234/a.html", StatusDone, "plugin:reply-report")
	conv.AddSourced(RoleUser, "子代理结论", StatusDone, "agent")
	conv.Add(RoleAssistant, "第二答", StatusDone)

	history := RequestHistory(conv, nil)
	if len(history) != 4 {
		t.Fatalf("history = %d, want 4: %+v", len(history), history)
	}
	for _, m := range history {
		if strings.Contains(m.Text, "127.0.0.1") {
			t.Fatalf("插件消息混进了请求历史：%q", m.Text)
		}
	}
	// 子代理汇报必须在历史里。
	var found bool
	for _, m := range history {
		if m.Text == "子代理结论" {
			found = true
		}
	}
	if !found {
		t.Fatalf("子代理汇报应当保留在历史里：%+v", history)
	}
}
