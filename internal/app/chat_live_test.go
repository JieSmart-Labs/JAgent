//go:build live

package app_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/richtext"
)

// TestLiveExchange sends one message through the provider configured at
// ~/.jagent/config.json, stores it, and reads it back. It is opt-in:
//
//	go test -tags live -run TestLiveExchange -v
func TestLiveExchange(t *testing.T) {
	// 先读真实 HOME 下的配置：这几个用例的意义就是「用手头配好的提供商真跑一次」，
	// 提前隔离 HOME 会让它们永远读不到 ~/.jagent/config.json 而静默 Skip。
	cfg, err := readLLMConfig(llmConfigFile())
	if err != nil {
		t.Skipf("no provider config: %v", err)
	}
	// 配置到手后再隔离：NewApp 会按 HOME 扫插件、技能与子代理，不隔离就会
	// 往真实 ~/.jagent 里写。
	t.Setenv("HOME", t.TempDir())
	if len(cfg.Providers) == 0 || len(cfg.Providers[0].Models) == 0 {
		t.Skip("no provider or model configured")
	}

	a := NewApp()
	a.Providers = cfg.Providers
	a.Model = 0
	a.Level = 0
	a.Stream = streamProvider
	a.SuggestNext = false // 冒烟只验证主对话，不额外消耗预测请求
	a.Clipboard = func(string) {}

	store, err := OpenChatStore(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	a.ChatStore = store

	a.Doc.SetText(richtext.NewText("请只回复两个字：收到"))
	start := time.Now()
	if !a.Send() {
		t.Fatal("send refused")
	}
	reply := a.Chat.Messages[1]
	t.Logf("reply in %v: status=%s text=%q thinking=%d bytes",
		time.Since(start), reply.Status, reply.Text, len(reply.Thinking))
	if reply.Status != chatDone {
		t.Fatalf("status %q error %q", reply.Status, reply.Error)
	}
	if strings.TrimSpace(reply.Text) == "" && strings.TrimSpace(reply.Thinking) == "" {
		t.Fatal("empty reply")
	}

	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil || len(loaded.Messages) != 2 {
		t.Fatalf("loaded %+v", loaded)
	}
	if loaded.Messages[1].Text != reply.Text || loaded.Messages[1].Thinking != reply.Thinking {
		t.Fatalf("stored text %q thinking %q", loaded.Messages[1].Text, loaded.Messages[1].Thinking)
	}
}

// TestLiveToolCall asks the configured provider to use read_file. It is
// opt-in like TestLiveExchange:
//
//	go test -tags live -run TestLiveToolCall -v
func TestLiveToolCall(t *testing.T) {
	// 先读真实 HOME 下的配置：这几个用例的意义就是「用手头配好的提供商真跑一次」，
	// 提前隔离 HOME 会让它们永远读不到 ~/.jagent/config.json 而静默 Skip。
	cfg, err := readLLMConfig(llmConfigFile())
	if err != nil {
		t.Skipf("no provider config: %v", err)
	}
	// 配置到手后再隔离：NewApp 会按 HOME 扫插件、技能与子代理，不隔离就会
	// 往真实 ~/.jagent 里写。
	t.Setenv("HOME", t.TempDir())
	if len(cfg.Providers) == 0 || len(cfg.Providers[0].Models) == 0 {
		t.Skip("no provider or model configured")
	}
	a := NewApp()
	a.Providers = cfg.Providers
	a.Model = 0
	a.Level = 0
	a.Permission = permissionFull
	a.SuggestNext = false // 冒烟只验证主对话，不额外消耗预测请求
	a.Clipboard = func(string) {}

	a.Doc.SetText(richtext.NewText("请先调用 read_file 读取 README.md（只读前 5 行），然后用一句话告诉我第一行是什么。"))
	if !a.Send() {
		t.Fatal("send refused")
	}
	reply := a.Chat.Messages[1]
	if reply.Status != chatDone {
		t.Fatalf("status %q error %q", reply.Status, reply.Error)
	}
	var calls []*ToolCall
	for i := range reply.Parts {
		if reply.Parts[i].Tool != nil {
			calls = append(calls, reply.Parts[i].Tool)
		}
	}
	if len(calls) == 0 {
		t.Skip("model did not call a tool")
	}
	if calls[0].Status != toolDone || calls[0].IsError {
		t.Fatalf("tool %+v", calls[0])
	}
	if !strings.Contains(calls[0].Result, "JAgent") {
		t.Fatalf("tool result %q", calls[0].Result)
	}
	if strings.TrimSpace(reply.Text) == "" {
		t.Fatal("empty final reply")
	}
}

// TestLiveImageExchange sends an image through the configured provider and
// checks the model answers about it. It is opt-in like TestLiveExchange:
//
//	go test -tags live -run TestLiveImageExchange -v
func TestLiveImageExchange(t *testing.T) {
	// 先读真实 HOME 下的配置：这几个用例的意义就是「用手头配好的提供商真跑一次」，
	// 提前隔离 HOME 会让它们永远读不到 ~/.jagent/config.json 而静默 Skip。
	cfg, err := readLLMConfig(llmConfigFile())
	if err != nil {
		t.Skipf("no provider config: %v", err)
	}
	// 配置到手后再隔离：NewApp 会按 HOME 扫插件、技能与子代理，不隔离就会
	// 往真实 ~/.jagent 里写。
	t.Setenv("HOME", t.TempDir())
	if len(cfg.Providers) == 0 || len(cfg.Providers[0].Models) == 0 {
		t.Skip("no provider or model configured")
	}

	a := NewApp()
	a.Providers = cfg.Providers
	a.Model = 0
	a.Level = 0
	a.Stream = streamProvider
	a.SuggestNext = false
	a.Clipboard = func(string) {}
	a.PasteImage = func() ([]byte, string) { return liveRedSquarePNG(t), "" }

	store, err := OpenChatStore(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	a.ChatStore = store

	if !a.PasteAttachment() {
		t.Fatal("paste refused the image")
	}
	// 只看请求是否送达、回复是否成文；模型对图的描述本身不作断言，
	// 同一张图它偶发会答「看不到」。
	a.Doc.SetText(richtext.NewText("这张图是什么颜色？只回答颜色。"))
	start := time.Now()
	if !a.Send() {
		t.Fatal("send refused")
	}
	reply := a.Chat.Messages[1]
	t.Logf("reply in %v: status=%s text=%q", time.Since(start), reply.Status, reply.Text)
	if reply.Status != chatDone {
		t.Fatalf("status %q error %q", reply.Status, reply.Error)
	}
	if strings.TrimSpace(reply.Text) == "" {
		t.Fatal("empty reply to an image")
	}
	t.Logf("model answered: %q", reply.Text)

	user := a.Chat.Messages[0]
	if len(user.Images) != 1 {
		t.Fatalf("user images = %+v", user.Images)
	}
	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil || len(loaded.Messages) == 0 || len(loaded.Messages[0].Images) != 1 {
		t.Fatalf("stored messages = %+v", loaded)
	}
}

// liveRedSquarePNG makes a solid red PNG for the live image test.
func liveRedSquarePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 96, 96))
	for y := 0; y < 96; y++ {
		for x := 0; x < 96; x++ {
			img.Set(x, y, color.RGBA{R: 220, G: 30, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
