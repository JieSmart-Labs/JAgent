package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// contextLabel 是上下文圆环的稳定标签；百分比目前是占位的 0。
func contextLabel(a *app) string {
	return fmt.Sprintf("Context %d%%", a.contextPercent())
}

// newTester 构建一个隔离的测试应用：home 与工作区都指向临时目录，文件
// 索引固定，避免测试随仓库内容变化。
func newTester(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := newApp()
	a.homeDir = t.TempDir()
	a.workspaceRoot = t.TempDir()
	a.launchRoot = a.workspaceRoot
	writeTestFile(t, a.workspaceRoot, "go.mod", "module demo\n")
	writeTestFile(t, a.workspaceRoot, "main.go", "package main\n")
	a.files = loadWorkspaceFiles(a.workspaceRoot)
	return a, ui.NewTester(a.view, windowWidth, windowHeight)
}

func writeTestFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func click(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	if err := tt.Click(s); err != nil {
		t.Fatalf("click %q: %v (texts %q)", s, err, tt.Texts())
	}
}

func TestSendStop(t *testing.T) {
	a, tt := newTester(t)
	a.chat.Add(chatUser, "你好", chatDone)
	m := a.chat.Add(chatAssistant, "正在回复", chatStreaming)
	a.busy = true
	a.streamMsg = m
	canceled := false
	a.streamCancel = func() { canceled = true }
	tt.Frame()

	click(t, tt, "停止")
	if !a.stopping || !canceled {
		t.Fatalf("after stop stopping=%v canceled=%v", a.stopping, canceled)
	}
	if !tt.HasText("停止中") {
		t.Fatalf("texts %q", tt.Texts())
	}

	a.endStream(a.chatEpoch, m, context.Canceled)
	tt.Frame()
	if a.busy || a.stopping {
		t.Fatalf("after stop settles busy=%v stopping=%v", a.busy, a.stopping)
	}
	if m.Status != chatStopped {
		t.Fatalf("status %q", m.Status)
	}
}

func TestSendEnds(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.stream = fakeStream(nil, streamText, "好的")
	tt.Type("你好")
	click(t, tt, "发送")
	if a.busy || a.stopping {
		t.Fatalf("after reply busy=%v stopping=%v", a.busy, a.stopping)
	}
	if len(a.chat.Messages) != 2 || a.chat.Messages[1].Status != chatDone {
		t.Fatalf("messages %+v", a.chat.Messages)
	}
	if got := a.chat.Messages[1].Text; got != "好的" {
		t.Fatalf("reply %q", got)
	}
}

func TestPlanMode(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("/plan")
	tt.Key(0, ui.KeyEnter)
	if !a.planMode {
		t.Fatal("plan mode did not turn on")
	}
	if got := a.doc.Text().PlainText(); got != "" {
		t.Fatalf("draft %q", got)
	}
	if !tt.HasText("Plan Mode") {
		t.Fatalf("texts %q", tt.Texts())
	}
	tt.Type("排个计划")
	click(t, tt, "发送")
	if a.planMode {
		t.Fatal("plan mode survived the send")
	}
}

func TestContextCard(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, contextLabel(a))
	if !tt.HasText("预计下一次请求") {
		t.Fatalf("texts %q", tt.Texts())
	}
	if !tt.HasText("0") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestMarkdownFormatting(t *testing.T) {
	a, tt := newTester(t)
	for _, r := range "**bold**" {
		tt.Type(string(r))
	}
	if got := a.doc.Text().PlainText(); got != "bold" {
		t.Fatalf("plain %q", got)
	}
	if got := a.doc.Text().Markdown(); !strings.Contains(got, "**bold**") {
		t.Fatalf("markdown %q", got)
	}
}

func TestPermissionMenu(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "权限设置")
	if !tt.HasText("替我审批") {
		t.Fatalf("texts %q", tt.Texts())
	}
	click(t, tt, "替我审批")
	if a.permission != 1 {
		t.Fatalf("permission %d", a.permission)
	}
	if !tt.HasText("替我审批") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestModelMenu(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "选择模型")
	if !tt.HasText("GPT-5.2") {
		t.Fatalf("texts %q", tt.Texts())
	}
	click(t, tt, "GPT-5.2")
	if a.model != 1 {
		t.Fatalf("model %d", a.model)
	}
	r, ok := tt.Find("推理强度滑块")
	if !ok {
		t.Fatalf("no slider: texts %q", tt.Texts())
	}
	y := r.Y + r.H/2
	tt.Press(r.X+r.W*0.1, y)
	tt.Move(r.X+r.W*0.9, y)
	tt.Release(r.X+r.W*0.9, y)
	if a.level != 3 {
		t.Fatalf("level %d", a.level)
	}
	if got := a.levelName(); got != "极高" {
		t.Fatalf("level name %q", got)
	}
	if !a.modelOpen {
		t.Fatal("model menu closed while dragging")
	}
}

func TestLevelStops(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "选择模型")
	click(t, tt, "GPT-5.2")
	click(t, tt, "推理强度：高")
	if a.level != 2 {
		t.Fatalf("level %d", a.level)
	}
	if got := a.levelName(); got != "高" {
		t.Fatalf("level name %q", got)
	}
	if !a.modelOpen {
		t.Fatal("model menu closed after a stop")
	}
}

func TestSliderSnapsOnRelease(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "选择模型")
	click(t, tt, "GPT-5.2")
	r, ok := tt.Find("推理强度滑块")
	if !ok {
		t.Fatalf("no slider: texts %q", tt.Texts())
	}
	y := r.Y + r.H/2
	tt.Press(r.X+r.W*0.1, y)
	tt.Move(r.X+r.W*0.62, y)
	if a.levelValue == math.Trunc(a.levelValue) {
		t.Fatalf("thumb snapped to %v while dragging", a.levelValue)
	}
	if a.level != 2 {
		t.Fatalf("level %d while dragging", a.level)
	}
	tt.Release(r.X+r.W*0.62, y)
	if a.levelValue != 2 {
		t.Fatalf("value %v, want snap to 2", a.levelValue)
	}
	if a.level != 2 {
		t.Fatalf("level %d", a.level)
	}
	a.levelValue = 1.4
	tt.Frame()
	if a.levelValue != 1 {
		t.Fatalf("value %v, want snap to 1", a.levelValue)
	}
	if a.level != 1 {
		t.Fatalf("level %d", a.level)
	}
}

func TestCloudSpeed(t *testing.T) {
	a := newApp()
	a.model = 1 // four levels
	a.effortValue = 0
	slow := a.cloudSpeed()
	a.effortValue = 3
	fast := a.cloudSpeed()
	if fast <= slow {
		t.Fatalf("speed %v at max is not faster than %v at min", fast, slow)
	}
}

func TestCloudAnimation(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "选择模型")
	before := a.cloudPhase
	tt.Advance(200 * time.Millisecond)
	if a.cloudPhase <= before {
		t.Fatalf("clouds did not move: before %v after %v", before, a.cloudPhase)
	}
	tt.Key(0, ui.KeyEscape)
	frozen := a.cloudPhase
	tt.Advance(200 * time.Millisecond)
	if a.cloudPhase != frozen {
		t.Fatalf("clouds moved with the menu closed: %v -> %v", frozen, a.cloudPhase)
	}
}

func TestFileTrigger(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("@")
	if !tt.HasText("main.go") {
		t.Fatalf("texts %q", tt.Texts())
	}
	tt.Type("main")
	if !tt.HasText("main.go") {
		t.Fatalf("texts %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if got := a.doc.Text().PlainText(); got != "@main.go " {
		t.Fatalf("draft %q", got)
	}
}

func TestSkillTrigger(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("$")
	if !tt.HasText("mygo") {
		t.Fatalf("texts %q", tt.Texts())
	}
	tt.Type("myg")
	tt.Key(0, ui.KeyEnter)
	if got := a.doc.Text().PlainText(); got != "$mygo " {
		t.Fatalf("draft %q", got)
	}
}

func TestYenTrigger(t *testing.T) {
	_, tt := newTester(t)
	tt.Type("¥")
	if !tt.HasText("mygo") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestCommandTrigger(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("/")
	if !tt.HasText("/clear") {
		t.Fatalf("texts %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if got := a.doc.Text().PlainText(); got != "/clear " {
		t.Fatalf("draft %q", got)
	}
}

func TestEscapeClosesCompletion(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("@")
	tt.Key(0, ui.KeyEscape)
	if a.completion.open {
		t.Fatal("completion stayed open")
	}
	tt.Type("x")
	if a.completion.open {
		t.Fatal("completion reopened after escape")
	}
}

func TestPlusMenuFile(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "添加")
	if !tt.HasText("插入技能") || !tt.HasText("MCP 服务器") || !tt.HasText("引用文件") {
		t.Fatalf("texts %q", tt.Texts())
	}
	click(t, tt, "引用文件")
	if got := a.doc.Text().PlainText(); got != "@" {
		t.Fatalf("draft %q", got)
	}
	if !tt.HasText("main.go") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestPlusMenuSkill(t *testing.T) {
	a, tt := newTester(t)
	a.skills = []skill{{Name: "mygo", Description: "MyGo 框架开发"}}
	click(t, tt, "添加")
	click(t, tt, "插入技能")
	if got := a.doc.Text().PlainText(); got != "$" {
		t.Fatalf("draft %q", got)
	}
	if !tt.HasText("mygo") {
		t.Fatalf("texts %q", tt.Texts())
	}
	click(t, tt, "mygo")
	if got := a.doc.Text().PlainText(); got != "$mygo " {
		t.Fatalf("draft %q", got)
	}
}

func TestAttachments(t *testing.T) {
	a, tt := newTester(t)
	a.addAttachmentPaths([]string{"README.md", "resources/icon.png"})
	tt.Frame()
	if !tt.HasText("README.md") {
		t.Fatalf("texts %q", tt.Texts())
	}
	if !tt.HasText("文本") {
		t.Fatalf("texts %q", tt.Texts())
	}
	if len(a.attachments) != 2 {
		t.Fatalf("attachments %d", len(a.attachments))
	}
	click(t, tt, "移除附件：README.md")
	if len(a.attachments) != 1 {
		t.Fatalf("attachments after remove %d", len(a.attachments))
	}
	// Files alone can be sent.
	click(t, tt, "发送")
	if got := a.doc.Text().PlainText(); got != "" {
		t.Fatalf("draft after send %q", got)
	}
	if len(a.attachments) != 0 {
		t.Fatalf("attachments after send %d", len(a.attachments))
	}
	if len(a.chat.Messages) == 0 || a.chat.Messages[0].Role != chatUser {
		t.Fatalf("messages %v", a.chat.Messages)
	}
	if got := a.chat.Messages[0].Text; !strings.Contains(got, "icon.png") {
		t.Fatalf("attachment message %q", got)
	}
}

func TestModelArgCompletion(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("/model")
	if !tt.HasText("GPT-5.2") {
		t.Fatalf("texts %q", tt.Texts())
	}
	if !tt.HasText("当前模型") {
		t.Fatalf("texts %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if got := a.doc.Text().PlainText(); got != "/model Claude Opus 4.5 " {
		t.Fatalf("draft %q", got)
	}
}

func TestThinkingArgCompletion(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("/thinking")
	if !tt.HasText("简单") || !tt.HasText("深度") {
		t.Fatalf("texts %q", tt.Texts())
	}
	tt.Type(" 深")
	tt.Key(0, ui.KeyEnter)
	if got := a.doc.Text().PlainText(); got != "/thinking 深度 " {
		t.Fatalf("draft %q", got)
	}
}

func TestSliderCursor(t *testing.T) {
	_, tt := newTester(t)
	click(t, tt, "选择模型")
	r, ok := tt.Find("推理强度滑块")
	if !ok {
		t.Fatalf("no slider: texts %q", tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	if got := tt.Cursor(); got != ui.CursorPointer {
		t.Fatalf("cursor over slider = %v, want CursorPointer", got)
	}
}

func TestSliderClickGlides(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "选择模型")
	r, ok := tt.Find("推理强度滑块")
	if !ok {
		t.Fatalf("no slider: texts %q", tt.Texts())
	}
	y := r.Y + r.H/2
	// A press on the track glides toward the pointer instead of jumping.
	tt.Press(r.X+r.W*0.85, y)
	tt.Advance(50 * time.Millisecond)
	if a.effortValue >= 1.9 {
		t.Fatalf("thumb jumped to %v instead of gliding", a.effortValue)
	}
	tt.Release(r.X+r.W*0.85, y)
	tt.Advance(700 * time.Millisecond)
	if a.effortValue != 2 {
		t.Fatalf("effort %v after release, want 2", a.effortValue)
	}
}
