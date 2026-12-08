package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
)

// Slash commands run in the app, not in the model. A draft that is exactly a
// known command executes locally; anything else beginning with a slash is
// left to the model, so paths and prose still send.

// parseCommand recognizes a draft that is one known command line.
func parseCommand(text string) (name, arg string, ok bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") || strings.Contains(text, "\n") {
		return "", "", false
	}
	fields := strings.SplitN(text, " ", 2)
	name = strings.ToLower(fields[0])
	for _, command := range commandList {
		if command.Name != name {
			continue
		}
		if len(fields) > 1 {
			arg = strings.TrimSpace(fields[1])
		}
		return name, arg, true
	}
	return "", "", false
}

// runCommand executes a recognized command and reports whether it consumed
// the draft.
func (a *app) runCommand(name, arg string) bool {
	switch name {
	case "/clear":
		a.newChat()
	case "/compact":
		a.startCompact()
	case "/model":
		a.commandModel(arg)
	case "/thinking":
		a.commandThinking(arg)
	case "/plan":
		a.planMode = !a.planMode
		state := "开启"
		if !a.planMode {
			state = "关闭"
		}
		a.addLocalMessage("计划模式已" + state + "。")
	case "/help":
		a.addLocalMessage(helpText())
	case "/tools":
		a.addLocalMessage(a.toolsText())
	case "/mcp":
		a.addLocalMessage(a.mcpStatusText())
	case "/skills":
		a.addLocalMessage(a.skillsText())
	case "/reload":
		a.reloadContext()
	default:
		return false
	}
	return true
}

// commandModel switches to a model by name, or opens the menu without an
// argument.
func (a *app) commandModel(arg string) {
	if arg == "" {
		a.modelOpen = true
		return
	}
	models := a.models()
	for i, m := range models {
		if strings.EqualFold(m.Name, arg) {
			a.setModel(i)
			a.addLocalMessage("已切换到模型 **" + m.Name + "**。")
			return
		}
	}
	for i, m := range models {
		if strings.Contains(strings.ToLower(m.Name), strings.ToLower(arg)) {
			a.setModel(i)
			a.addLocalMessage("已切换到模型 **" + m.Name + "**。")
			return
		}
	}
	names := make([]string, 0, len(models))
	for _, m := range models {
		names = append(names, m.Name)
	}
	a.addLocalMessage("没有找到模型「" + arg + "」。可用模型：" + strings.Join(names, "、"))
}

// commandThinking sets the reasoning effort by name or by number.
func (a *app) commandThinking(arg string) {
	levels := a.currentLevels()
	if len(levels) == 0 {
		a.addLocalMessage("当前模型没有配置推理强度。")
		return
	}
	if arg == "" {
		a.modelOpen = true
		return
	}
	if len(arg) == 1 && arg[0] >= '1' && arg[0] <= '9' {
		if i := int(arg[0] - '1'); i < len(levels) {
			a.setThinkingLevel(i)
			return
		}
	}
	for i, level := range levels {
		if strings.EqualFold(level, arg) {
			a.setThinkingLevel(i)
			return
		}
	}
	a.addLocalMessage("没有找到推理强度「" + arg + "」。可用：" + strings.Join(levels, "、"))
}

func (a *app) setThinkingLevel(i int) {
	a.level = i
	a.levelValue = float64(i)
	a.addLocalMessage(fmt.Sprintf("推理强度已切换到 **%s**。", a.levelName()))
}

// reloadContext rescans skills, AGENTS.md and MCP tools.
func (a *app) reloadContext() {
	a.loadSkills()
	a.loadInstructions()
	servers := 0
	if a.mcp != nil {
		a.mcp.reload(a.mcpServers)
		servers = len(a.mcpServers)
	}
	log.Printf("skill: reloaded %d skills, %d instruction files, %d mcp servers", len(a.skills), len(a.instructions), servers)
	a.addLocalMessage(fmt.Sprintf("已重新加载：%d 个技能、%d 份 AGENTS.md、%d 个 MCP 服务器。",
		len(a.skills), len(a.instructions), servers))
}

// addLocalMessage appends the app's own note to the conversation and stores
// it. It never goes to the model.
func (a *app) addLocalMessage(text string) {
	if a.chat == nil {
		a.chat = newConversation()
	}
	m := a.chat.add(chatLocal, text, chatDone)
	a.section = 0
	if a.chatStore != nil {
		if err := a.chatStore.appendMessage(a.chat, m); err != nil {
			a.setChatError(err)
			return
		}
		a.clearChatError()
	}
}

// helpText is /help's Markdown.
func helpText() string {
	var b strings.Builder
	b.WriteString("## 命令\n\n")
	for _, command := range commandList {
		fmt.Fprintf(&b, "- `%s`：%s\n", command.Name, command.Description)
	}
	b.WriteString("\n在输入框里输入 `/` 打开命令，`$` 选择技能，`@` 引用文件。Enter 发送，Shift+Enter 换行。\n")
	return b.String()
}

// toolsText lists what the next request will carry.
func (a *app) toolsText() string {
	specs := a.toolSpecs(false)
	var b strings.Builder
	b.WriteString("## 工具\n\n")
	for _, spec := range specs {
		mutating := ""
		if spec.Mutating {
			mutating = "（会修改）"
		}
		fmt.Fprintf(&b, "- `%s`%s：%s\n", spec.Name, mutating, spec.Description)
	}
	if len(specs) == 0 {
		b.WriteString("没有可用的工具。")
	}
	return b.String()
}

// skillsText lists the discovered skills and the instruction files.
func (a *app) skillsText() string {
	var b strings.Builder
	b.WriteString("## 技能\n\n")
	if len(a.skills) == 0 {
		b.WriteString("没有找到技能。把 `<技能名>/SKILL.md` 放进项目的 `.agents/skills` 或 `~/.agent/skills`。\n")
	} else {
		for _, s := range a.skills {
			fmt.Fprintf(&b, "- `%s`：%s\n", s.Name, s.Description)
		}
	}
	b.WriteString("\n## AGENTS.md\n\n")
	if len(a.instructions) == 0 {
		b.WriteString("没有加载 AGENTS.md。\n")
	} else {
		for _, file := range a.instructions {
			fmt.Fprintf(&b, "- `%s`（%d 字节）\n", a.toolDisplayPath(file.Path), len(file.Text))
		}
	}
	return b.String()
}

// mcpStatusText is /mcp's Markdown. The manager formats its own status.
func (a *app) mcpStatusText() string {
	if a.mcp == nil || len(a.mcpServers) == 0 {
		return "## MCP\n\n没有配置 MCP 服务器。在设置 → MCP 里添加。\n"
	}
	return a.mcp.statusText()
}

// The compact request has its own prompt and carries no tools: it is one
// summarizer call, not part of the conversation's tool loop.
const compactSystemPrompt = `你是对话摘要器。把用户提供的对话压缩成一段中文摘要，保留：用户目标、已确认的决定、关键事实、文件与代码改动、工具调用及其结果、未完成事项。不要添加对话里没有的内容，不要调用工具，只输出摘要。`

// startCompact asks the model to summarize the conversation so far and
// stores the result as the context prefix for later turns.
func (a *app) startCompact() {
	if a.busy {
		return
	}
	if a.chat == nil || len(a.chat.Messages) < 2 {
		a.addLocalMessage("没有可压缩的对话。")
		return
	}
	provider, model, ok := a.selectedModel()
	if !ok {
		a.addLocalMessage("没有可用的模型提供商。")
		return
	}
	transcript := a.compactTranscript()
	if strings.TrimSpace(transcript) == "" {
		a.addLocalMessage("没有可压缩的对话。")
		return
	}
	summaryAt := a.chat.lastStoredID()
	conv := a.chat
	m := a.chat.add(chatLocal, "正在压缩上下文…", chatStreaming)
	if a.chatStore != nil {
		if err := a.chatStore.appendMessage(a.chat, m); err != nil {
			a.setChatError(err)
		}
	}
	a.busy, a.stopping = true, false
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	a.streamCancel = cancel
	a.streamMsg = m
	level := a.level
	stream := a.stream
	log.Printf("chat: compact conversation=%s history=%d at=%d", a.chat.ID, len(a.chat.Messages), summaryAt)
	run := func() {
		var b strings.Builder
		err := stream(ctx, streamRequest{
			Provider: provider,
			Model:    model,
			Level:    level,
			System:   compactSystemPrompt,
			History:  []chatMessage{{Role: chatUser, Text: transcript}},
		}, func(ev streamEvent) {
			if ev.Kind == streamText {
				b.WriteString(ev.Text)
			}
		})
		a.onMain(func() { a.finishCompact(conv, m, summaryAt, b.String(), err) })
	}
	if a.win == nil {
		run()
		return
	}
	go run()
}

// finishCompact stores the summary or reports why it failed. A result that
// arrives after the user left the conversation is dropped.
func (a *app) finishCompact(conv *conversation, m *chatMessage, summaryAt int64, summary string, err error) {
	if a.streamCancel != nil {
		a.streamCancel()
		a.streamCancel = nil
	}
	a.streamMsg = nil
	if a.chat != conv {
		a.busy, a.stopping = false, false
		return
	}
	a.busy, a.stopping = false, false
	if err != nil {
		m.Status = chatFailed
		m.Error = "压缩失败：" + err.Error()
		a.persistMessage(m)
		log.Printf("chat: compact failed: %v", err)
		return
	}
	summary = strings.TrimSpace(summary)
	if summary == "" {
		m.Status = chatFailed
		m.Error = "模型没有返回摘要。"
		a.persistMessage(m)
		return
	}
	a.chat.Summary = summary
	a.chat.SummaryAt = summaryAt
	if a.chatStore != nil {
		if err := a.chatStore.saveSummary(a.chat); err != nil {
			a.setChatError(err)
		}
	}
	m.Status = chatDone
	m.Text = "已压缩此前对话。后续请求会带上这段摘要：\n\n" + summary
	a.persistMessage(m)
	log.Printf("chat: compact done conversation=%s summary=%d bytes at=%d", a.chat.ID, len(summary), summaryAt)
}

// compactTranscript writes the conversation as a plain transcript for the
// summarizer, with each long message kept to a readable slice.
func (a *app) compactTranscript() string {
	if a.chat == nil {
		return ""
	}
	var b strings.Builder
	for _, m := range a.chat.Messages {
		if m.Role == chatLocal || m.Status == chatFailed {
			continue
		}
		role := "用户"
		if m.Role == chatAssistant {
			role = "助手"
		}
		if text := strings.TrimSpace(m.Text); text != "" {
			fmt.Fprintf(&b, "%s：%s\n\n", role, truncateRunes(text, 6000))
		}
		for _, part := range m.Parts {
			if part.Kind != partTool || part.Tool == nil || part.Tool.Result == "" {
				continue
			}
			fmt.Fprintf(&b, "[工具 %s %s → %s]\n\n",
				part.Tool.Name,
				truncateRunes(part.Tool.Arguments, 500),
				truncateRunes(part.Tool.Result, 1500))
		}
	}
	return strings.TrimSpace(b.String())
}
