package chat

import "strings"

// RecordInjectedSkills 从一条消息的 <system-reminder> 中提取已注入正文的技能名（小写），
// 只解析结构化的 <skill name="..."> 标记，避免被 SKILL.md 正文里的 Markdown 标题干扰。
func RecordInjectedSkills(conv *Conversation, reminder string) {
	if conv == nil || reminder == "" {
		return
	}
	const prefix = `<skill name="`
	for _, line := range strings.Split(reminder, "\n") {
		if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, `">`) {
			continue
		}
		raw := line[len(prefix) : len(line)-len(`">`)]
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		if conv.InjectedSkills == nil {
			conv.InjectedSkills = make(map[string]bool)
		}
		conv.InjectedSkills[name] = true
	}
}

// RebuildInjectedSkills 按当前仍会发给模型的消息重建 InjectedSkills 集合：
// 跳过已被 /compact 摘要覆盖的消息（ID <= SummaryAt）以及本地/失败/插件状态消息，
// 确保压缩或编辑回退后，再次 $ 点名旧技能时能够重新注入完整正文。
func RebuildInjectedSkills(conv *Conversation) {
	if conv == nil {
		return
	}
	conv.InjectedSkills = nil
	for _, m := range conv.Messages {
		if m.Role == RoleLocal || m.Status == StatusFailed || strings.HasPrefix(m.Source, "plugin:") {
			continue
		}
		if conv.SummaryAt > 0 && m.ID != 0 && m.ID <= conv.SummaryAt {
			continue
		}
		if m.Reminder != "" {
			RecordInjectedSkills(conv, m.Reminder)
		}
	}
}
