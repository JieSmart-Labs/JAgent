package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"jagent/internal/chat"
	"jagent/internal/logx"
	"jagent/internal/prompt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/richtext"
)

// 对话领域类型定义在 internal/chat；下面的别名让视图与 agent 继续使用短名。
type (
	ChatRole     = chat.Role
	ChatStatus   = chat.Status
	PartKind     = chat.PartKind
	ToolStatus   = chat.ToolStatus
	ToolCall     = chat.ToolCall
	ChatPart     = chat.Part
	ChatMessage  = chat.Message
	Conversation = chat.Conversation
	Image        = chat.Image
)

const (
	ChatUser      = chat.RoleUser
	ChatAssistant = chat.RoleAssistant
	ChatLocal     = chat.RoleLocal

	ChatStreaming = chat.StatusStreaming
	ChatDone      = chat.StatusDone
	ChatStopped   = chat.StatusStopped
	ChatFailed    = chat.StatusFailed

	PartText     = chat.PartText
	PartThinking = chat.PartThinking
	PartTool     = chat.PartTool
	PartRaw      = chat.PartRaw

	ToolPending  = chat.ToolPending
	ToolAwaiting = chat.ToolAwaiting
	ToolRunning  = chat.ToolRunning
	ToolDone     = chat.ToolDone
	ToolError    = chat.ToolError
	ToolRejected = chat.ToolRejected
)

// newConversation 开始一条空会话。
func NewConversation() *Conversation { return chat.NewConversation() }

// startExchange 追加用户消息与助手占位消息、写入存储，并运行本轮：
// 流式回复、执行工具、再次流式回复，直到模型完成。refs 是这一轮草稿里
// 被 # 引用的会话，随系统提示交给模型。images 是这一轮随文字发来的图片，
// 存进用户消息，模型在历史里看到它们。
func (a *App) startExchange(text string, namedSkills []string, refs []SessionRef, images []Image) {
	if a.Chat == nil {
		a.Chat = NewConversation()
	}
	if a.Chat.Workspace == "" {
		a.Chat.Workspace = a.WorkspaceRoot
	}
	a.cancelStream()
	a.clearSuggestion()
	a.Busy, a.Stopping = true, false
	a.StreamMsg = nil
	// 每次发送都从第一句工作文案开始轮播。
	a.WorkLine, a.WorkLineAt = 0, time.Time{}

	if a.EditingKey != 0 {
		a.TruncateForEdit(a.EditingKey)
		a.EditingKey = 0
	}
	for _, m := range a.Chat.Messages {
		if m.Role == ChatAssistant {
			m.CloseAllWork()
		}
	}

	user := a.Chat.Add(ChatUser, text, ChatDone)
	user.Images = images
	assistant := a.Chat.Add(ChatAssistant, "", ChatStreaming)

	namedPlugins := a.NamedPluginsFromText(text)
	namedSkills = a.mergePluginSkills(namedSkills, namedPlugins)
	freshSkills := make([]string, 0, len(namedSkills))
	if a.Chat.InjectedSkills == nil {
		a.Chat.InjectedSkills = make(map[string]bool)
	}
	for _, name := range namedSkills {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" || a.Chat.InjectedSkills[key] {
			continue
		}
		a.Chat.InjectedSkills[key] = true
		freshSkills = append(freshSkills, name)
	}
	mentionPrompt := a.PluginMentionPrompt(namedPlugins)
	if rem := prompt.BuildTurnReminder(a.resolveSkills(freshSkills), promptSessions(refs), mentionPrompt); rem != "" {
		user.Reminder = rem
	}

	a.ChatEpoch++
	epoch := a.ChatEpoch
	a.persistExchange(user, assistant)

	// 保持 req.System 会话内静态恒定以命中 Prompt Cache：将单轮的 $技能、#引用会话、
	// @插件说明放进当轮用户消息的 <system-reminder> 块，同会话已注入的技能按名去重。
	turn, ok := a.newTurn(nil, nil)
	if !ok {
		logx.Eventf("chat", "send conversation=%s: no provider configured", a.Chat.ID)
		a.failAssistant(epoch, assistant, "没有可用的模型提供商。请在设置 → 模型里添加提供商和模型。")
		return
	}

	history := a.RequestHistory(assistant)
	logx.Noticef("chat", "send conversation=%s provider=%s model=%s level=%d history=%d tools=%d text=%d bytes",
		a.Chat.ID, DisplayProviderName(turn.provider), turn.model.ID, turn.level, len(history), len(turn.tools), len([]byte(text)))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	a.StreamCancel = cancel
	a.StreamMsg = assistant

	if a.Win == nil {
		// 测试不创建窗口就构建视图：此时回合在当前线程运行，点击会在检查
		// 帧之前完成。
		func() {
			defer a.guardTurn(epoch, assistant)()
			a.runExchange(ctx, epoch, assistant, turn)
		}()
		return
	}
	go func() {
		defer a.guardTurn(epoch, assistant)()
		a.runExchange(ctx, epoch, assistant, turn)
	}()
}

// endStream 收尾占位消息：标记完成、停止或出错，并保存回复到达的最后
// 文本。
func (a *App) EndStream(epoch int, m *ChatMessage, err error) {
	if epoch != a.ChatEpoch {
		return
	}
	a.clearSuggestion()
	if a.StreamCancel != nil {
		a.StreamCancel()
		a.StreamCancel = nil
	}
	a.StreamMsg = nil
	switch {
	case err == nil:
		if !m.HasVisibleContent() {
			m.Status = ChatFailed
			m.Error = "模型没有返回内容"
		} else {
			m.Status = ChatDone
		}
	case errors.Is(err, context.Canceled):
		m.Status = ChatStopped
	case errors.Is(err, context.DeadlineExceeded):
		logx.Warnf("chat", "request timeout conversation=%s", a.Chat.ID)
		m.Status = ChatFailed
		m.Error = "请求超时"
	default:
		m.Status = ChatFailed
		m.Error = err.Error()
	}
	a.Busy, a.Stopping = false, false
	m.MarkStreamEnd()
	// 停止可能落在调用中途；工具卡不能永远转圈。
	if m.InterruptedTools() {
		m.Aggregate()
	}
	logx.Noticef("chat", "reply conversation=%s status=%s text=%d thinking=%d input=%d cache_read=%d cache_write=%d output=%d error=%q",
		a.Chat.ID, m.Status, len(m.Text), len(m.Thinking),
		m.Usage.InputTokens, m.Usage.CacheReadTokens, m.Usage.CacheWriteTokens, m.Usage.OutputTokens, m.Error)
	a.persistMessage(m)
	if m.Status == ChatDone {
		a.startSuggestion(m)
	}
}

// failAssistant 结束一次从未到达提供商的回合。
func (a *App) failAssistant(epoch int, m *ChatMessage, message string) {
	if epoch != a.ChatEpoch {
		return
	}
	m.Status = ChatFailed
	m.Error = message
	a.Busy, a.Stopping = false, false
	a.StreamCancel = nil
	a.StreamMsg = nil
	logx.Warnf("chat", "reply conversation=%s failed: %s", a.Chat.ID, message)
	a.persistMessage(m)
}

// stop 取消正在运行的请求；取消结果返回时，流会以停止状态收尾。
func (a *App) Stop() {
	if !a.Busy || a.Stopping {
		return
	}
	logx.Noticef("chat", "stop requested conversation=%s", a.Chat.ID)
	a.Stopping = true
	if a.StreamCancel != nil {
		a.StreamCancel()
		return
	}
	a.Busy, a.Stopping = false, false
}

// cancelStream 取消请求但不改动 busy 状态，用于新建对话或退出。
func (a *App) cancelStream() {
	if a.StreamCancel != nil {
		a.StreamCancel()
		a.StreamCancel = nil
	}
}

// settleStreamForReset 取消正在进行的回复并写入停止状态，让被留下的会话
// 不再保留流式中的行。
func (a *App) settleStreamForReset() {
	a.cancelStream()
	if a.StreamMsg != nil {
		logx.Noticef("chat", "settle running reply conversation=%s status=%s", a.Chat.ID, a.StreamMsg.Status)
		if a.StreamMsg.Status == ChatStreaming {
			a.StreamMsg.Status = ChatStopped
			a.persistMessage(a.StreamMsg)
		}
		a.StreamMsg = nil
	}
}

// onMain 在视图线程上运行 fn。fn 里的 panic 会在这里被拦下：它跑在 mygo
// 的主循环回调里，未恢复的 panic 会直接结束进程。
//
// 没有窗口时（测试、启动早期）mygo 没有主循环可投递，回调直接在调用方的
// 协程执行。调用方因此必须保证此时没有其他协程在读应用状态，否则会与视图
// 线程等价的东西竞争；生产路径总有窗口。
func (a *App) onMain(fn func()) {
	guarded := func() {
		defer a.Guard("ui", "视图更新")()
		fn()
	}
	if a.Win == nil {
		guarded()
		return
	}
	a.Win.Update(guarded)
}

// onMainSync 在视图线程上运行 fn 并等待完成。goroutine 用它作为投递更新
// 后的屏障，也用于在不与视图竞争的情况下读取应用状态。fn 的 panic 同样
// 在这里拦下，否则 RunOnMain 的阻塞调用会让 panic 变成进程退出。
func (a *App) onMainSync(fn func()) {
	guarded := func() {
		defer a.Guard("ui", "视图同步更新")()
		fn()
	}
	if a.Win == nil {
		guarded()
		return
	}
	mygo.RunOnMain(guarded)
}

// chatCloneMessage 深拷贝一条消息，供后台请求读取，避免与视图竞争。
func chatCloneMessage(m *ChatMessage) ChatMessage { return chat.CloneMessage(m) }

// requestHistory 是下一次请求携带的历史；过滤规则在 internal/chat。
func (a *App) RequestHistory(last *ChatMessage) []ChatMessage {
	if a.Chat != nil && strings.TrimSpace(a.Chat.Summary) != "" && a.Chat.SummaryAt > 0 {
		logx.Verbosef("chat", "history uses summary at=%d bytes=%d", a.Chat.SummaryAt, len(a.Chat.Summary))
	}
	return chat.RequestHistory(a.Chat, last)
}

// beginEdit 把消息文本放回输入卡。再次发送会替换这条消息及其之后的
// 所有内容。
func (a *App) BeginEdit(m *ChatMessage) {
	if a.Busy || a.Chat == nil || m.Role != ChatUser {
		return
	}
	a.clearSuggestion()
	a.EditingKey = m.Key
	a.Doc.SetText(richtext.NewText(m.Text))
	n := len([]rune(m.Text))
	a.Doc.SetSelection(n, n)
	a.Completion = Completion{}
	// 编辑带图的消息时把图带回附件行：改完再发仍带着同一批图，而不是
	// 悄悄丢图只重发文字。
	a.Attachments = nil
	for _, img := range m.Images {
		encoded, err := base64.StdEncoding.DecodeString(img.Data)
		if err != nil {
			logx.Warnf("chat", "edit image decode: %v", logx.SafeError(err))
			continue
		}
		a.Attachments = append(a.Attachments, Attachment{
			ID:      a.NextAttachID,
			Name:    img.Name,
			Kind:    AttachImage,
			Thumb:   decodeAttachmentThumb(encoded),
			Media:   img.Media,
			Encoded: []byte(img.Data),
		})
		a.NextAttachID++
	}
	a.FocusComposer = true
	logx.Noticef("chat", "edit conversation=%s message=%d text=%d bytes images=%d",
		a.Chat.ID, m.Key, len([]byte(m.Text)), len(a.Attachments))
}

// cancelEdit 取消编辑并清空载入的草稿。
func (a *App) CancelEdit() {
	if a.EditingKey == 0 {
		return
	}
	a.EditingKey = 0
	a.Doc.SetText(richtext.NewText(""))
	a.Completion = Completion{}
	a.FocusComposer = true
}

// truncateForEdit 删除被编辑的消息及其之后的内容，内存与数据库中已存储
// 的部分都会移除。
func (a *App) TruncateForEdit(key int) {
	index := -1
	for i, m := range a.Chat.Messages {
		if m.Key == key {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	from := a.Chat.Messages[index]
	logx.Noticef("chat", "replace conversation=%s from message=%d, removing %d messages",
		a.Chat.ID, key, len(a.Chat.Messages)-index)
	if a.ChatStore != nil && from.ID != 0 {
		if err := a.ChatStore.DeleteFrom(a.Chat.ID, from.ID); err != nil {
			a.setChatError(err)
		}
	}
	// 跨越压缩点编辑会让摘要描述已不存在的文本；丢弃摘要，保留可见
	// 对话。
	if a.Chat.SummaryAt > 0 && from.ID != 0 && from.ID <= a.Chat.SummaryAt {
		a.Chat.Summary, a.Chat.SummaryAt = "", 0
		if a.ChatStore != nil {
			if err := a.ChatStore.SaveSummary(a.Chat); err != nil {
				a.setChatError(err)
			}
		}
	}
	a.Chat.Messages = a.Chat.Messages[:index]
	chat.RebuildInjectedSkills(a.Chat)
	a.Diffs = nil
	a.ChatEpoch++
}

// persistExchange 一起写入用户回合与助手占位消息。
func (a *App) persistExchange(user, assistant *ChatMessage) {
	if a.ChatStore == nil {
		return
	}
	if err := a.ChatStore.AppendExchange(a.Chat, user, assistant); err != nil {
		a.setChatError(err)
		return
	}
	a.clearChatError()
	a.ProjectsDirty = true
	logx.Infof("chatstore", "appended conversation=%s user=%d assistant=%d",
		a.Chat.ID, user.ID, assistant.ID)
}

// persistMessage 写入消息最新的文本与状态。
func (a *App) persistMessage(m *ChatMessage) {
	if a.ChatStore == nil || a.Chat == nil || m.ID == 0 {
		return
	}
	if err := a.ChatStore.UpdateMessage(a.Chat.ID, m); err != nil {
		a.setChatError(err)
		return
	}
	a.clearChatError()
}

// setChatError 让最新的数据库故障保持可见，只记录一次，而不是每个流式
// token 都记录。
func (a *App) setChatError(err error) {
	if err == nil {
		return
	}
	message := err.Error()
	if a.ChatError == message {
		return
	}
	a.ChatError = message
	logx.Warnf("chatstore", "%v", logx.SafeError(err))
}

// clearChatError 在写入恢复正常后移除提示条。
func (a *App) clearChatError() {
	if a.ChatError != "" {
		logx.Noticef("chatstore", "recovered")
		a.ChatError = ""
	}
}

// copyText 把消息放入剪贴板。
func (a *App) CopyText(text string) {
	if a.Clipboard != nil {
		a.Clipboard(text)
	}
}

// loadChat 打开会话存储并开始一条空会话。启动不恢复上次会话的内容，但沿用
// 上次退出时所在的项目：偏好里保存过工作区就用它（退出时必写），没有保存过
// 位置时退回数据库里最新主会话的目录与项目，避免升级后落回启动目录。读取
// 最新会话只取摘要，不载入消息；存储打不开时应用退化为仅内存模式，由提示条
// 说明。
func (a *App) loadChat() {
	store, err := OpenChatStore(ChatDatabaseFile())
	if err != nil {
		a.setChatError(err)
		return
	}
	a.ChatStore = store
	a.ChatError = ""
	// 先迁移旧会话的沙箱，再开新会话：迁移会改写当前会话的工作区，顺序反了
	// 会让刚开的新会话被旧逻辑覆盖。
	a.MigrateChatWorkspaces()
	projectID := a.inheritLaunchProject(store)
	// 启动沿用上次的位置：项目会话直接在项目选项卡下开会话，归属与工作区
	// 一起落在项目里；没有可继承的项目时开一条聊天会话，落在自己的沙箱。
	if projectID != "" {
		a.Section = SidebarProject
	}
	a.NewChat()
	if projectID != "" && a.Chat.ProjectID != projectID {
		// 项目列表还没载入时 NewChat 找不到目标项目，这里补上归属与目录。
		if project, err := store.ProjectByID(projectID); err != nil {
			logx.Warnf("chatstore", "lookup launch project %q: %v", projectID, logx.SafeError(err))
		} else if project != nil && a.SetWorkspace(project.Root, true) {
			a.Chat.ProjectID = project.ID
			a.Chat.Workspace = project.Root
		}
	}
	a.ProjectsDirty = true
	logx.Noticef("chatstore", "started new conversation=%s workspace=%s project=%s",
		a.Chat.ID, logx.SafePath(a.Chat.Workspace), a.Chat.ProjectID)
}

// inheritLaunchProject 决定启动时新会话的项目位置。偏好保存的工作区可用时
// 工作区已经切过去，按目录推导项目即可；只有没保存过位置（或保存的目录已
// 失效）才退回最后一条主会话的项目与目录。返回继承到的项目 ID，空表示交给
// NewChat 按当前工作区推导。
func (a *App) inheritLaunchProject(store *ChatStore) string {
	if a.SavedWorkspace != "" && filepath.Clean(a.SavedWorkspace) == filepath.Clean(a.WorkspaceRoot) {
		return ""
	}
	// 列出未归档会话不载入消息；跳过子代理会话，只认用户看到的最后一条。
	list, err := store.ListConversations()
	if err != nil {
		logx.Warnf("chatstore", "list conversations for launch project: %v", logx.SafeError(err))
		return ""
	}
	for _, conv := range list {
		if conv.ParentID != "" {
			continue
		}
		workspace, projectID := conv.Workspace, ""
		if conv.ProjectID != "" {
			if project, err := store.ProjectByID(conv.ProjectID); err != nil {
				logx.Warnf("chatstore", "lookup project %q: %v", conv.ProjectID, logx.SafeError(err))
			} else if project != nil {
				workspace, projectID = project.Root, project.ID
			}
		}
		if workspace == "" {
			workspace = a.WorkspaceRoot
		}
		if !a.SetWorkspace(workspace, false) {
			logx.Warnf("chatstore", "launch workspace %s unavailable, keeping %s", logx.SafePath(workspace), logx.SafePath(a.WorkspaceRoot))
			return ""
		}
		return projectID
	}
	return ""
}

// closeChat 取消流并关闭数据库。仍在进行的回复会以停止状态保存。
func (a *App) closeChat() {
	a.stopAllSubagents()
	a.settleStreamForReset()
	a.ChatEpoch++
	if a.ChatStore != nil {
		if err := a.ChatStore.Close(); err != nil {
			logx.Warnf("chatstore", "close: %v", logx.SafeError(err))
		}
		a.ChatStore = nil
	}
}

// attachmentMessage 在没有文本可发送时，列出本次发送携带的文件名。文件
// 本身尚未读取；但从代码视图挑出来的片段不用等这句，appendAttachedSnippets
// 已经把正文带上了。图片走视觉内容块，同样不列名字。
func attachmentMessage(attachments []Attachment) string {
	names := make([]string, 0, len(attachments))
	for _, att := range attachments {
		if att.Snippet != "" || att.Kind == AttachImage {
			continue
		}
		names = append(names, att.Name)
	}
	if len(names) == 0 {
		return ""
	}
	return "（附件：" + strings.Join(names, "、") + "）"
}

// appendAttachedSnippets 把附件里带正文的代码片段拼到消息后面，每段带文件
// 名与行号范围，围在围栏代码块里。没有片段时原样返回 text。
func appendAttachedSnippets(text string, attachments []Attachment) string {
	var b strings.Builder
	b.WriteString(text)
	for _, att := range attachments {
		if att.Snippet == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "`%s` 第 %d–%d 行：\n\n", att.Name, att.LineFrom, att.LineTo)
		lang := strings.TrimPrefix(strings.ToLower(filepath.Ext(att.Name)), ".")
		b.WriteString("```" + lang + "\n")
		b.WriteString(att.Snippet)
		if !strings.HasSuffix(att.Snippet, "\n") {
			b.WriteString("\n")
		}
		b.WriteString("```")
	}
	return b.String()
}
