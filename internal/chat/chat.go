// Package chat 定义对话的领域模型：会话、消息、内容片段、工具调用与用量。
//
// 这些类型不依赖 UI。internal/ui 的视图、internal/store 的持久化与 internal/llm
// 的请求编码共用同一套结构；字段可跨包读写，内部计数由方法维护。
package chat

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Role 是消息的作者。
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	// RoleLocal 是应用自己的输出，例如斜杠命令的帮助文本。它显示在对话里，
	// 但从不发给模型。
	RoleLocal Role = "local"
)

// Status 是消息的状态，主要是流式回复占位符的状态。
type Status string

const (
	StatusStreaming Status = "streaming"
	StatusDone      Status = "done"
	StatusStopped   Status = "stopped"
	StatusFailed    Status = "error"
)

// PartKind 是助手回合中一个片段的类型：正文、思考、工具调用，或按原样
// 回传的提供商条目（Responses 的 reasoning）。
type PartKind string

const (
	PartText     PartKind = "text"
	PartThinking PartKind = "thinking"
	PartTool     PartKind = "tool"
	PartRaw      PartKind = "raw"
)

// ToolStatus 跟随工具调用经过审批与执行。
type ToolStatus string

const (
	ToolPending  ToolStatus = "pending"
	ToolAwaiting ToolStatus = "awaiting"
	ToolRunning  ToolStatus = "running"
	ToolDone     ToolStatus = "done"
	ToolError    ToolStatus = "error"
	ToolRejected ToolStatus = "rejected"
)

// ToolCall 是模型要求的一次函数调用及其结果。StreamIndex 是它在当前轮
// 流里的位置，不持久化。
type ToolCall struct {
	ID          string          `json:"id,omitempty"`
	ItemID      string          `json:"item_id,omitempty"`
	Name        string          `json:"name"`
	Arguments   string          `json:"arguments,omitempty"`
	Result      string          `json:"result,omitempty"`
	IsError     bool            `json:"is_error,omitempty"`
	Status      ToolStatus      `json:"status,omitempty"`
	Annotations map[string]bool `json:"annotations,omitempty"`
	// DiffOld 与 DiffNew 是文件类工具执行前后的文本，只供界面展示差异；
	// 任何协议的历史编码都不读取它们。超过工具侧上限时为空。
	DiffOld string `json:"diff_old,omitempty"`
	DiffNew string `json:"diff_new,omitempty"`
	// ChildID 是 task 工具启动的子代理会话标识，供卡片跳转与重启后找回；
	// 其他工具为空。
	ChildID string `json:"child_id,omitempty"`
	// Approval 是卡片等待回答时显示的风险标签。
	Approval    string `json:"-"`
	Expanded    bool   `json:"-"`
	StreamIndex int    `json:"-"`
	// TimedOut 表示这是一条跑满超时被杀的长跑命令（开发服务器、监听、
	// tail -f 一类）：主线程不会等它跑完，它本来也没有「跑完」这个终点。
	// 它随消息一起落库，否则重启后字段回到 false，那条命令又会冒进状态胶囊；
	// 但任何协议的历史编码都不读它，模型看不到。
	TimedOut bool `json:"timed_out,omitempty"`
}

// Image 是用户随消息发来的一张图片。Data 是 base64 编码的图片正文，Media
// 是它的 MIME 类型（image/png 或 image/jpeg）。图片与消息一起存在数据库里，
// 会话换机器也带得走图片，模型在每次请求的历史里都能重新看到它。
type Image struct {
	Name  string `json:"name,omitempty"`
	Media string `json:"media"`
	Data  string `json:"data"`
}

// Part 是助手回合中的一个片段。Round 把一次模型请求产生的片段分组，历史
// 编码按它还原每个协议的轮次结构。
type Part struct {
	Kind      PartKind        `json:"kind"`
	Round     int             `json:"round,omitempty"`
	Text      string          `json:"text,omitempty"`
	Signature string          `json:"signature,omitempty"`
	Redacted  bool            `json:"redacted,omitempty"`
	Tool      *ToolCall       `json:"tool,omitempty"`
	Raw       json.RawMessage `json:"raw,omitempty"`
}

// Message 是对话的一轮。Key 是列表的稳定身份；ID 是 SQLite 行号，存库前
// 为零。Parts 是助手的结构化内容；Text 与 Thinking 是给标题、预览和思考
// 折叠用的聚合值。Images 是用户这一轮发来的图片，按发送顺序排列。
type Message struct {
	ID        int64
	Key       int
	Role      Role
	Parts     []Part
	Images    []Image
	Text      string
	Thinking  string
	Status    Status
	Error     string
	CreatedAt int64
	Usage     UsageInfo
	// StreamStartedAt、StreamEndedAt 与 StreamTokens 是流式速率的统计量：
	// 起点是首个正文到达的时刻，终点是流结束的时刻，StreamTokens 是正文
	// 折算的 token 数。三者只在内存里用，不落库。
	StreamStartedAt time.Time
	StreamEndedAt   time.Time
	StreamTokens    int
	// ThinkingOpen 与 WorkOpen 是视图状态，按片段下标记账（Parts 只追加，
	// 下标在一帧内稳定），不落库。键缺失表示收起。
	ThinkingOpen map[int]bool
	WorkOpen     map[int]bool
	// Source 标记消息的来源。空值是用户自己写的；"agent" 表示这条是子代理
	// 的汇报，角色仍是 user（让它进入请求历史），界面据此画成汇报卡。
	Source string
	// AgentName 是汇报消息对应的子代理名，供界面显示。
	AgentName string
	// AgentConvID 是汇报消息对应的子代理会话，供界面跳转。
	AgentConvID string
	// Reminder 是宿主为该轮用户消息注入的 <system-reminder> 上下文（如 $技能、
	// #会话引用、@插件说明）。仅随请求历史发给模型，不渲染在界面气泡中，
	// 从而保持 req.System 跨轮恒定以命中 Prompt Cache 且次轮不失忆。
	Reminder string
}

// Conversation 是一条会话，启动时恢复并保存在 SQLite。Workspace 是会话
// 工作所在的文件夹，多个会话可以共享一个文件夹；ProjectID 是显式项目的
// 主键，为空表示这条会话不归属任何项目，显示在侧栏的「对话」分组。
type Conversation struct {
	ID        string
	Title     string
	Workspace string
	ProjectID string
	// InjectedSkills 记录本会话已通过 <system-reminder> 注入过正文的技能名（小写），
	// 避免同会话多次 $ 点名重复塞入 64KB 正文。
	InjectedSkills map[string]bool
	Archived       bool
	// Permission 是这条会话最后选择的审批模式下标；切换回会话或重启后
	// 恢复，因此每个会话各自保留自己的选择。
	Permission int
	CreatedAt  int64
	UpdatedAt  int64
	Messages   []*Message
	// Summary 是 /compact 为 SummaryAt 之前的内容保留的摘要；后续请求用
	// 它代替那些消息。
	Summary   string
	SummaryAt int64
	// ParentID、AgentName、AgentType 与 AgentTask 只在子代理会话上有值：
	// ParentID 指向发起它的会话，其余三个描述这个子代理。主会话这四个字段
	// 都为空。
	ParentID  string
	AgentName string
	AgentType string
	AgentTask string

	NextKey int
}

// IsSubagent 报告这条会话是否由 task 工具或手动点名启动的子代理。
func (c *Conversation) IsSubagent() bool { return c != nil && c.ParentID != "" }

// NewConversation 开始一条空会话，并给它一个不会撞车的 ID。
func NewConversation() *Conversation {
	return &Conversation{
		ID:        uuid.NewString(),
		CreatedAt: time.Now().UnixMilli(),
		NextKey:   1,
	}
}

// Add 追加一条消息并给它列表键。
func (c *Conversation) Add(role Role, text string, status Status) *Message {
	return c.AddSourced(role, text, status, "")
}

// AddSourced 追加一条带来源标记的消息。Source 非空时（目前只有子代理汇报）
// 界面会画成对应的卡片，而它仍然按 role 进入请求历史。
func (c *Conversation) AddSourced(role Role, text string, status Status, source string) *Message {
	m := &Message{
		Key:       c.NextKey,
		Role:      role,
		Text:      text,
		Status:    status,
		Source:    source,
		CreatedAt: time.Now().UnixMilli(),
	}
	c.NextKey++
	c.Messages = append(c.Messages, m)
	return m
}

// WorkExpanded 报告某个工作段的展开状态。段用它的首个片段下标标识。
func (m *Message) WorkExpanded(at int) bool { return m.WorkOpen[at] }

// SetWorkOpen 记录某个工作段的展开状态。
func (m *Message) SetWorkOpen(at int, open bool) {
	if m.WorkOpen == nil {
		m.WorkOpen = make(map[int]bool)
	}
	if open {
		m.WorkOpen[at] = true
		return
	}
	delete(m.WorkOpen, at)
}

// ThinkingExpanded 报告某个思考片段的展开状态。
func (m *Message) ThinkingExpanded(at int) bool { return m.ThinkingOpen[at] }

// SetThinkingOpen 记录某个思考片段的展开状态。
func (m *Message) SetThinkingOpen(at int, open bool) {
	if m.ThinkingOpen == nil {
		m.ThinkingOpen = make(map[int]bool)
	}
	if open {
		m.ThinkingOpen[at] = true
		return
	}
	delete(m.ThinkingOpen, at)
}

// CloseAllWork 收起全部工作段与思考，用于新回合与切换会话：新的问题到达时
// 旧回合只留结论，不再占着展开的细节。
func (m *Message) CloseAllWork() {
	m.WorkOpen = nil
	m.ThinkingOpen = nil
}

// LastStoredID 返回最新一条已落库消息的行号，没有则为零。
func (c *Conversation) LastStoredID() int64 {
	for i := len(c.Messages) - 1; i >= 0; i-- {
		if c.Messages[i].ID != 0 {
			return c.Messages[i].ID
		}
	}
	return 0
}

// AppendPart 追加一个片段并返回它。
func (m *Message) AppendPart(part Part) *Part {
	m.Parts = append(m.Parts, part)
	return &m.Parts[len(m.Parts)-1]
}

// LastPart 在最后一个片段属于给定轮次与类型时返回它，否则返回 nil。
func (m *Message) LastPart(round int, kind PartKind) *Part {
	if len(m.Parts) == 0 {
		return nil
	}
	last := &m.Parts[len(m.Parts)-1]
	if last.Round == round && last.Kind == kind {
		return last
	}
	return nil
}

// ToolPart 按流内索引在一轮里查找工具片段。
func (m *Message) ToolPart(round, index int) *ToolCall {
	for i := range m.Parts {
		part := &m.Parts[i]
		if part.Kind == PartTool && part.Round == round && part.Tool != nil && part.Tool.StreamIndex == index {
			return part.Tool
		}
	}
	return nil
}

// EnsureParts 为早先存储、没有 Parts 的消息重建结构化视图：先思考，再正文。
// 两个字段都空时不给助手消息补空正文片段：流式占位符必须保持 Parts 为空，
// 视图才能显示「开始工作」状态，收尾也能把空回复判为失败。
func (m *Message) EnsureParts() {
	if len(m.Parts) > 0 {
		return
	}
	if strings.TrimSpace(m.Thinking) != "" {
		m.Parts = append(m.Parts, Part{Kind: PartThinking, Text: m.Thinking})
	}
	if strings.TrimSpace(m.Text) != "" {
		m.Parts = append(m.Parts, Part{Kind: PartText, Text: m.Text})
	}
}

// HasVisibleContent 报告消息是否有可展示的内容：正文、思考，或至少一个
// 工具调用。流式占位消息在第一个片段到达前为空。
func (m *Message) HasVisibleContent() bool {
	if strings.TrimSpace(m.Text) != "" || strings.TrimSpace(m.Thinking) != "" {
		return true
	}
	for i := range m.Parts {
		part := &m.Parts[i]
		switch part.Kind {
		case PartText, PartThinking:
			if strings.TrimSpace(part.Text) != "" {
				return true
			}
		case PartTool:
			if part.Tool != nil {
				return true
			}
		}
	}
	return false
}

// Aggregate 从片段刷新 Text 与 Thinking。
func (m *Message) Aggregate() {
	var text, thinking strings.Builder
	for _, part := range m.Parts {
		switch part.Kind {
		case PartText:
			text.WriteString(part.Text)
		case PartThinking:
			if !part.Redacted {
				thinking.WriteString(part.Text)
			}
		}
	}
	m.Text = text.String()
	m.Thinking = thinking.String()
}

// InterruptedTools 收尾停止或崩溃时仍在途的调用，避免重新加载的会话一直
// 转圈；返回是否有调用被改动。
func (m *Message) InterruptedTools() bool {
	changed := false
	for i := range m.Parts {
		part := &m.Parts[i]
		if part.Kind != PartTool || part.Tool == nil {
			continue
		}
		call := part.Tool
		switch call.Status {
		case ToolPending, ToolAwaiting, ToolRunning:
			call.Status = ToolError
			call.IsError = true
			if call.Result == "" {
				call.Result = "已中断。"
			}
			changed = true
		}
	}
	return changed
}
