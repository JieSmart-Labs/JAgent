package main

import "jagent/internal/prompt"

// systemPrompt 构建本轮系统提示；具体文本在 internal/prompt。
func (a *app) systemPrompt(permission int, planMode bool, named []string) string {
	return prompt.Build(prompt.Input{
		Workspace:    a.workspaceRoot,
		Permission:   permission,
		PlanMode:     planMode,
		Instructions: a.instructions,
		Skills:       a.skills,
		NamedSkills:  a.resolveSkills(named),
		DisplayPath:  a.toolDisplayPath,
	})
}
