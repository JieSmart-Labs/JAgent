package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"jagent/internal/agents"
	"jagent/internal/logx"
	"jagent/internal/plugins"
	"jagent/internal/prompt"
	"jagent/internal/textutil"
)

// 子代理与主回合并行：主模型调用 task 后立即拿到会话标识，子代理在自己的
// 会话里跑完，结论作为一条汇报消息回到主会话并触发新一轮。因为主回合可能
// 已经结束，子代理不随主回合停止而取消——停止入口在卡片与子代理页上。

// Agent 是子代理定义，类型来自 internal/agents。
type Agent = agents.Agent

const (
	AgentTypeExplore = agents.TypeExplore
	AgentTypeGeneral = agents.TypeGeneral
)

// 子代理的并发与时长上限：同时在跑太多会同时打满提供商与数据库，单个
// 子代理也可能因为绕圈而一直不停。
const (
	maxRunningSubagents = 4
	subagentTimeout     = 15 * time.Minute
	subagentToolRounds  = 100
	subagentToolCalls   = 130
	// subagentReportLimit 是汇报正文回到主会话时的上限；完整结论留在子代理
	// 自己的会话里，主线只需要可判断的摘要。
	subagentReportLimit = 8 << 10
	// subagentStepKeep 是保留给 agent 工具 status 查看的最近步骤数。
	subagentStepKeep = 12
)

// SubagentStatus 是子代理在界面上的状态。
type SubagentStatus string

const (
	SubagentStarting SubagentStatus = "starting"
	SubagentRunning  SubagentStatus = "running"
	SubagentWaiting  SubagentStatus = "waiting"
	SubagentDone     SubagentStatus = "done"
	SubagentFailed   SubagentStatus = "failed"
	SubagentStopped  SubagentStatus = "stopped"
)

// SubagentStep 是子代理的一步，供卡片与 agent 工具的 status 读取。
type SubagentStep struct {
	Text string
	At   time.Time
}

// SubagentApproval 描述子代理当前排队的审批，供主会话的卡片渲染。
type SubagentApproval struct {
	Round  int
	Index  int
	Tool   string
	Risk   string
	Detail string
}

// Subagent 是一个在跑的子代理。字段只在视图线程读写：运行器通过 onMain
// 投递更新，界面直接读取。
type Subagent struct {
	ConvID string
	// Parent 是发起它的会话 ID；状态胶囊据此只列本会话的子代理。
	Parent string
	Name   string
	Task   string
	Status SubagentStatus
	// Step 是当前动作的一句话，显示在卡片与子代理页的头行。
	Step string
	// Steps 是最近若干步，agent 工具的 status 读它。
	Steps []SubagentStep
	// Pending 非空时说明它在等审批；主会话卡片据此显示按钮。
	Pending *SubagentApproval
	// Inbox 是主模型经 agent 工具注入、尚未被子代理读到的干预。
	Inbox []string
	// Err 是失败原因，只在 Status 为 failed 时有值。
	Err string
	// cancel 停止这个子代理。
	cancel context.CancelFunc
}

// Active 报告子代理是否仍在运行（含等待批准）。
func (s *Subagent) Active() bool {
	if s == nil {
		return false
	}
	switch s.Status {
	case SubagentStarting, SubagentRunning, SubagentWaiting:
		return true
	}
	return false
}

// step 记录一步动作并推入历史，只保留最近若干条。
func (s *Subagent) step(text string) {
	if text == "" {
		return
	}
	s.Step = text
	s.Steps = append(s.Steps, SubagentStep{Text: text, At: time.Now()})
	if len(s.Steps) > subagentStepKeep {
		s.Steps = s.Steps[len(s.Steps)-subagentStepKeep:]
	}
}

// LoadAgentDefs 重新扫描子代理定义：内置的两个加上项目、用户目录与插件
// 带来的定义。插件目录追加在最后，同名时先出现者胜出。
func (a *App) LoadAgentDefs() {
	dirs := agents.AgentRoots(a.WorkspaceRoot, a.HomeDir)
	dirs = append(dirs, a.pluginAgents()...)
	a.Agents = agents.LoadAgents(dirs)
	logx.Infof("agent", "loaded %d agents", len(a.Agents))
}

// agentByName 按名字查找子代理定义。
func (a *App) agentByName(name string) (Agent, bool) {
	return agents.Find(a.Agents, name)
}

// defaultAgent 是 task 没指定 agent 时使用的定义。
func (a *App) defaultAgent() Agent {
	if def, ok := a.agentByName(AgentTypeGeneral); ok {
		return def
	}
	return Agent{Name: AgentTypeGeneral, Type: AgentTypeGeneral}
}

// agentMeta 把定义压成提示词用的清单。
func (a *App) agentMeta() []prompt.AgentMeta {
	out := make([]prompt.AgentMeta, 0, len(a.Agents))
	for _, def := range a.Agents {
		out = append(out, prompt.AgentMeta{Name: def.Name, Type: def.Type, Description: def.Description})
	}
	return out
}

// subagentModel 解析子代理使用的模型：定义里的 model 优先，其次设置里的
// 子代理模型，最后跟随当前模型。任何一环失效都记录并回退，因为一个过时的
// 配置不该让子代理无法运行。
func (a *App) subagentModel(def Agent) (ProviderConfig, ModelConfig, bool) {
	if ref := strings.TrimSpace(def.Model); ref != "" {
		if p, m, ok := a.modelByRef(ref); ok {
			return p, m, true
		}
		logx.Warnf("agent", "agent %s model %q not found, falling back", def.Name, ref)
	}
	if a.SubagentModel != "" {
		if p, m, ok := a.modelByIDs(a.SubagentProvider, a.SubagentModel); ok {
			return p, m, true
		}
		logx.Warnf("agent", "subagent model %q not found, falling back to current", a.SubagentModel)
	}
	return a.selectedModel()
}

// modelByIDs 按稳定 ID 查找提供商与模型。providerID 为空时不限制提供商。
func (a *App) modelByIDs(providerID, modelID string) (ProviderConfig, ModelConfig, bool) {
	if strings.TrimSpace(modelID) == "" {
		return ProviderConfig{}, ModelConfig{}, false
	}
	for _, p := range a.Providers {
		if providerID != "" && p.ID != providerID {
			continue
		}
		for _, m := range p.Models {
			if m.ID == modelID {
				return p, m, true
			}
		}
	}
	return ProviderConfig{}, ModelConfig{}, false
}

// modelByRef 解析 "provider/model" 或 "provider:model"；没有分隔符时按
// 模型 ID 处理。
func (a *App) modelByRef(ref string) (ProviderConfig, ModelConfig, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ProviderConfig{}, ModelConfig{}, false
	}
	for _, sep := range []string{"/", ":"} {
		if i := strings.Index(ref, sep); i > 0 {
			return a.modelByIDs(ref[:i], ref[i+1:])
		}
	}
	return a.modelByIDs("", ref)
}

// subagentSpecs 返回某个子代理可用的工具：explore 只有只读四件；general
// 拿到除 task 外的全部注册工具（含 MCP 与插件工具），从而不能继续嵌套。
// 计划模式强制降到只读。自定义白名单可以写任意注册表里的名字，写错的名字
// 直接跳过，不报错。
func (a *App) subagentSpecs(def Agent, planMode bool) []ToolSpec {
	reg := a.toolRegistry()
	a.syncMCPTools(reg)
	all := reg.Specs(false)
	byName := make(map[string]ToolSpec, len(all))
	for _, spec := range all {
		byName[spec.Name] = spec
	}
	var names []string
	switch {
	case planMode || def.Type == AgentTypeExplore:
		names = []string{"read_file", "list_dir", "glob", "grep", "skill"}
	case len(def.Tools) > 0:
		names = def.Tools
	default:
		for _, spec := range all {
			if spec.Name != "task" && spec.Name != "agent" && spec.Name != "todo_write" && spec.Name != "ask_user" {
				names = append(names, spec.Name)
			}
		}
	}
	out := make([]ToolSpec, 0, len(names))
	for _, name := range names {
		spec, ok := byName[name]
		// task、agent、todo_write、ask_user 永不下发给子代理。
		if !ok || spec.Name == "task" || spec.Name == "agent" || spec.Name == "todo_write" || spec.Name == "ask_user" {
			continue
		}
		if planMode && spec.Mutating {
			continue
		}
		out = append(out, spec)
	}
	return out
}

// subagentSystemPrompt 构建子代理的系统提示。
func (a *App) subagentSystemPrompt(def Agent, permission int, planMode bool, specs []ToolSpec) string {
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Name)
	}
	return prompt.BuildAgent(prompt.AgentInput{
		Name:         def.Name,
		Workspace:    a.WorkspaceRoot,
		Permission:   permission,
		PlanMode:     planMode,
		ReadOnly:     def.Type == AgentTypeExplore,
		Tools:        names,
		Instructions: a.Instructions,
		Skills:       a.Skills,
		DisplayPath:  a.ToolDisplayPath,
		Body:         def.Body,
	})
}

// truncateRunes 在 rune 边界截断，并补省略号。
func truncateRunes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "…"
}

// ctxCanceled 报告错误是否来自上下文取消或超时。
func ctxCanceled(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	text := err.Error()
	return strings.Contains(text, context.Canceled.Error()) || strings.Contains(text, context.DeadlineExceeded.Error())
}

// toolTitleOf 把任务正文压成一行短标题。
func toolTitleOf(task string) string {
	return truncateRunes(strings.Join(strings.Fields(task), " "), 60)
}

// openAgentConversation 创建一条子代理会话；首条消息由 runSubagent 写入。
func (a *App) openAgentConversation(parent *Conversation, def Agent, task string) (*Conversation, error) {
	conv := NewConversation()
	conv.Title = def.Name + " · " + truncateRunes(toolTitleOf(task), 40)
	conv.Workspace = a.WorkspaceRoot
	conv.Permission = clampPermission(a.Permission)
	if parent != nil {
		if parent.Workspace != "" {
			conv.Workspace = parent.Workspace
		}
		conv.ProjectID = parent.ProjectID
		conv.ParentID = parent.ID
	}
	conv.AgentName = def.Name
	conv.AgentType = def.Type
	conv.AgentTask = toolTitleOf(task)
	if a.ChatStore != nil {
		if err := a.ChatStore.CreateConversation(conv); err != nil {
			return nil, err
		}
	}
	a.ProjectsDirty = true
	return conv, nil
}

// subagentOptions 允许调用方（如主回合 task 工具）透传本轮快照的 planMode/permission/parentID，
// 避免读取已被 composer 复位的实时 a.PlanMode。
type subagentOptions struct {
	hasPlanMode   bool
	planMode      bool
	hasPermission bool
	permission    int
	parentID      string
}

// SpawnSubagent 启动一个子代理并在后台运行，立即返回 {会话标识, 桌面标题}
// 以及给模型的一句话。调用方应在视图线程上执行。
func (a *App) SpawnSubagent(def Agent, description, task string) (convID, title, note string, err error) {
	return a.SpawnSubagentWithOptions(def, description, task, subagentOptions{})
}

// SpawnSubagentWithOptions 使用显式快照选项启动子代理。
func (a *App) SpawnSubagentWithOptions(def Agent, description, task string, opts subagentOptions) (convID, title, note string, err error) {
	if strings.TrimSpace(task) == "" {
		return "", "", "", fmt.Errorf("task 需要 prompt：子代理看不到本对话，必须带完整任务说明")
	}
	if a.runningSubagentCount() >= maxRunningSubagents {
		return "", "", "", fmt.Errorf("同时运行的子代理已达 %d 个，等其中一个结束再试", maxRunningSubagents)
	}
	provider, model, ok := a.subagentModel(def)
	if !ok {
		return "", "", "", fmt.Errorf("没有可用的模型提供商，无法启动子代理")
	}
	var parent *Conversation
	if a.Chat != nil && !a.Chat.IsSubagent() {
		parent = a.Chat
	}
	conv, err := a.openAgentConversation(parent, def, task)
	if err != nil {
		return "", "", "", err
	}
	if opts.parentID != "" && conv.ParentID == "" {
		conv.ParentID = opts.parentID
	}
	if opts.hasPermission {
		conv.Permission = clampPermission(opts.permission)
	}
	planMode := a.PlanMode
	if opts.hasPlanMode {
		planMode = opts.planMode
	}
	title = strings.TrimSpace(description)
	if title == "" {
		title = toolTitleOf(task)
	}
	ctx, cancel := context.WithTimeout(context.Background(), subagentTimeout)
	sub := &Subagent{ConvID: conv.ID, Parent: conv.ParentID, Name: def.Name, Task: title, Status: SubagentStarting, cancel: cancel}
	sub.step("已启动，正在准备")
	a.Subagents[conv.ID] = sub

	logx.Noticef("agent", "subagent start id=%s agent=%s type=%s provider=%s model=%s parent=%s plan=%v",
		conv.ID, def.Name, def.Type, DisplayProviderName(provider), model.ID, conv.ParentID, planMode)

	specs := a.subagentSpecs(def, planMode)
	system := a.subagentSystemPrompt(def, conv.Permission, planMode, specs)
	// 技能与权限在启动时快照，运行期间切换工作区不会影响这个子代理。
	skills := append([]Skill(nil), a.Skills...)
	go func() {
		defer a.guardSubagent(conv.ID)()
		a.runSubagent(ctx, conv, def, provider, model, system, specs, skills, task)
	}()

	note = fmt.Sprintf("子代理 %s 已启动（id=%s，任务：%s）。它完成后结论会自动回到本对话并触发新一轮；"+
		"需要看进度用 agent 工具 action=status id=%s，要补充说明用 action=send。", def.Name, conv.ID, title, conv.ID)
	return conv.ID, title, note, nil
}

// runningSubagentCount 统计仍在跑的子代理。
func (a *App) runningSubagentCount() int {
	n := 0
	for _, sub := range a.Subagents {
		if sub.Active() {
			n++
		}
	}
	return n
}

// runSubagent 是子代理的主循环。它持有自己的会话与消息，只通过 store
// 落库，不触碰 a.Chat、a.Busy 与 a.ChatEpoch。
func (a *App) runSubagent(ctx context.Context, conv *Conversation, def Agent, provider ProviderConfig, model ModelConfig, system string, specs []ToolSpec, skills []Skill, task string) {
	// 首条用户消息就是任务。
	user := conv.Add(ChatUser, task, ChatDone)
	if err := a.storeAppendMessage(conv, user); err != nil {
		a.failSubagent(conv.ID, "写入子代理任务失败："+err.Error())
		return
	}
	assistant := conv.Add(ChatAssistant, "", ChatStreaming)
	if err := a.storeAppendMessage(conv, assistant); err != nil {
		a.failSubagent(conv.ID, "写入子代理占位消息失败："+err.Error())
		return
	}
	a.setSubagentStatus(conv.ID, SubagentRunning, "开始分析任务")

	totalCalls := 0
	for round := 0; round < subagentToolRounds; round++ {
		if ctx.Err() != nil {
			a.finishSubagent(conv, assistant, ctx.Err(), "")
			return
		}
		// 干预只能插在轮次边界，否则会落在 tool_calls 与工具结果之间。
		a.drainInbox(conv)

		req := StreamRequest{
			Provider: provider,
			Model:    model,
			Level:    clampLevel(a.Level, model),
			System:   system,
			History:  subagentHistory(conv),
			Tools:    specs,
			CacheKey: conv.ID,
		}
		var calls []*ToolCall
		thinking := false
		err := a.Stream(ctx, req, func(ev StreamEvent) {
			applySubagentEvent(assistant, round, ev)
			calls = assembleToolCalls(calls, ev)
			if ev.Kind == StreamThinking && !thinking {
				thinking = true
				a.setSubagentStep(conv.ID, "正在思考")
			}
		})
		if err != nil {
			a.finishSubagent(conv, assistant, err, "")
			return
		}

		pending := make([]*ToolCall, 0, len(calls))
		for _, call := range calls {
			if strings.TrimSpace(call.Name) == "" {
				continue
			}
			if strings.TrimSpace(call.Arguments) == "" {
				call.Arguments = "{}"
			}
			pending = append(pending, call)
		}
		if len(pending) == 0 {
			// 没有工具调用：这一轮的正文就是结论。
			assistant.Aggregate()
			a.finishSubagent(conv, assistant, nil, assistant.Text)
			return
		}
		for _, call := range pending {
			totalCalls++
			if totalCalls > subagentToolCalls {
				a.finishSubagent(conv, assistant, fmt.Errorf("工具调用次数过多，已停止。"), "")
				return
			}
			a.execSubagentTool(ctx, conv, assistant, round, call, specs, skills)
			if ctx.Err() != nil {
				a.finishSubagent(conv, assistant, ctx.Err(), "")
				return
			}
		}
		// 工具轮后的正文是下一轮的输入；聚合值留给最终结论。
		assistant.Aggregate()
		a.persistSubagent(conv, assistant)
	}
	a.finishSubagent(conv, assistant, fmt.Errorf("轮数过多，已停止。"), "")
}

// clampLevel 把推理强度夹到模型提供的档位内。
func clampLevel(level int, model ModelConfig) int {
	if n := len(model.Efforts); n > 0 && level >= n {
		level = n - 1
	}
	if level < 0 {
		return 0
	}
	return level
}

// subagentHistory 构建子代理请求的历史：它自己的全部消息。
func subagentHistory(conv *Conversation) []ChatMessage {
	out := make([]ChatMessage, 0, len(conv.Messages))
	for _, m := range conv.Messages {
		if m.Role == ChatLocal || m.Status == ChatFailed {
			continue
		}
		if len(m.Parts) == 0 && strings.TrimSpace(m.Text) == "" {
			continue
		}
		out = append(out, chatCloneMessage(m))
	}
	return out
}

// applySubagentEvent 把一块流事件写进子代理的助手消息。
func applySubagentEvent(m *ChatMessage, round int, ev StreamEvent) {
	switch ev.Kind {
	case StreamText:
		part := m.LastPart(round, PartText)
		if part == nil {
			part = m.AppendPart(ChatPart{Kind: PartText, Round: round})
		}
		part.Text += ev.Text
		m.Text += ev.Text
	case StreamThinking:
		part := m.LastPart(round, PartThinking)
		if part == nil {
			part = m.AppendPart(ChatPart{Kind: PartThinking, Round: round})
		}
		part.Text += ev.Text
		m.Thinking += ev.Text
	case StreamSignature:
		for i := len(m.Parts) - 1; i >= 0; i-- {
			if m.Parts[i].Round == round && m.Parts[i].Kind == PartThinking {
				m.Parts[i].Signature = ev.Text
				break
			}
		}
	case StreamRedacted:
		m.AppendPart(ChatPart{Kind: PartThinking, Round: round, Redacted: true, Text: ev.Text})
	case StreamToolStart:
		if call := m.ToolPart(round, ev.Index); call != nil {
			if ev.ID != "" {
				call.ID = ev.ID
			}
			if ev.Name != "" {
				call.Name = ev.Name
			}
		} else {
			m.AppendPart(ChatPart{Kind: PartTool, Round: round, Tool: &ToolCall{
				ID:          ev.ID,
				ItemID:      ev.ItemID,
				Name:        ev.Name,
				Status:      ToolPending,
				StreamIndex: ev.Index,
			}})
		}
	case StreamToolArguments:
		if call := m.ToolPart(round, ev.Index); call != nil {
			call.Arguments += ev.Text
		} else {
			m.AppendPart(ChatPart{Kind: PartTool, Round: round, Tool: &ToolCall{
				Status:      ToolPending,
				StreamIndex: ev.Index,
				Arguments:   ev.Text,
			}})
		}
	case StreamRawItem:
		m.AppendPart(ChatPart{Kind: PartRaw, Round: round, Raw: append(json.RawMessage(nil), ev.Raw...)})
	case StreamUsage:
		m.Usage = m.Usage.Add(ev.Usage)
	}
}

// execSubagentTool 审批并执行子代理的一次调用；审批挂在主会话共享的通道
// 上，因此主会话的卡片能直接回答。
func (a *App) execSubagentTool(ctx context.Context, conv *Conversation, m *ChatMessage, round int, call *ToolCall, specs []ToolSpec, skills []Skill) {
	spec, ok := specNamed(specs, call.Name)
	if !ok {
		a.setSubagentCallResult(conv, m, round, call, ToolResult{Text: "子代理没有这个工具：" + call.Name, IsError: true})
		return
	}
	if !json.Valid([]byte(ToolArguments(call))) {
		a.setSubagentCallResult(conv, m, round, call, ToolResult{Text: "工具参数不是合法 JSON", IsError: true})
		return
	}
	risk := a.ToolRiskOf(call, spec)
	needs := a.requiresApproval(conv.Permission, risk, spec, call)
	if outcome := a.runHooks(ctx, plugins.HookPreToolUse, hookInitialDecision(needs), a.toolHookPayload(call, "")); outcome.Decision != plugins.HookDecisionAllow {
		if outcome.Decision == plugins.HookDecisionDeny {
			reason := strings.TrimSpace(outcome.Text)
			if reason == "" {
				reason = "插件拒绝了这个工具调用。"
			}
			a.setSubagentCallResult(conv, m, round, call, ToolResult{Text: reason, IsError: true})
			return
		}
		needs = true
	}
	if needs {
		if outcome := a.runHooks(ctx, plugins.HookPermissionRequest, plugins.HookDecisionAllow, a.toolHookPayload(call, "")); outcome.Decision == plugins.HookDecisionDeny {
			reason := strings.TrimSpace(outcome.Text)
			if reason == "" {
				reason = "插件拒绝了这个工具调用。"
			}
			a.setSubagentCallResult(conv, m, round, call, ToolResult{Text: reason, IsError: true})
			return
		}
		a.setSubagentStep(conv.ID, "等待批准："+call.Name)
		if !a.askSubagentApproval(ctx, conv.ID, round, call, spec, risk) {
			if ctx.Err() != nil {
				return
			}
			a.setSubagentCallResult(conv, m, round, call, ToolResult{Text: "用户拒绝了这个工具调用。", IsError: true})
			return
		}
	}
	a.setSubagentStep(conv.ID, callStepLabel(call))
	a.setSubagentCallStatus(conv, m, round, call, ToolRunning, "")
	res := a.executeToolIn(ctx, call, specs, skills)
	postEvent := plugins.HookPostToolUse
	postPayload := a.toolHookResultPayload(call, res.Text)
	if res.IsError {
		postEvent = plugins.HookPostToolUseFailure
		postPayload = a.toolHookPayload(call, res.Text)
	}
	if outcome := a.runHooks(ctx, postEvent, plugins.HookDecisionAllow, postPayload); outcome.Text != "" {
		res.Text = TruncateToolText(outcome.Text)
	}
	a.setSubagentCallResult(conv, m, round, call, res)
}

// specNamed 在给定工具集中查找一个工具。
func specNamed(specs []ToolSpec, name string) (ToolSpec, bool) {
	for _, spec := range specs {
		if spec.Name == name {
			return spec, true
		}
	}
	return ToolSpec{}, false
}

// executeToolIn 用给定工具集执行一次调用，并保证 panic 不会带崩后台。
func (a *App) executeToolIn(ctx context.Context, call *ToolCall, specs []ToolSpec, skills []Skill) (res ToolResult) {
	start := time.Now()
	defer func() {
		if r := recover(); r != nil {
			logx.Panicf("agent", "subagent tool "+call.Name, r)
			res = ToolResult{Text: fmt.Sprintf("工具崩溃：%v", r), IsError: true}
		}
		res.Text = TruncateToolText(res.Text)
		if res.IsError {
			logx.Warnf("agent", "subagent tool %s error took=%v", call.Name, time.Since(start))
		} else {
			logx.Noticef("agent", "subagent tool %s ok took=%v bytes=%d", call.Name, time.Since(start), len(res.Text))
		}
	}()
	// 子代理只执行自己拿到的工具集里的名字：注册表里有但不在本次白名单里的
	// 工具不下发，也不执行。
	spec, ok := specNamed(specs, call.Name)
	if !ok {
		return unimplementedTool(call.Name)
	}
	if executed, ok := a.executeRegistered(ctx, call, skills); ok {
		return executed
	}
	if strings.HasPrefix(call.Name, McpToolPrefix) {
		return a.callMCPTool(ctx, call)
	}
	return unimplementedTool(spec.Name)
}

// callStepLabel 把一次调用写成一行步骤，如「正在读取 main.go」。
func callStepLabel(call *ToolCall) string {
	switch call.Name {
	case "read_file":
		return "正在读取 " + baseNameOf(ArgString(call.Arguments, "path"))
	case "write_file":
		return "正在写入 " + baseNameOf(ArgString(call.Arguments, "path"))
	case "edit_file":
		return "正在修改 " + baseNameOf(ArgString(call.Arguments, "path"))
	case "list_dir":
		return "正在列出目录"
	case "glob":
		return "正在查找文件"
	case "grep":
		return "正在搜索代码"
	case "bash":
		return "正在运行命令"
	case "fetch":
		return "正在访问网页"
	case "skill":
		return "正在加载技能"
	}
	return "正在使用 " + call.Name
}

// baseNameOf 取路径最后一段，用于步骤文案。
func baseNameOf(path string) string {
	path = strings.ReplaceAll(strings.TrimSpace(path), "\\", "/")
	if path == "" {
		return "文件"
	}
	if i := strings.LastIndex(path, "/"); i >= 0 && i+1 < len(path) {
		return path[i+1:]
	}
	return path
}

// setSubagentCallStatus 改一张子代理工具卡的状态并落库。
func (a *App) setSubagentCallStatus(conv *Conversation, m *ChatMessage, round int, call *ToolCall, status ToolStatus, approval string) {
	if part := m.ToolPart(round, call.StreamIndex); part != nil {
		part.Status = status
		part.Approval = approval
	}
	a.persistSubagent(conv, m)
}

// setSubagentCallResult 用结果收尾一张子代理工具卡。
func (a *App) setSubagentCallResult(conv *Conversation, m *ChatMessage, round int, call *ToolCall, res ToolResult) {
	if part := m.ToolPart(round, call.StreamIndex); part != nil {
		part.Status = ToolDone
		if res.IsError {
			part.Status = ToolError
		}
		part.IsError = res.IsError
		part.Result = res.Text
		if part.Result == "" {
			part.Result = "（完成）"
		}
		part.DiffOld, part.DiffNew = res.DiffOld, res.DiffNew
		part.TimedOut = res.TimedOut
	}
	a.persistSubagent(conv, m)
}

// askSubagentApproval 把审批挂到共享通道并等答复；等待期间子代理进入
// waiting，主会话的卡片显示按钮。
func (a *App) askSubagentApproval(ctx context.Context, convID string, round int, call *ToolCall, spec ToolSpec, risk ToolRisk) bool {
	if a.ToolApprover != nil {
		a.setSubagentPending(convID, round, call, risk)
		approved := a.ToolApprover(call, spec)
		a.clearSubagentPending(convID)
		return approved
	}
	if a.Win == nil {
		// 没有窗口就没人能回答；明确记一条日志而不是永久挂住。
		logx.Warnf("agent", "subagent %s tool %s needs approval but there is no window", convID, call.Name)
		return false
	}
	key := SubagentApprovalKey(convID, round, call.StreamIndex)
	ch := make(chan ApprovalChoice, 1)
	a.onMain(func() {
		a.PendingApprovals[key] = ch
		a.setSubagentPendingOnMain(convID, round, call, risk)
		if a.CallActive() {
			a.speakCallNotice("后台工作请求执行一项操作，请在界面确认。")
		}
	})
	select {
	case choice := <-ch:
		a.onMainSync(func() {
			delete(a.PendingApprovals, key)
			a.clearSubagentPendingOnMain(convID)
		})
		if choice == ApprovalAlways {
			a.onMainSync(func() { a.ToolAlways[ApprovalKey(call)] = true })
		}
		return choice != ApprovalDeny
	case <-ctx.Done():
		a.onMainSync(func() {
			delete(a.PendingApprovals, key)
			a.clearSubagentPendingOnMain(convID)
		})
		return false
	}
}

// SubagentApprovalKey 为子代理的审批卡命名，与主会话的键不会撞。
func SubagentApprovalKey(convID string, round, index int) string {
	return fmt.Sprintf("sub:%s:%d:%d", convID, round, index)
}

// ResolveSubagentApproval 回答子代理的审批请求；主会话卡片与子代理页共用。
func (a *App) ResolveSubagentApproval(convID string, round, index int, choice ApprovalChoice) {
	key := SubagentApprovalKey(convID, round, index)
	ch, ok := a.PendingApprovals[key]
	if !ok {
		return
	}
	select {
	case ch <- choice:
	default:
	}
	delete(a.PendingApprovals, key)
	if sub := a.Subagents[convID]; sub != nil {
		sub.Pending = nil
		if sub.Status == SubagentWaiting {
			sub.Status = SubagentRunning
		}
	}
}

// setSubagentPending 在视图线程上记录等待中的审批。
func (a *App) setSubagentPending(convID string, round int, call *ToolCall, risk ToolRisk) {
	a.onMain(func() { a.setSubagentPendingOnMain(convID, round, call, risk) })
}

// setSubagentPendingOnMain 是待审批状态的落地写入，调用方已在线程内。
func (a *App) setSubagentPendingOnMain(convID string, round int, call *ToolCall, risk ToolRisk) {
	sub := a.Subagents[convID]
	if sub == nil {
		return
	}
	sub.Status = SubagentWaiting
	sub.Step = "等待批准：" + call.Name
	sub.Pending = &SubagentApproval{Round: round, Index: call.StreamIndex, Tool: call.Name, Risk: risk.Label()}
}

// clearSubagentPending 清掉等待状态。
func (a *App) clearSubagentPending(convID string) {
	a.onMain(func() { a.clearSubagentPendingOnMain(convID) })
}

// clearSubagentPendingOnMain 是上一行的线程内实现。
func (a *App) clearSubagentPendingOnMain(convID string) {
	sub := a.Subagents[convID]
	if sub == nil {
		return
	}
	sub.Pending = nil
	if sub.Status == SubagentWaiting {
		sub.Status = SubagentRunning
	}
}

// setSubagentStatus 更新状态与当前步骤。
func (a *App) setSubagentStatus(convID string, status SubagentStatus, step string) {
	a.onMain(func() {
		sub := a.Subagents[convID]
		if sub == nil {
			return
		}
		sub.Status = status
		sub.step(step)
	})
}

// setSubagentStep 只更新当前步骤。
func (a *App) setSubagentStep(convID, step string) {
	a.onMain(func() {
		if sub := a.Subagents[convID]; sub != nil {
			sub.step(step)
		}
	})
}

// drainInbox 把主模型注入的干预写成一条用户消息，插在本轮请求之前。
func (a *App) drainInbox(conv *Conversation) {
	var messages []string
	a.onMainSync(func() {
		sub := a.Subagents[conv.ID]
		if sub == nil || len(sub.Inbox) == 0 {
			return
		}
		messages = append(messages, sub.Inbox...)
		sub.Inbox = nil
	})
	for _, text := range messages {
		if strings.TrimSpace(text) == "" {
			continue
		}
		m := conv.Add(ChatUser, text, ChatDone)
		m.Source = "agent-intervention"
		if err := a.storeAppendMessage(conv, m); err != nil {
			logx.Warnf("agent", "subagent %s inbox write: %v", conv.ID, logx.SafeError(err))
		}
		a.setSubagentStep(conv.ID, "收到主代理的补充说明")
	}
}

// finishSubagent 收尾子代理：标记消息状态、落库、汇报给主会话。
func (a *App) finishSubagent(conv *Conversation, m *ChatMessage, err error, conclusion string) {
	status := SubagentDone
	switch {
	case ctxCanceled(err):
		status = SubagentStopped
	case err != nil:
		status = SubagentFailed
	}
	switch status {
	case SubagentStopped:
		m.Status = ChatStopped
	case SubagentFailed:
		m.Status = ChatFailed
		m.Error = err.Error()
	default:
		m.Status = ChatDone
	}
	m.Aggregate()
	a.persistSubagent(conv, m)

	text := strings.TrimSpace(conclusion)
	if text == "" {
		text = strings.TrimSpace(m.Text)
	}
	a.onMain(func() {
		sub := a.Subagents[conv.ID]
		if sub == nil {
			return
		}
		if sub.cancel != nil {
			sub.cancel()
		}
		sub.Pending = nil
		sub.Status = status
		switch status {
		case SubagentDone:
			sub.step("已完成")
		case SubagentStopped:
			sub.step("已停止")
		case SubagentFailed:
			sub.Err = m.Error
			sub.step("失败：" + m.Error)
		}
	})
	logx.Noticef("agent", "subagent finish id=%s agent=%s status=%s text=%d", conv.ID, conv.AgentName, status, len(text))
	if status == SubagentStopped {
		// 用户主动停止的不打扰主线。
		return
	}
	a.deliverReport(conv, text, status)
}

// failSubagent 在循环还没开始时就失败。
func (a *App) failSubagent(convID, reason string) {
	logx.Warnf("agent", "subagent %s failed to start: %s", convID, reason)
	a.onMain(func() {
		if sub := a.Subagents[convID]; sub != nil {
			sub.Status = SubagentFailed
			sub.Err = reason
			sub.step(reason)
		}
	})
}

// deliverReport 把结论作为一条汇报消息写进父会话，并在父会话空闲时触发
// 新一轮。父会话没打开时也要写进数据库：否则用户切回去看不到结论，主模型
// 下一轮也会丢掉这段上下文。
func (a *App) deliverReport(conv *Conversation, conclusion string, status SubagentStatus) {
	if conv.ParentID == "" {
		return
	}
	body := strings.TrimSpace(conclusion)
	if body == "" {
		body = "子代理没有产出结论。"
	}
	if len(body) > subagentReportLimit {
		body = truncateRunes(body, subagentReportLimit) + "\n…（结论过长，已截断，完整内容在子代理会话里）"
	}
	statusTag := "done"
	header := fmt.Sprintf("【子代理 %s 汇报】%s\n\n", conv.AgentName, conv.AgentTask)
	if status == SubagentFailed {
		statusTag = "failed"
		header = fmt.Sprintf("【子代理 %s 失败】%s\n\n", conv.AgentName, conv.AgentTask)
	}
	safeBody := escapeSubagentReportClose(body)
	text := fmt.Sprintf("%s<subagent-report agent=%q status=%q>\n%s\n</subagent-report>", header, conv.AgentName, statusTag, safeBody)

	var live, inCall bool
	a.onMainSync(func() {
		live = a.Chat != nil && a.Chat.ID == conv.ParentID
		inCall = a.CallActive()
	})
	if live {
		a.onMain(func() {
			msg := a.Chat.AddSourced(ChatUser, text, ChatDone, "agent")
			msg.AgentName = conv.AgentName
			msg.AgentConvID = conv.ID
			a.persistMessage(msg)
		})
		logx.Noticef("agent", "report delivered parent=%s child=%s status=%s bytes=%d live=true call=%v", conv.ParentID, conv.ID, status, len(body), inCall)
		if inCall {
			// 通话进行中直接经后台播报队列排队朗读结论，不自动触发 startFollowup
			// 抢占 a.Chat/a.Busy 撞击正在进行的通话。
			a.speakCallNotice(body)
			return
		}
		a.startFollowup()
		return
	}
	// 父会话不在前台：只写数据库。先确认它还在，避免 AppendMessage 的
	// INSERT OR IGNORE 顺手创建一条僵尸会话。
	if a.ChatStore == nil {
		return
	}
	if parent, err := a.ChatStore.ConversationByID(conv.ParentID); err != nil {
		logx.Warnf("agent", "report parent %s lookup: %v", conv.ParentID, logx.SafeError(err))
		return
	} else if parent == nil {
		logx.Warnf("agent", "report parent %s no longer exists, dropping child %s report", conv.ParentID, conv.ID)
		return
	}
	msg := &ChatMessage{
		Role:        ChatUser,
		Text:        text,
		Status:      ChatDone,
		Source:      "agent",
		AgentName:   conv.AgentName,
		AgentConvID: conv.ID,
		CreatedAt:   time.Now().UnixMilli(),
	}
	shelf := &Conversation{ID: conv.ParentID}
	if err := a.ChatStore.AppendMessage(shelf, msg); err != nil {
		logx.Warnf("agent", "report write parent=%s: %v", conv.ParentID, logx.SafeError(err))
		return
	}
	logx.Noticef("agent", "report delivered parent=%s child=%s status=%s bytes=%d live=false", conv.ParentID, conv.ID, status, len(body))
}

// startFollowup 在主会话空闲时自动发起一轮，让主模型读到刚回灌的汇报。忙时
// 什么都不做：汇报已在历史里，下一轮自然带上。
func (a *App) startFollowup() {
	var run func()
	var guard func()
	var convID string
	a.onMain(func() {
		if a.Busy || a.Chat == nil || a.Chat.IsSubagent() {
			return
		}
		turn, ok := a.newTurn(nil, nil)
		if !ok {
			return
		}
		convID = a.Chat.ID
		a.Busy, a.Stopping = true, false
		a.ChatEpoch++
		epoch := a.ChatEpoch
		assistant := a.Chat.Add(ChatAssistant, "", ChatStreaming)
		a.persistMessage(assistant)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		a.StreamCancel = cancel
		a.StreamMsg = assistant
		run = func() { a.runExchange(ctx, epoch, assistant, turn) }
		guard = a.guardTurn(epoch, assistant)
	})
	if run == nil {
		return
	}
	logx.Noticef("agent", "followup turn started conversation=%s", convID)
	if a.Win == nil {
		// 测试没有窗口，同步跑完，调用方可以立刻断言。
		run()
		return
	}
	go func() {
		defer guard()
		run()
	}()
}

// storeAppendMessage 用 store 追加一条消息并回填 ID。
func (a *App) storeAppendMessage(conv *Conversation, m *ChatMessage) error {
	if a.ChatStore == nil {
		return nil
	}
	return a.ChatStore.AppendMessage(conv, m)
}

// persistSubagent 用子代理自己的会话 ID 落库，绝不使用 a.Chat。
func (a *App) persistSubagent(conv *Conversation, m *ChatMessage) {
	if a.ChatStore == nil || m.ID == 0 {
		return
	}
	if err := a.ChatStore.UpdateMessage(conv.ID, m); err != nil {
		logx.Warnf("agent", "subagent %s persist: %v", conv.ID, logx.SafeError(err))
	}
}

// StopSubagent 取消一个在跑的子代理；卡片与子代理页的停止按钮调用它。
func (a *App) StopSubagent(convID string) {
	sub := a.Subagents[convID]
	if sub == nil {
		return
	}
	logx.Noticef("agent", "subagent stop requested id=%s", convID)
	sub.Step = "正在停止"
	if sub.cancel != nil {
		sub.cancel()
	}
}

// stopAllSubagents 取消全部子代理并清空状态；退出与关闭数据库时调用。
// 先收集取消函数并清空 map 再调用 cancel，避免无窗口测试下被唤醒的子代理协程
// 与 delete 并发访问 a.Subagents。
func (a *App) stopAllSubagents() {
	cancels := make([]context.CancelFunc, 0, len(a.Subagents))
	for id, sub := range a.Subagents {
		if sub.cancel != nil {
			cancels = append(cancels, sub.cancel)
		}
		delete(a.Subagents, id)
	}
	for _, cancel := range cancels {
		cancel()
	}
}

// SubagentByID 返回一个子代理的运行状态，供视图读取。
func (a *App) SubagentByID(id string) *Subagent {
	if a.Subagents == nil {
		return nil
	}
	return a.Subagents[id]
}

// AgentStatusTool 是 agent 工具的 status 分支。
func (a *App) AgentStatusTool(id string) ToolResult {
	if strings.TrimSpace(id) == "" {
		return ToolResult{Text: "action=status 需要 id：task 返回的会话标识。", IsError: true}
	}
	sub := a.SubagentByID(id)
	if sub == nil {
		return ToolResult{Text: "没有正在运行的子代理 " + id + "。它可能已经结束，结论会自动回到本对话。", IsError: true}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "子代理 %s（%s）：%s\n任务：%s\n", sub.Name, id, sub.Status, sub.Task)
	if sub.Pending != nil {
		fmt.Fprintf(&b, "正在等待用户批准：%s（%s）\n", sub.Pending.Tool, sub.Pending.Risk)
	}
	if sub.Err != "" {
		fmt.Fprintf(&b, "错误：%s\n", sub.Err)
	}
	if len(sub.Steps) > 0 {
		b.WriteString("最近步骤：\n")
		for _, step := range sub.Steps {
			fmt.Fprintf(&b, "- %s\n", step.Text)
		}
	}
	return ToolResult{Text: strings.TrimSpace(b.String())}
}

// AgentSendTool 是 agent 工具的 send 分支：把干预交给子代理的下一个轮次。
func (a *App) AgentSendTool(id, message string) ToolResult {
	message = strings.TrimSpace(message)
	if message == "" {
		return ToolResult{Text: "action=send 需要 message。", IsError: true}
	}
	sub := a.SubagentByID(id)
	if sub == nil {
		return ToolResult{Text: "没有正在运行的子代理 " + id, IsError: true}
	}
	if !sub.Active() {
		return ToolResult{Text: fmt.Sprintf("子代理 %s 已经结束（%s）", id, sub.Status), IsError: true}
	}
	sub.Inbox = append(sub.Inbox, message)
	sub.step("收到主代理的补充说明")
	return ToolResult{Text: fmt.Sprintf("已交给子代理 %s，它会在下一步开始时读到。", id)}
}

// DefaultAgent 返回 task 未指定 agent 时使用的定义，供测试与手动点名复用。
func (a *App) DefaultAgent() Agent { return a.defaultAgent() }

// AgentByName 按名字查找子代理定义，供测试与手动点名复用。
func (a *App) AgentByName(name string) (Agent, bool) { return a.agentByName(name) }

// SubagentSpecs 返回某个子代理可用的工具集，供测试与设置页复用。
func (a *App) SubagentSpecs(def Agent, planMode bool) []ToolSpec {
	return a.subagentSpecs(def, planMode)
}

// OpenSubagent 把子代理过程放进右栏的一个标签页。它不改动主会话：主对话
// 的消息与进行中的回合都留在原处，关掉标签就回到原来的视图。
//
// 同一个子代理只开一个标签：已经开着就切过去，不再追加。标签标题在打开时
// 定一次，之后子代理改标题也不跟着跳，用户在标签栏里点的是同一样东西。
func (a *App) OpenSubagent(convID string) {
	if convID == "" {
		return
	}
	for i := range a.RailTabs {
		if a.RailTabs[i].Kind == RailTabSubagent && a.RailTabs[i].Sub == convID {
			a.ExplorerOpen = true
			a.RailActive = i
			logx.Verbosef("agent", "focus subagent tab id=%s", convID)
			return
		}
	}
	a.ExplorerOpen = true
	a.RailNextKey++
	tab := RailTab{Key: a.RailNextKey, Kind: RailTabSubagent, Sub: convID}
	tab.subagentLabel = a.subagentTabLabel(convID)
	if cur := a.ActiveRailTab(); cur != nil && cur.Kind == RailTabChooser {
		// 当前是空的选择页：它原地变成子代理标签，不留一张空页。
		cur.Kind, cur.Sub, cur.subagentLabel = RailTabSubagent, convID, tab.subagentLabel
		logx.Noticef("agent", "subagent tab key=%d becomes id=%s", cur.Key, convID)
		return
	}
	a.RailTabs = append(a.RailTabs, tab)
	a.RailActive = len(a.RailTabs) - 1
	logx.Noticef("agent", "open subagent tab key=%d id=%s tabs=%d", tab.Key, convID, len(a.RailTabs))
}

// subagentTabLabel 给子代理标签起标题：优先「名字 · 任务」，取不到会话时
// 退回运行状态里的名字，再退回通用名。
func (a *App) subagentTabLabel(convID string) string {
	name, task := "", ""
	if sub := a.SubagentByID(convID); sub != nil {
		name, task = sub.Name, sub.Task
	}
	if a.ChatStore != nil {
		if conv, err := a.ChatStore.ConversationByID(convID); err == nil && conv != nil {
			if name == "" {
				name = conv.AgentName
			}
			if task == "" {
				task = conv.AgentTask
				if task == "" {
					task = conv.Title
				}
			}
		}
	}
	if name == "" {
		name = "子代理"
	}
	if task == "" {
		return name
	}
	return textutil.TruncateRunes(name+" · "+task, 30)
}

// CloseSubagent 关闭子代理页，回到主对话。
func (a *App) CloseSubagent() {
	if a.SubagentView == "" {
		return
	}
	logx.Noticef("agent", "close subagent view id=%s", a.SubagentView)
	a.SubagentView = ""
	a.FocusComposer = true
}

// SubagentConversationByID 按会话标识加载子代理会话，供右栏标签使用；
// 读不到时返回 nil，由视图显示空态。
func (a *App) SubagentConversationByID(convID string) *Conversation {
	if convID == "" || a.ChatStore == nil {
		return nil
	}
	conv, err := a.ChatStore.ConversationByID(convID)
	if err != nil {
		logx.Warnf("agent", "load subagent %s: %v", convID, logx.SafeError(err))
		return nil
	}
	return conv
}

// SubagentConversation 加载正在查看的子代理会话；没有打开或读取失败时返回
// nil，由视图显示空态。
func (a *App) SubagentConversation() *Conversation {
	return a.SubagentConversationByID(a.SubagentView)
}

// DeleteSubagentConversation 删除一条子代理会话；若它正在运行，先取消再
// 删除，避免有 goroutine 继续往一条不存在的会话里写。
func (a *App) DeleteSubagentConversation(convID string) {
	if convID == "" {
		return
	}
	if sub := a.Subagents[convID]; sub != nil {
		if sub.cancel != nil {
			sub.cancel()
		}
		delete(a.Subagents, convID)
	}
	if a.ChatStore != nil {
		if err := a.ChatStore.DeleteConversation(convID); err != nil {
			a.setChatError(err)
			return
		}
	}
	if a.SubagentView == convID {
		a.SubagentView = ""
	}
	a.ProjectsDirty = true
	logx.Noticef("agent", "deleted subagent conversation id=%s", convID)
}

// agentMentionRe 匹配写法：@explore 找出所有调用点。只在行首、且后面跟
// 空格或结尾时才算点名，避免把邮箱和 @path 当成委派。
var agentMentionRe = regexp.MustCompile(`^@([A-Za-z0-9_.\-]+)(?:\s+|$)`)

// parseAgentMention 拆出开头的 @名字 与剩下的任务正文。
func (a *App) parseAgentMention(text string) (Agent, string, bool) {
	m := agentMentionRe.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return Agent{}, "", false
	}
	def, ok := a.agentByName(m[1])
	if !ok {
		return Agent{}, "", false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), m[0]))
	return def, rest, true
}

// StartAgentFromComposer 用手动点名启动一个子代理：@名字 任务 或
// /agent 名字 任务。它不进入主回合，直接把结论交回主对话。返回是否消费了
// 这份草稿。
func (a *App) StartAgentFromComposer(def Agent, task string) bool {
	if strings.TrimSpace(task) == "" {
		a.addLocalMessage(fmt.Sprintf("请在 `@%s` 后写清要它做什么。", def.Name))
		return true
	}
	if a.Busy {
		a.addLocalMessage("主对话正在回复，等这一轮结束后再委派。")
		return true
	}
	convID, title, _, err := a.SpawnSubagent(def, toolTitleOf(task), task)
	if err != nil {
		a.addLocalMessage("没能启动子代理：" + err.Error())
		return true
	}
	// 主对话里留一条用户可见的记录，说明这次委派，并附上跳转入口。
	a.addLocalMessage(fmt.Sprintf("已把「%s」交给子代理 **%s**，完成后结论会回到这里。", title, def.Name))
	a.ProjectsDirty = true
	logx.Noticef("agent", "manual delegation agent=%s conv=%s", def.Name, convID)
	return true
}

// ParseAgentMention 是 parseAgentMention 的导出形式，供测试与命令复用。
func (a *App) ParseAgentMention(text string) (Agent, string, bool) {
	return a.parseAgentMention(text)
}

// escapeSubagentReportClose 转义子代理正文中可能出现的闭合标签，防止提示注入逃逸隔离块。
func escapeSubagentReportClose(s string) string {
	const tag = "</subagent-report>"
	lower := strings.ToLower(s)
	if !strings.Contains(lower, tag) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	for i := 0; i < len(s); {
		idx := strings.Index(lower[i:], tag)
		if idx < 0 {
			b.WriteString(s[i:])
			break
		}
		b.WriteString(s[i : i+idx])
		b.WriteString("&lt;/subagent-report&gt;")
		i += idx + len(tag)
	}
	return b.String()
}
