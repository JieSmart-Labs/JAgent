package app_test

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
func contextLabel(a *App) string {
	return fmt.Sprintf("Context %d%%", a.ContextPercent())
}

// repoRoot 从测试运行目录向上找到模块根，供需要仓库内 fixture 的测试使用。
// 测试二进制的工作目录是包目录，直接写 README.md 会指向 internal/app。
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("repo root not found from %s", dir)
		}
		dir = parent
	}
}

// newTester 构建一个隔离的测试应用：home 与工作区都指向临时目录，文件
// 索引固定，避免测试随仓库内容变化。仓库里的技能复制进工作区，技能发现
// 只读临时目录，不依赖测试运行目录或真实 home。
//
// HOME 必须在 NewApp 之前设好：NewApp 在构造期就要扫描 home 下的插件、
// 技能、子代理与 AGENTS.md，晚设会先读到真实 home。
func newTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := NewApp()
	// 预测会走真实提供商；测试默认关掉，需要它的用例自己打开并替换
	// Predict，避免普通视图测试发起网络请求。
	a.SuggestNext = false
	// NewApp 读的就是临时 home；这里显式覆盖一次，防止将来构造期行为
	// 变化时测试悄悄失去隔离。
	a.HomeDir = home
	a.WorkspaceRoot = t.TempDir()
	a.LaunchRoot = a.WorkspaceRoot
	if src := filepath.Join(repoRoot(t), ".agents", "skills"); dirExists(src) {
		if err := os.CopyFS(filepath.Join(a.WorkspaceRoot, ".agents", "skills"), os.DirFS(src)); err != nil {
			t.Fatal(err)
		}
	}
	a.Skills = nil
	a.LoadSkills()
	writeTestFile(t, a.WorkspaceRoot, "go.mod", "module demo\n")
	writeTestFile(t, a.WorkspaceRoot, "main.go", "package main\n")
	a.Files = LoadWorkspaceFiles(a.WorkspaceRoot)
	return a, ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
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
	a.Chat.Add(chatUser, "你好", chatDone)
	m := a.Chat.Add(chatAssistant, "正在回复", chatStreaming)
	a.Busy = true
	a.StreamMsg = m
	canceled := false
	a.StreamCancel = func() { canceled = true }
	tt.Frame()

	click(t, tt, "停止")
	if !a.Stopping || !canceled {
		t.Fatalf("after stop stopping=%v canceled=%v", a.Stopping, canceled)
	}
	if !tt.HasText("停止中") {
		t.Fatalf("texts %q", tt.Texts())
	}

	a.EndStream(a.ChatEpoch, m, context.Canceled)
	tt.Frame()
	if a.Busy || a.Stopping {
		t.Fatalf("after stop settles busy=%v stopping=%v", a.Busy, a.Stopping)
	}
	if m.Status != chatStopped {
		t.Fatalf("status %q", m.Status)
	}
}

func TestSendEnds(t *testing.T) {
	a, tt := newTester(t)
	useTestProvider(a)
	a.Stream = fakeStream(nil, streamText, "好的")
	tt.Type("你好")
	click(t, tt, "发送")
	if a.Busy || a.Stopping {
		t.Fatalf("after reply busy=%v stopping=%v", a.Busy, a.Stopping)
	}
	if len(a.Chat.Messages) != 2 || a.Chat.Messages[1].Status != chatDone {
		t.Fatalf("messages %+v", a.Chat.Messages)
	}
	if got := a.Chat.Messages[1].Text; got != "好的" {
		t.Fatalf("reply %q", got)
	}
}

func TestPlanMode(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("/plan")
	tt.Key(0, ui.KeyEnter)
	if !a.PlanMode {
		t.Fatal("plan mode did not turn on")
	}
	if got := a.Doc.Text().PlainText(); got != "" {
		t.Fatalf("draft %q", got)
	}
	if !tt.HasText("Plan Mode") {
		t.Fatalf("texts %q", tt.Texts())
	}
	tt.Type("排个计划")
	click(t, tt, "发送")
	if a.PlanMode {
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
	if got := a.Doc.Text().PlainText(); got != "bold" {
		t.Fatalf("plain %q", got)
	}
	if got := a.Doc.Text().Markdown(); !strings.Contains(got, "**bold**") {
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
	if a.Permission != 1 {
		t.Fatalf("permission %d", a.Permission)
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
	if a.Model != 1 {
		t.Fatalf("model %d", a.Model)
	}
	r, ok := tt.Find("推理强度滑块")
	if !ok {
		t.Fatalf("no slider: texts %q", tt.Texts())
	}
	y := r.Y + r.H/2
	tt.Press(r.X+r.W*0.1, y)
	tt.Move(r.X+r.W*0.9, y)
	tt.Release(r.X+r.W*0.9, y)
	if a.Level != 3 {
		t.Fatalf("level %d", a.Level)
	}
	if got := a.LevelName(); got != "极高" {
		t.Fatalf("level name %q", got)
	}
	if !a.ModelOpen {
		t.Fatal("model menu closed while dragging")
	}
}

func TestLevelStops(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "选择模型")
	click(t, tt, "GPT-5.2")
	click(t, tt, "推理强度：高")
	if a.Level != 2 {
		t.Fatalf("level %d", a.Level)
	}
	if got := a.LevelName(); got != "高" {
		t.Fatalf("level name %q", got)
	}
	if !a.ModelOpen {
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
	if a.LevelValue == math.Trunc(a.LevelValue) {
		t.Fatalf("thumb snapped to %v while dragging", a.LevelValue)
	}
	if a.Level != 2 {
		t.Fatalf("level %d while dragging", a.Level)
	}
	tt.Release(r.X+r.W*0.62, y)
	if a.LevelValue != 2 {
		t.Fatalf("value %v, want snap to 2", a.LevelValue)
	}
	if a.Level != 2 {
		t.Fatalf("level %d", a.Level)
	}
	a.LevelValue = 1.4
	tt.Frame()
	if a.LevelValue != 1 {
		t.Fatalf("value %v, want snap to 1", a.LevelValue)
	}
	if a.Level != 1 {
		t.Fatalf("level %d", a.Level)
	}
}

func TestCloudSpeed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.Model = 1 // four levels
	a.EffortValue = 0
	slow := a.CloudSpeed()
	a.EffortValue = 3
	fast := a.CloudSpeed()
	if fast <= slow {
		t.Fatalf("speed %v at max is not faster than %v at min", fast, slow)
	}
}

func TestCloudAnimation(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "选择模型")
	before := a.CloudPhase
	tt.Advance(200 * time.Millisecond)
	if a.CloudPhase <= before {
		t.Fatalf("clouds did not move: before %v after %v", before, a.CloudPhase)
	}
	tt.Key(0, ui.KeyEscape)
	frozen := a.CloudPhase
	tt.Advance(200 * time.Millisecond)
	if a.CloudPhase != frozen {
		t.Fatalf("clouds moved with the menu closed: %v -> %v", frozen, a.CloudPhase)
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
	if got := a.Doc.Text().PlainText(); got != "@main.go " {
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
	if got := a.Doc.Text().PlainText(); got != "$mygo " {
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
	if got := a.Doc.Text().PlainText(); got != "/clear " {
		t.Fatalf("draft %q", got)
	}
}

func TestEscapeClosesCompletion(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("@")
	tt.Key(0, ui.KeyEscape)
	if a.Completion.Open {
		t.Fatal("Completion stayed open")
	}
	tt.Type("x")
	if a.Completion.Open {
		t.Fatal("Completion reopened after escape")
	}
}

func TestPlusMenuFile(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "添加")
	if !tt.HasText("插入技能") || !tt.HasText("MCP 服务器") || !tt.HasText("引用文件") {
		t.Fatalf("texts %q", tt.Texts())
	}
	click(t, tt, "引用文件")
	if got := a.Doc.Text().PlainText(); got != "@" {
		t.Fatalf("draft %q", got)
	}
	if !tt.HasText("main.go") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestPlusMenuSkill(t *testing.T) {
	a, tt := newTester(t)
	a.Skills = []Skill{{Name: "mygo", Description: "MyGo 框架开发"}}
	click(t, tt, "添加")
	click(t, tt, "插入技能")
	if got := a.Doc.Text().PlainText(); got != "$" {
		t.Fatalf("draft %q", got)
	}
	if !tt.HasText("mygo") {
		t.Fatalf("texts %q", tt.Texts())
	}
	click(t, tt, "mygo")
	if got := a.Doc.Text().PlainText(); got != "$mygo " {
		t.Fatalf("draft %q", got)
	}
}

func TestAttachments(t *testing.T) {
	a, tt := newTester(t)
	a.AddAttachmentPaths([]string{filepath.Join(repoRoot(t), "README.md"), filepath.Join(repoRoot(t), "resources", "icon.png")})
	tt.Frame()
	if !tt.HasText("README.md") {
		t.Fatalf("texts %q", tt.Texts())
	}
	if !tt.HasText("文本") {
		t.Fatalf("texts %q", tt.Texts())
	}
	if len(a.Attachments) != 2 {
		t.Fatalf("attachments %d", len(a.Attachments))
	}
	click(t, tt, "移除附件：README.md")
	if len(a.Attachments) != 1 {
		t.Fatalf("attachments after remove %d", len(a.Attachments))
	}
	// Files alone can be sent.
	click(t, tt, "发送")
	if got := a.Doc.Text().PlainText(); got != "" {
		t.Fatalf("draft after send %q", got)
	}
	if len(a.Attachments) != 0 {
		t.Fatalf("attachments after send %d", len(a.Attachments))
	}
	if len(a.Chat.Messages) == 0 || a.Chat.Messages[0].Role != chatUser {
		t.Fatalf("messages %v", a.Chat.Messages)
	}
	// 图片作为视觉内容块随消息送出，文字只剩文本附件的文件名。
	user := a.Chat.Messages[0]
	if strings.Contains(user.Text, "icon.png") {
		t.Fatalf("image name should not be listed as text: %q", user.Text)
	}
	if len(user.Images) != 1 || user.Images[0].Media == "" || user.Images[0].Data == "" {
		t.Fatalf("images = %+v", user.Images)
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
	if got := a.Doc.Text().PlainText(); got != "/model Claude Opus 4.5 " {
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
	if got := a.Doc.Text().PlainText(); got != "/thinking 深度 " {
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
	if a.EffortValue >= 1.9 {
		t.Fatalf("thumb jumped to %v instead of gliding", a.EffortValue)
	}
	tt.Release(r.X+r.W*0.85, y)
	tt.Advance(700 * time.Millisecond)
	if a.EffortValue != 2 {
		t.Fatalf("effort %v after release, want 2", a.EffortValue)
	}
}
