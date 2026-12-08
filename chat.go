package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"jagent/internal/chat"
	"jagent/internal/logx"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
)

// 对话领域类型定义在 internal/chat；下面的别名让视图与 agent 继续使用短名。
type (
	chatRole     = chat.Role
	chatStatus   = chat.Status
	partKind     = chat.PartKind
	toolStatus   = chat.ToolStatus
	toolCall     = chat.ToolCall
	chatPart     = chat.Part
	chatMessage  = chat.Message
	conversation = chat.Conversation
)

const (
	chatUser      = chat.RoleUser
	chatAssistant = chat.RoleAssistant
	chatLocal     = chat.RoleLocal

	chatStreaming = chat.StatusStreaming
	chatDone      = chat.StatusDone
	chatStopped   = chat.StatusStopped
	chatFailed    = chat.StatusFailed

	partText     = chat.PartText
	partThinking = chat.PartThinking
	partTool     = chat.PartTool
	partRaw      = chat.PartRaw

	toolPending  = chat.ToolPending
	toolAwaiting = chat.ToolAwaiting
	toolRunning  = chat.ToolRunning
	toolDone     = chat.ToolDone
	toolError    = chat.ToolError
	toolRejected = chat.ToolRejected
)

// newConversation 开始一条空会话。
func newConversation() *conversation { return chat.NewConversation() }

// chatView 是输入卡上方的轮次列表。回复流式输出时它跟随末尾，直到用户
// 向上滚动。
func (a *app) chatView(c *ui.Context) {
	a.ensureMarkdownTheme(c.Theme())
	a.chatList.Key = func(i int) any { return a.chat.Messages[i].Key }
	a.chatList.FollowEnd = true
	a.chatList.FollowAnimation = &ui.Smooth
	ui.List(c, &a.chatList, len(a.chat.Messages), func(i int) {
		a.chatRow(c, a.chat.Messages[i])
	}).Grow(1).Padding(12, 0).Gap(20).Justify(ui.End)
}

// chatRow 让消息在输入卡的宽度内居中。
func (a *app) chatRow(c *ui.Context, m *chatMessage) {
	ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(768).Children(func() {
			switch m.Role {
			case chatUser:
				a.userMessage(c, m)
			case chatLocal:
				a.localMessage(c, m)
			default:
				a.assistantMessage(c, m)
			}
		})
	})
}

// userMessage 是右侧的气泡，下方带有复制与编辑操作。
func (a *app) userMessage(c *ui.Context, m *chatMessage) {
	t := c.Theme()
	tint := float32(0.22)
	if !t.Dark {
		tint = 0.20
	}
	ui.Row(c).FillWidth().Children(func() {
		ui.Spacer(c)
		ui.Column(c).MaxWidth(560).Children(func() {
			ui.Text(c, m.Text).FontSize(textBody).LineHeight(1.5).TextColor(t.Text).
				Padding(9, 14).Radius(18).
				Background(t.Surface.Mix(t.Accent, tint).Alpha(0.88)).
				Border(1, t.Accent.Alpha(0.18)).
				Selectable()
			ui.Row(c).FillWidth().Justify(ui.End).Gap(2).MarginTop(2).Children(func() {
				a.copyAction(c, m)
				a.editAction(c, m)
			})
		})
	})
}

// copyAction 复制消息文本，并短暂显示确认。复制与勾选两个图标叠在一起，
// 用缩放、淡入淡出和模糊互相切换，而不是瞬间换图。
func (a *app) copyAction(c *ui.Context, m *chatMessage) {
	t := c.Theme()
	copied := a.copiedKey == m.Key && a.now.Before(a.copiedAt)
	label := "复制"
	if copied {
		label = "已复制"
		c.After(200 * time.Millisecond)
	}
	b := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(6).
		AlignItems(ui.Center).Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	b.Background(hoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.45)))
	target := float32(0)
	if copied {
		target = 1
	}
	swap := target
	if motionEnabled {
		swap = b.Animate("copy-swap", target, 220*time.Millisecond)
	}
	color := t.TextMuted
	if b.Hovered() {
		color = t.Text
	}
	b.Children(func() {
		box := ui.Box(c).Size(13, 13)
		box.Children(func() {
			copyLayer := ui.Box(c).Absolute().Left(0).Top(0).Size(13, 13).
				Opacity(1 - swap)
			copyLayer.Children(func() {
				appIcon(c, iconCopy, 13, color, b.Hovered())
			})
			checkLayer := ui.Box(c).Absolute().Left(0).Top(0).Size(13, 13).
				Opacity(swap).Scale(0.25+0.75*swap, 0.25+0.75*swap).
				TransformOrigin(6.5, 6.5).Blur((1 - swap) * 4)
			checkLayer.Children(func() {
				appIcon(c, iconCheck, 13, color, b.Hovered())
			})
		})
	})
	b = pressFeedback(b)
	if b.Clicked() {
		a.copyText(m.Text)
		a.copiedKey = m.Key
		a.copiedAt = a.now.Add(1200 * time.Millisecond)
		c.After(200 * time.Millisecond)
	}
}

// editAction 把消息重新载入输入卡。回复进行中禁用编辑，避免把正在回复
// 的对话从底下抽走。
func (a *app) editAction(c *ui.Context, m *chatMessage) {
	b := chatIconAction(c, iconPencil, "编辑", !a.busy)
	if b.Clicked() {
		a.beginEdit(m)
	}
}

// chatIconAction 是气泡下方安静的图标按钮；label 同时用于提示与无障碍。
func chatIconAction(c *ui.Context, icon *ui.SVG, label string, enabled bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(6).
		AlignItems(ui.Center).Label(label).Tooltip(label).Cursor(ui.CursorPointer).Disabled(!enabled)
	b.Background(hoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.45)))
	color := t.TextMuted
	switch {
	case !enabled:
		color = t.TextMuted.Alpha(0.45)
	case b.Hovered():
		color = t.Text
	}
	b.Children(func() {
		appIcon(c, icon, 13, color, enabled && b.Hovered())
	})
	return pressFeedback(b)
}

// chatAction 是行内操作使用的安静文字按钮。
func chatAction(c *ui.Context, label string, enabled bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(6).
		AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer).Disabled(!enabled)
	b.Background(hoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.45)))
	color := t.TextMuted
	switch {
	case !enabled:
		color = t.TextMuted.Alpha(0.45)
	case b.Hovered():
		color = t.Text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(textMeta).FontWeight(500).TextColor(color).SingleLine()
	})
	return pressFeedback(b)
}

// assistantMessage 是模型的回合：上方是思考过程，然后按顺序渲染各部分，
// 不画气泡，让页面直接展示回复本身。
func (a *app) assistantMessage(c *ui.Context, m *chatMessage) {
	t := c.Theme()
	m.EnsureParts()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if strings.TrimSpace(m.Thinking) != "" {
			a.thinkingBlock(c, m)
		}
		// 最后一个文本部分仍在流式输出，更早的轮次都已定型。
		lastText := -1
		for i := range m.Parts {
			if m.Parts[i].Kind == partText {
				lastText = i
			}
		}
		for i := range m.Parts {
			part := &m.Parts[i]
			switch part.Kind {
			case partThinking, partRaw:
				continue
			case partText:
				if part.Text == "" {
					continue
				}
				if m.Status == chatStreaming && i == lastText {
					markdown.Stream(c, part.Text, &a.md)
				} else {
					markdown.View(c, part.Text, &a.md)
				}
			case partTool:
				if part.Tool != nil {
					a.toolCard(c, m, part)
				}
			}
		}
		switch {
		case m.Status == chatFailed:
			a.errorLine(c, m.Error)
		case m.Status == chatStreaming && m.Text == "" && len(m.Parts) == 0:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(14, 14).Label("正在生成回复")
				ui.Text(c, "正在生成回复").FontSize(textSmall).TextColor(t.TextMuted)
			})
		case m.Status == chatStopped && m.Text == "" && len(m.Parts) == 0:
			ui.Text(c, "已停止").FontSize(textSmall).TextColor(t.TextMuted)
		}
	})
}

// localMessage 是应用在会话里的提示，例如斜杠命令打印的帮助。它不属于
// 模型的历史。
func (a *app) localMessage(c *ui.Context, m *chatMessage) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			appIcon(c, iconTerminal, 12, t.TextMuted, false)
			ui.Text(c, "命令").FontSize(textMeta).FontWeight(500).TextColor(t.TextMuted)
		})
		if m.Text != "" {
			if m.Status == chatStreaming {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(12, 12).Label("处理中")
					ui.Text(c, m.Text).FontSize(textSmall).TextColor(t.TextMuted)
				})
			} else {
				markdown.View(c, m.Text, &a.md)
			}
		}
		if m.Status == chatFailed && m.Error != "" {
			a.errorLine(c, m.Error)
		}
	})
}

// thinkingBlock 是回复背后的推理：一个可折叠标题，展开后是比正文更低调
// 的文本，左侧用线条标识。
func (a *app) thinkingBlock(c *ui.Context, m *chatMessage) {
	t := c.Theme()
	head := ui.ButtonBase(c).Height(24).Padding(0, 4).Gap(5).Radius(6).
		AlignItems(ui.Center).AlignSelf(ui.Start).Label("思考过程").Cursor(ui.CursorPointer)
	if head.Hovered() {
		head.Background(t.SurfaceHover.Alpha(0.4))
	}
	head.Children(func() {
		chevron := appIcon(c, iconChevronDown, 11, t.TextMuted, head.Hovered())
		if !m.ThinkingOpen {
			chevron.Rotate(-90)
		}
		ui.Text(c, "思考过程").FontSize(textMeta).FontWeight(500).TextColor(t.TextMuted).SingleLine()
		if thinkingLive(m) {
			ui.Spinner(c).Size(11, 11).Label("正在思考")
		}
	})
	if head.Clicked() {
		m.ThinkingOpen = !m.ThinkingOpen
		a.chatList.HoldPlace()
	}
	if !m.ThinkingOpen {
		return
	}
	ui.Box(c).FillWidth().Padding(0, 0, 0, 10).
		BorderWidth(0, 0, 0, 2).BorderColor(t.Border.Alpha(0.7)).
		MarginTop(2).Children(func() {
		ui.Text(c, m.Thinking).FontSize(textSmall).LineHeight(1.5).
			TextColor(t.TextMuted).Selectable()
	})
}

// thinkingLive 报告模型此刻是否正在推理：它最后写入的是思考部分，且回复
// 仍在流式输出。
func thinkingLive(m *chatMessage) bool {
	if m.Status != chatStreaming || len(m.Parts) == 0 {
		return false
	}
	return m.Parts[len(m.Parts)-1].Kind == partThinking
}

// errorLine 展示失败或空回复，使用上下文圆环将满时的红色。
func (a *app) errorLine(c *ui.Context, message string) {
	if strings.TrimSpace(message) == "" {
		message = "请求失败"
	}
	color := ui.Hex("#dc4b41")
	ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Start).Children(func() {
		appIcon(c, iconCircleAlert, 14, color, false).MarginTop(2)
		ui.Text(c, message).FontSize(textSmall).TextColor(color).Grow(1)
	})
}

// chatErrorBanner 提示数据库不可用；对话仍在内存中可用，但下次启动不会
// 恢复。
func (a *app) chatErrorBanner(c *ui.Context) {
	ui.Row(c).FillWidth().Justify(ui.Center).MarginBottom(8).Children(func() {
		ui.Row(c).FillWidth().MaxWidth(768).Gap(7).AlignItems(ui.Center).
			Padding(8, 12).Radius(radiusCard).Background(ui.RGBA(220, 75, 65, 0.10)).Children(func() {
			appIcon(c, iconCircleAlert, 14, ui.Hex("#dc4b41"), false)
			ui.Text(c, "对话存储不可用："+a.chatError).FontSize(textMeta).
				TextColor(ui.Hex("#dc4b41")).Grow(1)
		})
	})
}

// ensureMarkdownTheme 在每次外观切换时构建一次 Markdown 样式。不能每帧
// 新建主题：视图会比较主题来决定何时重新排版代码块。
func (a *app) ensureMarkdownTheme(t *ui.Theme) {
	if a.mdReady && a.mdDark == t.Dark {
		return
	}
	theme := markdown.DefaultTheme(t)
	theme.FontSize = textBody
	a.md.Theme = theme

	// 工具卡的代码采用卡片的密度，并且换行：命令或输出沿页面纵向阅读，
	// 而不是在卡片内横向滚动。
	tool := markdown.DefaultTheme(t)
	tool.FontSize = textSmall
	a.mdTool.Theme = tool
	a.mdTool.WrapCode = true

	a.mdReady, a.mdDark = true, t.Dark
}

// startExchange 追加用户消息与助手占位消息、写入存储，并运行本轮：
// 流式回复、执行工具、再次流式回复，直到模型完成。
func (a *app) startExchange(text string, namedSkills []string) {
	if a.chat == nil {
		a.chat = newConversation()
	}
	if a.chat.Workspace == "" {
		a.chat.Workspace = a.workspaceRoot
	}
	a.cancelStream()
	a.busy, a.stopping = true, false
	a.streamMsg = nil

	if a.editingKey != 0 {
		a.truncateForEdit(a.editingKey)
		a.editingKey = 0
	}
	for _, m := range a.chat.Messages {
		if m.Role == chatAssistant {
			m.ThinkingOpen = false
		}
	}

	user := a.chat.Add(chatUser, text, chatDone)
	assistant := a.chat.Add(chatAssistant, "", chatStreaming)
	assistant.ThinkingOpen = true

	a.chatEpoch++
	epoch := a.chatEpoch
	a.persistExchange(user, assistant)

	turn, ok := a.newTurn(namedSkills)
	if !ok {
		logx.Eventf("chat", "send conversation=%s: no provider configured", a.chat.ID)
		a.failAssistant(epoch, assistant, "没有可用的模型提供商。请在设置 → 模型里添加提供商和模型。")
		return
	}

	history := a.requestHistory(assistant)
	logx.Noticef("chat", "send conversation=%s provider=%s model=%s level=%d history=%d tools=%d text=%d bytes",
		a.chat.ID, displayProviderName(turn.provider), turn.model.ID, turn.level, len(history), len(turn.tools), len([]byte(text)))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	a.streamCancel = cancel
	a.streamMsg = assistant

	if a.win == nil {
		// 测试不创建窗口就构建视图：此时回合在当前线程运行，点击会在检查
		// 帧之前完成。
		a.runExchange(ctx, epoch, assistant, turn)
		return
	}
	go a.runExchange(ctx, epoch, assistant, turn)
}

// endStream 收尾占位消息：标记完成、停止或出错，并保存回复到达的最后
// 文本。
func (a *app) endStream(epoch int, m *chatMessage, err error) {
	if epoch != a.chatEpoch {
		return
	}
	if a.streamCancel != nil {
		a.streamCancel()
		a.streamCancel = nil
	}
	a.streamMsg = nil
	switch {
	case err == nil:
		if strings.TrimSpace(m.Text) == "" && strings.TrimSpace(m.Thinking) == "" && len(m.Parts) == 0 {
			m.Status = chatFailed
			m.Error = "模型没有返回内容"
		} else {
			m.Status = chatDone
		}
	case errors.Is(err, context.Canceled):
		m.Status = chatStopped
	case errors.Is(err, context.DeadlineExceeded):
		logx.Warnf("chat", "request timeout conversation=%s", a.chat.ID)
		m.Status = chatFailed
		m.Error = "请求超时"
	default:
		m.Status = chatFailed
		m.Error = err.Error()
	}
	a.busy, a.stopping = false, false
	// 停止可能落在调用中途；工具卡不能永远转圈。
	if m.InterruptedTools() {
		m.Aggregate()
	}
	logx.Noticef("chat", "reply conversation=%s status=%s text=%d thinking=%d input=%d cache_read=%d cache_write=%d output=%d error=%q",
		a.chat.ID, m.Status, len(m.Text), len(m.Thinking),
		m.Usage.InputTokens, m.Usage.CacheReadTokens, m.Usage.CacheWriteTokens, m.Usage.OutputTokens, m.Error)
	a.persistMessage(m)
}

// failAssistant 结束一次从未到达提供商的回合。
func (a *app) failAssistant(epoch int, m *chatMessage, message string) {
	if epoch != a.chatEpoch {
		return
	}
	m.Status = chatFailed
	m.Error = message
	a.busy, a.stopping = false, false
	a.streamCancel = nil
	a.streamMsg = nil
	logx.Warnf("chat", "reply conversation=%s failed: %s", a.chat.ID, message)
	a.persistMessage(m)
}

// stop 取消正在运行的请求；取消结果返回时，流会以停止状态收尾。
func (a *app) stop() {
	if !a.busy || a.stopping {
		return
	}
	logx.Noticef("chat", "stop requested conversation=%s", a.chat.ID)
	a.stopping = true
	if a.streamCancel != nil {
		a.streamCancel()
		return
	}
	a.busy, a.stopping = false, false
}

// cancelStream 取消请求但不改动 busy 状态，用于新建对话或退出。
func (a *app) cancelStream() {
	if a.streamCancel != nil {
		a.streamCancel()
		a.streamCancel = nil
	}
}

// settleStreamForReset 取消正在进行的回复并写入停止状态，让被留下的会话
// 不再保留流式中的行。
func (a *app) settleStreamForReset() {
	a.cancelStream()
	if a.streamMsg != nil {
		logx.Noticef("chat", "settle running reply conversation=%s status=%s", a.chat.ID, a.streamMsg.Status)
		if a.streamMsg.Status == chatStreaming {
			a.streamMsg.Status = chatStopped
			a.persistMessage(a.streamMsg)
		}
		a.streamMsg = nil
	}
}

// onMain 在视图线程上运行 fn。
func (a *app) onMain(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	a.win.Update(fn)
}

// onMainSync 在视图线程上运行 fn 并等待完成。goroutine 用它作为投递更新
// 后的屏障，也用于在不与视图竞争的情况下读取应用状态。
func (a *app) onMainSync(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	mygo.RunOnMain(fn)
}

// requestHistory 是下一次请求携带的历史；过滤规则在 internal/chat。
func (a *app) requestHistory(last *chatMessage) []chatMessage {
	if a.chat != nil && strings.TrimSpace(a.chat.Summary) != "" && a.chat.SummaryAt > 0 {
		logx.Verbosef("chat", "history uses summary at=%d bytes=%d", a.chat.SummaryAt, len(a.chat.Summary))
	}
	return chat.RequestHistory(a.chat, last)
}

// beginEdit 把消息文本放回输入卡。再次发送会替换这条消息及其之后的
// 所有内容。
func (a *app) beginEdit(m *chatMessage) {
	if a.busy || a.chat == nil || m.Role != chatUser {
		return
	}
	a.editingKey = m.Key
	a.doc.SetText(richtext.NewText(m.Text))
	n := len([]rune(m.Text))
	a.doc.SetSelection(n, n)
	a.completion = completion{}
	a.focusComposer = true
	logx.Noticef("chat", "edit conversation=%s message=%d text=%d bytes", a.chat.ID, m.Key, len([]byte(m.Text)))
}

// cancelEdit 取消编辑并清空载入的草稿。
func (a *app) cancelEdit() {
	if a.editingKey == 0 {
		return
	}
	a.editingKey = 0
	a.doc.SetText(richtext.NewText(""))
	a.completion = completion{}
	a.focusComposer = true
}

// truncateForEdit 删除被编辑的消息及其之后的内容，内存与数据库中已存储
// 的部分都会移除。
func (a *app) truncateForEdit(key int) {
	index := -1
	for i, m := range a.chat.Messages {
		if m.Key == key {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	from := a.chat.Messages[index]
	logx.Noticef("chat", "replace conversation=%s from message=%d, removing %d messages",
		a.chat.ID, key, len(a.chat.Messages)-index)
	if a.chatStore != nil && from.ID != 0 {
		if err := a.chatStore.DeleteFrom(a.chat.ID, from.ID); err != nil {
			a.setChatError(err)
		}
	}
	// 跨越压缩点编辑会让摘要描述已不存在的文本；丢弃摘要，保留可见
	// 对话。
	if a.chat.SummaryAt > 0 && from.ID != 0 && from.ID <= a.chat.SummaryAt {
		a.chat.Summary, a.chat.SummaryAt = "", 0
		if a.chatStore != nil {
			if err := a.chatStore.SaveSummary(a.chat); err != nil {
				a.setChatError(err)
			}
		}
	}
	a.chat.Messages = a.chat.Messages[:index]
	a.chatEpoch++
}

// persistExchange 一起写入用户回合与助手占位消息。
func (a *app) persistExchange(user, assistant *chatMessage) {
	if a.chatStore == nil {
		return
	}
	if err := a.chatStore.AppendExchange(a.chat, user, assistant); err != nil {
		a.setChatError(err)
		return
	}
	a.clearChatError()
	a.projectsDirty = true
	logx.Infof("chat store", "appended conversation=%s user=%d assistant=%d",
		a.chat.ID, user.ID, assistant.ID)
}

// persistMessage 写入消息最新的文本与状态。
func (a *app) persistMessage(m *chatMessage) {
	if a.chatStore == nil || a.chat == nil || m.ID == 0 {
		return
	}
	if err := a.chatStore.UpdateMessage(a.chat.ID, m); err != nil {
		a.setChatError(err)
		return
	}
	a.clearChatError()
}

// setChatError 让最新的数据库故障保持可见，只记录一次，而不是每个流式
// token 都记录。
func (a *app) setChatError(err error) {
	if err == nil {
		return
	}
	message := err.Error()
	if a.chatError == message {
		return
	}
	a.chatError = message
	logx.Warnf("chat store", "%v", err)
}

// clearChatError 在写入恢复正常后移除提示条。
func (a *app) clearChatError() {
	if a.chatError != "" {
		logx.Noticef("chat store", "recovered")
		a.chatError = ""
	}
}

// copyText 把消息放入剪贴板。
func (a *app) copyText(text string) {
	if a.clipboard != nil {
		a.clipboard(text)
	}
}

// loadChat 打开数据库并恢复最后更新的对话。失败时应用退化为仅内存模式，
// 由提示条说明。
func (a *app) loadChat() {
	store, err := openChatStore(chatDatabaseFile())
	if err != nil {
		a.setChatError(err)
		return
	}
	a.chatStore = store
	conv, err := store.LatestConversation()
	if err != nil {
		a.setChatError(err)
		return
	}
	if conv != nil {
		a.chat = conv
		// 会话所在的文件夹就是当前项目：工具、技能、MCP 根目录、文件树与
		// 终端都从它出发工作。
		if conv.Workspace != "" {
			if !a.setWorkspace(conv.Workspace, false) {
				logx.Warnf("chat store", "workspace %s unavailable, keeping %s", logx.SafePath(conv.Workspace), logx.SafePath(a.workspaceRoot))
				conv.Workspace = a.workspaceRoot
			}
		} else {
			conv.Workspace = a.workspaceRoot
		}
		a.chatError = ""
		a.projectsDirty = true
		logx.Noticef("chat store", "restored conversation=%s workspace=%s messages=%d", conv.ID, logx.SafePath(conv.Workspace), len(conv.Messages))
		return
	}
	if a.chat != nil {
		a.chat.Workspace = a.workspaceRoot
		a.chat.ProjectID = a.projectIDForRoot(a.workspaceRoot)
	}
	a.projectsDirty = true
	logx.Infof("chat store", "no saved conversation")
}

// closeChat 取消流并关闭数据库。仍在进行的回复会以停止状态保存。
func (a *app) closeChat() {
	a.settleStreamForReset()
	a.chatEpoch++
	if a.chatStore != nil {
		if err := a.chatStore.Close(); err != nil {
			logx.Warnf("chat store", "close: %v", err)
		}
		a.chatStore = nil
	}
}

// attachmentMessage 在没有文本可发送时，列出本次发送携带的文件名。文件
// 本身尚未读取。
func attachmentMessage(attachments []attachment) string {
	names := make([]string, len(attachments))
	for i, att := range attachments {
		names[i] = att.name
	}
	return "（附件：" + strings.Join(names, "、") + "）"
}
