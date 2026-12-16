package app

import (
	"fmt"
	"sort"
	"strings"

	"jagent/internal/logx"
)

// SessionRef 是一条可以被 # 引用的会话：标题、ID 与所在工作区。标题是用户
// 在输入框里打出来的引用文本，ID 供模型随后查询内容。
type SessionRef struct {
	ID    string
	Title string
	// Project 是所属项目的显示名；不归属项目时为空。
	Project string
}

// ReferableSessions 返回可以被 # 引用的会话，最近的在前，排除当前会话与
// 子代理会话。侧栏已按更新时间倒序载入，这里沿用它的顺序。
//
// 结果由 LoadProjects 算好，这里只做一层筛选：当前会话会在切会话之后变化，
// 而列表本身不变，所以排除当前会话要现算。
func (a *App) ReferableSessions() []SessionRef {
	if len(a.sessionRefs) == 0 {
		return nil
	}
	out := make([]SessionRef, 0, len(a.sessionRefs))
	for _, ref := range a.sessionRefs {
		if a.Chat != nil && ref.ID == a.Chat.ID {
			continue
		}
		out = append(out, ref)
	}
	return out
}

// rebuildSessionRefs 从侧栏列表重算可引用会话与它们的标题。LoadProjects
// 在换过 a.Projects 与 a.ChatConversations 之后调用它。
func (a *App) rebuildSessionRefs() {
	refs := make([]SessionRef, 0, len(a.ChatConversations))
	seen := make(map[string]bool)
	add := func(conv ConversationSummary, project string) {
		if conv.ID == "" || seen[conv.ID] || conv.ParentID != "" {
			return
		}
		title := strings.TrimSpace(conv.Title)
		if title == "" {
			title = "新对话"
		}
		seen[conv.ID] = true
		refs = append(refs, SessionRef{ID: conv.ID, Title: title, Project: project})
	}
	for _, conv := range a.ChatConversations {
		add(conv, "")
	}
	for _, group := range a.Projects {
		for _, conv := range group.Conversations {
			add(conv, group.Name)
		}
	}
	titles := make([]string, 0, len(refs))
	for _, ref := range refs {
		titles = append(titles, ref.Title)
	}
	a.sessionRefs, a.sessionTitles = refs, titles
}

// SessionTitles 返回可引用会话的标题，供输入框把 # 后带空格的标题整段认出。
// 当前会话不在其中：# 引用自己既没有意义，也会让界面出现一个模型收不到的
// 胶囊——ReferableSessions 已经排除了它，这里必须一致。
func (a *App) SessionTitles() []string {
	if a.Chat == nil || a.Chat.Title == "" {
		return a.sessionTitles
	}
	self := strings.TrimSpace(a.Chat.Title)
	out := make([]string, 0, len(a.sessionTitles))
	for _, title := range a.sessionTitles {
		if title == self {
			continue
		}
		out = append(out, title)
	}
	return out
}

// sessionItems 过滤可引用的会话，标题匹配的排前面，其次按标题前缀。
func (a *App) sessionItems(q string) []CompletionItem {
	refs := a.ReferableSessions()
	type match struct {
		ref  SessionRef
		rank int
	}
	matches := make([]match, 0, len(refs))
	for _, ref := range refs {
		lower := strings.ToLower(ref.Title)
		rank := 0
		switch {
		case q == "":
		case strings.HasPrefix(lower, q):
			rank = 0
		case strings.Contains(lower, q):
			rank = 1
		default:
			continue
		}
		matches = append(matches, match{ref: ref, rank: rank})
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].rank < matches[j].rank })
	items := make([]CompletionItem, 0, len(matches))
	for _, m := range matches {
		detail := m.ref.Project
		if detail == "" {
			detail = "对话"
		}
		items = append(items, CompletionItem{
			Title:    m.ref.Title,
			Detail:   detail,
			Insert:   "#" + m.ref.Title,
			Tag:      SessionTag,
			Category: "会话",
		})
	}
	return items
}

// SessionTag 是输入框里会话引用使用的标记名，界面对它上色并画成胶囊。
const SessionTag = "Session"

// ReferencedSessions 返回这一份草稿里被 # 引用到的会话，按在文本中出现的
// 顺序去重。文本先按标题匹配，再用会话 ID 兜底，让模型拿到的清单与用户看
// 到的胶囊一致。
func (a *App) ReferencedSessions() []SessionRef {
	if a.Doc == nil {
		return nil
	}
	var refs []SessionRef
	for _, name := range a.namedSessionsFromDoc() {
		if ref, ok := a.sessionByTitle(name); ok {
			refs = append(refs, ref)
		}
	}
	return refs
}

// namedSessionsFromDoc 返回草稿里 # 后的标题：优先取带标记的文本段，对手工
// 输入的文本再按纯文本后缀匹配兜底。
func (a *App) namedSessionsFromDoc() []string {
	var names []string
	seen := make(map[string]bool)
	add := func(raw string) {
		name := strings.TrimSpace(strings.TrimLeft(raw, "#"))
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	text := a.Doc.Text()
	for _, run := range text.Runs(0, text.Len()) {
		if run.Attributes.Tag == SessionTag {
			add(run.Text)
		}
	}
	// 手工输入的文本没有标记：按已知标题做后缀匹配，长标题优先，避免
	// 「侧栏」这种短标题抢走「侧栏重构」。切片先拷一份再排序，不依赖
	// SessionTitles 每次是否新建。
	plain := text.PlainText()
	titles := append([]string(nil), a.SessionTitles()...)
	sort.SliceStable(titles, func(i, j int) bool { return len(titles[i]) > len(titles[j]) })
	for _, title := range titles {
		if strings.Contains(plain, "#"+title) {
			add(title)
		}
	}
	return names
}

// sessionByTitle 按标题找一条可引用的会话；标题重复时取最近更新的那条。
func (a *App) sessionByTitle(title string) (SessionRef, bool) {
	title = strings.TrimSpace(title)
	if title == "" {
		return SessionRef{}, false
	}
	for _, ref := range a.ReferableSessions() {
		if ref.Title == title {
			return ref, true
		}
	}
	return SessionRef{}, false
}

// SessionMessageLimit 是单个被引用会话最多送给模型的条数，从最近往前取。
const SessionMessageLimit = 60

// SessionTool 返回一条被引用会话的标题、时间与最近的消息，供模型回答
// 「参考那条会话」这类请求。它只读，不改会话内容。
func (a *App) SessionTool(call *ToolCall) ToolResult {
	var args struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return ToolResult{Text: err.Error(), IsError: true}
	}
	if a.ChatStore == nil {
		return ToolResult{Text: "会话存储还没打开，读不到别的会话。", IsError: true}
	}
	conv, err := a.openReferencedSession(args.ID, args.Title)
	if err != nil {
		return ToolResult{Text: err.Error(), IsError: true}
	}
	logx.Noticef("session", "tool read conversation=%s messages=%d", conv.ID, len(conv.Messages))
	return ToolResult{Text: sessionTranscript(conv, SessionMessageLimit)}
}

// openReferencedSession 按 ID 或标题加载被引用的会话，两种都没给或都找不到
// 时报错。按标题找到多条时返回提示，让模型改用 ID。
func (a *App) openReferencedSession(id, title string) (*Conversation, error) {
	id = strings.TrimSpace(id)
	title = strings.TrimSpace(title)
	if id == "" && title == "" {
		return nil, fmt.Errorf("session 需要 id 或 title")
	}
	if id == "" {
		var matches []SessionRef
		for _, ref := range a.ReferableSessions() {
			if ref.Title == title {
				matches = append(matches, ref)
			}
		}
		switch len(matches) {
		case 0:
			return nil, fmt.Errorf("没有标题为 %q 的会话；先调用 session_list 看可用会话", title)
		case 1:
			id = matches[0].ID
		default:
			return nil, fmt.Errorf("标题 %q 有多条会话，改用 id 指定：%s", title, sessionIDList(matches))
		}
	} else {
		allowed := false
		for _, ref := range a.ReferableSessions() {
			if ref.ID == id {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, fmt.Errorf("会话 %q 不在可引用列表中；先调用 session_list 查看可引用的会话", id)
		}
	}
	conv, err := a.ChatStore.ConversationByID(id)
	if err != nil {
		return nil, err
	}
	if conv == nil {
		return nil, fmt.Errorf("找不到会话 %q", id)
	}
	return conv, nil
}

// sessionIDList 把候选会话拼成「ID（标题）」清单，供报错信息使用。
func sessionIDList(refs []SessionRef) string {
	parts := make([]string, 0, len(refs))
	for _, ref := range refs {
		parts = append(parts, ref.ID+"（"+ref.Title+"）")
	}
	return strings.Join(parts, "、")
}

// sessionTranscript 把一条会话排版成纯文本：标题、时间与最近 limit 条消息。
// 只取文字，不取思考、工具参数与文件内容，避免把无关细节塞进上下文。
func sessionTranscript(conv *Conversation, limit int) string {
	var b strings.Builder
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "新对话"
	}
	fmt.Fprintf(&b, "会话《%s》\n", title)
	if conv.Workspace != "" {
		fmt.Fprintf(&b, "工作区：%s\n", conv.Workspace)
	}
	messages := conv.Messages
	skipped := 0
	if limit > 0 && len(messages) > limit {
		skipped = len(messages) - limit
		messages = messages[skipped:]
	}
	if skipped > 0 {
		fmt.Fprintf(&b, "（较早的 %d 条消息已省略）\n", skipped)
	}
	b.WriteString("\n")
	for _, m := range messages {
		if m == nil || m.Status == ChatFailed || strings.HasPrefix(m.Source, "plugin:") {
			continue
		}
		text := strings.TrimSpace(m.Text)
		if text == "" {
			continue
		}
		switch m.Role {
		case ChatUser:
			b.WriteString("用户：")
		case ChatAssistant:
			b.WriteString("助手：")
		default:
			b.WriteString("系统：")
		}
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

// SessionListTool 列出可被引用的会话，供模型在按标题找不到时挑选正确的
// 标题或 ID。它只读，不加载消息。
func (a *App) SessionListTool(call *ToolCall) ToolResult {
	refs := a.ReferableSessions()
	if len(refs) == 0 {
		return ToolResult{Text: "当前没有别的会话可引用。"}
	}
	var b strings.Builder
	b.WriteString("可引用的会话：\n")
	for _, ref := range refs {
		if ref.Project != "" {
			fmt.Fprintf(&b, "- %s ｜ id=%s ｜ 项目：%s\n", ref.Title, ref.ID, ref.Project)
			continue
		}
		fmt.Fprintf(&b, "- %s ｜ id=%s\n", ref.Title, ref.ID)
	}
	return ToolResult{Text: strings.TrimSpace(b.String())}
}
