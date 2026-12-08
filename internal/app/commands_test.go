package app_test

import (
	"context"
	"strings"
	"testing"
)

func TestParseCommand(t *testing.T) {
	cases := []struct {
		text string
		name string
		arg  string
		ok   bool
	}{
		{"/help", "/help", "", true},
		{"/model  Test Model ", "/model", "Test Model", true},
		{"/nope", "", "", false},
		{"hello /help", "", "", false},
		{"/help\nmore", "", "", false},
	}
	for _, tc := range cases {
		name, arg, ok := parseCommand(tc.text)
		if name != tc.name || arg != tc.arg || ok != tc.ok {
			t.Errorf("%q: got (%q,%q,%v) want (%q,%q,%v)", tc.text, name, arg, ok, tc.name, tc.arg, tc.ok)
		}
	}
}

func TestCommandHelpRunsLocally(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	tt.Type("/help")
	click(t, tt, "发送")
	tt.Frame()

	if len(a.Chat.Messages) != 1 || a.Chat.Messages[0].Role != chatLocal {
		t.Fatalf("messages %+v", a.Chat.Messages)
	}
	if !strings.Contains(a.Chat.Messages[0].Text, "## 命令") || !strings.Contains(a.Chat.Messages[0].Text, "/compact") {
		t.Fatalf("help %q", a.Chat.Messages[0].Text)
	}
	if a.Busy {
		t.Fatal("command left the app busy")
	}
	if got := a.Doc.Text().PlainText(); got != "" {
		t.Fatalf("draft %q", got)
	}
}

func TestCommandModelAndThinking(t *testing.T) {
	a, _ := newTester(t)
	useTestProvider(a)
	a.Providers[0].Models = append(a.Providers[0].Models, ModelConfig{
		Name: "Other Model", ID: "other", Efforts: []string{"低", "中", "高"},
	})
	a.RunCommand("/model", "Other Model")
	if a.Model != 1 {
		t.Fatalf("model index %d", a.Model)
	}
	if last := a.Chat.Messages[len(a.Chat.Messages)-1]; last.Role != chatLocal || !strings.Contains(last.Text, "Other Model") {
		t.Fatalf("note %+v", last)
	}

	a.RunCommand("/thinking", "高")
	if a.Level != 2 {
		t.Fatalf("level %d", a.Level)
	}
	a.RunCommand("/thinking", "2")
	if a.Level != 1 {
		t.Fatalf("level from number %d", a.Level)
	}
	a.RunCommand("/thinking", "不存在")
	if last := a.Chat.Messages[len(a.Chat.Messages)-1]; !strings.Contains(last.Text, "没有找到") {
		t.Fatalf("level error %+v", last)
	}
}

func TestCommandPlanToggles(t *testing.T) {
	a, _ := newTester(t)
	a.RunCommand("/plan", "")
	if !a.PlanMode {
		t.Fatal("plan mode did not turn on")
	}
	a.RunCommand("/plan", "")
	if a.PlanMode {
		t.Fatal("plan mode did not turn off")
	}
}

func TestCommandListsToolsSkillsMCP(t *testing.T) {
	a, _ := newTester(t)
	a.Skills = []Skill{{Name: "mygo", Description: "MyGo 框架开发"}}
	a.RunCommand("/tools", "")
	if last := a.Chat.Messages[len(a.Chat.Messages)-1]; !strings.Contains(last.Text, "read_file") || !strings.Contains(last.Text, "bash") {
		t.Fatalf("tools %q", last.Text)
	}
	a.RunCommand("/skills", "")
	if last := a.Chat.Messages[len(a.Chat.Messages)-1]; !strings.Contains(last.Text, "mygo") {
		t.Fatalf("skills %q", last.Text)
	}
	a.RunCommand("/mcp", "")
	if last := a.Chat.Messages[len(a.Chat.Messages)-1]; !strings.Contains(last.Text, "没有配置 MCP") {
		t.Fatalf("mcp %q", last.Text)
	}
}

func TestCommandClearStartsNewConversation(t *testing.T) {
	a, _ := newTester(t)
	a.Chat.Add(chatUser, "旧对话", chatDone)
	oldID := a.Chat.ID
	a.RunCommand("/clear", "")
	if a.Chat.ID == oldID {
		t.Fatal("Conversation id unchanged")
	}
	if len(a.Chat.Messages) != 0 {
		t.Fatalf("messages %+v", a.Chat.Messages)
	}
}

func TestCommandCompact(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	store := openTestStore(t)
	a.ChatStore = store
	a.Stream = fakeStream(nil, streamText, "第一轮回复")
	tt.Type("第一问")
	click(t, tt, "发送")
	tt.Frame()

	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		if len(req.Tools) != 0 {
			t.Errorf("compact request carried tools: %d", len(req.Tools))
		}
		emit(StreamEvent{Kind: streamText, Text: "用户问了第一问，助手回了第一轮回复。"})
		return nil
	}
	a.RunCommand("/compact", "")
	tt.Frame()

	if a.Busy {
		t.Fatal("compact left the app busy")
	}
	if a.Chat.Summary != "用户问了第一问，助手回了第一轮回复。" {
		t.Fatalf("summary %q", a.Chat.Summary)
	}
	if a.Chat.SummaryAt == 0 {
		t.Fatal("summary has no cutoff")
	}
	last := a.Chat.Messages[len(a.Chat.Messages)-1]
	if last.Role != chatLocal || last.Status != chatDone || !strings.Contains(last.Text, "已压缩") {
		t.Fatalf("compact note %+v", last)
	}
	history := a.RequestHistory(last)
	if len(history) != 1 || !strings.Contains(history[0].Text, "摘要") || !strings.Contains(history[0].Text, "第一轮回复") {
		t.Fatalf("history after compact %+v", history)
	}
}
