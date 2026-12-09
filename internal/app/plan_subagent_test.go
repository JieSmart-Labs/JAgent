package app_test

import "testing"

// TestPlanModeKeepsTask 验证计划模式仍可委派（子代理被强制降到只读），
// 不然用户在计划模式下没法让子代理去调研。
func TestPlanModeKeepsTask(t *testing.T) {
	a, _ := newTester(t)
	a.Agents = nil
	a.LoadAgentDefs()

	hasTask := false
	for _, s := range a.ToolSpecs(true) {
		if s.Name == "task" {
			hasTask = true
		}
	}
	if !hasTask {
		t.Fatal("plan mode must keep task")
	}
	g, _ := a.AgentByName("general")
	specs := a.SubagentSpecs(g, true)
	for _, s := range specs {
		if s.Mutating {
			t.Fatalf("plan mode leaked mutating tool %q", s.Name)
		}
	}
	if len(specs) != 4 {
		t.Fatalf("plan-mode subagent should be read-only, got %d tools", len(specs))
	}
}
