package im

import (
	"context"
	"strings"
	"testing"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

// strPtr 是测试里取字符串地址的简写。
func strPtr(s string) *string { return &s }

// TestFeishuConvertTextMessage 验证文本消息被正确规整，凭据解析对了字段。
func TestFeishuConvertTextMessage(t *testing.T) {
	event := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Sender: &larkim.EventSender{
				SenderId:   &larkim.UserId{OpenId: strPtr("ou_alice")},
				SenderType: strPtr("user"),
			},
			Message: &larkim.EventMessage{
				MessageId:   strPtr("om_1"),
				ChatId:      strPtr("oc_group_1"),
				ChatType:    strPtr("group"),
				MessageType: strPtr("text"),
				Content:     strPtr(`{"text":"帮我看看这个"}`),
				CreateTime:  strPtr("1797085071000"),
			},
		},
	}
	msg := convertFeishuEvent(event, "飞书主号")
	if msg == nil {
		t.Fatal("应解析出消息")
	}
	if msg.Platform != PlatformFeishu {
		t.Fatalf("platform = %q", msg.Platform)
	}
	if msg.Text != "帮我看看这个" {
		t.Fatalf("正文 = %q", msg.Text)
	}
	if msg.ChatID != "oc_group_1" {
		t.Fatalf("chat = %q", msg.ChatID)
	}
	if msg.UserID != "ou_alice" {
		t.Fatalf("user = %q", msg.UserID)
	}
	if msg.MessageID != "om_1" {
		t.Fatalf("message id = %q", msg.MessageID)
	}
	if msg.Account != "飞书主号" {
		t.Fatalf("account = %q", msg.Account)
	}
	if msg.At.UnixMilli() != 1797085071000 {
		t.Fatalf("时间 = %v", msg.At)
	}
}

// TestFeishuSkipsBotMessages 验证机器人自己发的消息被跳过，避免自问自答死循环。
func TestFeishuSkipsBotMessages(t *testing.T) {
	event := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Sender: &larkim.EventSender{
				SenderType: strPtr("app"),
			},
			Message: &larkim.EventMessage{
				Content: strPtr(`{"text":"我是机器人"}`),
			},
		},
	}
	if got := convertFeishuEvent(event, "a"); got != nil {
		t.Fatalf("应用消息应跳过，实际 %+v", got)
	}
}

// TestFeishuNonTextPlaceholder 验证非文本消息用占位说明。
func TestFeishuNonTextPlaceholder(t *testing.T) {
	event := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Sender: &larkim.EventSender{
				SenderId:   &larkim.UserId{OpenId: strPtr("ou_b")},
				SenderType: strPtr("user"),
			},
			Message: &larkim.EventMessage{
				ChatId:      strPtr("oc_1"),
				MessageType: strPtr("image"),
				Content:     strPtr(`{"image_key":"img_1"}`),
			},
		},
	}
	msg := convertFeishuEvent(event, "a")
	if msg == nil {
		t.Fatal("应解析出占位")
	}
	if msg.Text != "[非文本消息]" {
		t.Fatalf("占位 = %q", msg.Text)
	}
}

// TestFeishuReceiveIDType 验证按前缀推断 receive_id_type。
func TestFeishuReceiveIDType(t *testing.T) {
	cases := map[string]string{
		"oc_group_1": "chat_id",
		"ou_user_1":  "open_id",
		"":           "open_id",
	}
	for id, want := range cases {
		if got := feishuReceiveIDType(id); got != want {
			t.Errorf("feishuReceiveIDType(%q) = %q，期望 %q", id, got, want)
		}
	}
}

// TestFeishuMissingCredentials 验证缺凭证时报错而不是静默。
func TestFeishuMissingCredentials(t *testing.T) {
	adapter := &FeishuAdapter{}
	if err := adapter.Start(context.Background(), make(chan Inbound, 1)); err == nil {
		t.Fatal("缺凭证应报错")
	}
	if err := adapter.Send(context.Background(), Outbound{ChatID: "oc_1", Text: "x"}); err == nil {
		t.Fatal("缺凭证发送应报错")
	}
}

// TestFeishuEmptySend 验证空正文不发请求。
func TestFeishuEmptySend(t *testing.T) {
	adapter := &FeishuAdapter{AppID: "cli_x", AppSecret: "s"}
	if err := adapter.Send(context.Background(), Outbound{ChatID: "oc_1", Text: "  \n"}); err != nil {
		t.Fatalf("空正文不该报错：%v", err)
	}
}

// TestFeishuPlatform 验证平台标识。
func TestFeishuPlatform(t *testing.T) {
	adapter := &FeishuAdapter{}
	if adapter.Platform() != PlatformFeishu {
		t.Fatalf("platform = %q", adapter.Platform())
	}
	if !strings.Contains(PlatformFeishu.Label(), "飞书") {
		t.Fatalf("label = %q", PlatformFeishu.Label())
	}
}

// TestFeishuOptions 验证长连接与 REST 客户端的参数构造。
func TestFeishuOptions(t *testing.T) {
	feishuAdapter := &FeishuAdapter{AppID: "cli_a", AppSecret: "s", Domain: "feishu"}
	if opts := feishuAdapter.wsOptions(nil); len(opts) != 3 {
		t.Fatalf("飞书 ws 选项数 = %d，期望 3", len(opts))
	}
	if opts := feishuAdapter.clientOptions(); len(opts) != 1 {
		t.Fatalf("飞书 client 选项数 = %d，期望 1", len(opts))
	}
	// Lark 要多一个域名选项。
	larkAdapter := &FeishuAdapter{AppID: "cli_a", AppSecret: "s", Domain: "lark"}
	if opts := larkAdapter.wsOptions(nil); len(opts) != 4 {
		t.Fatalf("Lark ws 选项数 = %d，期望 4", len(opts))
	}
	if opts := larkAdapter.clientOptions(); len(opts) != 2 {
		t.Fatalf("Lark client 选项数 = %d，期望 2", len(opts))
	}
	// Domain 大小写不敏感。
	upper := &FeishuAdapter{AppID: "x", AppSecret: "s", Domain: "LARK"}
	if opts := upper.wsOptions(nil); len(opts) != 4 {
		t.Fatalf("大写 Lark 选项数 = %d", len(opts))
	}
}

// TestFeishuLarkClientCached 验证 REST 客户端只构造一次并被复用。
func TestFeishuLarkClientCached(t *testing.T) {
	adapter := &FeishuAdapter{AppID: "cli_a", AppSecret: "s"}
	first := adapter.larkClient()
	if first == nil {
		t.Fatal("客户端不应为 nil")
	}
	second := adapter.larkClient()
	if first != second {
		t.Fatal("客户端应被缓存复用")
	}
}

// TestFeishuSendBuildsRequest 验证超长正文会分成多条请求。
// 这里只验证「不 panic 且不因空内容短路」，网络请求会在鉴权阶段失败，
// 因此用一个明显无效的凭据并只断言错误非空。
func TestFeishuSendAttemptsRequest(t *testing.T) {
	adapter := &FeishuAdapter{AppID: "cli_invalid", AppSecret: "invalid", Domain: "feishu"}
	err := adapter.Send(context.Background(), Outbound{ChatID: "oc_1", Text: "测试"})
	if err == nil {
		t.Fatal("无效凭据应返回错误")
	}
	if !strings.Contains(err.Error(), "飞书") {
		t.Fatalf("错误文案应标明来源：%v", err)
	}
}
