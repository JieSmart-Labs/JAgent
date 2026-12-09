package chat

import (
	"encoding/json"
	"strings"
)

// RequestHistory 返回下一次请求携带的历史：last 之前的会话，加上有内容的
// last 本身（工具轮次继续时）。压缩摘要代替它覆盖的消息。
func RequestHistory(conv *Conversation, last *Message) []Message {
	if conv == nil {
		return nil
	}
	out := make([]Message, 0, len(conv.Messages))
	if strings.TrimSpace(conv.Summary) != "" && conv.SummaryAt > 0 {
		out = append(out, Message{Role: RoleUser, Text: "（此前对话的摘要）\n" + conv.Summary})
	}
	for _, m := range conv.Messages {
		if m == last {
			if len(last.Parts) > 0 {
				out = append(out, CloneMessage(last))
			}
			break
		}
		if m.Role == RoleLocal || m.Status == StatusFailed {
			continue
		}
		if conv.SummaryAt > 0 && m.ID != 0 && m.ID <= conv.SummaryAt {
			continue
		}
		if m.Role == RoleUser {
			if strings.TrimSpace(m.Text) == "" {
				continue
			}
			out = append(out, Message{Role: m.Role, Text: m.Text})
			continue
		}
		if len(m.Parts) == 0 && strings.TrimSpace(m.Text) == "" {
			continue
		}
		out = append(out, CloneMessage(m))
	}
	return out
}

// CloneMessage 深拷贝消息，使请求在 goroutine 里读取时，视图仍可修改原
// 消息。
func CloneMessage(m *Message) Message {
	c := *m
	c.ThinkingOpen = false
	c.WorkOpen = false
	c.Parts = make([]Part, len(m.Parts))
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
