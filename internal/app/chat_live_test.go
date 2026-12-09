//go:build live

package app_test

import (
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
	cfg, err := readLLMConfig(llmConfigFile())
	if err != nil {
		t.Skipf("no provider config: %v", err)
	}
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
	cfg, err := readLLMConfig(llmConfigFile())
	if err != nil {
		t.Skipf("no provider config: %v", err)
	}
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
