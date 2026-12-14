package im

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

// fakeAdapter 是测试用的适配器：按脚本推消息，记录发送与调用次数。
type fakeAdapter struct {
	platform Platform
	// emit 是启动时要推出去的消息。
	emit []Inbound
	// failWith 非空时 Start 直接返回这个错误，模拟彻底失败。
	failWith error
	// blockUntilCancel 为真时 Start 阻塞到 ctx 结束，模拟正常长轮询。
	blockUntilCancel bool

	mu      sync.Mutex
	sent    []Outbound
	started int
	stopped chan struct{}
}

func (f *fakeAdapter) Platform() Platform { return f.platform }

func (f *fakeAdapter) Start(ctx context.Context, out chan<- Inbound) error {
	f.mu.Lock()
	f.started++
	stopped := f.stopped
	f.mu.Unlock()
	defer func() {
		if stopped != nil {
			close(stopped)
		}
	}()
	if f.failWith != nil {
		return f.failWith
	}
	for _, msg := range f.emit {
		out <- msg
	}
	if f.blockUntilCancel {
		<-ctx.Done()
	}
	return nil
}

func (f *fakeAdapter) Send(_ context.Context, msg Outbound) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, msg)
	return nil
}

func (f *fakeAdapter) sentCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

// TestManagerDispatchesInbound 验证收到的消息交给 onInbound，状态刷成已连接。
func TestManagerDispatchesInbound(t *testing.T) {
	received := make(chan Inbound, 4)
	m := NewManager(func(msg Inbound) { received <- msg })

	// 直接用 fakeAdapter 替换构造结果：借 Config 走真实 Start 路径不便注入，
	// 这里验证 Manager 的转发与状态逻辑。
	fake := &fakeAdapter{
		platform:         PlatformTelegram,
		emit:             []Inbound{{Platform: PlatformTelegram, Account: "a", ChatID: "1", Text: "hi", At: time.Now()}},
		blockUntilCancel: true,
		stopped:          make(chan struct{}),
	}
	ch := &Channel{
		cfg:     Config{Account: "a", Platform: PlatformTelegram, Enabled: true, TelegramToken: "T"},
		adapter: fake,
		cancel:  func() {},
		done:    make(chan struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch.cancel = cancel
	m.mu.Lock()
	m.channels["a"] = ch
	m.mu.Unlock()
	go m.run(ctx, ch)

	select {
	case msg := <-received:
		if msg.Text != "hi" {
			t.Fatalf("正文 = %q", msg.Text)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("超时：没收到消息")
	}

	// 状态应为已连接。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var st Status
		for _, s := range m.Statuses() {
			if s.Account == "a" {
				st = s
			}
		}
		if st.State == StateReady {
			cancel()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	t.Fatal("状态没有变成已连接")
}

// TestManagerDisabledChannel 验证未启用的通道不启动，状态记为已停止。
func TestManagerDisabledChannel(t *testing.T) {
	m := NewManager(nil)
	m.Start(Config{Account: "off", Platform: PlatformTelegram, Enabled: false})
	statuses := m.Statuses()
	if len(statuses) != 1 || statuses[0].State != StateStopped {
		t.Fatalf("状态 = %+v", statuses)
	}
}

// TestManagerUnconfiguredChannel 验证缺凭证时记未配置并给出原因。
func TestManagerUnconfiguredChannel(t *testing.T) {
	m := NewManager(nil)
	m.Start(Config{Account: "tg", Platform: PlatformTelegram, Enabled: true})
	m.Start(Config{Account: "wx", Platform: PlatformWeixin, Enabled: true})
	m.Start(Config{Account: "fs", Platform: PlatformFeishu, Enabled: true})

	byAccount := map[string]Status{}
	for _, st := range m.Statuses() {
		byAccount[st.Account] = st
	}
	if st := byAccount["tg"]; st.State != StateUnconfigured || st.Error == "" {
		t.Fatalf("Telegram = %+v", st)
	}
	if st := byAccount["wx"]; st.State != StateUnconfigured {
		t.Fatalf("微信 = %+v", st)
	}
	if st := byAccount["fs"]; st.State != StateUnconfigured {
		t.Fatalf("飞书 = %+v", st)
	}
}

// TestConfigRunnable 覆盖 Runnable 的各分支。
func TestConfigRunnable(t *testing.T) {
	cases := []struct {
		cfg Config
		ok  bool
	}{
		{Config{Platform: PlatformTelegram, TelegramToken: "T"}, true},
		{Config{Platform: PlatformTelegram}, false},
		{Config{Platform: PlatformWeixin, WeixinToken: "W"}, true},
		{Config{Platform: PlatformWeixin}, false},
		{Config{Platform: PlatformFeishu}, false},
		{Config{Platform: Platform("nope")}, false},
	}
	for _, c := range cases {
		if got, _ := c.cfg.Runnable(); got != c.ok {
			t.Errorf("%+v Runnable() = %v，期望 %v", c.cfg, got, c.ok)
		}
	}
	// 不支持的平台要把平台名写进原因。
	_, reason := Config{Platform: Platform("nope")}.Runnable()
	if reason == "" {
		t.Error("原因不能为空")
	}
}

// TestManagerCursorPersistence 验证游标能存盘并读回。
func TestManagerCursorPersistence(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Windows 没有 POSIX 的文件权限位，后面的 0600 断言无从成立。
		t.Skip("POSIX file mode is not reported on Windows")
	}
	dir := t.TempDir()
	cursorFile := filepath.Join(dir, "cursor.json")
	if err := os.MkdirAll(filepath.Dir(cursorFile), 0o700); err != nil {
		t.Fatal(err)
	}

	m := NewManager(nil)
	// 手工写一个游标文件，验证 loadCursor 能装回。
	offset := int64(555)
	data, _ := json.Marshal(Cursors{TelegramOffset: &offset})
	if err := os.WriteFile(cursorFile, data, 0o600); err != nil {
		t.Fatal(err)
	}

	adapter := &TelegramAdapter{Token: "T"}
	cfg := Config{Account: "a", Platform: PlatformTelegram, CursorFile: cursorFile}
	if err := m.loadCursor(cfg, adapter); err != nil {
		t.Fatalf("loadCursor: %v", err)
	}
	if adapter.Offset == nil || *adapter.Offset != 555 {
		t.Fatalf("offset = %v", adapter.Offset)
	}

	// 改一个值再存回，读出来应一致。
	next := int64(777)
	adapter.Offset = &next
	if err := m.persistCursor(cfg, adapter); err != nil {
		t.Fatalf("persistCursor: %v", err)
	}
	raw, err := os.ReadFile(cursorFile)
	if err != nil {
		t.Fatal(err)
	}
	var got Cursors
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.TelegramOffset == nil || *got.TelegramOffset != 777 {
		t.Fatalf("存回 = %+v", got)
	}
	// 权限应为 0600。
	info, err := os.Stat(cursorFile)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("文件权限 = %o", mode)
	}

	// 微信游标走另一个字段。
	wx := &WeixinAdapter{Token: "W", Buf: "BUF-X"}
	wxCfg := Config{Account: "w", Platform: PlatformWeixin, CursorFile: filepath.Join(dir, "wx.json")}
	if err := m.persistCursor(wxCfg, wx); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(wxCfg.CursorFile)
	var wxGot Cursors
	if err := json.Unmarshal(raw, &wxGot); err != nil {
		t.Fatal(err)
	}
	if wxGot.WeixinBuf != "BUF-X" {
		t.Fatalf("微信 buf = %q", wxGot.WeixinBuf)
	}
}

// TestManagerCursorFileMissing 验证游标文件不存在时不算错误。
func TestManagerCursorFileMissing(t *testing.T) {
	m := NewManager(nil)
	adapter := &TelegramAdapter{Token: "T"}
	cfg := Config{Account: "a", Platform: PlatformTelegram, CursorFile: filepath.Join(t.TempDir(), "none.json")}
	if err := m.loadCursor(cfg, adapter); err != nil {
		t.Fatalf("缺文件不该报错：%v", err)
	}
	if adapter.Offset != nil {
		t.Fatalf("不该有 offset，实际 %v", adapter.Offset)
	}
}

// TestManagerCloseIdempotent 验证 Close 可重复调用且阻止后续 Start。
func TestManagerCloseIdempotent(t *testing.T) {
	m := NewManager(nil)
	m.Close()
	m.Close()
	// 关闭后再 Start 不应再起通道。
	m.Start(Config{Account: "a", Platform: PlatformTelegram, Enabled: true, TelegramToken: "T"})
	if got := m.Adapter("a"); got != nil {
		t.Fatal("关闭后不该再启动通道")
	}
}

// TestManagerNoteOutbound 验证记录发送时间。
func TestManagerNoteOutbound(t *testing.T) {
	m := NewManager(nil)
	m.Start(Config{Account: "a", Platform: PlatformTelegram, Enabled: false})
	now := time.Now()
	m.NoteOutbound("a", now)
	for _, st := range m.Statuses() {
		if st.Account == "a" {
			if !st.LastOutboundAt.Equal(now) {
				t.Fatalf("发送时间 = %v", st.LastOutboundAt)
			}
			return
		}
	}
	t.Fatal("没找到通道")
}

// TestManagerFailedChannelRecordsError 验证适配器彻底失败时记录失败状态。
func TestManagerFailedChannelRecordsError(t *testing.T) {
	m := NewManager(nil)
	fake := &fakeAdapter{platform: PlatformTelegram, failWith: context.Canceled}
	// context.Canceled 会被当作主动取消，换一个普通错误。
	fake.failWith = errTestFailure
	ch := &Channel{
		cfg:     Config{Account: "a", Platform: PlatformTelegram, Enabled: true, TelegramToken: "T"},
		adapter: fake,
		cancel:  func() {},
		done:    make(chan struct{}),
	}
	m.mu.Lock()
	m.channels["a"] = ch
	m.mu.Unlock()
	go m.run(context.Background(), ch)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, st := range m.Statuses() {
			if st.Account == "a" && st.State == StateFailed {
				if st.Error == "" {
					t.Fatal("失败状态应带原因")
				}
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("没有记录失败状态")
}

// errTestFailure 是一个普通错误，用来区分「适配器失败」与「用户取消」。
var errTestFailure = &testFailureError{}

// testFailureError 是测试用的错误类型。
type testFailureError struct{}

func (*testFailureError) Error() string { return "适配器测试失败" }

// TestManagerBuildAdapter 验证按平台构造出正确的适配器类型与字段。
func TestManagerBuildAdapter(t *testing.T) {
	tg, err := buildAdapter(Config{Account: "a", Platform: PlatformTelegram, TelegramToken: "TK"})
	if err != nil {
		t.Fatalf("Telegram: %v", err)
	}
	if ta, ok := tg.(*TelegramAdapter); !ok || ta.Token != "TK" || ta.AccountName != "a" {
		t.Fatalf("Telegram 适配器 = %+v", tg)
	}
	wx, err := buildAdapter(Config{Account: "w", Platform: PlatformWeixin, WeixinToken: "WK", WeixinSelfID: "self"})
	if err != nil {
		t.Fatalf("微信: %v", err)
	}
	if wa, ok := wx.(*WeixinAdapter); !ok || wa.Token != "WK" || wa.SelfUserID != "self" {
		t.Fatalf("微信适配器 = %+v", wx)
	}
	fs, err := buildAdapter(Config{Account: "f", Platform: PlatformFeishu, FeishuAppID: "cli_x", FeishuSecret: "s", FeishuDomain: "lark"})
	if err != nil {
		t.Fatalf("飞书: %v", err)
	}
	fa, ok := fs.(*FeishuAdapter)
	if !ok || fa.AppID != "cli_x" || fa.AppSecret != "s" || fa.Domain != "lark" {
		t.Fatalf("飞书适配器 = %+v", fs)
	}
}

// TestManagerStartAndStopRealChannel 用假服务端跑一条真实通道，验证
// Start 后能收到消息、Stop 会保存游标并把状态置为已停止。
func TestManagerStartAndStopRealChannel(t *testing.T) {
	dir := t.TempDir()
	cursorFile := filepath.Join(dir, "cursor.json")

	received := make(chan Inbound, 2)
	ts := newTelegramServer(t, func(method string, body map[string]any) (int, any) {
		if method != "getUpdates" {
			return 200, map[string]any{"ok": true, "result": map[string]any{}}
		}
		return 200, map[string]any{"ok": true, "result": []any{
			map[string]any{
				"update_id": 900,
				"message": map[string]any{
					"message_id": 1,
					"from":       map[string]any{"id": 3},
					"chat":       map[string]any{"id": 3},
					"text":       "真实通道",
				},
			},
		}}
	})

	m := NewManager(func(msg Inbound) { received <- msg })
	// 让 buildAdapter 构造出的适配器指向假服务：用一个测试钩子替换。
	m.buildOverride = func(cfg Config) (Adapter, error) {
		return &TelegramAdapter{
			Token:       cfg.TelegramToken,
			AccountName: cfg.Account,
			BaseURL:     ts.baseURL(),
			Client:      ts.server.Client(),
		}, nil
	}
	m.Start(Config{
		Account:       "tg",
		Platform:      PlatformTelegram,
		Enabled:       true,
		TelegramToken: "T",
		CursorFile:    cursorFile,
	})

	select {
	case msg := <-received:
		if msg.Text != "真实通道" {
			t.Fatalf("正文 = %q", msg.Text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("超时：真实通道没收到消息")
	}

	m.Stop("tg")
	// 停掉后状态应为已停止。
	found := false
	for _, st := range m.Statuses() {
		if st.Account == "tg" && st.State == StateStopped {
			found = true
		}
	}
	if !found {
		t.Fatalf("停止后没有已停止状态：%+v", m.Statuses())
	}
	// 游标应已落盘。
	if _, err := os.Stat(cursorFile); err != nil {
		t.Fatalf("游标文件没写：%v", err)
	}
}

// TestManagerStatusSink 验证状态变化会通知订阅者。
func TestManagerStatusSink(t *testing.T) {
	m := NewManager(nil)
	got := make(chan Status, 8)
	m.SetStatusSink(func(st Status) { got <- st })
	m.Start(Config{Account: "x", Platform: PlatformTelegram, Enabled: false})
	select {
	case st := <-got:
		if st.Account != "x" || st.State != StateStopped {
			t.Fatalf("状态 = %+v", st)
		}
	case <-time.After(time.Second):
		t.Fatal("没有收到状态通知")
	}
}
