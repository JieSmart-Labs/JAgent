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
		// 插件经 sessions/send 写入的消息角色是 user，但它表达的是宿主状态
		// （报告进度、工具结果之类），不是用户意图。放进历史会让模型把一串
		// 路径与状态当成用户发言，所以按来源跳过。子代理汇报（Source 为
		// "agent"）不走这个前缀，仍按用户消息进历史，那是真实的上下文。
		if strings.HasPrefix(m.Source, "plugin:") {
			continue
		}
		if m.Role == RoleUser {
			text := m.Text
			if rem := strings.TrimSpace(m.Reminder); rem != "" {
				if strings.TrimSpace(text) == "" {
					text = rem
				} else {
					text = rem + "\n\n" + text
				}
			}
			// 只有图片没有文字也能发：模型看得到图，这里不能按文本为空丢掉。
			if strings.TrimSpace(text) == "" && len(m.Images) == 0 {
				continue
			}
			out = append(out, Message{Role: m.Role, Text: text, Images: m.Images})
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
	c.ThinkingOpen = nil
	c.WorkOpen = nil
	// 图片的 Data 是只读字符串，复制切片本身即可；请求侧不修改它。
	if len(m.Images) > 0 {
		c.Images = append([]Image(nil), m.Images...)
	}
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
