package app_test

import (
	"testing"
	"time"
)

// TestVoiceDiscardedOnNewChat 验证录音中新建对话会停止并丢弃：识别结果不
// 插进新会话的输入框，相位回到空闲。
func TestVoiceDiscardedOnNewChat(t *testing.T) {
	a, f := voiceApp(t)

	a.VoicePress(true)
	waitVoiceStarted(t, f)
	a.Now = a.Now.Add(400 * time.Millisecond)

	// 录音进行中切到新对话，旧结果必须作废。
	a.NewChat()
	waitVoiceIdle(t, a)

	if text := a.Doc.Text().PlainText(); text != "" {
		t.Fatalf("draft = %q, want empty after discarding the recording", text)
	}
	if note := a.VoiceNote(); note != "" {
		t.Fatalf("note = %q, want none after discarding", note)
	}
}

// TestVoiceDiscardedOnOpenConversation 验证录音中切换会话同样停止并丢弃，
// 识别结果不会插进刚打开的会话。
func TestVoiceDiscardedOnOpenConversation(t *testing.T) {
	a, _, _, loose := projectApp(t)
	f := newFakeVoice()
	a.Voice = f
	a.VoiceLocale = ""
	a.NewChat()

	a.VoicePress(true)
	waitVoiceStarted(t, f)
	a.Now = a.Now.Add(400 * time.Millisecond)

	a.OpenConversation(loose.ID)
	waitVoiceIdle(t, a)

	if text := a.Doc.Text().PlainText(); text != "" {
		t.Fatalf("draft = %q, want empty after switching conversations", text)
	}
}
