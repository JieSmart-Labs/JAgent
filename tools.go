package main

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"jagent/internal/logx"
	"jagent/internal/tool"
	"jagent/internal/tools"
)

// 应用的工具是模型在对话之外可以调用的能力：文件、搜索、shell、网络、
// 技能，以及 MCP 服务器提供的工具。每个工具都带有模型读取的 schema，
// 审批策略再按调用判定它的风险等级。

const toolResultLimit = tools.ResultLimit

// 工具目录的类型与审批策略在 internal/tool；下面的别名让执行层与视图
// 继续使用短名。
type (
	toolSpec   = tool.Spec
	toolResult = tool.Result
	toolRisk   = tool.Risk
)

const (
	permissionAsk  = tool.PermissionAsk
	permissionAuto = tool.PermissionAuto
	permissionFull = tool.PermissionFull

	riskRead         = tool.RiskRead
	riskReadOutside  = tool.RiskReadOutside
	riskWrite        = tool.RiskWrite
	riskWriteOutside = tool.RiskWriteOutside
	riskExec         = tool.RiskExec
	riskNetwork      = tool.RiskNetwork
	riskMCP          = tool.RiskMCP
)

func objectSchema(props map[string]any, required ...string) map[string]any {
	return tool.ObjectSchema(props, required...)
}

func stringProperty(description string) map[string]any  { return tool.StringProperty(description) }
func integerProperty(description string) map[string]any { return tool.IntegerProperty(description) }
func booleanProperty(description string) map[string]any { return tool.BooleanProperty(description) }

func builtinToolSpecs() []toolSpec { return tool.BuiltinSpecs() }

// toolSpecs 是请求携带的工具目录：内置工具加上 MCP 工具。计划模式会去掉
// 所有可能改动机器的工具。
func (a *app) toolSpecs(planMode bool) []toolSpec {
	specs := builtinToolSpecs()
	if a.mcp != nil {
		specs = append(specs, a.mcp.Specs()...)
	}
	if !planMode {
		return specs
	}
	kept := specs[:0]
	for _, spec := range specs {
		if !spec.Mutating {
			kept = append(kept, spec)
		}
	}
	return kept
}

// toolSpecNamed 按名称查找一个工具。
func (a *app) toolSpecNamed(name string) (toolSpec, bool) {
	for _, spec := range a.toolSpecs(false) {
		if spec.Name == name {
			return spec, true
		}
	}
	return toolSpec{}, false
}

// toolRiskOf 对调用分类，供权限模式决定是否询问。它只读取参数，因此
// 格式错误的调用也能得到合理的风险等级。
func (a *app) toolRiskOf(call *toolCall, spec toolSpec) toolRisk {
	switch {
	case strings.HasPrefix(call.Name, mcpToolPrefix):
		return riskMCP
	case spec.Name == "bash":
		return riskExec
	case spec.Name == "fetch":
		return riskNetwork
	case spec.Name == "write_file" || spec.Name == "edit_file":
		if a.toolPathInside(argString(call.Arguments, "path")) {
			return riskWrite
		}
		return riskWriteOutside
	case spec.Name == "skill":
		return riskRead
	default:
		if a.toolPathInside(argString(call.Arguments, "path")) {
			return riskRead
		}
		return riskReadOutside
	}
}

// needsApproval 是 internal/tool 审批策略的薄封装。
func needsApproval(mode int, risk toolRisk, spec toolSpec, call *toolCall) bool {
	return tool.NeedsApproval(mode, risk, spec, call.Name, call.Arguments)
}

// approvalKey 是 internal/tool 审批 key 的薄封装。
func approvalKey(call *toolCall) string {
	return tool.ApprovalKey(call.Name, call.Arguments)
}

func riskyCommand(command string) bool { return tool.RiskyCommand(command) }

// executeTool 执行一次调用并报告结果。工具中的 panic 不能让应用崩溃。
func (a *app) executeTool(ctx context.Context, call *toolCall, skills []skill) toolResult {
	spec, ok := a.toolSpecNamed(call.Name)
	if !ok {
		return toolResult{Text: fmt.Sprintf("未知工具：%s", call.Name), IsError: true}
	}
	start := time.Now()
	var res toolResult
	func() {
		defer func() {
			if r := recover(); r != nil {
				logx.Criticalf("tool", "%s panic: %v", call.Name, r)
				res = toolResult{Text: fmt.Sprintf("工具崩溃：%v", r), IsError: true}
			}
		}()
		if strings.HasPrefix(call.Name, mcpToolPrefix) {
			res = a.callMCPTool(ctx, call)
		} else {
			res = a.runBuiltinTool(ctx, call, spec, skills)
		}
	}()
	res.Text = truncateToolText(res.Text)
	if res.IsError {
		logx.Warnf("tool", "%s status=error took=%v bytes=%d", call.Name, time.Since(start), len(res.Text))
	} else {
		logx.Noticef("tool", "%s status=ok took=%v bytes=%d", call.Name, time.Since(start), len(res.Text))
	}
	return res
}

// runBuiltinTool 分派应用自带的工具。
func (a *app) runBuiltinTool(ctx context.Context, call *toolCall, spec toolSpec, skills []skill) toolResult {
	switch spec.Name {
	case "read_file":
		return a.readFileTool(call)
	case "write_file":
		return a.writeFileTool(call)
	case "edit_file":
		return a.editFileTool(call)
	case "list_dir":
		return a.listDirTool(call)
	case "glob":
		return a.globTool(call)
	case "grep":
		return a.grepTool(call)
	case "bash":
		return a.bashTool(ctx, call)
	case "fetch":
		return a.fetchTool(ctx, call)
	case "skill":
		return a.skillTool(call, skills)
	}
	return toolResult{Text: "这个工具还没有实现：" + spec.Name, IsError: true}
}

// decodeToolArgs 是 internal/tool 参数解码的薄封装。
func decodeToolArgs(raw string, v any) error { return tool.DecodeArgs(raw, v) }

// argString 读取一个字符串参数，缺失或类型不符时返回空串。
func argString(raw, key string) string { return tool.ArgString(raw, key) }

// truncateToolText 把结果控制在模型的预算内，在 rune 边界处截断并注明。
func truncateToolText(s string) string {
	if len(s) <= toolResultLimit {
		return s
	}
	cut := toolResultLimit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	logx.Verbosef("tool", "result truncated from %d to %d bytes", len(s), cut)
	return s[:cut] + "\n…（结果过长，已截断）"
}

// toolPathInside 报告路径参数是否解析到工作区内。只解析路径，不触碰
// 文件。
func (a *app) toolPathInside(path string) bool {
	_, inside := a.resolveToolPath(path)
	return inside
}
