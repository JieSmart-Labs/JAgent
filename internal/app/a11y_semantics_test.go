package app_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"jagent/internal/app"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// TestChatFoldHeadsAccessible 验证对话里的折叠头与子代理行进得了无障碍树：
// 工作过程段头、思考段头是按钮且名字非空、带展开状态，子代理行说明「在右栏
// 查看」。这三处原来只是 clickable 的 Row，读屏既读不出也按不动。
func TestChatFoldHeadsAccessible(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "重做一下", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partThinking, Round: 0, Text: "先把范围拆清楚。\n再并行交给子代理。"},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c1", Name: "bash", Arguments: `{"command":"go test ./...","description":"跑测试"}`,
			Result: "(exit 0)", Status: toolDone, StreamIndex: 0,
		}},
		{Kind: partText, Round: 0, Text: "拆完了。"},
		{Kind: partTool, Round: 1, Tool: &ToolCall{
			ID: "c2", Name: "task", Arguments: `{"description":"核对渲染","prompt":"x","agent":"explore"}`,
			Result: "已启动", Status: toolDone, StreamIndex: 1, ChildID: "child-a",
		}},
	}
	m.Aggregate()
	a.Subagents["child-a"] = &Subagent{ConvID: "child-a", Parent: a.Chat.ID, Name: "explore", Task: "核对渲染", Status: app.SubagentRunning}
	tt.Frame()

	// 工作过程段头：按钮名以「展开工作过程」开头，摘要跟在后面。
	head, ok := accessWithPrefix(tt, ui.RoleButton, "展开工作过程")
	if !ok {
		t.Fatalf("work segment head not in tree: %+v", tt.AccessAll())
	}
	if head.Expanded {
		t.Fatalf("collapsed work segment reports expanded: %+v", head)
	}

	// 展开后同一颗按钮改说「收起工作过程」，Expanded 为真。子代理在第二段，
	// 收起状态下工具行本来就不构建，所以两段一起展开再看子代理行。
	m.SetWorkOpen(0, true)
	m.SetWorkOpen(3, true)
	tt.Frame()
	open, ok := accessWithPrefix(tt, ui.RoleButton, "收起工作过程")
	if !ok {
		t.Fatalf("opened work segment head not in tree: %+v", tt.AccessAll())
	}
	if !open.Expanded {
		t.Fatalf("open work segment reports collapsed: %+v", open)
	}

	// 思考段头在展开的段里出现，名字是「展开/收起思考过程」。
	if _, ok := accessWithPrefix(tt, ui.RoleButton, "展开思考过程"); !ok {
		t.Fatalf("thinking head not in tree: %+v", tt.AccessAll())
	}

	// 子代理行：按钮，名字带「在右栏查看」。
	line, ok := accessWithPrefix(tt, ui.RoleButton, "explore：核对渲染")
	if !ok {
		t.Fatalf("subagent line not in tree: %+v", tt.AccessAll())
	}
	if !strings.Contains(line.Name, "在右栏查看") {
		t.Fatalf("subagent line name %q does not say where it opens", line.Name)
	}

	// 每个按钮类节点都必须有名字，否则读屏只会念「按钮」。
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == "" {
			t.Fatalf("button at %v has no name", info.Bounds)
		}
	}
}

// TestToolCardHeadAccessible 验证工具卡头只补名字不抢角色：头行里套着
// 「打开 xxx」按钮，给头行 Button 会把内层按钮从树里摘掉，所以头行保持
// 有名字的分组，内层的打开按钮仍在树里。
func TestToolCardHeadAccessible(t *testing.T) {
	a, tt := newTester(t)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c1", Name: "write_file", Arguments: `{"path":"main.go","content":"x"}`,
			DiffOld: "a", DiffNew: "b", Result: "ok", Status: toolDone, StreamIndex: 0,
		}},
		{Kind: partText, Round: 0, Text: "改好了。"},
	}
	m.Aggregate()
	m.SetWorkOpen(0, true)
	tt.Frame()

	head, ok := accessWithPrefix(tt, ui.RoleGroup, "展开工具详情，写入 main.go")
	if !ok {
		t.Fatalf("tool head not in tree as a named group: %+v", tt.AccessAll())
	}
	if head.Expanded {
		t.Fatalf("collapsed tool card reports expanded: %+v", head)
	}
	// 头行里的打开按钮仍在树里，可被读屏找到并按。
	if _, ok := tt.AccessByRole(ui.RoleButton, "打开 main.go"); !ok {
		t.Fatalf("open button vanished from the tree: %+v", tt.AccessAll())
	}
}

// TestCompletionListOptions 验证补全列表是 listbox，行是 option，选中行带
// Checked；方向键移动后焦点（ActiveDescendant）跟到新的一行。
func TestCompletionListOptions(t *testing.T) {
	a, tt := newTester(t)
	a.FocusComposer = true
	tt.Frame()
	tt.Type("$")
	tt.Frame()

	if _, ok := tt.AccessByRole(ui.RoleListBox, ""); !ok {
		t.Fatalf("completion list is not a list box: %+v", tt.AccessAll())
	}
	var options []ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleOption {
			options = append(options, info)
		}
	}
	if len(options) < 2 {
		t.Fatalf("completion list has %d options: %+v", len(options), tt.AccessAll())
	}
	// RoleOption 的 Checked 到读屏那一侧是「选中」（aria-selected），
	// 所以这里看 Selected。
	checked := 0
	for _, o := range options {
		if o.Name == "" {
			t.Fatalf("option at %v has no name", o.Bounds)
		}
		if o.Selected {
			checked++
		}
	}
	if checked != 1 {
		t.Fatalf("%d options selected, want exactly the highlighted one: %+v", checked, options)
	}

	// 方向键下移一行，Checked 换到第二项，且它拿到焦点。
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	options = nil
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleOption {
			options = append(options, info)
		}
	}
	if len(options) < 2 || options[0].Selected || !options[1].Selected {
		t.Fatalf("arrow key did not move the choice: %+v", options)
	}
	if !options[1].Focused {
		t.Fatalf("highlighted option has no focus: %+v", options[1])
	}
}

// TestSuggestionRowAccessible 验证下一条消息预测行是按钮，名字说明点它会
// 采纳，并按 → 声明快捷键。
func TestSuggestionRowAccessible(t *testing.T) {
	a, tt := newTester(t)
	a.SuggestNext = true
	a.Predict = func(_ context.Context, _ StreamRequest) (string, error) {
		return "继续把这个功能做完", nil
	}
	a.Stream = fakeStream(nil, streamText, "好的")
	useTestProvider(a)
	a.Doc.SetText(richtext.NewText("帮我看下这个功能"))
	if !a.Send() {
		t.Fatal("send refused")
	}
	tt.Frame()
	info, ok := accessWithPrefix(tt, ui.RoleButton, "采纳下一条消息预测")
	if !ok {
		t.Fatalf("suggestion row not in tree: %+v", tt.AccessAll())
	}
	if !strings.Contains(info.Name, "继续把这个功能做完") {
		t.Fatalf("suggestion row name %q lacks the prediction", info.Name)
	}
	if info.KeyShortcuts == "" {
		t.Fatalf("suggestion row declares no key shortcut: %+v", info)
	}
}

// TestSettingsRowsAccessible 验证设置里的引擎选项、模型行与技能行都进了
// 无障碍树并带名字；引擎选项是单选按钮并报告哪个选中。
func TestSettingsRowsAccessible(t *testing.T) {
	a, tt := newTester(t)
	a.Providers = []ProviderConfig{{
		Name: "OpenAI", ID: "openai", Protocol: protocolOpenAIChat,
		BaseURL: "https://api.openai.com/v1", APIKey: "sk-test",
		Models: []ModelConfig{{Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000}},
	}}
	a.Skills = []Skill{{Name: "mygo", Description: "MyGo 框架开发。", Path: filepath.Join(a.WorkspaceRoot, "skills", "mygo", "SKILL.md")}}
	a.VoiceEngine = app.EngineSherpa

	a.OpenSettingsTab(app.SettingsVoice)
	tt.Frame()
	radios := 0
	checked := ""
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleRadio {
			continue
		}
		radios++
		if info.Name == "" {
			t.Fatalf("radio at %v has no name", info.Bounds)
		}
		if info.Checked {
			checked = info.Name
		}
	}
	if radios != 2 {
		t.Fatalf("%d engine radios, want 2: %+v", radios, tt.AccessAll())
	}
	if !strings.Contains(checked, "sherpa-onnx") {
		t.Fatalf("selected engine radio %q is not the one chosen", checked)
	}

	a.OpenSettingsTab(app.SettingsModels)
	tt.Frame()
	if _, ok := accessWithPrefix(tt, ui.RoleGroup, "模型 GPT-5.2"); !ok {
		t.Fatalf("model row not in tree: %+v", tt.AccessAll())
	}
	// 模型行里的测试按钮仍在树里，没被外层名字摘掉。
	if _, ok := tt.AccessByRole(ui.RoleButton, "测试"); !ok {
		t.Fatalf("model test button vanished: %+v", tt.AccessAll())
	}

	a.OpenSettingsTab(app.SettingsSkills)
	tt.Frame()
	if _, ok := accessWithPrefix(tt, ui.RoleButton, "插入技能 mygo"); !ok {
		t.Fatalf("skill row not in tree: %+v", tt.AccessAll())
	}
}

// accessWithPrefix 返回名字以 prefix 开头、角色为 r 的第一个无障碍节点。
func accessWithPrefix(tt *ui.Tester, r ui.Role, prefix string) (ui.AccessInfo, bool) {
	for _, info := range tt.AccessAll() {
		if info.Role == r && strings.HasPrefix(info.Name, prefix) {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}
