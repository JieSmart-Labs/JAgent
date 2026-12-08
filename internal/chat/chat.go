// Package chat 定义对话的领域模型：会话、消息、内容片段、工具调用与用量。
//
// 这些类型不依赖 UI。根目录的视图、internal/store 的持久化与 internal/llm
// 的请求编码共用同一套结构；字段可跨包读写，内部计数由方法维护。
package chat

import (
	"crypto/rand"
	"encoding/json"
	"strings"
	"time"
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
	// Approval 是卡片等待回答时显示的风险标签。
	Approval    string `json:"-"`
	Expanded    bool   `json:"-"`
	StreamIndex int    `json:"-"`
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
// 折叠用的聚合值。
type Message struct {
	ID           int64
	Key          int
	Role         Role
	Parts        []Part
	Text         string
	Thinking     string
	Status       Status
	Error        string
	CreatedAt    int64
	Usage        UsageInfo
	ThinkingOpen bool
}

// Conversation 是一条会话，启动时恢复并保存在 SQLite。Workspace 是会话
// 工作所在的文件夹，多个会话可以共享一个文件夹；ProjectID 是显式项目的
// 主键，为空表示这条会话不归属任何项目，显示在侧栏的「对话」分组。
type Conversation struct {
	ID        string
	Title     string
	Workspace string
	ProjectID string
	Archived  bool
	CreatedAt int64
	UpdatedAt int64
	Messages  []*Message
	// Summary 是 /compact 为 SummaryAt 之前的内容保留的摘要；后续请求用
	// 它代替那些消息。
	Summary   string
	SummaryAt int64

	NextKey int
}

// NewConversation 开始一条空会话，并给它一个不会撞车的 ID。
func NewConversation() *Conversation {
	return &Conversation{
		ID:        rand.Text(),
		CreatedAt: time.Now().UnixMilli(),
		NextKey:   1,
	}
}

// Add 追加一条消息并给它列表键。
func (c *Conversation) Add(role Role, text string, status Status) *Message {
	m := &Message{
		Key:       c.NextKey,
		Role:      role,
		Text:      text,
		Status:    status,
		CreatedAt: time.Now().UnixMilli(),
	}
	c.NextKey++
	c.Messages = append(c.Messages, m)
	return m
}

// OpenLatestThinking 只展开最新一条有思考的助手消息，其余折叠，与加载
// 会话时的读法一致。
func (c *Conversation) OpenLatestThinking() {
	latest := -1
	for i, m := range c.Messages {
		m.ThinkingOpen = false
		if m.Role == RoleAssistant && strings.TrimSpace(m.Thinking) != "" {
			latest = i
		}
	}
	if latest >= 0 {
		c.Messages[latest].ThinkingOpen = true
	}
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
func (m *Message) EnsureParts() {
	if len(m.Parts) > 0 {
		return
	}
	if strings.TrimSpace(m.Thinking) != "" {
		m.Parts = append(m.Parts, Part{Kind: PartThinking, Text: m.Thinking})
	}
	if m.Text != "" || m.Role == RoleAssistant {
		m.Parts = append(m.Parts, Part{Kind: PartText, Text: m.Text})
	}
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
