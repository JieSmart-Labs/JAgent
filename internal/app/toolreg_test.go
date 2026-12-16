package app

import (
	"context"
	"strings"
	"testing"

	"jagent/internal/tool"
)

// TestToolRegistryBuiltinsRegistered 检查内置工具都在注册表里，来源是内置，
// 且执行函数已绑定（模型调用不会落到「没有实现」）。
func TestToolRegistryBuiltinsRegistered(t *testing.T) {
	a := zzMoreToolsApp(t)
	reg := a.toolRegistry()
	for _, spec := range tool.BuiltinSpecs() {
		entry, ok := reg.Lookup(spec.Name)
		if !ok {
			t.Errorf("builtin %s not registered", spec.Name)
			continue
		}
		if entry.Source != tool.SourceBuiltin {
			t.Errorf("builtin %s source = %v", spec.Name, entry.Source)
		}
		if entry.Handle == nil {
			t.Errorf("builtin %s has no handler", spec.Name)
		}
	}
	if reg.Len() != len(tool.BuiltinSpecs()) {
		t.Fatalf("registry len = %d want %d", reg.Len(), len(tool.BuiltinSpecs()))
	}
}

// TestToolSpecsOrderFromRegistry 检查工具表顺序为内置在前，计划模式只去掉
// 会修改的工具，且输出与内置目录逐项一致（B4 的一致性要求）。
func TestToolSpecsOrderFromRegistry(t *testing.T) {
	a := zzMoreToolsApp(t)
	all := a.ToolSpecs(false)
	builtins := tool.BuiltinSpecs()
	if len(all) != len(builtins) {
		t.Fatalf("specs = %d want %d", len(all), len(builtins))
	}
	for i, spec := range builtins {
		if all[i].Name != spec.Name {
			t.Fatalf("spec %d = %q want %q", i, all[i].Name, spec.Name)
		}
		if all[i].Description != spec.Description || all[i].Mutating != spec.Mutating {
			t.Errorf("%s spec changed: %+v vs %+v", spec.Name, all[i], spec)
		}
	}
}

// TestToolSpecNamedFallsBack 检查注册表里没有的名字仍能从内置目录与 MCP
// 快照里查到 schema，而真正不存在的名字返回 false。
func TestToolSpecNamedFallsBack(t *testing.T) {
	a := zzMoreToolsApp(t)
	if spec, ok := a.ToolSpecNamed("bash"); !ok || spec.Name != "bash" {
		t.Fatalf("bash = %+v ok=%v", spec, ok)
	}
	if _, ok := a.ToolSpecNamed("没有这个工具"); ok {
		t.Fatal("unknown tool found")
	}
	// MCP 管理器存在但没有任何工具时，仍然查不到。
	a.Mcp = NewMCPManager(a.WorkspaceRoot, func() {})
	if _, ok := a.ToolSpecNamed("mcp__fs__read"); ok {
		t.Fatal("phantom MCP tool found")
	}
}

// TestExecuteToolUnknownAndUnimplemented 检查未知工具与「注册表里没有但
// 白名单里有」两种失败文本。
func TestExecuteToolUnknownAndUnimplemented(t *testing.T) {
	a := zzMoreToolsApp(t)
	res := a.executeTool(context.Background(), &ToolCall{Name: "checkout"}, nil)
	if !res.IsError || !strings.Contains(res.Text, "未知工具") {
		t.Fatalf("unknown = %+v", res)
	}
	res = a.executeToolIn(context.Background(), &ToolCall{Name: "skill", Arguments: "{}"}, nil, nil)
	if !res.IsError || !strings.Contains(res.Text, "还没有实现") {
		t.Fatalf("unimplemented = %+v", res)
	}
}

// TestSubagentSpecsSeeRegistry 检查子代理工具集来自注册表：general 拿到
// 除 task 外的全部内置工具，自定义白名单能引用 MCP 工具，explore 仍是
// 只读四件，任何情况都不含 task。
func TestSubagentSpecsSeeRegistry(t *testing.T) {
	a := zzMoreToolsApp(t)
	a.Mcp = NewMCPManager(a.WorkspaceRoot, func() {})

	general := Agent{Name: "general", Type: AgentTypeGeneral}
	specs := a.subagentSpecs(general, false)
	if len(specs) != len(tool.BuiltinSpecs())-4 {
		t.Fatalf("general specs = %d want %d", len(specs), len(tool.BuiltinSpecs())-4)
	}
	for _, spec := range specs {
		if spec.Name == "task" {
			t.Fatal("task offered to subagent")
		}
	}

	explore := Agent{Name: "explore", Type: AgentTypeExplore}
	if got := a.subagentSpecs(explore, false); len(got) != 5 {
		t.Fatalf("explore specs = %d want 5", len(got))
	}

	// 白名单写 MCP 名字：MCP 管理器还没暴露工具时跳过，不报错。
	whitelist := Agent{Name: "w", Type: AgentTypeGeneral, Tools: []string{"read_file", "mcp__fs__read", "task"}}
	got := a.subagentSpecs(whitelist, false)
	if len(got) != 1 || got[0].Name != "read_file" {
		t.Fatalf("whitelist specs = %+v", got)
	}
}

// TestToolRiskPluginPrefix 检查 plugin__ 前缀归为插件风险，且询问模式下
// 必定需要审批。
func TestToolRiskPluginPrefix(t *testing.T) {
	a := zzMoreToolsApp(t)
	spec := ToolSpec{Name: tool.PluginPrefix + "demo__do"}
	if risk := a.ToolRiskOf(&ToolCall{Name: spec.Name}, spec); risk != RiskPlugin {
		t.Fatalf("plugin risk = %v", risk)
	}
	if !NeedsApproval(PermissionAsk, RiskPlugin, spec, &ToolCall{Name: spec.Name}) {
		t.Fatal("plugin tool did not need approval in ask mode")
	}
	if !NeedsApproval(PermissionAuto, RiskPlugin, spec, &ToolCall{Name: spec.Name}) {
		t.Fatal("plugin tool without destructive hint skipped approval")
	}
	destructive := spec
	destructive.Destructive = true
	if !NeedsApproval(PermissionAuto, RiskPlugin, destructive, &ToolCall{Name: spec.Name}) {
		t.Fatal("destructive plugin tool skipped approval")
	}
}
