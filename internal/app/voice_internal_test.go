package app

import (
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

// TestVoiceInsertAtCaret 检查识别文本插在光标处，并在需要时补一个空格把
// 前后文字隔开；文档索引按 rune 计。
func TestVoiceInsertAtCaret(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cases := []struct {
		name   string
		before string
		caret  int
		text   string
		want   string
	}{
		{name: "between words", before: "前缀后缀", caret: 2, text: "中间的", want: "前缀 中间的 后缀"},
		{name: "at start", before: "已有内容", caret: 0, text: "开头", want: "开头 已有内容"},
		{name: "at end", before: "已有内容", caret: 4, text: "结尾", want: "已有内容 结尾"},
		{name: "after space", before: "前缀 后缀", caret: 3, text: "中间的", want: "前缀 中间的 后缀"},
		{name: "empty doc", before: "", caret: 0, text: "只有语音", want: "只有语音"},
		{name: "after punctuation", before: "你好。", caret: 3, text: "再说", want: "你好。再说"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := NewApp()
			a.Doc = richtext.NewDocument(richtext.NewText(""))
			a.Doc.SetText(richtext.NewText(tc.before))
			a.Doc.SetSelection(tc.caret, tc.caret)
			a.insertAtCaret(tc.text)
			if got := a.Doc.Text().PlainText(); got != tc.want {
				t.Fatalf("doc = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestVoiceInsertPreservesSelection 说明有选区时识别文本替换选区，而不是
// 插在选区边上。
func TestVoiceInsertPreservesSelection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.Doc = richtext.NewDocument(richtext.NewText(""))
	a.Doc.SetText(richtext.NewText("把这段换掉"))
	a.Doc.SetSelection(1, 3)
	a.insertAtCaret("新的")
	if got := a.Doc.Text().PlainText(); got != "把新的换掉" {
		t.Fatalf("doc = %q", got)
	}
}

// TestVoicePhaseString 检查没有引擎时按钮状态是禁用。
func TestVoicePhaseWithoutEngine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	if a.VoicePhase() != VoiceUnavailable {
		t.Fatalf("phase = %v, want unavailable", a.VoicePhase())
	}
	if a.VoiceStatusLine() == "" {
		t.Fatal("status line should explain the platform lacks an engine")
	}
}

// TestShutdownCancelsBackgroundWork 检查退出会取消预测与引擎下载这两个
// 不跟随会话关闭的后台任务；它们各自只留一个取消句柄，退出后必须被调用。
func TestShutdownCancelsBackgroundWork(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	suggested, downloaded := false, false
	a.suggestionCancel = func() { suggested = true }
	a.sherpaCancel = func() { downloaded = true }

	a.Shutdown()

	if !suggested {
		t.Error("suggestion request not cancelled on shutdown")
	}
	if !downloaded {
		t.Error("sherpa download not cancelled on shutdown")
	}
}
