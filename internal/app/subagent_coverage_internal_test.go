package app

// 这组测试直接调用 subagent.go 的未导出函数，覆盖子代理主循环、审批、
// 收尾与模型解析等分支。全部用假 Stream 驱动，不访问网络；工作区与 home
// 都是 t.TempDir()，数据库用内存库。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// zzSubagentApp 构造一个隔离的 App：HOME、工作区都是临时目录，内置子代理
// 定义已加载，提供商是一个本地假模型。
func zzSubagentApp(t *testing.T) *App {
	t.Helper()
	// NewApp 会读 HOME；先隔离它，避免碰真实 ~/.jagent。
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := NewApp()
	a.SuggestNext = false
	a.HomeDir = home
	a.WorkspaceRoot = t.TempDir()
	a.LaunchRoot = a.WorkspaceRoot
	a.Files = nil
	a.Skills = nil
	a.Agents = nil
	a.LoadAgentDefs()
	a.Providers = []ProviderConfig{{
		Name:     "ZZ",
		ID:       "zz",
		Protocol: ProtocolOpenAIChat,
		Models: []ModelConfig{{
			Name:    "ZZ Model",
			ID:      "zz-model",
			Context: 64000,
			Output:  4096,
			Efforts: []string{"低", "中", "高"},
		}},
	}}
	a.Model = 0
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		emit(StreamEvent{Kind: StreamText, Text: "默认回复"})
		return nil
	}
	return a
}

// zzStore 给 App 挂一个内存数据库，测试结束时关闭。
func zzStore(t *testing.T, a *App) *ChatStore {
	t.Helper()
	st, err := OpenChatStore(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	a.ChatStore = st
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// zzWriteFile 在工作区写一个测试文件。
func zzWriteFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// zzParentConv 新建一条父会话（可选写入 store），并把它设为当前会话。
func zzParentConv(t *testing.T, a *App, permission int) *Conversation {
	t.Helper()
	parent := NewConversation()
	parent.Title = "父会话"
	parent.Workspace = a.WorkspaceRoot
	parent.Permission = permission
	if a.ChatStore != nil {
		if err := a.ChatStore.CreateConversation(parent); err != nil {
			t.Fatal(err)
		}
	}
	a.Chat = parent
	return parent
}

// zzChildSubagent 通过 openAgentConversation 建一条子会话并登记运行状态。
func zzChildSubagent(t *testing.T, a *App, parent *Conversation, def Agent, task string) (*Conversation, *Subagent) {
	t.Helper()
	conv, err := a.openAgentConversation(parent, def, task)
	if err != nil {
		t.Fatal(err)
	}
	_, cancel := context.WithTimeout(context.Background(), time.Minute)
	sub := &Subagent{ConvID: conv.ID, Parent: conv.ParentID, Name: def.Name, Task: task, Status: SubagentStarting, cancel: cancel}
	sub.step("已启动，正在准备")
	a.Subagents[conv.ID] = sub
	return conv, sub
}

// zzStreamRound 是假流的一轮：先发事件再返回错误。
type zzStreamRound struct {
	events []StreamEvent
	err    error
}

// zzStreamScript 按轮次回放事件；超出脚本的调用一律回一段收尾文本，供
// 汇报触发的后续回合使用。
type zzStreamScript struct {
	rounds []zzStreamRound
	final  string
	calls  int
	reqs   []StreamRequest
}

func (s *zzStreamScript) stream(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
	s.calls++
	s.reqs = append(s.reqs, req)
	if s.calls <= len(s.rounds) {
		round := s.rounds[s.calls-1]
		for _, ev := range round.events {
			emit(ev)
		}
		return round.err
	}
	text := s.final
	if text == "" {
		text = "补充回复"
	}
	emit(StreamEvent{Kind: StreamText, Text: text})
	return nil
}

// zzRunSubagent 建子会话、取真实工具集并在当前 goroutine 里跑完整循环。
func zzRunSubagent(t *testing.T, a *App, parent *Conversation, def Agent, script *zzStreamScript, ctx context.Context, task string) (*Conversation, *Subagent) {
	t.Helper()
	conv, sub := zzChildSubagent(t, a, parent, def, task)
	if script != nil {
		a.Stream = script.stream
	}
	specs := a.subagentSpecs(def, a.PlanMode)
	system := a.subagentSystemPrompt(def, conv.Permission, a.PlanMode, specs)
	provider, model, ok := a.subagentModel(def)
	if !ok {
		t.Fatal("no provider for subagent")
	}
	a.runSubagent(ctx, conv, def, provider, model, system, specs, append([]Skill(nil), a.Skills...), task)
	return conv, sub
}

// zzToolEvents 生成一次工具调用的两个流事件。
func zzToolEvents(index int, name, args string) []StreamEvent {
	return []StreamEvent{
		{Kind: StreamToolStart, Index: index, ID: fmt.Sprintf("call-%d", index), Name: name},
		{Kind: StreamToolArguments, Index: index, Text: args},
	}
}

// zzBogusToolEvents 生成 count 个不在工具清单里的调用，用来撞调用次数上限。
func zzBogusToolEvents(count int) []StreamEvent {
	var events []StreamEvent
	for i := 0; i < count; i++ {
		events = append(events, zzToolEvents(i, "zz_bogus_tool", "{}")...)
	}
	return events
}

// zzReportIn 从父会话里找一条子代理汇报。
func zzReportIn(t *testing.T, conv *Conversation) *ChatMessage {
	t.Helper()
	for _, m := range conv.Messages {
		if m.Source == "agent" {
			return m
		}
	}
	t.Fatalf("父会话里没有汇报，messages=%d", len(conv.Messages))
	return nil
}

// TestZzCoverSubagentModelResolution 覆盖模型引用解析与逐级回退。
func TestZzCoverSubagentModelResolution(t *testing.T) {
	a := zzSubagentApp(t)
	a.Providers = []ProviderConfig{
		{Name: "P1", ID: "p1", Protocol: ProtocolOpenAIChat, Models: []ModelConfig{
			{Name: "M1", ID: "m1"},
			{Name: "M2", ID: "m2", Efforts: []string{"a"}},
		}},
		{Name: "P2", ID: "p2", Protocol: ProtocolOpenAIChat, Models: []ModelConfig{
			{Name: "M3", ID: "m3"},
		}},
	}
	a.Model = 0

	refs := []struct {
		ref      string
		provider string
		model    string
		ok       bool
	}{
		{"p2/m3", "p2", "m3", true},
		{"p1:m2", "p1", "m2", true},
		{"m3", "p2", "m3", true},
		{"  p1/m2  ", "p1", "m2", true},
		{"", "", "", false},
		{"   ", "", "", false},
		{"/m1", "", "", false},
		{"nope/m1", "", "", false},
		{"p1/nope", "", "", false},
	}
	for _, tc := range refs {
		provider, model, ok := a.modelByRef(tc.ref)
		if ok != tc.ok {
			t.Fatalf("modelByRef(%q) ok=%v want %v", tc.ref, ok, tc.ok)
		}
		if ok && (provider.ID != tc.provider || model.ID != tc.model) {
			t.Fatalf("modelByRef(%q) = %s/%s want %s/%s", tc.ref, provider.ID, model.ID, tc.provider, tc.model)
		}
	}

	if _, _, ok := a.modelByIDs("p1", "m3"); ok {
		t.Fatal("provider id mismatch should not resolve")
	}
	if _, _, ok := a.modelByIDs("", "m2"); !ok {
		t.Fatal("empty provider should match any")
	}
	if _, _, ok := a.modelByIDs("p1", ""); ok {
		t.Fatal("empty model id should not resolve")
	}

	// 定义里的模型优先。
	def := Agent{Name: "general", Model: "p1/m2"}
	provider, model, ok := a.subagentModel(def)
	if !ok || provider.ID != "p1" || model.ID != "m2" {
		t.Fatalf("definition model = %v/%v ok=%v", provider.ID, model.ID, ok)
	}

	// 定义失效时用设置里的子代理模型。
	a.SubagentProvider, a.SubagentModel = "p2", "m3"
	if provider, model, ok := a.subagentModel(Agent{Name: "general", Model: "gone/model"}); !ok || provider.ID != "p2" || model.ID != "m3" {
		t.Fatalf("subagent setting = %v/%v ok=%v", provider.ID, model.ID, ok)
	}

	// 设置里的模型不存在时跟随当前模型（m1）。
	a.SubagentProvider, a.SubagentModel = "", "gone"
	if provider, model, ok := a.subagentModel(Agent{Name: "general"}); !ok || provider.ID != "p1" || model.ID != "m1" {
		t.Fatalf("fallback selected = %v/%v ok=%v", provider.ID, model.ID, ok)
	}

	// 设置里的提供商不匹配也回退。
	a.SubagentProvider, a.SubagentModel = "p2", "m1"
	if provider, model, ok := a.subagentModel(Agent{Name: "general"}); !ok || model.ID != "m1" || provider.ID != "p1" {
		t.Fatalf("mismatched provider fallback = %v/%v", provider.ID, model.ID)
	}

	// 完全没有提供商时报告失败。
	a.Providers = nil
	if _, _, ok := a.subagentModel(Agent{Name: "general"}); ok {
		t.Fatal("no provider should fail")
	}
}

// TestZzCoverSubagentDefaultAgentFallback 覆盖 general 定义缺失时的兜底。
func TestZzCoverSubagentDefaultAgentFallback(t *testing.T) {
	a := zzSubagentApp(t)
	a.Agents = []Agent{{Name: AgentTypeGeneral, Type: AgentTypeGeneral, Description: "自定义"}}
	if def := a.defaultAgent(); def.Description != "自定义" || def.Name != AgentTypeGeneral {
		t.Fatalf("defaultAgent = %+v", def)
	}
	a.Agents = []Agent{{Name: AgentTypeExplore, Type: AgentTypeExplore}}
	def := a.defaultAgent()
	if def.Name != AgentTypeGeneral || def.Type != AgentTypeGeneral || def.Description != "" {
		t.Fatalf("synthetic general = %+v", def)
	}
}

// TestZzCoverSubagentSpecsCustomWhitelist 覆盖自定义工具白名单、未知名字与
// task 的过滤，以及计划模式强制只读。
func TestZzCoverSubagentSpecsCustomWhitelist(t *testing.T) {
	a := zzSubagentApp(t)
	def := Agent{Name: "custom", Type: AgentTypeGeneral, Tools: []string{"read_file", "no_such_tool", "task", "bash"}}
	specs := a.subagentSpecs(def, false)
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Name)
	}
	if len(names) != 2 || names[0] != "read_file" || names[1] != "bash" {
		t.Fatalf("custom specs = %v", names)
	}

	// 计划模式忽略白名单，只留只读五件（含 skill）。
	plan := a.subagentSpecs(def, true)
	if len(plan) != 5 {
		t.Fatalf("plan specs = %v", plan)
	}
	for _, spec := range plan {
		if spec.Name == "task" || spec.Mutating {
			t.Fatalf("plan leaked %q", spec.Name)
		}
	}

	// explore 即使没写 tools 也只有只读五件（含 skill）。
	explore := Agent{Name: "explore", Type: AgentTypeExplore}
	if got := a.subagentSpecs(explore, false); len(got) != 5 {
		t.Fatalf("explore specs = %v", got)
	}

	// general 默认拿到除 task、agent、todo_write、ask_user 外的全部内置工具。
	general := Agent{Name: "general", Type: AgentTypeGeneral}
	all := a.subagentSpecs(general, false)
	if len(all) != len(builtinToolSpecs())-4 {
		t.Fatalf("general specs = %d want %d", len(all), len(builtinToolSpecs())-1)
	}
	for _, spec := range all {
		if spec.Name == "task" {
			t.Fatal("general must not get task")
		}
	}
}

// TestZzCoverSubagentHistoryFilter 覆盖历史过滤与深拷贝。
func TestZzCoverSubagentHistoryFilter(t *testing.T) {
	conv := NewConversation()
	conv.Add(ChatUser, "保留", ChatDone)
	conv.Add(ChatLocal, "本地提示", ChatDone)
	conv.Add(ChatAssistant, "失败的回复", ChatFailed)
	conv.Add(ChatAssistant, "", ChatDone)
	ok := conv.Add(ChatAssistant, "保留的回复", ChatDone)

	history := subagentHistory(conv)
	if len(history) != 2 {
		t.Fatalf("history = %d", len(history))
	}
	if history[0].Text != "保留" || history[1].Text != "保留的回复" {
		t.Fatalf("history texts = %q %q", history[0].Text, history[1].Text)
	}
	// 深拷贝：改原消息不影响已构建的历史。
	conv.Messages[0].Text = "changed"
	ok.Text = "changed too"
	if history[0].Text != "保留" || history[1].Text != "保留的回复" {
		t.Fatal("history shares message storage")
	}
}

// TestZzCoverSubagentTextHelpers 覆盖截断、取消判定、档位夹取与工具文案。
func TestZzCoverSubagentTextHelpers(t *testing.T) {
	if got := truncateRunes("abc", 0); got != "" {
		t.Fatalf("limit 0 = %q", got)
	}
	if got := truncateRunes("abc", 3); got != "abc" {
		t.Fatalf("exact limit = %q", got)
	}
	if got := truncateRunes("中文测试", 2); got != "中文…" {
		t.Fatalf("rune truncate = %q", got)
	}
	if got := truncateRunes("中文测试", 1); got != "中…" {
		t.Fatalf("rune truncate 1 = %q", got)
	}
	if got := truncateRunes("", 5); got != "" {
		t.Fatalf("empty = %q", got)
	}

	if ctxCanceled(nil) {
		t.Fatal("nil error is not a cancel")
	}
	if !ctxCanceled(context.Canceled) || !ctxCanceled(context.DeadlineExceeded) {
		t.Fatal("sentinel errors should count as cancel")
	}
	if !ctxCanceled(fmt.Errorf("request failed: %w", context.Canceled)) {
		t.Fatal("wrapped cancel should count")
	}
	if !ctxCanceled(errors.New("peer said: context canceled")) {
		t.Fatal("cancel text should count")
	}
	if ctxCanceled(errors.New("boom")) {
		t.Fatal("unrelated error should not count")
	}

	model := ModelConfig{Efforts: []string{"a", "b"}}
	if got := clampLevel(5, model); got != 1 {
		t.Fatalf("clamp high = %d", got)
	}
	if got := clampLevel(1, model); got != 1 {
		t.Fatalf("clamp in range = %d", got)
	}
	if got := clampLevel(-3, model); got != 0 {
		t.Fatalf("clamp negative = %d", got)
	}
	if got := clampLevel(7, ModelConfig{}); got != 7 {
		t.Fatalf("clamp without efforts = %d", got)
	}

	labels := []struct {
		call *ToolCall
		want string
	}{
		{&ToolCall{Name: "read_file", Arguments: `{"path":"dir/main.go"}`}, "正在读取 main.go"},
		{&ToolCall{Name: "read_file", Arguments: "{}"}, "正在读取 文件"},
		{&ToolCall{Name: "write_file", Arguments: `{"path":"a.txt"}`}, "正在写入 a.txt"},
		{&ToolCall{Name: "edit_file", Arguments: `{"path":"b.txt"}`}, "正在修改 b.txt"},
		{&ToolCall{Name: "list_dir"}, "正在列出目录"},
		{&ToolCall{Name: "glob"}, "正在查找文件"},
		{&ToolCall{Name: "grep"}, "正在搜索代码"},
		{&ToolCall{Name: "bash"}, "正在运行命令"},
		{&ToolCall{Name: "fetch"}, "正在访问网页"},
		{&ToolCall{Name: "skill"}, "正在加载技能"},
		{&ToolCall{Name: "custom_tool"}, "正在使用 custom_tool"},
	}
	for _, tc := range labels {
		if got := callStepLabel(tc.call); got != tc.want {
			t.Fatalf("callStepLabel(%s) = %q want %q", tc.call.Name, got, tc.want)
		}
	}

	baseNames := []struct{ path, want string }{
		{"", "文件"},
		{"   ", "文件"},
		{"a/b/c.txt", "c.txt"},
		{`dir\sub\file.go`, "file.go"},
		{`C:\x\y.txt`, "y.txt"},
		{"/a/", "/a/"},
		{"plain", "plain"},
	}
	for _, tc := range baseNames {
		if got := baseNameOf(tc.path); got != tc.want {
			t.Fatalf("baseNameOf(%q) = %q want %q", tc.path, got, tc.want)
		}
	}

	specs := builtinToolSpecs()
	if spec, ok := specNamed(specs, "read_file"); !ok || spec.Name != "read_file" {
		t.Fatalf("specNamed read_file = %+v ok=%v", spec, ok)
	}
	if _, ok := specNamed(specs, "zz_missing"); ok {
		t.Fatal("unknown spec should not resolve")
	}
}

// TestZzCoverSubagentActiveAndStep 覆盖 Active 的各状态与步骤保留上限。
func TestZzCoverSubagentActiveAndStep(t *testing.T) {
	var nilSub *Subagent
	if nilSub.Active() {
		t.Fatal("nil subagent must not be active")
	}
	statuses := map[SubagentStatus]bool{
		SubagentStarting: true,
		SubagentRunning:  true,
		SubagentWaiting:  true,
		SubagentDone:     false,
		SubagentFailed:   false,
		SubagentStopped:  false,
	}
	for status, want := range statuses {
		sub := &Subagent{Status: status}
		if got := sub.Active(); got != want {
			t.Fatalf("status %q active = %v", status, got)
		}
	}

	sub := &Subagent{}
	sub.step("")
	if sub.Step != "" || len(sub.Steps) != 0 {
		t.Fatalf("empty step recorded: %+v", sub)
	}
	for i := 0; i < subagentStepKeep+3; i++ {
		sub.step(fmt.Sprintf("步骤 %d", i))
	}
	if len(sub.Steps) != subagentStepKeep {
		t.Fatalf("steps kept = %d want %d", len(sub.Steps), subagentStepKeep)
	}
	if sub.Step != fmt.Sprintf("步骤 %d", subagentStepKeep+2) {
		t.Fatalf("current step = %q", sub.Step)
	}
	if sub.Steps[len(sub.Steps)-1].At.IsZero() {
		t.Fatal("step time should be set")
	}

	a := zzSubagentApp(t)
	a.Subagents = map[string]*Subagent{
		"nil":      nil,
		"starting": {Status: SubagentStarting},
		"running":  {Status: SubagentRunning},
		"waiting":  {Status: SubagentWaiting},
		"done":     {Status: SubagentDone},
		"failed":   {Status: SubagentFailed},
	}
	if got := a.runningSubagentCount(); got != 3 {
		t.Fatalf("running count = %d want 3", got)
	}
}

// TestZzCoverApplySubagentEvent 逐类事件验证助手消息的分段更新。
func TestZzCoverApplySubagentEvent(t *testing.T) {
	m := &ChatMessage{}
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamText, Text: "a"})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamText, Text: "b"})
	applySubagentEvent(m, 1, StreamEvent{Kind: StreamText, Text: "c"})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamThinking, Text: "t"})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamSignature, Text: "sig"})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamThinking, Text: "+t"})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamRedacted, Text: "secret"})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamToolStart, Index: 0, ID: "id0", Name: "read_file"})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamToolStart, Index: 0, ID: "id1", Name: "list_dir"})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamToolStart, Index: 0})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{"path":"x"}`})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamToolArguments, Index: 1, Text: `{"path":"y"}`})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamUsage, Usage: UsageInfo{InputTokens: 10, OutputTokens: 5}})

	if m.Text != "abc" {
		t.Fatalf("text = %q", m.Text)
	}
	if m.Thinking != "t+t" {
		t.Fatalf("thinking = %q", m.Thinking)
	}
	if m.Usage.InputTokens != 10 || m.Usage.OutputTokens != 5 {
		t.Fatalf("usage = %+v", m.Usage)
	}

	if len(m.Parts) != 6 {
		t.Fatalf("parts = %d: %+v", len(m.Parts), m.Parts)
	}
	if m.Parts[0].Kind != PartText || m.Parts[0].Round != 0 || m.Parts[0].Text != "ab" {
		t.Fatalf("text part = %+v", m.Parts[0])
	}
	if m.Parts[1].Kind != PartText || m.Parts[1].Round != 1 || m.Parts[1].Text != "c" {
		t.Fatalf("round 1 text part = %+v", m.Parts[1])
	}
	if m.Parts[2].Kind != PartThinking || m.Parts[2].Signature != "sig" || m.Parts[2].Text != "t+t" {
		t.Fatalf("thinking part = %+v", m.Parts[2])
	}
	if m.Parts[3].Kind != PartThinking || !m.Parts[3].Redacted || m.Parts[3].Text != "secret" {
		t.Fatalf("redacted part = %+v", m.Parts[3])
	}
	call := m.ToolPart(0, 0)
	if call == nil || call.ID != "id1" || call.Name != "list_dir" || call.Arguments != `{"path":"x"}` {
		t.Fatalf("tool part = %+v", call)
	}
	other := m.ToolPart(0, 1)
	if other == nil || other.Arguments != `{"path":"y"}` {
		t.Fatalf("second tool part = %+v", other)
	}

	// 没有上下文时签名与参数事件也会自行建出分段。
	m2 := &ChatMessage{}
	applySubagentEvent(m2, 2, StreamEvent{Kind: StreamSignature, Text: "orphan"})
	if len(m2.Parts) != 0 {
		t.Fatalf("orphan signature created parts: %+v", m2.Parts)
	}
	applySubagentEvent(m2, 2, StreamEvent{Kind: StreamToolArguments, Index: 3, Text: `{"path":"z"}`})
	applySubagentEvent(m2, 2, StreamEvent{Kind: StreamToolStart, Index: 3, ID: "id3", Name: "glob"})
	call2 := m2.ToolPart(2, 3)
	if call2 == nil || call2.Name != "glob" || call2.ID != "id3" || call2.Arguments != `{"path":"z"}` {
		t.Fatalf("args-first tool part = %+v", call2)
	}
}

// TestZzCoverSubagentRunHappyPath 驱动完整循环：思考、签名、工具调用、用量、
// 结论、落库与汇报回灌。
func TestZzCoverSubagentRunHappyPath(t *testing.T) {
	a := zzSubagentApp(t)
	st := zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, ok := a.agentByName(AgentTypeGeneral)
	if !ok {
		t.Fatal("general agent missing")
	}
	zzWriteFile(t, a.WorkspaceRoot, "notes.txt", "hello zz")

	script := &zzStreamScript{
		rounds: []zzStreamRound{
			{events: []StreamEvent{
				{Kind: StreamThinking, Text: "先想一下"},
				{Kind: StreamSignature, Text: "sig-1"},
				{Kind: StreamRedacted, Text: "隐藏的思考"},
				{Kind: StreamText, Text: "先读文件。"},
				{Kind: StreamToolStart, Index: 0, ID: "call-0", Name: "read_file"},
				{Kind: StreamToolArguments, Index: 0, Text: `{"path":"notes.txt"}`},
				{Kind: StreamUsage, Usage: UsageInfo{InputTokens: 12, OutputTokens: 3}},
			}},
			{events: []StreamEvent{{Kind: StreamText, Text: "结论：hello zz。"}}},
		},
		final: "收到汇报。",
	}
	conv, sub := zzRunSubagent(t, a, parent, def, script, context.Background(), "读一下 notes.txt")

	if script.calls < 2 {
		t.Fatalf("stream calls = %d", script.calls)
	}
	first := script.reqs[0]
	if first.CacheKey != conv.ID {
		t.Fatalf("cache key = %q want %q", first.CacheKey, conv.ID)
	}
	if len(first.Tools) != len(a.subagentSpecs(def, false)) {
		t.Fatalf("tools = %d", len(first.Tools))
	}
	if first.Level != clampLevel(a.Level, a.Providers[0].Models[0]) {
		t.Fatalf("level = %d", first.Level)
	}
	if first.System == "" {
		t.Fatal("system prompt empty")
	}
	if len(first.History) != 1 || first.History[0].Role != ChatUser || first.History[0].Text != "读一下 notes.txt" {
		t.Fatalf("first history = %+v", first.History)
	}
	if len(script.reqs[1].History) != 2 {
		t.Fatalf("second history = %d", len(script.reqs[1].History))
	}

	if len(conv.Messages) != 2 {
		t.Fatalf("child messages = %d", len(conv.Messages))
	}
	if conv.Messages[0].ID == 0 || conv.Messages[0].Role != ChatUser || conv.Messages[0].Text != "读一下 notes.txt" {
		t.Fatalf("task message = %+v", conv.Messages[0])
	}
	assistant := conv.Messages[1]
	if assistant.ID == 0 || assistant.Status != ChatDone {
		t.Fatalf("assistant message = %+v", assistant)
	}
	if !strings.Contains(assistant.Text, "先读文件。") || !strings.Contains(assistant.Text, "结论：hello zz。") {
		t.Fatalf("assistant text = %q", assistant.Text)
	}
	if assistant.Thinking != "先想一下" {
		t.Fatalf("assistant thinking = %q", assistant.Thinking)
	}
	var signed bool
	for _, part := range assistant.Parts {
		if part.Kind == PartThinking && part.Signature == "sig-1" && part.Text == "先想一下" {
			signed = true
		}
	}
	if !signed {
		t.Fatalf("thinking signature missing: %+v", assistant.Parts)
	}
	call := assistant.ToolPart(0, 0)
	if call == nil || call.Status != ToolDone || call.IsError {
		t.Fatalf("tool call = %+v", call)
	}
	if !strings.Contains(call.Result, "hello zz") {
		t.Fatalf("tool result = %q", call.Result)
	}
	if call.Approval != "" {
		t.Fatalf("tool approval = %q", call.Approval)
	}

	if sub.Status != SubagentDone || sub.Step != "已完成" {
		t.Fatalf("sub status = %q step=%q", sub.Status, sub.Step)
	}
	wantSteps := []string{"已启动，正在准备", "开始分析任务", "正在思考", "正在读取 notes.txt", "已完成"}
	for _, want := range wantSteps {
		found := false
		for _, step := range sub.Steps {
			if step.Text == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("step %q missing: %+v", want, sub.Steps)
		}
	}

	stored, err := st.ConversationByID(conv.ID)
	if err != nil || stored == nil {
		t.Fatalf("load child: %v", err)
	}
	if stored.ParentID != parent.ID || stored.AgentName != def.Name || stored.AgentType != def.Type {
		t.Fatalf("stored child = %+v", stored)
	}
	if stored.AgentTask != toolTitleOf("读一下 notes.txt") {
		t.Fatalf("stored task = %q", stored.AgentTask)
	}
	if len(stored.Messages) != 2 {
		t.Fatalf("stored messages = %d", len(stored.Messages))
	}
	if stored.Messages[1].Status != ChatDone || !strings.Contains(stored.Messages[1].Text, "结论：hello zz。") {
		t.Fatalf("stored assistant = %+v", stored.Messages[1])
	}
	var persistedTool bool
	for _, part := range stored.Messages[1].Parts {
		if part.Tool != nil && strings.Contains(part.Tool.Result, "hello zz") {
			persistedTool = true
		}
	}
	if !persistedTool {
		t.Fatalf("tool result not persisted: %+v", stored.Messages[1].Parts)
	}

	report := zzReportIn(t, parent)
	if report.Role != ChatUser || report.AgentName != def.Name || report.AgentConvID != conv.ID {
		t.Fatalf("report = %+v", report)
	}
	if !strings.Contains(report.Text, "【子代理 general 汇报】读一下 notes.txt") {
		t.Fatalf("report header = %q", report.Text)
	}
	if !strings.Contains(report.Text, "结论：hello zz。") {
		t.Fatalf("report body = %q", report.Text)
	}

	// 汇报触发的后续回合在无窗口测试里同步跑完。
	if len(parent.Messages) != 2 {
		t.Fatalf("parent messages = %d", len(parent.Messages))
	}
	last := parent.Messages[len(parent.Messages)-1]
	if last.Status != ChatDone || last.Text != "收到汇报。" {
		t.Fatalf("followup assistant = %+v", last)
	}
	if a.Busy {
		t.Fatal("followup should settle busy")
	}
}

// TestZzCoverSubagentRunApproval 覆盖审批拒绝、同意与「总是允许」的跳过。
func TestZzCoverSubagentRunApproval(t *testing.T) {
	a := zzSubagentApp(t)
	zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, _ := a.agentByName(AgentTypeGeneral)
	conv, sub := zzChildSubagent(t, a, parent, def, "跑命令")

	asked := 0
	a.ToolApprover = func(call *ToolCall, spec ToolSpec) bool {
		asked++
		cur := a.Subagents[conv.ID]
		if cur == nil || cur.Pending == nil || cur.Status != SubagentWaiting {
			t.Errorf("approval without pending state: %+v", cur)
		}
		if cur != nil && cur.Pending != nil && cur.Pending.Risk != RiskExec.Label() {
			t.Errorf("pending risk = %q want %q", cur.Pending.Risk, RiskExec.Label())
		}
		switch asked {
		case 1:
			return false
		case 2:
			// 同意这次，并把命令首词记为始终允许，第三次不再询问。
			a.ToolAlways[ApprovalKey(call)] = true
			return true
		}
		t.Errorf("approval asked %d times", asked)
		return false
	}

	script := &zzStreamScript{rounds: []zzStreamRound{
		{events: zzToolEvents(0, "bash", `{"command":"echo zz-denied"}`)},
		{events: zzToolEvents(1, "bash", `{"command":"echo zz-ok"}`)},
		{events: zzToolEvents(2, "bash", `{"command":"echo zz-always"}`)},
		{events: []StreamEvent{{Kind: StreamText, Text: "命令跑完了。"}}},
	}}
	specs := a.subagentSpecs(def, false)
	system := a.subagentSystemPrompt(def, conv.Permission, false, specs)
	a.Stream = script.stream
	a.runSubagent(context.Background(), conv, def, a.Providers[0], a.Providers[0].Models[0], system, specs, nil, "跑命令")

	assistant := conv.Messages[1]
	denied := assistant.ToolPart(0, 0)
	if denied == nil || denied.Status != ToolError || !denied.IsError {
		t.Fatalf("denied call = %+v", denied)
	}
	if denied.Result != "用户拒绝了这个工具调用。" {
		t.Fatalf("denied result = %q", denied.Result)
	}
	allowed := assistant.ToolPart(1, 1)
	if allowed == nil || allowed.Status != ToolDone || allowed.IsError {
		t.Fatalf("allowed call = %+v", allowed)
	}
	if !strings.Contains(allowed.Result, "zz-ok") {
		t.Fatalf("allowed result = %q", allowed.Result)
	}
	always := assistant.ToolPart(2, 2)
	if always == nil || always.Status != ToolDone || always.IsError {
		t.Fatalf("always call = %+v", always)
	}
	if !strings.Contains(always.Result, "zz-always") {
		t.Fatalf("always result = %q", always.Result)
	}
	if asked != 2 {
		t.Fatalf("approvals asked = %d, always-allow should skip the third", asked)
	}
	if !strings.Contains(assistant.Text, "命令跑完了。") {
		t.Fatalf("assistant text = %q", assistant.Text)
	}
	if sub.Status != SubagentDone {
		t.Fatalf("sub status = %q", sub.Status)
	}
	if sub.Pending != nil {
		t.Fatalf("pending left = %+v", sub.Pending)
	}
	for _, want := range []string{"等待批准：bash", "正在运行命令"} {
		found := false
		for _, step := range sub.Steps {
			if step.Text == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("step %q missing: %+v", want, sub.Steps)
		}
	}
}

// TestZzCoverSubagentApprovalCancelStops 覆盖批准后运行中取消：执行结果被
// 记下，循环以 stopped 收尾且不打扰主线。
func TestZzCoverSubagentApprovalCancelStops(t *testing.T) {
	a := zzSubagentApp(t)
	zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, _ := a.agentByName(AgentTypeGeneral)
	conv, sub := zzChildSubagent(t, a, parent, def, "跑命令")

	ctx, cancel := context.WithCancel(context.Background())
	a.ToolApprover = func(call *ToolCall, spec ToolSpec) bool {
		cancel()
		return true
	}
	script := &zzStreamScript{rounds: []zzStreamRound{
		{events: zzToolEvents(0, "bash", `{"command":"echo zz-late"}`)},
		{events: []StreamEvent{{Kind: StreamText, Text: "不该到达"}}},
	}}
	specs := a.subagentSpecs(def, false)
	system := a.subagentSystemPrompt(def, conv.Permission, false, specs)
	a.Stream = script.stream
	a.runSubagent(ctx, conv, def, a.Providers[0], a.Providers[0].Models[0], system, specs, nil, "跑命令")

	if script.calls != 1 {
		t.Fatalf("stream calls = %d, cancellation should stop before round 2", script.calls)
	}
	if sub.Status != SubagentStopped || sub.Step != "已停止" {
		t.Fatalf("sub = %q step=%q", sub.Status, sub.Step)
	}
	assistant := conv.Messages[1]
	if assistant.Status != ChatStopped {
		t.Fatalf("assistant status = %q", assistant.Status)
	}
	call := assistant.ToolPart(0, 0)
	if call == nil || call.Status != ToolError {
		t.Fatalf("tool call = %+v", call)
	}
	if !strings.Contains(call.Result, "取消") {
		t.Fatalf("tool result = %q", call.Result)
	}
	if len(parent.Messages) != 0 {
		t.Fatalf("stopped subagent should not report: %d", len(parent.Messages))
	}
}

// TestZzCoverSubagentCanceledBeforeStart 覆盖循环开始前上下文已取消。
func TestZzCoverSubagentCanceledBeforeStart(t *testing.T) {
	a := zzSubagentApp(t)
	zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, _ := a.agentByName(AgentTypeGeneral)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	script := &zzStreamScript{}
	conv, sub := zzRunSubagent(t, a, parent, def, script, ctx, "任务")

	if script.calls != 0 {
		t.Fatalf("stream calls = %d", script.calls)
	}
	if sub.Status != SubagentStopped || sub.Step != "已停止" {
		t.Fatalf("sub = %q step=%q", sub.Status, sub.Step)
	}
	if len(conv.Messages) != 2 || conv.Messages[1].Status != ChatStopped {
		t.Fatalf("messages = %+v", conv.Messages)
	}
	if len(parent.Messages) != 0 {
		t.Fatalf("stopped subagent reported to parent: %d", len(parent.Messages))
	}
}

// TestZzCoverSubagentRunFailure 覆盖普通错误与超时的收尾差异。
func TestZzCoverSubagentRunFailure(t *testing.T) {
	a := zzSubagentApp(t)
	zzStore(t, a)
	def, _ := a.agentByName(AgentTypeGeneral)

	parent := zzParentConv(t, a, PermissionAsk)
	script := &zzStreamScript{rounds: []zzStreamRound{{err: errors.New("provider exploded")}}}
	conv, sub := zzRunSubagent(t, a, parent, def, script, context.Background(), "任务")
	if sub.Status != SubagentFailed || sub.Err != "provider exploded" {
		t.Fatalf("sub = %q err=%q", sub.Status, sub.Err)
	}
	if !strings.HasPrefix(sub.Step, "失败：") {
		t.Fatalf("step = %q", sub.Step)
	}
	assistant := conv.Messages[1]
	if assistant.Status != ChatFailed || assistant.Error != "provider exploded" {
		t.Fatalf("assistant = %+v", assistant)
	}
	report := zzReportIn(t, parent)
	if !strings.Contains(report.Text, "【子代理 general 失败】") {
		t.Fatalf("report header = %q", report.Text)
	}
	if !strings.Contains(report.Text, "子代理没有产出结论。") {
		t.Fatalf("report body = %q", report.Text)
	}

	parent2 := zzParentConv(t, a, PermissionAsk)
	script2 := &zzStreamScript{rounds: []zzStreamRound{{err: context.DeadlineExceeded}}}
	conv2, sub2 := zzRunSubagent(t, a, parent2, def, script2, context.Background(), "任务")
	if sub2.Status != SubagentStopped {
		t.Fatalf("deadline status = %q", sub2.Status)
	}
	if conv2.Messages[1].Status != ChatStopped {
		t.Fatalf("deadline assistant = %q", conv2.Messages[1].Status)
	}
	if len(parent2.Messages) != 0 {
		t.Fatalf("deadline should not report: %d", len(parent2.Messages))
	}
}

// TestZzCoverSubagentRunEmptyToolName 覆盖空白工具名被过滤后直接收尾。
func TestZzCoverSubagentRunEmptyToolName(t *testing.T) {
	a := zzSubagentApp(t)
	zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, _ := a.agentByName(AgentTypeGeneral)
	script := &zzStreamScript{rounds: []zzStreamRound{
		{events: []StreamEvent{
			{Kind: StreamToolStart, Index: 0, Name: "   "},
			{Kind: StreamToolArguments, Index: 0, Text: "{}"},
		}},
	}}
	conv, sub := zzRunSubagent(t, a, parent, def, script, context.Background(), "任务")
	if sub.Status != SubagentDone {
		t.Fatalf("status = %q", sub.Status)
	}
	assistant := conv.Messages[1]
	if assistant.Status != ChatDone {
		t.Fatalf("assistant status = %q", assistant.Status)
	}
	// 空白名字的工具片段仍被记录，但不会被派发；这一轮因此直接收尾。
	if len(assistant.Parts) != 1 || assistant.Parts[0].Kind != PartTool {
		t.Fatalf("assistant parts = %+v", assistant.Parts)
	}
	if assistant.Text != "" {
		t.Fatalf("assistant text = %q", assistant.Text)
	}
	report := zzReportIn(t, parent)
	if !strings.Contains(report.Text, "子代理没有产出结论。") {
		t.Fatalf("report = %q", report.Text)
	}
}

// TestZzCoverSubagentRunDefaultArguments 覆盖空参数被补成 "{}" 后正常执行。
func TestZzCoverSubagentRunDefaultArguments(t *testing.T) {
	a := zzSubagentApp(t)
	zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, _ := a.agentByName(AgentTypeGeneral)
	script := &zzStreamScript{rounds: []zzStreamRound{
		{events: []StreamEvent{{Kind: StreamToolStart, Index: 0, ID: "call-0", Name: "list_dir"}}},
		{events: []StreamEvent{{Kind: StreamText, Text: "目录列完了。"}}},
	}}
	conv, sub := zzRunSubagent(t, a, parent, def, script, context.Background(), "列目录")
	if sub.Status != SubagentDone {
		t.Fatalf("status = %q", sub.Status)
	}
	call := conv.Messages[1].ToolPart(0, 0)
	if call == nil || call.Status != ToolDone || call.IsError {
		t.Fatalf("list_dir call = %+v", call)
	}
	if call.Result == "" {
		t.Fatal("list_dir result empty")
	}
	if call.Result == "" {
		t.Fatal("list_dir result empty")
	}
}

// TestZzCoverSubagentRunBadToolCall 覆盖非法参数与未知工具两种工具错误。
func TestZzCoverSubagentRunBadToolCall(t *testing.T) {
	a := zzSubagentApp(t)
	zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, _ := a.agentByName(AgentTypeGeneral)
	script := &zzStreamScript{rounds: []zzStreamRound{
		{events: zzToolEvents(0, "read_file", `{not json`)},
		{events: zzToolEvents(1, "zz_bogus_tool", `{}`)},
		{events: []StreamEvent{{Kind: StreamText, Text: "参数问题已记录。"}}},
	}}
	conv, sub := zzRunSubagent(t, a, parent, def, script, context.Background(), "坏参数")
	if sub.Status != SubagentDone {
		t.Fatalf("status = %q", sub.Status)
	}
	assistant := conv.Messages[1]
	invalid := assistant.ToolPart(0, 0)
	if invalid == nil || invalid.Status != ToolError || !invalid.IsError {
		t.Fatalf("invalid json call = %+v", invalid)
	}
	if !strings.Contains(invalid.Result, "不是合法 JSON") {
		t.Fatalf("invalid json result = %q", invalid.Result)
	}
	unknown := assistant.ToolPart(1, 1)
	if unknown == nil || unknown.Status != ToolError || !unknown.IsError {
		t.Fatalf("unknown tool call = %+v", unknown)
	}
	if !strings.Contains(unknown.Result, "子代理没有这个工具") {
		t.Fatalf("unknown tool result = %q", unknown.Result)
	}
	if !strings.Contains(assistant.Text, "参数问题已记录。") {
		t.Fatalf("assistant text = %q", assistant.Text)
	}
}

// TestZzCoverSubagentRunInbox 覆盖主代理干预在轮次边界写入子会话。
func TestZzCoverSubagentRunInbox(t *testing.T) {
	a := zzSubagentApp(t)
	zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, _ := a.agentByName(AgentTypeGeneral)
	conv, sub := zzChildSubagent(t, a, parent, def, "任务")
	sub.Inbox = []string{"补充：只看 internal/app", "   "}
	script := &zzStreamScript{rounds: []zzStreamRound{
		{events: []StreamEvent{{Kind: StreamText, Text: "结合补充说明完成。"}}},
	}}
	specs := a.subagentSpecs(def, false)
	system := a.subagentSystemPrompt(def, conv.Permission, false, specs)
	a.Stream = script.stream
	a.runSubagent(context.Background(), conv, def, a.Providers[0], a.Providers[0].Models[0], system, specs, nil, "任务")

	if sub.Inbox != nil {
		t.Fatalf("inbox not drained: %v", sub.Inbox)
	}
	if len(conv.Messages) != 3 {
		t.Fatalf("messages = %d: %+v", len(conv.Messages), conv.Messages)
	}
	intervention := conv.Messages[2]
	if intervention.Role != ChatUser || intervention.Source != "agent-intervention" {
		t.Fatalf("intervention = %+v", intervention)
	}
	if intervention.Text != "补充：只看 internal/app" {
		t.Fatalf("intervention text = %q", intervention.Text)
	}
	stepFound := false
	for _, step := range sub.Steps {
		if step.Text == "收到主代理的补充说明" {
			stepFound = true
		}
	}
	if !stepFound {
		t.Fatalf("steps = %+v", sub.Steps)
	}

	stored, err := a.ChatStore.ConversationByID(conv.ID)
	if err != nil || stored == nil {
		t.Fatalf("load child: %v", err)
	}
	if len(stored.Messages) != 3 || stored.Messages[2].Source != "agent-intervention" {
		t.Fatalf("stored messages = %+v", stored.Messages)
	}
}

// TestZzCoverSubagentRunToolCallLimit 覆盖工具调用次数上限。
func TestZzCoverSubagentRunToolCallLimit(t *testing.T) {
	a := zzSubagentApp(t)
	zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, _ := a.agentByName(AgentTypeGeneral)
	var rounds []zzStreamRound
	// 每轮两次调用，第 131 次时触顶（上限 130）。
	for i := 0; i < 66; i++ {
		rounds = append(rounds, zzStreamRound{events: zzBogusToolEvents(2)})
	}
	script := &zzStreamScript{rounds: rounds}
	conv, sub := zzRunSubagent(t, a, parent, def, script, context.Background(), "撞上限")
	if sub.Status != SubagentFailed {
		t.Fatalf("status = %q", sub.Status)
	}
	if !strings.Contains(sub.Err, "工具调用次数过多") {
		t.Fatalf("err = %q", sub.Err)
	}
	if conv.Messages[1].Status != ChatFailed {
		t.Fatalf("assistant status = %q", conv.Messages[1].Status)
	}
	// 所有轮次只有工具、没有正文，汇报使用兜底说明。
	if report := zzReportIn(t, parent); !strings.Contains(report.Text, "子代理没有产出结论。") {
		t.Fatalf("report = %q", report.Text)
	}
}

// TestZzCoverSubagentRunRoundLimit 覆盖轮数上限。
func TestZzCoverSubagentRunRoundLimit(t *testing.T) {
	a := zzSubagentApp(t)
	zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, _ := a.agentByName(AgentTypeGeneral)
	var rounds []zzStreamRound
	for i := 0; i < subagentToolRounds; i++ {
		rounds = append(rounds, zzStreamRound{events: zzBogusToolEvents(1)})
	}
	script := &zzStreamScript{rounds: rounds}
	_, sub := zzRunSubagent(t, a, parent, def, script, context.Background(), "撞轮数")
	if sub.Status != SubagentFailed {
		t.Fatalf("status = %q", sub.Status)
	}
	if sub.Err != "轮数过多，已停止。" {
		t.Fatalf("err = %q", sub.Err)
	}
}

// TestZzCoverFailSubagent 覆盖循环前的失败收尾与未知会话的静默处理。
func TestZzCoverFailSubagent(t *testing.T) {
	a := zzSubagentApp(t)
	sub := &Subagent{ConvID: "zz-fail", Status: SubagentRunning}
	a.Subagents["zz-fail"] = sub
	a.failSubagent("zz-fail", "写不进去")
	if sub.Status != SubagentFailed || sub.Err != "写不进去" {
		t.Fatalf("sub = %q err=%q", sub.Status, sub.Err)
	}
	if sub.Step != "写不进去" {
		t.Fatalf("step = %q", sub.Step)
	}
	// 未登记的会话只记日志，不 panic。
	a.failSubagent("zz-missing", "无")
}

// TestZzCoverSubagentStoreAppendFailure 覆盖写任务消息失败时的启动失败收尾。
func TestZzCoverSubagentStoreAppendFailure(t *testing.T) {
	a := zzSubagentApp(t)
	st := zzStore(t, a)
	parent := zzParentConv(t, a, PermissionAsk)
	def, _ := a.agentByName(AgentTypeGeneral)
	conv, sub := zzChildSubagent(t, a, parent, def, "任务")
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	a.Stream = func(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
		t.Error("stream should not run when the task cannot be stored")
		return nil
	}
	a.runSubagent(context.Background(), conv, def, a.Providers[0], a.Providers[0].Models[0], "", nil, nil, "任务")
	if sub.Status != SubagentFailed {
		t.Fatalf("status = %q", sub.Status)
	}
	if !strings.Contains(sub.Err, "写入子代理任务失败") {
		t.Fatalf("err = %q", sub.Err)
	}
	if len(conv.Messages) != 1 || conv.Messages[0].Text != "任务" {
		t.Fatalf("messages = %+v", conv.Messages)
	}
}

// TestZzCoverOpenAgentConversation 覆盖父会话字段继承、空父会话与无 store。
func TestZzCoverOpenAgentConversation(t *testing.T) {
	a := zzSubagentApp(t)
	st := zzStore(t, a)
	def, ok := a.agentByName(AgentTypeExplore)
	if !ok {
		t.Fatal("explore missing")
	}

	parent := NewConversation()
	parent.ID = "zz-parent-open"
	parent.Workspace = "/custom/workspace"
	parent.ProjectID = "zz-project"
	if err := st.CreateConversation(parent); err != nil {
		t.Fatal(err)
	}
	conv, err := a.openAgentConversation(parent, def, "  多   空格  任务 ")
	if err != nil {
		t.Fatal(err)
	}
	if conv.ParentID != parent.ID || conv.Workspace != "/custom/workspace" || conv.ProjectID != "zz-project" {
		t.Fatalf("child conv = %+v", conv)
	}
	if conv.AgentName != AgentTypeExplore || conv.AgentType != AgentTypeExplore {
		t.Fatalf("agent fields = %q/%q", conv.AgentName, conv.AgentType)
	}
	if conv.AgentTask != "多 空格 任务" || !strings.Contains(conv.Title, "explore ·") {
		t.Fatalf("title=%q task=%q", conv.Title, conv.AgentTask)
	}
	if conv.Permission != clampPermission(a.Permission) {
		t.Fatalf("permission = %d", conv.Permission)
	}
	if !a.ProjectsDirty {
		t.Fatal("ProjectsDirty should be set")
	}
	stored, err := st.ConversationByID(conv.ID)
	if err != nil || stored == nil || stored.ParentID != parent.ID {
		t.Fatalf("stored child = %+v err=%v", stored, err)
	}

	// 父会话工作区为空时沿用应用工作区。
	parent2 := NewConversation()
	parent2.ID = "zz-parent-empty"
	if err := st.CreateConversation(parent2); err != nil {
		t.Fatal(err)
	}
	conv2, err := a.openAgentConversation(parent2, def, "任务")
	if err != nil {
		t.Fatal(err)
	}
	if conv2.Workspace != a.WorkspaceRoot {
		t.Fatalf("workspace = %q", conv2.Workspace)
	}

	// 没有父会话：ParentID 为空。
	conv3, err := a.openAgentConversation(nil, def, "任务")
	if err != nil || conv3.ParentID != "" {
		t.Fatalf("no-parent child = %+v err=%v", conv3, err)
	}

	// 没有 store：只建内存会话。
	a.ChatStore = nil
	conv4, err := a.openAgentConversation(nil, def, "任务")
	if err != nil || conv4 == nil {
		t.Fatalf("nil store child = %+v err=%v", conv4, err)
	}
}

// TestZzCoverOpenAgentConversationStoreError 覆盖建会话失败时的错误返回。
func TestZzCoverOpenAgentConversationStoreError(t *testing.T) {
	a := zzSubagentApp(t)
	st := zzStore(t, a)
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	def, _ := a.agentByName(AgentTypeExplore)
	if _, err := a.openAgentConversation(nil, def, "任务"); err == nil {
		t.Fatal("closed store should fail CreateConversation")
	}
}

// TestZzCoverSubagentExecToolBranches 直接调用执行层，覆盖未知工具、非法参数、
// MCP 前缀与未实现工具。
func TestZzCoverSubagentExecToolBranches(t *testing.T) {
	a := zzSubagentApp(t)
	a.ChatStore = nil
	def, _ := a.agentByName(AgentTypeGeneral)
	specs := a.subagentSpecs(def, false)
	conv := NewConversation()
	conv.Permission = PermissionAsk
	zzWriteFile(t, a.WorkspaceRoot, "main.go", "package main\n")
	ctx := context.Background()

	// 正常工具。
	m := conv.Add(ChatAssistant, "", ChatStreaming)
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamToolStart, Index: 0, ID: "c0", Name: "read_file"})
	applySubagentEvent(m, 0, StreamEvent{Kind: StreamToolArguments, Index: 0, Text: `{"path":"main.go"}`})
	a.execSubagentTool(ctx, conv, m, 0, &ToolCall{Name: "read_file", Arguments: `{"path":"main.go"}`, StreamIndex: 0}, specs, nil)
	part := m.ToolPart(0, 0)
	if part == nil || part.Status != ToolDone || !strings.Contains(part.Result, "package main") {
		t.Fatalf("read_file part = %+v", part)
	}

	// 不在允许清单。
	m2 := conv.Add(ChatAssistant, "", ChatStreaming)
	applySubagentEvent(m2, 0, StreamEvent{Kind: StreamToolStart, Index: 0, Name: "zz_bogus"})
	a.execSubagentTool(ctx, conv, m2, 0, &ToolCall{Name: "zz_bogus", Arguments: "{}", StreamIndex: 0}, specs, nil)
	part2 := m2.ToolPart(0, 0)
	if part2 == nil || part2.Status != ToolError || !strings.Contains(part2.Result, "子代理没有这个工具") {
		t.Fatalf("unknown part = %+v", part2)
	}

	// 非法 JSON。
	m3 := conv.Add(ChatAssistant, "", ChatStreaming)
	applySubagentEvent(m3, 0, StreamEvent{Kind: StreamToolStart, Index: 0, Name: "read_file"})
	a.execSubagentTool(ctx, conv, m3, 0, &ToolCall{Name: "read_file", Arguments: "{bad", StreamIndex: 0}, specs, nil)
	part3 := m3.ToolPart(0, 0)
	if part3 == nil || part3.Status != ToolError || !strings.Contains(part3.Result, "不是合法 JSON") {
		t.Fatalf("invalid part = %+v", part3)
	}

	// MCP 前缀：管理器为空时明确失败。
	a.Mcp = nil
	conv.Permission = PermissionFull
	mcpSpecs := append(specs, ToolSpec{Name: "mcp__zz__ping"})
	m4 := conv.Add(ChatAssistant, "", ChatStreaming)
	applySubagentEvent(m4, 0, StreamEvent{Kind: StreamToolStart, Index: 0, Name: "mcp__zz__ping"})
	a.execSubagentTool(ctx, conv, m4, 0, &ToolCall{Name: "mcp__zz__ping", Arguments: "{}", StreamIndex: 0}, mcpSpecs, nil)
	part4 := m4.ToolPart(0, 0)
	if part4 == nil || part4.Status != ToolError || !strings.Contains(part4.Result, "MCP 客户端不可用") {
		t.Fatalf("mcp part = %+v", part4)
	}

	// 工具集为空时 runBuiltinTool 走未实现分支。
	res := a.executeToolIn(ctx, &ToolCall{Name: "skill", Arguments: "{}"}, nil, nil)
	if !res.IsError || !strings.Contains(res.Text, "还没有实现") {
		t.Fatalf("unimplemented result = %+v", res)
	}
}

// TestZzCoverSubagentCallStatusAndResult 覆盖工具卡状态与结果收尾，包括缺失
// 分段与空结果。
func TestZzCoverSubagentCallStatusAndResult(t *testing.T) {
	a := zzSubagentApp(t)
	a.ChatStore = nil
	conv := NewConversation()
	m := conv.Add(ChatAssistant, "", ChatStreaming)
	part := m.AppendPart(ChatPart{Kind: PartTool, Round: 0, Tool: &ToolCall{Name: "read_file", StreamIndex: 0, Status: ToolPending}})
	call := &ToolCall{Name: "read_file", StreamIndex: 0}

	a.setSubagentCallStatus(conv, m, 0, call, ToolRunning, "读取工作区")
	if part.Tool.Status != ToolRunning || part.Tool.Approval != "读取工作区" {
		t.Fatalf("status part = %+v", part.Tool)
	}

	a.setSubagentCallResult(conv, m, 0, call, ToolResult{})
	if part.Tool.Status != ToolDone || part.Tool.Result != "（完成）" || part.Tool.IsError {
		t.Fatalf("empty result part = %+v", part.Tool)
	}

	a.setSubagentCallResult(conv, m, 0, call, ToolResult{Text: "坏了", IsError: true, DiffOld: "old", DiffNew: "new"})
	if part.Tool.Status != ToolError || !part.Tool.IsError || part.Tool.Result != "坏了" {
		t.Fatalf("error result part = %+v", part.Tool)
	}
	if part.Tool.DiffOld != "old" || part.Tool.DiffNew != "new" {
		t.Fatalf("diffs = %q/%q", part.Tool.DiffOld, part.Tool.DiffNew)
	}

	// 找不到分段时静默落库（内存消息没有行号，直接跳过）。
	missing := &ToolCall{Name: "read_file", StreamIndex: 9}
	a.setSubagentCallStatus(conv, m, 0, missing, ToolRunning, "")
	a.setSubagentCallResult(conv, m, 0, missing, ToolResult{Text: "x"})
	if len(m.Parts) != 1 {
		t.Fatalf("missing part created one: %+v", m.Parts)
	}
}

// TestZzCoverDeliverReportNonLive 覆盖父会话不在前台时的落库、父会话缺失与
// 结论截断。
func TestZzCoverDeliverReportNonLive(t *testing.T) {
	a := zzSubagentApp(t)
	st := zzStore(t, a)
	parent := NewConversation()
	parent.ID = "zz-report-parent"
	parent.Title = "汇报目标"
	if err := st.CreateConversation(parent); err != nil {
		t.Fatal(err)
	}
	current := NewConversation()
	current.ID = "zz-report-current"
	a.Chat = current

	child := NewConversation()
	child.ID = "zz-report-child"
	child.ParentID = parent.ID
	child.AgentName = AgentTypeGeneral
	child.AgentTask = "核对循环"
	a.deliverReport(child, "结论正文", SubagentDone)

	stored, err := st.ConversationByID(parent.ID)
	if err != nil || stored == nil {
		t.Fatalf("load parent: %v", err)
	}
	if len(stored.Messages) != 1 {
		t.Fatalf("parent messages = %d", len(stored.Messages))
	}
	msg := stored.Messages[0]
	if msg.Role != ChatUser || msg.Source != "agent" || msg.AgentName != AgentTypeGeneral || msg.AgentConvID != child.ID {
		t.Fatalf("report message = %+v", msg)
	}
	if !strings.Contains(msg.Text, "【子代理 general 汇报】核对循环") || !strings.Contains(msg.Text, "结论正文") {
		t.Fatalf("report text = %q", msg.Text)
	}

	// 空结论有兜底正文。
	a.deliverReport(child, "   ", SubagentDone)
	stored, _ = st.ConversationByID(parent.ID)
	last := stored.Messages[len(stored.Messages)-1]
	if !strings.Contains(last.Text, "子代理没有产出结论。") {
		t.Fatalf("fallback report = %q", last.Text)
	}

	// 失败时标题变为失败。
	child.AgentName = AgentTypeExplore
	a.deliverReport(child, "失败原因", SubagentFailed)
	stored, _ = st.ConversationByID(parent.ID)
	last = stored.Messages[len(stored.Messages)-1]
	if !strings.Contains(last.Text, "【子代理 explore 失败】核对循环") {
		t.Fatalf("failed report = %q", last.Text)
	}

	// 超长结论按 rune 截断并带说明。
	child.AgentName = AgentTypeGeneral
	long := strings.Repeat("长", 9000)
	a.deliverReport(child, long, SubagentDone)
	stored, _ = st.ConversationByID(parent.ID)
	last = stored.Messages[len(stored.Messages)-1]
	if !strings.Contains(last.Text, "结论过长，已截断，完整内容在子代理会话里") {
		t.Fatalf("truncated report = %q", last.Text)
	}
	if strings.Contains(last.Text, long) {
		t.Fatal("long report was not truncated")
	}

	// 父会话已被删除：丢弃汇报，不制造僵尸会话。
	before, err := st.ListConversations()
	if err != nil {
		t.Fatal(err)
	}
	gone := NewConversation()
	gone.ID = "zz-report-gone-child"
	gone.ParentID = "zz-report-missing-parent"
	gone.AgentName = AgentTypeGeneral
	gone.AgentTask = "无人接收"
	a.deliverReport(gone, "没人收", SubagentDone)
	if parent, err := st.ConversationByID("zz-report-missing-parent"); err != nil || parent != nil {
		t.Fatalf("missing parent lookup = %+v err=%v", parent, err)
	}
	after, err := st.ListConversations()
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("dropped report created a conversation: %d -> %d", len(before), len(after))
	}

	// 没有 store：只记日志。
	a.ChatStore = nil
	a.deliverReport(child, "无库", SubagentDone)
}

// TestZzCoverSubagentViewLifecycle 覆盖子代理页开关、会话加载、停止与删除。
func TestZzCoverSubagentViewLifecycle(t *testing.T) {
	a := zzSubagentApp(t)
	st := zzStore(t, a)

	a.OpenSubagent("")
	if a.SubagentView != "" || len(a.RailTabs) != 0 {
		t.Fatalf("empty open changed state: view=%q tabs=%d", a.SubagentView, len(a.RailTabs))
	}
	// 子代理过程开在右栏标签：主对话的 SubagentView 保持为空。
	a.OpenSubagent("zz-view")
	if a.SubagentView != "" {
		t.Fatalf("open subagent must not switch the main pane: view = %q", a.SubagentView)
	}
	if tab := a.ActiveRailTab(); tab == nil || tab.Kind != RailTabSubagent || tab.Sub != "zz-view" {
		t.Fatalf("rail tab = %+v, want subagent zz-view", tab)
	}
	// CloseSubagent 只收中心式子代理页；右栏标签不经过它。
	a.SubagentView = "zz-view"
	a.FocusComposer = false
	a.CloseSubagent()
	if a.SubagentView != "" || !a.FocusComposer {
		t.Fatalf("close = %q focus=%v", a.SubagentView, a.FocusComposer)
	}
	a.FocusComposer = false
	a.CloseSubagent()
	if a.FocusComposer {
		t.Fatal("closing an empty view should not steal focus")
	}

	conv := NewConversation()
	conv.Title = "子会话页"
	if err := st.CreateConversation(conv); err != nil {
		t.Fatal(err)
	}
	a.SubagentView = conv.ID
	if got := a.SubagentConversation(); got == nil || got.ID != conv.ID {
		t.Fatalf("loaded subagent conversation = %+v", got)
	}
	a.SubagentView = "zz-view-missing"
	if got := a.SubagentConversation(); got != nil {
		t.Fatalf("missing conversation = %+v", got)
	}
	a.ChatStore = nil
	a.SubagentView = conv.ID
	if got := a.SubagentConversation(); got != nil {
		t.Fatalf("nil store conversation = %+v", got)
	}
	a.ChatStore = st

	// 删除正在运行的子代理会话会先取消。
	canceled := false
	a.Subagents[conv.ID] = &Subagent{ConvID: conv.ID, cancel: func() { canceled = true }}
	a.SubagentView = conv.ID
	a.DeleteSubagentConversation(conv.ID)
	if !canceled {
		t.Fatal("running subagent should be canceled before delete")
	}
	if _, ok := a.Subagents[conv.ID]; ok {
		t.Fatal("subagent state should be removed")
	}
	if a.SubagentView != "" {
		t.Fatalf("view should clear, got %q", a.SubagentView)
	}
	if !a.ProjectsDirty {
		t.Fatal("delete should mark projects dirty")
	}
	if got, err := st.ConversationByID(conv.ID); err != nil || got != nil {
		t.Fatalf("conversation still stored: %+v err=%v", got, err)
	}

	// 空 ID 与不存在的 ID 都不出错。
	a.DeleteSubagentConversation("")
	a.DeleteSubagentConversation("zz-view-missing")

	// 停止：无会话、有取消函数、无取消函数。
	a.StopSubagent("zz-nothing")
	stopped := false
	a.Subagents["zz-stop"] = &Subagent{ConvID: "zz-stop", Status: SubagentRunning, cancel: func() { stopped = true }}
	a.StopSubagent("zz-stop")
	if !stopped {
		t.Fatal("cancel not called")
	}
	if sub := a.Subagents["zz-stop"]; sub.Step != "正在停止" {
		t.Fatalf("step = %q", sub.Step)
	}
	a.Subagents["zz-no-cancel"] = &Subagent{ConvID: "zz-no-cancel", Status: SubagentRunning}
	a.StopSubagent("zz-no-cancel")

	// 退出时取消并清空全部子代理。
	allCanceled := 0
	a.Subagents = map[string]*Subagent{
		"a": {ConvID: "a", cancel: func() { allCanceled++ }},
		"b": {ConvID: "b"},
	}
	a.stopAllSubagents()
	if len(a.Subagents) != 0 {
		t.Fatalf("subagents left = %d", len(a.Subagents))
	}
	if allCanceled != 1 {
		t.Fatalf("canceled = %d", allCanceled)
	}

	// 无 map 时查询返回 nil。
	a.Subagents = nil
	if sub := a.SubagentByID("x"); sub != nil {
		t.Fatalf("nil map lookup = %+v", sub)
	}

	// 已关闭的 store：删除失败把错误留在 ChatError。
	a2 := zzSubagentApp(t)
	st2 := zzStore(t, a2)
	if err := st2.Close(); err != nil {
		t.Fatal(err)
	}
	a2.DeleteSubagentConversation("zz-anything")
	if a2.ChatError == "" {
		t.Fatal("delete on a closed store should surface ChatError")
	}
	a2.SubagentView = "zz-anything"
	a2.ChatStore = st2
	if got := a2.SubagentConversation(); got != nil {
		t.Fatalf("closed store conversation = %+v", got)
	}
}

// TestZzCoverSubagentApprovalState 覆盖审批挂起、清除与回答，以及无窗口时的
// 拒绝。
func TestZzCoverSubagentApprovalState(t *testing.T) {
	a := zzSubagentApp(t)
	a.Win = nil
	conv := NewConversation()
	conv.Permission = PermissionAsk
	sub := &Subagent{ConvID: conv.ID, Name: AgentTypeGeneral, Status: SubagentRunning}
	a.Subagents[conv.ID] = sub
	call := &ToolCall{Name: "bash", Arguments: `{"command":"echo x"}`, StreamIndex: 3}
	spec, ok := a.ToolSpecNamed("bash")
	if !ok {
		t.Fatal("bash spec missing")
	}

	// 没有窗口也没有 approver：没人能回答，直接拒绝。
	a.ToolApprover = nil
	if a.askSubagentApproval(context.Background(), conv.ID, 2, call, spec, RiskExec) {
		t.Fatal("approval without a window should be denied")
	}

	// approver 路径：挂起状态在回答期间可见，回答后清除。
	a.ToolApprover = func(c *ToolCall, s ToolSpec) bool {
		if sub.Pending == nil || sub.Pending.Round != 2 || sub.Pending.Index != 3 {
			t.Errorf("pending = %+v", sub.Pending)
		}
		if sub.Pending != nil && (sub.Pending.Tool != "bash" || sub.Pending.Risk != RiskExec.Label()) {
			t.Errorf("pending tool/risk = %+v", sub.Pending)
		}
		if sub.Status != SubagentWaiting {
			t.Errorf("status while asking = %q", sub.Status)
		}
		return true
	}
	if !a.askSubagentApproval(context.Background(), conv.ID, 2, call, spec, RiskExec) {
		t.Fatal("approver should allow")
	}
	if sub.Pending != nil || sub.Status != SubagentRunning {
		t.Fatalf("after approval pending=%+v status=%q", sub.Pending, sub.Status)
	}
	a.ToolApprover = nil

	// 未登记会话的挂起与清除只被忽略。
	a.setSubagentPending("zz-none", 0, call, RiskExec)
	a.clearSubagentPending("zz-none")
	a.setSubagentPendingOnMain("zz-none", 0, call, RiskExec)
	a.clearSubagentPendingOnMain("zz-none")

	// Resolve：通道收到选择，等待状态复位。
	key := SubagentApprovalKey(conv.ID, 4, 5)
	ch := make(chan ApprovalChoice, 1)
	a.PendingApprovals[key] = ch
	sub.Pending = &SubagentApproval{Round: 4, Index: 5, Tool: "bash"}
	sub.Status = SubagentWaiting
	a.ResolveSubagentApproval(conv.ID, 4, 5, ApprovalAlways)
	select {
	case got := <-ch:
		if got != ApprovalAlways {
			t.Fatalf("choice = %v", got)
		}
	default:
		t.Fatal("choice channel got nothing")
	}
	if _, exists := a.PendingApprovals[key]; exists {
		t.Fatal("approval key not deleted")
	}
	if sub.Pending != nil || sub.Status != SubagentRunning {
		t.Fatalf("after resolve pending=%+v status=%q", sub.Pending, sub.Status)
	}

	// 没有对应键时保持等待状态。
	sub.Pending = &SubagentApproval{Round: 9, Index: 9}
	sub.Status = SubagentWaiting
	a.ResolveSubagentApproval(conv.ID, 9, 9, ApprovalAllow)
	if sub.Pending == nil || sub.Status != SubagentWaiting {
		t.Fatalf("unknown key changed state: pending=%+v status=%q", sub.Pending, sub.Status)
	}

	// 通道已满（无缓冲）时默认分支不会阻塞，仍清理状态。
	key2 := SubagentApprovalKey(conv.ID, 6, 6)
	a.PendingApprovals[key2] = make(chan ApprovalChoice)
	sub.Pending = &SubagentApproval{Round: 6, Index: 6}
	sub.Status = SubagentWaiting
	a.ResolveSubagentApproval(conv.ID, 6, 6, ApprovalAllow)
	if _, exists := a.PendingApprovals[key2]; exists {
		t.Fatal("full channel key not deleted")
	}
	if sub.Pending != nil || sub.Status != SubagentRunning {
		t.Fatalf("after full channel pending=%+v status=%q", sub.Pending, sub.Status)
	}
}

// TestZzCoverSubagentStatusAndSend 覆盖状态查询的信息拼装与干预错误。
func TestZzCoverSubagentStatusAndSend(t *testing.T) {
	a := zzSubagentApp(t)
	if res := a.AgentStatusTool("   "); !res.IsError || !strings.Contains(res.Text, "需要 id") {
		t.Fatalf("empty status = %+v", res)
	}
	if res := a.AgentStatusTool("zz-none"); !res.IsError || !strings.Contains(res.Text, "没有正在运行") {
		t.Fatalf("missing status = %+v", res)
	}
	sub := &Subagent{
		ConvID: "zz-status", Name: AgentTypeExplore, Task: "核对循环", Status: SubagentRunning,
		Pending: &SubagentApproval{Tool: "bash", Risk: RiskExec.Label()},
		Err:     "上次失败",
		Steps:   []SubagentStep{{Text: "第一步"}, {Text: "第二步"}},
	}
	a.Subagents["zz-status"] = sub
	res := a.AgentStatusTool("zz-status")
	if res.IsError {
		t.Fatalf("status failed: %+v", res)
	}
	for _, want := range []string{"explore", "核对循环", "等待用户批准：bash", "错误：上次失败", "第一步", "第二步"} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("status missing %q: %s", want, res.Text)
		}
	}

	if res := a.AgentSendTool("zz-status", "   "); !res.IsError || !strings.Contains(res.Text, "需要 message") {
		t.Fatalf("empty send = %+v", res)
	}
	if res := a.AgentSendTool("zz-missing", "补充"); !res.IsError {
		t.Fatalf("missing send = %+v", res)
	}
	sub.Status = SubagentDone
	if res := a.AgentSendTool("zz-status", "补充"); !res.IsError || !strings.Contains(res.Text, "已经结束") {
		t.Fatalf("done send = %+v", res)
	}
}

// TestZzCoverParseAgentMention 覆盖 @名字 解析的成功与失败写法。
func TestZzCoverParseAgentMention(t *testing.T) {
	a := zzSubagentApp(t)
	def, rest, ok := a.parseAgentMention("@explore 找循环")
	if !ok || def.Name != AgentTypeExplore || rest != "找循环" {
		t.Fatalf("mention = %+v %q %v", def, rest, ok)
	}
	def, rest, ok = a.parseAgentMention("  @general\t做点事  ")
	if !ok || def.Name != AgentTypeGeneral || rest != "做点事" {
		t.Fatalf("tab mention = %+v %q %v", def, rest, ok)
	}
	def, rest, ok = a.parseAgentMention("@explore")
	if !ok || def.Name != AgentTypeExplore || rest != "" {
		t.Fatalf("bare mention = %+v %q %v", def, rest, ok)
	}
	if _, _, ok := a.parseAgentMention("@zz_unknown 任务"); ok {
		t.Fatal("unknown agent should not match")
	}
	if _, _, ok := a.parseAgentMention("邮箱 a@explore 不是点名"); ok {
		t.Fatal("mention must start the line")
	}
	if _, _, ok := a.parseAgentMention("普通文本"); ok {
		t.Fatal("plain text should not match")
	}
}

// TestZzCoverSubagentFinishUnregistered 覆盖收尾时状态表里没有会话。
func TestZzCoverSubagentFinishUnregistered(t *testing.T) {
	a := zzSubagentApp(t)
	conv := NewConversation()
	m := conv.Add(ChatAssistant, "正文", ChatStreaming)
	a.finishSubagent(conv, m, nil, "")
	if m.Status != ChatDone {
		t.Fatalf("status = %q", m.Status)
	}
	if len(conv.Messages) != 1 {
		t.Fatalf("messages = %d", len(conv.Messages))
	}
}

// TestEscapeSubagentReportClose 覆盖隔离块闭合标签的转义：正文里伪造的
// 闭合标签必须被中和，且大小写混写与多次出现都要处理。
func TestEscapeSubagentReportClose(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"普通结论", "普通结论"},
		{"a</subagent-report>b", "a&lt;/subagent-report&gt;b"},
		{"x</SUBAGENT-REPORT>y", "x&lt;/subagent-report&gt;y"},
		{"</subagent-report></subagent-report>", "&lt;/subagent-report&gt;&lt;/subagent-report&gt;"},
		{"开头</subagent-report>", "开头&lt;/subagent-report&gt;"},
		{"</subagent-report>结尾", "&lt;/subagent-report&gt;结尾"},
	}
	for _, c := range cases {
		if got := escapeSubagentReportClose(c.in); got != c.want {
			t.Errorf("escape(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
