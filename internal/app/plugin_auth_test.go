package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jagent/internal/config"
	"jagent/internal/plugins"
)

// 插件宿主通道授权接线的单元测试：E1 的判定层已经覆盖声明与批准两层，这里
// 只验证 app 侧的询问、持久化与拒绝不复问。

// channelTestApp 造一个带有隔离数据库的授权测试应用。
func channelTestApp(t *testing.T) *App {
	t.Helper()
	a := trustTestApp(t)
	st, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	a.ChatStore = st
	return a
}

// pluginWithGrants 造一个声明了指定 grant 的插件。
func pluginWithGrants(name string, grants ...string) plugins.Plugin {
	return plugins.Plugin{
		Name:  name,
		State: plugins.StateOK,
		Manifest: plugins.Manifest{
			Name:   name,
			Grants: grants,
		},
	}
}

// channelCode 从通道错误里取拒绝码；不是通道错误时返回空串。
func channelCode(err error) string {
	var channelErr *pluginChannelError
	if errors.As(err, &channelErr) {
		return channelErr.Code()
	}
	return ""
}

// TestPluginChannelNotDeclared 检查未声明 grant 直接拒绝，且不弹授权框。
func TestPluginChannelNotDeclared(t *testing.T) {
	a := channelTestApp(t)
	asked := 0
	a.PluginGrantApprover = func(string, string) bool { asked++; return true }
	p := pluginWithGrants("demo")
	_, err := a.handlePluginChannel(context.Background(), p, "sessions/list", nil)
	if got := channelCode(err); got != plugins.GrantNotDeclared {
		t.Fatalf("code = %q, want %q (err %v)", got, plugins.GrantNotDeclared, err)
	}
	if asked != 0 {
		t.Fatalf("未声明时不应询问用户，实际问了 %d 次", asked)
	}
	if !strings.Contains(err.Error(), plugins.GrantNotDeclared) {
		t.Fatalf("错误文案里没有拒绝码：%v", err)
	}
}

// TestPluginChannelDeclinedOnce 检查拒绝一次后通道保持关闭且不再询问。
func TestPluginChannelDeclinedOnce(t *testing.T) {
	a := channelTestApp(t)
	asked := 0
	a.PluginGrantApprover = func(plugin, grant string) bool {
		asked++
		return false
	}
	p := pluginWithGrants("demo", plugins.GrantSessionsRead)
	for i := 0; i < 3; i++ {
		_, err := a.handlePluginChannel(context.Background(), p, "sessions/list", nil)
		if got := channelCode(err); got != plugins.GrantNotApproved {
			t.Fatalf("第 %d 次 code = %q, want %q", i+1, got, plugins.GrantNotApproved)
		}
	}
	if asked != 1 {
		t.Fatalf("应当只询问一次，实际 %d 次", asked)
	}
	key := config.PluginGrantKey("demo", plugins.GrantSessionsRead)
	if len(a.PluginGrantDeclined) != 1 || a.PluginGrantDeclined[0] != key {
		t.Fatalf("declined = %v", a.PluginGrantDeclined)
	}
	saved, err := config.ReadPreferences(a.SettingsFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.PluginGrantDeclined) != 1 || saved.PluginGrantDeclined[0] != key {
		t.Fatalf("saved declined = %v", saved.PluginGrantDeclined)
	}
}

// TestPluginChannelApprovedReadsSessions 检查批准后可读会话列表与单条会话。
func TestPluginChannelApprovedReadsSessions(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	conv := NewConversation()
	conv.Title = "排期"
	if err := a.ChatStore.CreateConversation(conv); err != nil {
		t.Fatal(err)
	}
	user := conv.Add(ChatUser, "周一上线", ChatDone)
	if err := a.ChatStore.AppendMessage(conv, user); err != nil {
		t.Fatal(err)
	}
	p := pluginWithGrants("demo", plugins.GrantSessionsRead)

	raw, err := a.handlePluginChannel(context.Background(), p, "sessions/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	list, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("list 返回 %T", raw)
	}
	sessions, ok := list["sessions"].([]pluginSessionSummary)
	if !ok || len(sessions) != 1 || sessions[0].ID != conv.ID {
		t.Fatalf("sessions = %+v", list["sessions"])
	}

	params, _ := json.Marshal(map[string]any{"id": conv.ID, "limit": 10})
	raw, err = a.handlePluginChannel(context.Background(), p, "sessions/read", params)
	if err != nil {
		t.Fatal(err)
	}
	detail, ok := raw.(pluginSessionDetail)
	if !ok {
		t.Fatalf("read 返回 %T", raw)
	}
	if detail.Title != "排期" || len(detail.Messages) != 1 || detail.Messages[0].Text != "周一上线" {
		t.Fatalf("detail = %+v", detail)
	}
	if detail.Messages[0].Role != "user" {
		t.Fatalf("role = %q", detail.Messages[0].Role)
	}

	// 批准记录应当已落盘。
	saved, err := config.ReadPreferences(a.SettingsFile)
	if err != nil {
		t.Fatal(err)
	}
	want := config.PluginGrantKey("demo", plugins.GrantSessionsRead)
	if len(saved.PluginGrants) != 1 || saved.PluginGrants[0] != want {
		t.Fatalf("saved grants = %v", saved.PluginGrants)
	}
}

// TestPluginChannelReadRejectsMissingSession 检查不存在的会话返回明确码。
func TestPluginChannelReadRejectsMissingSession(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	p := pluginWithGrants("demo", plugins.GrantSessionsRead)
	params, _ := json.Marshal(map[string]any{"id": "nope"})
	_, err := a.handlePluginChannel(context.Background(), p, "sessions/read", params)
	if got := channelCode(err); got != pluginCodeNotFound {
		t.Fatalf("code = %q, err %v", got, err)
	}
}

// TestPluginSessionMessageTruncates 检查单条正文截到 8KB 并标注。
func TestPluginSessionMessageTruncates(t *testing.T) {
	long := strings.Repeat("中", pluginMessageTextLimit) // 每个字符 3 字节
	m := &ChatMessage{Role: ChatUser, Text: long}
	text, truncated := pluginMessageText(m)
	if !truncated {
		t.Fatal("应当标注截断")
	}
	if len(text) > pluginMessageTextLimit+64 {
		t.Fatalf("截断后长度 %d", len(text))
	}
	if !strings.Contains(text, "已截断") {
		t.Fatalf("缺少截断标注：%q", text)
	}
	if !strings.HasPrefix(text, "中") {
		t.Fatal("截断破坏了开头")
	}

	// 本地提示不交给插件；思考与工具原文不在 Text 里。
	if text, _ := pluginMessageText(&ChatMessage{Role: ChatLocal, Text: "命令输出"}); text != "" {
		t.Fatalf("本地提示被返回：%q", text)
	}
}

// TestPluginSessionsSendShelved 检查会话不在前台时只写库并标注来源。
func TestPluginSessionsSendShelved(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	conv := NewConversation()
	conv.Title = "目标"
	if err := a.ChatStore.CreateConversation(conv); err != nil {
		t.Fatal(err)
	}
	p := pluginWithGrants("demo", plugins.GrantSessionsWrite)
	params, _ := json.Marshal(map[string]any{"id": conv.ID, "text": "帮我看看构建"})
	if _, err := a.handlePluginChannel(context.Background(), p, "sessions/send", params); err != nil {
		t.Fatal(err)
	}
	reloaded, err := a.ChatStore.ConversationByID(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded == nil || len(reloaded.Messages) != 1 {
		t.Fatalf("messages = %+v", reloaded)
	}
	if reloaded.Messages[0].Source != "plugin:demo" {
		t.Fatalf("source = %q", reloaded.Messages[0].Source)
	}
	if reloaded.Messages[0].Text != "帮我看看构建" {
		t.Fatalf("text = %q", reloaded.Messages[0].Text)
	}
}

// TestPluginSessionsSendLive 检查会话在前台时立刻进入 a.Chat 并落库。
func TestPluginSessionsSendLive(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	a.Chat = NewConversation()
	if err := a.ChatStore.CreateConversation(a.Chat); err != nil {
		t.Fatal(err)
	}
	p := pluginWithGrants("demo", plugins.GrantSessionsWrite)
	params, _ := json.Marshal(map[string]any{"id": a.Chat.ID, "text": "来自插件的提醒"})
	if _, err := a.handlePluginChannel(context.Background(), p, "sessions/send", params); err != nil {
		t.Fatal(err)
	}
	if len(a.Chat.Messages) != 1 {
		t.Fatalf("messages = %d", len(a.Chat.Messages))
	}
	if m := a.Chat.Messages[0]; m.Source != "plugin:demo" || m.ID == 0 {
		t.Fatalf("message = %+v", m)
	}
}

// TestPluginSessionsSendRejectsEmpty 检查空文本与缺 id 都报参数错误。
func TestPluginSessionsSendRejectsEmpty(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	p := pluginWithGrants("demo", plugins.GrantSessionsWrite)
	cases := []map[string]any{
		{"id": "x", "text": "   "},
		{"text": "hi"},
	}
	for _, in := range cases {
		params, _ := json.Marshal(in)
		_, err := a.handlePluginChannel(context.Background(), p, "sessions/send", params)
		if got := channelCode(err); got != "invalid_params" {
			t.Fatalf("params %v code = %q, err %v", in, got, err)
		}
	}
}

// TestPluginNotifyThrottled 检查同一插件一分钟内的第 2 条通知被限流拒绝。
func TestPluginNotifyThrottled(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	var shown int
	a.PluginNotifier = func(plugin, id, title, body string) error {
		shown++
		if !strings.HasPrefix(title, "demo · ") {
			t.Fatalf("标题没有插件前缀：%q", title)
		}
		return nil
	}
	p := pluginWithGrants("demo", plugins.GrantNotifications)
	params, _ := json.Marshal(map[string]any{"title": "构建完成", "body": "产物在 dist/"})
	if _, err := a.handlePluginChannel(context.Background(), p, "notifications/show", params); err != nil {
		t.Fatal(err)
	}
	_, err := a.handlePluginChannel(context.Background(), p, "notifications/show", params)
	if got := channelCode(err); got != pluginCodeNotifyThrottled {
		t.Fatalf("code = %q, err %v", got, err)
	}
	if shown != 1 {
		t.Fatalf("shown = %d", shown)
	}
}

// TestPluginNotifyNoWindow 检查没有窗口时如实报告未发送。
func TestPluginNotifyNoWindow(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	p := pluginWithGrants("demo", plugins.GrantNotifications)
	params, _ := json.Marshal(map[string]any{"title": "hi"})
	_, err := a.handlePluginChannel(context.Background(), p, "notifications/show", params)
	if got := channelCode(err); got != pluginCodeNoWindow {
		t.Fatalf("code = %q, err %v", got, err)
	}
}

// TestPluginChannelUnknownMethod 检查未接线的方法返回不支持，而不是空结果。
func TestPluginChannelUnknownMethod(t *testing.T) {
	a := channelTestApp(t)
	_, err := a.handlePluginChannel(context.Background(), pluginWithGrants("demo"), "tools/bogus", nil)
	var methodErr *pluginMethodError
	if !errors.As(err, &methodErr) {
		t.Fatalf("err = %v", err)
	}
}

// TestPluginSessionsSendMainBusyFallsBack 检查主线程被 hook 占住时
// sessions/send 仍写库成功：不阻塞插件应答窗口，也不与 hook 调用死锁。
// 用只测试可设的 pluginMainTimeout 与 pluginMainSubmit 模拟主线程忙，不写
// 依赖真实计时的并发测试。
func TestPluginSessionsSendMainBusyFallsBack(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	a.Chat = NewConversation()
	if err := a.ChatStore.CreateConversation(a.Chat); err != nil {
		t.Fatal(err)
	}
	a.pluginMainTimeout = time.Millisecond
	// 投递成功但回调永不执行：等价于主线程卡在 hook 里。
	a.pluginMainSubmit = func(func()) bool { return true }
	p := pluginWithGrants("demo", plugins.GrantSessionsWrite)
	params, _ := json.Marshal(map[string]any{"id": a.Chat.ID, "text": "主线程忙时的提醒"})
	raw, err := a.handlePluginChannel(context.Background(), p, "sessions/send", params)
	if err != nil {
		t.Fatal(err)
	}
	result, ok := raw.(map[string]any)
	if !ok || result["delivered"] != true {
		t.Fatalf("result = %+v", raw)
	}
	// 没进内存（主线程没跑），但已经落库。
	if len(a.Chat.Messages) != 0 {
		t.Fatalf("主线程忙时不应改内存消息：%d", len(a.Chat.Messages))
	}
	reloaded, err := a.ChatStore.ConversationByID(a.Chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded == nil || len(reloaded.Messages) != 1 {
		t.Fatalf("messages = %+v", reloaded)
	}
	if reloaded.Messages[0].Text != "主线程忙时的提醒" || reloaded.Messages[0].Source != "plugin:demo" {
		t.Fatalf("message = %+v", reloaded.Messages[0])
	}
}

// TestPluginChannelUnsupportedSessions 检查 fork、中断、改权限模式回中文
// 「暂不支持」，不落到「未知方法」。
func TestPluginChannelUnsupportedSessions(t *testing.T) {
	a := channelTestApp(t)
	for _, method := range []string{"sessions/fork", "sessions/interrupt", "sessions/permission"} {
		_, err := a.handlePluginChannel(context.Background(), pluginWithGrants("demo"), method, nil)
		if got := channelCode(err); got != "unsupported" {
			t.Fatalf("%s code = %q, err %v", method, got, err)
		}
		if !strings.Contains(err.Error(), "暂不支持") {
			t.Fatalf("%s 文案 = %q", method, err.Error())
		}
	}
}

// TestPluginGrantPersistenceRoundTrip 检查批准记录写入后能被读回，并灌进
// 重新构造的运行时批准表。这里只走 ReadSettings：LoadSettings 会先设主题
// 源，而主题源要求 mygo 主循环在跑，单元测试里没有。
func TestPluginGrantPersistenceRoundTrip(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrantApprover = func(string, string) bool { return true }
	p := pluginWithGrants("demo", plugins.GrantSessionsRead)
	if _, err := a.handlePluginChannel(context.Background(), p, "sessions/list", nil); err != nil {
		t.Fatal(err)
	}

	saved := ReadSettings(a.SettingsFile)
	want := config.PluginGrantKey("demo", plugins.GrantSessionsRead)
	if len(saved.PluginGrants) != 1 || saved.PluginGrants[0] != want {
		t.Fatalf("saved grants = %v", saved.PluginGrants)
	}
	b := trustTestApp(t)
	b.PluginGrants = saved.PluginGrants
	if b.grantsTable().Authorize(p.Manifest, plugins.GrantSessionsRead) != nil {
		t.Fatal("读回后批准记录没有灌进运行时批准表")
	}
}

// TestPluginGrantSettingsCleanup 检查读盘两层的清洗口径：ReadSettings 只去
// 空串与重复（与其它偏好字段一致），格式与白名单校验在 LoadSettings 的
// 归一化里做，因为归一化职责本来就归 LoadSettings。
func TestPluginGrantSettingsCleanup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	prefs := AppSettings{
		PluginGrants:        []string{"demo@sessions.read", "nover", "@x", "demo@network", "a@b@notifications", "demo@notifications", "demo@sessions.read"},
		PluginGrantDeclined: []string{"bad", "demo@sessions.write"},
	}
	if err := config.WritePreferences(path, prefs); err != nil {
		t.Fatal(err)
	}
	saved := ReadSettings(path)
	if len(saved.PluginGrants) != 6 {
		t.Fatalf("ReadSettings 只应去重，得到 %v", saved.PluginGrants)
	}
	a := trustTestApp(t)
	a.PluginGrants = cleanPluginGrants(saved.PluginGrants)
	a.PluginGrantDeclined = cleanPluginGrants(saved.PluginGrantDeclined)
	wantGrants := []string{"demo@sessions.read", "a@b@notifications", "demo@notifications"}
	if strings.Join(a.PluginGrants, ",") != strings.Join(wantGrants, ",") {
		t.Fatalf("normalized grants = %v", a.PluginGrants)
	}
	if len(a.PluginGrantDeclined) != 1 || a.PluginGrantDeclined[0] != "demo@sessions.write" {
		t.Fatalf("normalized declined = %v", a.PluginGrantDeclined)
	}
}

// TestRevokePluginGrants 检查撤销清掉批准、拒绝与运行时记录。
func TestRevokePluginGrants(t *testing.T) {
	a := channelTestApp(t)
	a.PluginGrants = []string{"demo@sessions.read", "other@notifications"}
	a.PluginGrantDeclined = []string{"demo@notifications"}
	if !a.grantsTable().Approved("demo", plugins.GrantSessionsRead) {
		t.Fatal("批准表没有灌入")
	}
	a.RevokePluginGrants("demo")
	if len(a.PluginGrants) != 1 || a.PluginGrants[0] != "other@notifications" {
		t.Fatalf("grants = %v", a.PluginGrants)
	}
	if len(a.PluginGrantDeclined) != 0 {
		t.Fatalf("declined = %v", a.PluginGrantDeclined)
	}
	if a.grantsTable().Approved("demo", plugins.GrantSessionsRead) {
		t.Fatal("运行时批准表没有撤销")
	}
	if !a.grantsTable().Approved("other", plugins.GrantNotifications) {
		t.Fatal("撤销误伤了别的插件")
	}
}

// TestPluginGrantRuntimeSeededBeforeLoad 检查批准表首次构造时读取已有偏好。
func TestPluginGrantRuntimeSeededBeforeLoad(t *testing.T) {
	a := trustTestApp(t)
	a.PluginGrants = []string{config.PluginGrantKey("demo", plugins.GrantSessionsRead)}
	p := pluginWithGrants("demo", plugins.GrantSessionsRead)
	if err := a.authorizePluginChannel(context.Background(), p, plugins.GrantSessionsRead); err != nil {
		t.Fatalf("已有批准记录却没放行：%v", err)
	}
}

// TestPluginGrantMessageFacts 检查授权文案包含 spec 第 9 节的诚实口径。
func TestPluginGrantMessageFacts(t *testing.T) {
	msg := PluginGrantMessage("demo", plugins.GrantSessionsRead)
	for _, want := range []string{"全部会话", "宿主提供的通道", "文件与网络权限", "不再为此重复询问"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("文案缺少 %q：%s", want, msg)
		}
	}
}
