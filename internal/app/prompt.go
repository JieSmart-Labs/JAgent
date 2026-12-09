package app

import "jagent/internal/prompt"

// systemPrompt 构建本轮系统提示；具体文本在 internal/prompt。
func (a *App) SystemPrompt(permission int, planMode bool, named []string) string {
	return prompt.Build(prompt.Input{
		Workspace:    a.WorkspaceRoot,
		Permission:   permission,
		PlanMode:     planMode,
		Instructions: a.Instructions,
		Skills:       a.Skills,
		NamedSkills:  a.resolveSkills(named),
		Agents:       a.agentMeta(),
		DisplayPath:  a.ToolDisplayPath,
	})
}
