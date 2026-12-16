package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// TestSuggestionAfterReplyAndAccept 验证一次完成的回复会生成预测，输入框
// 为空时右方向键把预测填成可编辑草稿，而不是直接发送。
func TestSuggestionAfterReplyAndAccept(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.SuggestNext = true
	want := "继续优化这个功能"
	var gotReq StreamRequest
	a.Predict = func(ctx context.Context, req StreamRequest) (string, error) {
		gotReq = req
		return want, nil
	}
	a.Stream = fakeStream(nil, streamText, "好的")
	a.Doc.SetText(richtext.NewText("帮我看下这个功能"))
	if !a.Send() {
		t.Fatal("send refused")
	}
	a.FocusComposer = true
	tt.Frame()

	if got := gotReq.Model.ID; got != "test-model" {
		t.Fatalf("prediction model %q", got)
	}
	if got := gotReq.Model.Output; got != 1024 {
		t.Fatalf("prediction output budget %d", got)
	}
	if gotReq.Level != 0 || len(gotReq.Tools) != 0 {
		t.Fatalf("prediction request level=%d tools=%d", gotReq.Level, len(gotReq.Tools))
	}
	if !strings.Contains(gotReq.System, "预测") {
		t.Fatalf("prediction system %q", gotReq.System)
	}
	if len(gotReq.History) != 1 || gotReq.History[0].Role != chatUser ||
		!strings.Contains(gotReq.History[0].Text, "<dialogue>") ||
		!strings.Contains(gotReq.History[0].Text, "帮我看下这个功能") ||
		!strings.Contains(gotReq.History[0].Text, "好的") {
		t.Fatalf("prediction history %+v", gotReq.History)
	}
	if got := a.SuggestionText(); got != want {
		t.Fatalf("suggestion %q", got)
	}
	if !tt.HasText(want) || !tt.HasText("→") {
		t.Fatalf("suggestion row missing in %q", tt.Texts())
	}

	// 一开始输入，预测行就让位；清空后同一条预测还能回来。
	tt.Type("补充")
	tt.Frame()
	if a.SuggestionVisible() {
		t.Fatal("suggestion stayed visible with a draft")
	}
	a.Doc.SetText(richtext.NewText(""))
	tt.Frame()
	if got := a.SuggestionText(); got != want {
		t.Fatalf("suggestion after clearing draft %q", got)
	}

	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if got := a.Doc.Text().PlainText(); got != want {
		t.Fatalf("draft after right arrow %q", got)
	}
	n := len([]rune(want))
	if anchor, caret := a.Doc.Selection(); anchor != n || caret != n {
		t.Fatalf("caret %d/%d", anchor, caret)
	}
	if a.SuggestionText() != "" || a.Busy {
		t.Fatalf("suggestion after accept %q busy=%v", a.SuggestionText(), a.Busy)
	}
	if !a.CanSend() {
		t.Fatal("accepted draft is not sendable")
	}
}

// TestSuggestionSettings 验证偏好的默认值与显式关闭，并确认设置页提供
// 这一项。
func TestSuggestionSettings(t *testing.T) {
	path := t.TempDir() + "/settings.json"
	if !ReadSettings(path).SuggestNextEnabled() {
		t.Fatal("missing preference should default to enabled")
	}
	off := false
	WriteSettings(path, AppSettings{Theme: "dark", SuggestNext: &off})
	if ReadSettings(path).SuggestNextEnabled() {
		t.Fatal("saved off preference read as enabled")
	}

	a, tt := newTester(t)
	a.OpenSettingsTab(SettingsAppearance)
	tt.Frame()
	if !tt.HasText("下一条消息预测") {
		t.Fatalf("settings row missing in %q", tt.Texts())
	}
}

// TestSuggestionToggleOff 验证关闭开关会立即撤掉已有预测。
func TestSuggestionToggleOff(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.SuggestNext = true
	a.Predict = func(ctx context.Context, req StreamRequest) (string, error) {
		return "下一步", nil
	}
	a.Stream = fakeStream(nil, streamText, "好的")
	a.Doc.SetText(richtext.NewText("问题"))
	if !a.Send() {
		t.Fatal("send refused")
	}
	a.FocusComposer = true
	tt.Frame()
	if a.SuggestionText() == "" {
		t.Fatal("no suggestion")
	}
	a.SetSuggestNext(false)
	tt.Frame()
	if a.SuggestionText() != "" || a.SuggestionVisible() {
		t.Fatal("suggestion survived disabling")
	}
}
