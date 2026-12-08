package main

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

	if len(a.chat.Messages) != 1 || a.chat.Messages[0].Role != chatLocal {
		t.Fatalf("messages %+v", a.chat.Messages)
	}
	if !strings.Contains(a.chat.Messages[0].Text, "## 命令") || !strings.Contains(a.chat.Messages[0].Text, "/compact") {
		t.Fatalf("help %q", a.chat.Messages[0].Text)
	}
	if a.busy {
		t.Fatal("command left the app busy")
	}
	if got := a.doc.Text().PlainText(); got != "" {
		t.Fatalf("draft %q", got)
	}
}

func TestCommandModelAndThinking(t *testing.T) {
	a, _ := newTester(t)
	useTestProvider(a)
	a.providers[0].Models = append(a.providers[0].Models, modelConfig{
		Name: "Other Model", ID: "other", Efforts: []string{"低", "中", "高"},
	})
	a.runCommand("/model", "Other Model")
	if a.model != 1 {
		t.Fatalf("model index %d", a.model)
	}
	if last := a.chat.Messages[len(a.chat.Messages)-1]; last.Role != chatLocal || !strings.Contains(last.Text, "Other Model") {
		t.Fatalf("note %+v", last)
	}

	a.runCommand("/thinking", "高")
	if a.level != 2 {
		t.Fatalf("level %d", a.level)
	}
	a.runCommand("/thinking", "2")
	if a.level != 1 {
		t.Fatalf("level from number %d", a.level)
	}
	a.runCommand("/thinking", "不存在")
	if last := a.chat.Messages[len(a.chat.Messages)-1]; !strings.Contains(last.Text, "没有找到") {
		t.Fatalf("level error %+v", last)
	}
}

func TestCommandPlanToggles(t *testing.T) {
	a, _ := newTester(t)
	a.runCommand("/plan", "")
	if !a.planMode {
		t.Fatal("plan mode did not turn on")
	}
	a.runCommand("/plan", "")
	if a.planMode {
		t.Fatal("plan mode did not turn off")
	}
}

func TestCommandListsToolsSkillsMCP(t *testing.T) {
	a, _ := newTester(t)
	a.skills = []skill{{Name: "mygo", Description: "MyGo 框架开发"}}
	a.runCommand("/tools", "")
	if last := a.chat.Messages[len(a.chat.Messages)-1]; !strings.Contains(last.Text, "read_file") || !strings.Contains(last.Text, "bash") {
		t.Fatalf("tools %q", last.Text)
	}
	a.runCommand("/skills", "")
	if last := a.chat.Messages[len(a.chat.Messages)-1]; !strings.Contains(last.Text, "mygo") {
		t.Fatalf("skills %q", last.Text)
	}
	a.runCommand("/mcp", "")
	if last := a.chat.Messages[len(a.chat.Messages)-1]; !strings.Contains(last.Text, "没有配置 MCP") {
		t.Fatalf("mcp %q", last.Text)
	}
}

func TestCommandClearStartsNewConversation(t *testing.T) {
	a, _ := newTester(t)
	a.chat.add(chatUser, "旧对话", chatDone)
	oldID := a.chat.ID
	a.runCommand("/clear", "")
	if a.chat.ID == oldID {
		t.Fatal("conversation id unchanged")
	}
	if len(a.chat.Messages) != 0 {
		t.Fatalf("messages %+v", a.chat.Messages)
	}
}

func TestCommandCompact(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	store := openTestStore(t)
	a.chatStore = store
	a.stream = fakeStream(nil, streamText, "第一轮回复")
	tt.Type("第一问")
	click(t, tt, "发送")
	tt.Frame()

	a.stream = func(ctx context.Context, req streamRequest, emit func(streamEvent)) error {
		if len(req.Tools) != 0 {
			t.Errorf("compact request carried tools: %d", len(req.Tools))
		}
		emit(streamEvent{Kind: streamText, Text: "用户问了第一问，助手回了第一轮回复。"})
		return nil
	}
	a.runCommand("/compact", "")
	tt.Frame()

	if a.busy {
		t.Fatal("compact left the app busy")
	}
	if a.chat.Summary != "用户问了第一问，助手回了第一轮回复。" {
		t.Fatalf("summary %q", a.chat.Summary)
	}
	if a.chat.SummaryAt == 0 {
		t.Fatal("summary has no cutoff")
	}
	last := a.chat.Messages[len(a.chat.Messages)-1]
	if last.Role != chatLocal || last.Status != chatDone || !strings.Contains(last.Text, "已压缩") {
		t.Fatalf("compact note %+v", last)
	}
	history := a.requestHistory(last)
	if len(history) != 1 || !strings.Contains(history[0].Text, "摘要") || !strings.Contains(history[0].Text, "第一轮回复") {
		t.Fatalf("history after compact %+v", history)
	}
}
