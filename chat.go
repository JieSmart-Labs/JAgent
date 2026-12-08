package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
)

// chatRole is who wrote a message.
type chatRole string

const (
	chatUser      chatRole = "user"
	chatAssistant chatRole = "assistant"
	// chatLocal is the app's own output, such as a slash command's help
	// text. It is shown in the conversation but never sent to the model.
	chatLocal chatRole = "local"
)

// chatStatus is where a message stands, mainly the assistant placeholder
// a streaming reply grows in.
type chatStatus string

const (
	chatStreaming chatStatus = "streaming"
	chatDone      chatStatus = "done"
	chatStopped   chatStatus = "stopped"
	chatFailed    chatStatus = "error"
)

// partKind is what one segment of an assistant turn holds: prose, reasoning,
// a tool call, or a provider item passed back verbatim (Responses reasoning).
type partKind string

const (
	partText     partKind = "text"
	partThinking partKind = "thinking"
	partTool     partKind = "tool"
	partRaw      partKind = "raw"
)

// toolStatus follows a tool call through approval and execution.
type toolStatus string

const (
	toolPending  toolStatus = "pending"
	toolAwaiting toolStatus = "awaiting"
	toolRunning  toolStatus = "running"
	toolDone     toolStatus = "done"
	toolError    toolStatus = "error"
	toolRejected toolStatus = "rejected"
)

// toolCall is one function call the model asked for, with its result once
// the app ran it. StreamIndex is where the call sat in this round's stream;
// it is not persisted.
type toolCall struct {
	ID          string          `json:"id,omitempty"`
	ItemID      string          `json:"item_id,omitempty"`
	Name        string          `json:"name"`
	Arguments   string          `json:"arguments,omitempty"`
	Result      string          `json:"result,omitempty"`
	IsError     bool            `json:"is_error,omitempty"`
	Status      toolStatus      `json:"status,omitempty"`
	Annotations map[string]bool `json:"annotations,omitempty"`
	// Approval is the risk label shown while the card waits for an answer.
	Approval    string `json:"-"`
	Expanded    bool   `json:"-"`
	StreamIndex int    `json:"-"`
}

// chatPart is one segment of an assistant turn. Round numbers group the
// segments a single model request produced, which is how history is sent
// back to each protocol.
type chatPart struct {
	Kind      partKind        `json:"kind"`
	Round     int             `json:"round,omitempty"`
	Text      string          `json:"text,omitempty"`
	Signature string          `json:"signature,omitempty"`
	Redacted  bool            `json:"redacted,omitempty"`
	Tool      *toolCall       `json:"tool,omitempty"`
	Raw       json.RawMessage `json:"raw,omitempty"`
}

// chatMessage is one turn of the conversation. Key is the list's stable
// identity; ID is the row in SQLite, zero until the message is stored.
// Parts is the assistant's structured content; Text and Thinking are its
// aggregates for titles, previews and the thinking fold.
type chatMessage struct {
	ID           int64
	Key          int
	Role         chatRole
	Parts        []chatPart
	Text         string
	Thinking     string
	Status       chatStatus
	Error        string
	CreatedAt    int64
	Usage        usageInfo // the turn's tokens across its tool rounds
	thinkingOpen bool
}

// conversation is one thread, restored on launch and kept in SQLite. The
// workspace is the project folder the thread belongs to; several threads
// may share one folder.
type conversation struct {
	ID        string
	Title     string
	Workspace string
	CreatedAt int64
	UpdatedAt int64
	Messages  []*chatMessage
	// Summary is what /compact kept of everything up to SummaryAt; later
	// requests carry it instead of those messages.
	Summary   string
	SummaryAt int64

	nextKey int
}

// newConversation starts an empty thread with an id nothing else uses.
func newConversation() *conversation {
	return &conversation{
		ID:        rand.Text(),
		CreatedAt: time.Now().UnixMilli(),
		nextKey:   1,
	}
}

// add appends a message and gives it the list key.
func (c *conversation) add(role chatRole, text string, status chatStatus) *chatMessage {
	m := &chatMessage{
		Key:       c.nextKey,
		Role:      role,
		Text:      text,
		Status:    status,
		CreatedAt: time.Now().UnixMilli(),
	}
	c.nextKey++
	c.Messages = append(c.Messages, m)
	return m
}

// openLatestThinking folds every thinking but the latest one's, the way a
// loaded conversation reads: only the newest reasoning shows open.
func (c *conversation) openLatestThinking() {
	latest := -1
	for i, m := range c.Messages {
		m.thinkingOpen = false
		if m.Role == chatAssistant && strings.TrimSpace(m.Thinking) != "" {
			latest = i
		}
	}
	if latest >= 0 {
		c.Messages[latest].thinkingOpen = true
	}
}

// lastStoredID is the id of the newest message that has a row, or zero.
func (c *conversation) lastStoredID() int64 {
	for i := len(c.Messages) - 1; i >= 0; i-- {
		if c.Messages[i].ID != 0 {
			return c.Messages[i].ID
		}
	}
	return 0
}

// appendPart adds a part and returns it.
func (m *chatMessage) appendPart(part chatPart) *chatPart {
	m.Parts = append(m.Parts, part)
	return &m.Parts[len(m.Parts)-1]
}

// lastPart returns the newest part of a round and kind, or nil.
func (m *chatMessage) lastPart(round int, kind partKind) *chatPart {
	if len(m.Parts) == 0 {
		return nil
	}
	last := &m.Parts[len(m.Parts)-1]
	if last.Round == round && last.Kind == kind {
		return last
	}
	return nil
}

// toolPart finds a tool part by its stream index within a round.
func (m *chatMessage) toolPart(round, index int) *toolCall {
	for i := range m.Parts {
		part := &m.Parts[i]
		if part.Kind == partTool && part.Round == round && part.Tool != nil && part.Tool.StreamIndex == index {
			return part.Tool
		}
	}
	return nil
}

// ensureParts rebuilds the structured view of a message stored before parts
// existed: its thinking, then its text.
func (m *chatMessage) ensureParts() {
	if len(m.Parts) > 0 {
		return
	}
	if strings.TrimSpace(m.Thinking) != "" {
		m.Parts = append(m.Parts, chatPart{Kind: partThinking, Text: m.Thinking})
	}
	if m.Text != "" || m.Role == chatAssistant {
		m.Parts = append(m.Parts, chatPart{Kind: partText, Text: m.Text})
	}
}

// aggregate refreshes Text and Thinking from the parts.
func (m *chatMessage) aggregate() {
	var text, thinking strings.Builder
	for _, part := range m.Parts {
		switch part.Kind {
		case partText:
			text.WriteString(part.Text)
		case partThinking:
			if !part.Redacted {
				thinking.WriteString(part.Text)
			}
		}
	}
	m.Text = text.String()
	m.Thinking = thinking.String()
}

// interruptedTools settles calls a stop or a crash left mid-flight, so a
// reloaded conversation does not show a spinner forever.
func (m *chatMessage) interruptedTools() bool {
	changed := false
	for i := range m.Parts {
		part := &m.Parts[i]
		if part.Kind != partTool || part.Tool == nil {
			continue
		}
		call := part.Tool
		switch call.Status {
		case toolPending, toolAwaiting, toolRunning:
			call.Status = toolError
			call.IsError = true
			if call.Result == "" {
				call.Result = "已中断。"
			}
			changed = true
		}
	}
	return changed
}

// chatView is the list of turns above the composer. It follows the end
// while a reply streams, until the user scrolls up.
func (a *app) chatView(c *ui.Context) {
	a.ensureMarkdownTheme(c.Theme())
	a.chatList.Key = func(i int) any { return a.chat.Messages[i].Key }
	a.chatList.FollowEnd = true
	a.chatList.FollowAnimation = &ui.Smooth
	ui.List(c, &a.chatList, len(a.chat.Messages), func(i int) {
		a.chatRow(c, a.chat.Messages[i])
	}).Grow(1).Padding(12, 0).Gap(20).Justify(ui.End)
}

// chatRow centers a message in the width the composer takes.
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

// userMessage is the bubble on the right with its copy and edit actions
// underneath.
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

// copyAction copies the message's text and confirms it for a moment.
func (a *app) copyAction(c *ui.Context, m *chatMessage) {
	copied := a.copiedKey == m.Key && a.now.Before(a.copiedAt)
	label := "复制"
	if copied {
		label = "已复制"
		c.After(200 * time.Millisecond)
	}
	b := chatAction(c, label, true)
	if b.Clicked() {
		a.copyText(m.Text)
		a.copiedKey = m.Key
		a.copiedAt = a.now.Add(1200 * time.Millisecond)
		c.After(200 * time.Millisecond)
	}
}

// editAction loads the message back into the composer. Editing is off
// while a reply runs, so the thread is not pulled from under it.
func (a *app) editAction(c *ui.Context, m *chatMessage) {
	b := chatAction(c, "编辑", !a.busy)
	if b.Clicked() {
		a.beginEdit(m)
	}
}

// chatAction is the quiet text button under a bubble.
func chatAction(c *ui.Context, label string, enabled bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(6).
		AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer).Disabled(!enabled)
	color := t.TextMuted
	switch {
	case !enabled:
		color = t.TextMuted.Alpha(0.45)
	case b.Hovered():
		b.Background(t.SurfaceHover.Alpha(0.45))
		color = t.Text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(textMeta).FontWeight(500).TextColor(color).SingleLine()
	})
	return b
}

// assistantMessage is the model's turn: thinking above, then the parts in
// order, with no bubble, so the reply itself is what the page shows.
func (a *app) assistantMessage(c *ui.Context, m *chatMessage) {
	t := c.Theme()
	m.ensureParts()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if strings.TrimSpace(m.Thinking) != "" {
			a.thinkingBlock(c, m)
		}
		// The last text part streams; earlier rounds are settled.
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

// localMessage is the app's own note in the conversation, such as the help
// a slash command prints. It is not part of the model's history.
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

// thinkingBlock is the reasoning behind a reply: a fold header, and when
// open, the text in a quieter voice than the reply, marked by a rule.
func (a *app) thinkingBlock(c *ui.Context, m *chatMessage) {
	t := c.Theme()
	head := ui.ButtonBase(c).Height(24).Padding(0, 4).Gap(5).Radius(6).
		AlignItems(ui.Center).AlignSelf(ui.Start).Label("思考过程").Cursor(ui.CursorPointer)
	if head.Hovered() {
		head.Background(t.SurfaceHover.Alpha(0.4))
	}
	head.Children(func() {
		chevron := appIcon(c, iconChevronDown, 11, t.TextMuted, head.Hovered())
		if !m.thinkingOpen {
			chevron.Rotate(-90)
		}
		ui.Text(c, "思考过程").FontSize(textMeta).FontWeight(500).TextColor(t.TextMuted).SingleLine()
		if m.thinkingLive() {
			ui.Spinner(c).Size(11, 11).Label("正在思考")
		}
	})
	if head.Clicked() {
		m.thinkingOpen = !m.thinkingOpen
		a.chatList.HoldPlace()
	}
	if !m.thinkingOpen {
		return
	}
	ui.Box(c).FillWidth().Padding(0, 0, 0, 10).
		BorderWidth(0, 0, 0, 2).BorderColor(t.Border.Alpha(0.7)).
		MarginTop(2).Children(func() {
		ui.Text(c, m.Thinking).FontSize(textSmall).LineHeight(1.5).
			TextColor(t.TextMuted).Selectable()
	})
}

// thinkingLive reports whether the model is reasoning right now: the last
// part it wrote is a thinking part and the reply is still streaming.
func (m *chatMessage) thinkingLive() bool {
	if m.Status != chatStreaming || len(m.Parts) == 0 {
		return false
	}
	return m.Parts[len(m.Parts)-1].Kind == partThinking
}

// errorLine is a failed or empty reply, in the red the context ring uses
// when the window is nearly full.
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

// chatErrorBanner says the database is unavailable; the thread still
// works in memory, but it will not come back on the next launch.
func (a *app) chatErrorBanner(c *ui.Context) {
	ui.Row(c).FillWidth().Justify(ui.Center).MarginBottom(8).Children(func() {
		ui.Row(c).FillWidth().MaxWidth(768).Gap(7).AlignItems(ui.Center).
			Padding(8, 12).Radius(12).Background(ui.RGBA(220, 75, 65, 0.10)).Children(func() {
			appIcon(c, iconCircleAlert, 14, ui.Hex("#dc4b41"), false)
			ui.Text(c, "对话存储不可用："+a.chatError).FontSize(textMeta).
				TextColor(ui.Hex("#dc4b41")).Grow(1)
		})
	})
}

// ensureMarkdownTheme builds the Markdown look once per appearance. It
// must not allocate a theme every frame: the view compares themes to
// decide when to lay its blocks out again.
func (a *app) ensureMarkdownTheme(t *ui.Theme) {
	if a.mdReady && a.mdDark == t.Dark {
		return
	}
	theme := markdown.DefaultTheme(t)
	theme.FontSize = textBody
	a.md.Theme = theme

	// A tool card's code sits at the card's density, and wraps: a command
	// or its output reads down the page, not sideways inside it.
	tool := markdown.DefaultTheme(t)
	tool.FontSize = textSmall
	a.mdTool.Theme = tool
	a.mdTool.WrapCode = true

	a.mdReady, a.mdDark = true, t.Dark
}

// startExchange appends the user's message and the assistant placeholder,
// stores them, and runs the turn: stream, tools, stream again, until the
// model is done.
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
			m.thinkingOpen = false
		}
	}

	user := a.chat.add(chatUser, text, chatDone)
	assistant := a.chat.add(chatAssistant, "", chatStreaming)
	assistant.thinkingOpen = true

	a.chatEpoch++
	epoch := a.chatEpoch
	a.persistExchange(user, assistant)

	turn, ok := a.newTurn(namedSkills)
	if !ok {
		log.Printf("chat: send conversation=%s: no provider configured", a.chat.ID)
		a.failAssistant(epoch, assistant, "没有可用的模型提供商。请在设置 → 模型里添加提供商和模型。")
		return
	}

	history := a.requestHistory(assistant)
	log.Printf("chat: send conversation=%s provider=%s model=%s level=%d history=%d tools=%d text=%d bytes",
		a.chat.ID, displayProviderName(turn.provider), turn.model.ID, turn.level, len(history), len(turn.tools), len([]byte(text)))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	a.streamCancel = cancel
	a.streamMsg = assistant

	if a.win == nil {
		// Tests build the view without a window: the turn runs here, so a
		// click settles before the frame is checked.
		a.runExchange(ctx, epoch, assistant, turn)
		return
	}
	go a.runExchange(ctx, epoch, assistant, turn)
}

// endStream settles the placeholder: done, stopped, or an error, and
// saves the last text the reply reached.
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
		m.Status = chatFailed
		m.Error = "请求超时"
	default:
		m.Status = chatFailed
		m.Error = err.Error()
	}
	a.busy, a.stopping = false, false
	// A stop can land mid-call; the card must not spin forever.
	if m.interruptedTools() {
		m.aggregate()
	}
	log.Printf("chat: reply conversation=%s status=%s text=%d thinking=%d input=%d cache_read=%d cache_write=%d output=%d error=%q",
		a.chat.ID, m.Status, len(m.Text), len(m.Thinking),
		m.Usage.InputTokens, m.Usage.CacheReadTokens, m.Usage.CacheWriteTokens, m.Usage.OutputTokens, m.Error)
	a.persistMessage(m)
}

// failAssistant ends an exchange that never reached a provider.
func (a *app) failAssistant(epoch int, m *chatMessage, message string) {
	if epoch != a.chatEpoch {
		return
	}
	m.Status = chatFailed
	m.Error = message
	a.busy, a.stopping = false, false
	a.streamCancel = nil
	a.streamMsg = nil
	log.Printf("chat: reply conversation=%s failed: %s", a.chat.ID, message)
	a.persistMessage(m)
}

// stop cancels the running request; the stream settles as stopped when
// its cancellation comes back.
func (a *app) stop() {
	if !a.busy || a.stopping {
		return
	}
	log.Printf("chat: stop requested conversation=%s", a.chat.ID)
	a.stopping = true
	if a.streamCancel != nil {
		a.streamCancel()
		return
	}
	a.busy, a.stopping = false, false
}

// cancelStream cancels a request without touching the busy state, for a
// new chat or a quit.
func (a *app) cancelStream() {
	if a.streamCancel != nil {
		a.streamCancel()
		a.streamCancel = nil
	}
}

// settleStreamForReset cancels the running reply and writes it as stopped,
// so a conversation left behind does not keep a streaming row.
func (a *app) settleStreamForReset() {
	a.cancelStream()
	if a.streamMsg != nil {
		log.Printf("chat: settle running reply conversation=%s status=%s", a.chat.ID, a.streamMsg.Status)
		if a.streamMsg.Status == chatStreaming {
			a.streamMsg.Status = chatStopped
			a.persistMessage(a.streamMsg)
		}
		a.streamMsg = nil
	}
}

// onMain runs fn on the view's thread.
func (a *app) onMain(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	a.win.Update(fn)
}

// onMainSync runs fn on the view's thread and waits for it. A goroutine
// uses it as a barrier after posted updates, and to read app state without
// racing the view.
func (a *app) onMainSync(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	mygo.RunOnMain(fn)
}

// requestHistory is what the next request carries: the conversation before
// last, plus last itself once it has content (a tool round continuing). The
// compacted summary stands in for the messages it covers.
func (a *app) requestHistory(last *chatMessage) []chatMessage {
	out := make([]chatMessage, 0, len(a.chat.Messages))
	if a.chat != nil && strings.TrimSpace(a.chat.Summary) != "" && a.chat.SummaryAt > 0 {
		out = append(out, chatMessage{Role: chatUser, Text: "（此前对话的摘要）\n" + a.chat.Summary})
	}
	for _, m := range a.chat.Messages {
		if m == last {
			if len(last.Parts) > 0 {
				out = append(out, cloneHistoryMessage(last))
			}
			break
		}
		if m.Role == chatLocal || m.Status == chatFailed {
			continue
		}
		if a.chat.SummaryAt > 0 && m.ID != 0 && m.ID <= a.chat.SummaryAt {
			continue
		}
		if m.Role == chatUser {
			if strings.TrimSpace(m.Text) == "" {
				continue
			}
			out = append(out, chatMessage{Role: m.Role, Text: m.Text})
			continue
		}
		if len(m.Parts) == 0 && strings.TrimSpace(m.Text) == "" {
			continue
		}
		out = append(out, cloneHistoryMessage(m))
	}
	return out
}

// cloneHistoryMessage copies a message deeply enough that the request can
// read it on a goroutine while the view keeps mutating the original.
func cloneHistoryMessage(m *chatMessage) chatMessage {
	c := *m
	c.thinkingOpen = false
	c.Parts = make([]chatPart, len(m.Parts))
	for i, part := range m.Parts {
		c.Parts[i] = part
		c.Parts[i].Raw = append(json.RawMessage(nil), part.Raw...)
		if part.Tool != nil {
			tool := *part.Tool
			if part.Tool.Annotations != nil {
				tool.Annotations = make(map[string]bool, len(part.Tool.Annotations))
				for k, v := range part.Tool.Annotations {
					tool.Annotations[k] = v
				}
			}
			c.Parts[i].Tool = &tool
		}
	}
	return c
}

// beginEdit puts the message's text back in the composer. Sending it
// replaces the message and everything after it.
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
	log.Printf("chat: edit conversation=%s message=%d text=%d bytes", a.chat.ID, m.Key, len([]byte(m.Text)))
}

// cancelEdit drops the edit and clears the draft it had loaded.
func (a *app) cancelEdit() {
	if a.editingKey == 0 {
		return
	}
	a.editingKey = 0
	a.doc.SetText(richtext.NewText(""))
	a.completion = completion{}
	a.focusComposer = true
}

// truncateForEdit removes the edited message and everything after it,
// from memory and from the database when it was stored.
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
	log.Printf("chat: replace conversation=%s from message=%d, removing %d messages",
		a.chat.ID, key, len(a.chat.Messages)-index)
	if a.chatStore != nil && from.ID != 0 {
		if err := a.chatStore.deleteFrom(a.chat.ID, from.ID); err != nil {
			a.setChatError(err)
		}
	}
	// Editing across the compacted point makes the summary describe text
	// that no longer exists; drop it and keep the visible thread.
	if a.chat.SummaryAt > 0 && from.ID != 0 && from.ID <= a.chat.SummaryAt {
		a.chat.Summary, a.chat.SummaryAt = "", 0
		if a.chatStore != nil {
			if err := a.chatStore.saveSummary(a.chat); err != nil {
				a.setChatError(err)
			}
		}
	}
	a.chat.Messages = a.chat.Messages[:index]
	a.chatEpoch++
}

// persistExchange writes the user turn and its placeholder together.
func (a *app) persistExchange(user, assistant *chatMessage) {
	if a.chatStore == nil {
		return
	}
	if err := a.chatStore.appendExchange(a.chat, user, assistant); err != nil {
		a.setChatError(err)
		return
	}
	a.clearChatError()
	a.projectsDirty = true
	log.Printf("chat store: appended conversation=%s user=%d assistant=%d",
		a.chat.ID, user.ID, assistant.ID)
}

// persistMessage writes a message's latest text and state.
func (a *app) persistMessage(m *chatMessage) {
	if a.chatStore == nil || a.chat == nil || m.ID == 0 {
		return
	}
	if err := a.chatStore.updateMessage(a.chat.ID, m); err != nil {
		a.setChatError(err)
		return
	}
	a.clearChatError()
}

// setChatError keeps the latest database failure in front of the user,
// logging it once rather than on every streamed token.
func (a *app) setChatError(err error) {
	if err == nil {
		return
	}
	message := err.Error()
	if a.chatError == message {
		return
	}
	a.chatError = message
	log.Printf("chat store: %v", err)
}

// clearChatError takes the banner away once a write has worked again.
func (a *app) clearChatError() {
	if a.chatError != "" {
		log.Printf("chat store: recovered")
		a.chatError = ""
	}
}

// copyText puts a message on the clipboard.
func (a *app) copyText(text string) {
	if a.clipboard != nil {
		a.clipboard(text)
	}
}

// loadChat opens the database and restores the thread updated last. A
// failure leaves the app in memory-only mode, which the banner reports.
func (a *app) loadChat() {
	store, err := openChatStore(chatDatabaseFile())
	if err != nil {
		a.setChatError(err)
		return
	}
	a.chatStore = store
	conv, err := store.latestConversation()
	if err != nil {
		a.setChatError(err)
		return
	}
	if conv != nil {
		a.chat = conv
		// The thread's folder is the active project: tools, skills, MCP
		// roots, the file tree and the terminal all work from it.
		if conv.Workspace != "" {
			if !a.setWorkspace(conv.Workspace, false) {
				log.Printf("chat store: workspace %s unavailable, keeping %s", conv.Workspace, a.workspaceRoot)
				conv.Workspace = a.workspaceRoot
			}
		} else {
			conv.Workspace = a.workspaceRoot
		}
		a.chatError = ""
		a.projectsDirty = true
		log.Printf("chat store: restored conversation=%s workspace=%s messages=%d", conv.ID, conv.Workspace, len(conv.Messages))
		return
	}
	if a.chat != nil {
		a.chat.Workspace = a.workspaceRoot
	}
	a.projectsDirty = true
	log.Printf("chat store: no saved conversation")
}

// closeChat cancels the stream and closes the database. A reply still in
// flight is saved as stopped.
func (a *app) closeChat() {
	a.settleStreamForReset()
	a.chatEpoch++
	if a.chatStore != nil {
		if err := a.chatStore.close(); err != nil {
			log.Printf("chat store: close: %v", err)
		}
		a.chatStore = nil
	}
}

// attachmentMessage names the files a send carries when there is no text
// to send. The files themselves are not read yet.
func attachmentMessage(attachments []attachment) string {
	names := make([]string, len(attachments))
	for i, att := range attachments {
		names[i] = att.name
	}
	return "（附件：" + strings.Join(names, "、") + "）"
}
