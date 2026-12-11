package app

import "jagent/internal/prompt"

// systemPrompt 构建本轮系统提示；具体文本在 internal/prompt。
func (a *App) SystemPrompt(permission int, planMode bool, named []string) string {
	return a.systemPromptWith(permission, planMode, named, nil)
}

// systemPromptWith 在系统提示里带上本轮被 # 引用的会话。refs 为空时不多写
// 一段，保持与没有引用时完全相同的提示词。
func (a *App) systemPromptWith(permission int, planMode bool, named []string, refs []SessionRef) string {
	return prompt.Build(prompt.Input{
		Workspace:    a.WorkspaceRoot,
		Permission:   permission,
		PlanMode:     planMode,
		Instructions: a.Instructions,
		Skills:       a.Skills,
		NamedSkills:  a.resolveSkills(named),
		Referenced:   promptSessions(refs),
		Agents:       a.agentMeta(),
		DisplayPath:  a.ToolDisplayPath,
	})
}

// promptSessions 把会话引用转成系统提示需要的元数据。
func promptSessions(refs []SessionRef) []prompt.SessionMeta {
	if len(refs) == 0 {
		return nil
	}
	out := make([]prompt.SessionMeta, 0, len(refs))
	for _, ref := range refs {
		out = append(out, prompt.SessionMeta{ID: ref.ID, Title: ref.Title, Project: ref.Project})
	}
	return out
}
