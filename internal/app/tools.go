package app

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

const ToolResultLimit = tools.ResultLimit

// 工具目录的类型与审批策略在 internal/tool；下面的别名让执行层与视图
// 继续使用短名。
type (
	ToolSpec   = tool.Spec
	ToolResult = tool.Result
	ToolRisk   = tool.Risk
)

const (
	PermissionAsk  = tool.PermissionAsk
	PermissionAuto = tool.PermissionAuto
	PermissionFull = tool.PermissionFull

	RiskRead         = tool.RiskRead
	RiskReadOutside  = tool.RiskReadOutside
	RiskWrite        = tool.RiskWrite
	RiskWriteOutside = tool.RiskWriteOutside
	RiskExec         = tool.RiskExec
	RiskNetwork      = tool.RiskNetwork
	RiskMCP          = tool.RiskMCP
)

func objectSchema(props map[string]any, required ...string) map[string]any {
	return tool.ObjectSchema(props, required...)
}

func stringProperty(description string) map[string]any  { return tool.StringProperty(description) }
func integerProperty(description string) map[string]any { return tool.IntegerProperty(description) }
func booleanProperty(description string) map[string]any { return tool.BooleanProperty(description) }

func builtinToolSpecs() []ToolSpec { return tool.BuiltinSpecs() }

// toolSpecs 是请求携带的工具目录：内置工具加上 MCP 工具。计划模式会去掉
// 所有可能改动机器的工具。
func (a *App) toolSpecs(planMode bool) []ToolSpec {
	specs := builtinToolSpecs()
	if a.Mcp != nil {
		specs = append(specs, a.Mcp.Specs()...)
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
func (a *App) ToolSpecNamed(name string) (ToolSpec, bool) {
	for _, spec := range a.toolSpecs(false) {
		if spec.Name == name {
			return spec, true
		}
	}
	return ToolSpec{}, false
}

// toolRiskOf 对调用分类，供权限模式决定是否询问。它只读取参数，因此
// 格式错误的调用也能得到合理的风险等级。
func (a *App) ToolRiskOf(call *ToolCall, spec ToolSpec) ToolRisk {
	switch {
	case strings.HasPrefix(call.Name, McpToolPrefix):
		return RiskMCP
	case spec.Name == "bash":
		return RiskExec
	case spec.Name == "fetch":
		return RiskNetwork
	case spec.Name == "write_file" || spec.Name == "edit_file":
		if a.toolPathInside(ArgString(call.Arguments, "path")) {
			return RiskWrite
		}
		return RiskWriteOutside
	case spec.Name == "skill":
		return RiskRead
	case spec.Name == "task" || spec.Name == "agent" || spec.Name == "todo_write":
		// 这几个工具本身不触碰机器；子代理内部的调用会各自重新判定风险。
		return RiskRead
	default:
		if a.toolPathInside(ArgString(call.Arguments, "path")) {
			return RiskRead
		}
		return RiskReadOutside
	}
}

// NeedsApproval 是 internal/tool 审批策略的薄封装。
func NeedsApproval(mode int, risk ToolRisk, spec ToolSpec, call *ToolCall) bool {
	return tool.NeedsApproval(mode, risk, spec, call.Name, call.Arguments)
}

// ApprovalKey 是 internal/tool 审批 key 的薄封装。
func ApprovalKey(call *ToolCall) string {
	return tool.ApprovalKey(call.Name, call.Arguments)
}

func riskyCommand(command string) bool { return tool.RiskyCommand(command) }

// executeTool 执行一次调用并报告结果。工具中的 panic 不能让应用崩溃。
func (a *App) executeTool(ctx context.Context, call *ToolCall, skills []Skill) ToolResult {
	spec, ok := a.ToolSpecNamed(call.Name)
	if !ok {
		return ToolResult{Text: fmt.Sprintf("未知工具：%s", call.Name), IsError: true}
	}
	start := time.Now()
	var res ToolResult
	func() {
		defer func() {
			if r := recover(); r != nil {
				logx.Criticalf("tool", "%s panic: %v", call.Name, r)
				res = ToolResult{Text: fmt.Sprintf("工具崩溃：%v", r), IsError: true}
			}
		}()
		if strings.HasPrefix(call.Name, McpToolPrefix) {
			res = a.callMCPTool(ctx, call)
		} else {
			res = a.runBuiltinTool(ctx, call, spec, skills)
		}
	}()
	res.Text = TruncateToolText(res.Text)
	if res.IsError {
		logx.Warnf("tool", "%s status=error took=%v bytes=%d", call.Name, time.Since(start), len(res.Text))
	} else {
		logx.Noticef("tool", "%s status=ok took=%v bytes=%d", call.Name, time.Since(start), len(res.Text))
	}
	return res
}

// runBuiltinTool 分派应用自带的工具。
func (a *App) runBuiltinTool(ctx context.Context, call *ToolCall, spec ToolSpec, skills []Skill) ToolResult {
	switch spec.Name {
	case "read_file":
		return a.ReadFileTool(call)
	case "write_file":
		return a.WriteFileTool(call)
	case "edit_file":
		return a.EditFileTool(call)
	case "list_dir":
		return a.ListDirTool(call)
	case "glob":
		return a.GlobTool(call)
	case "grep":
		return a.GrepTool(call)
	case "bash":
		return a.BashTool(ctx, call)
	case "fetch":
		return a.FetchTool(ctx, call)
	case "skill":
		return a.SkillTool(call, skills)
	case "task":
		return a.TaskTool(call)
	case "agent":
		return a.AgentTool(call)
	case "session":
		return a.SessionTool(call)
	case "session_list":
		return a.SessionListTool(call)
	case "todo_write":
		return a.TodoWriteTool(call)
	}
	return ToolResult{Text: "这个工具还没有实现：" + spec.Name, IsError: true}
}

// TaskTool 启动一个子代理并立即返回，把会话标识写进工具卡以便界面跳转。
func (a *App) TaskTool(call *ToolCall) ToolResult {
	var args struct {
		Description string `json:"description"`
		Prompt      string `json:"prompt"`
		Agent       string `json:"agent"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return ToolResult{Text: err.Error(), IsError: true}
	}
	def := a.defaultAgent()
	if name := strings.TrimSpace(args.Agent); name != "" {
		found, ok := a.agentByName(name)
		if !ok {
			return ToolResult{Text: fmt.Sprintf("没有子代理 %q。可用：%s", name, strings.Join(agentNames(a.Agents), "、")), IsError: true}
		}
		def = found
	}
	convID, _, note, err := a.SpawnSubagent(def, args.Description, args.Prompt)
	if err != nil {
		return ToolResult{Text: err.Error(), IsError: true}
	}
	return ToolResult{Text: note, ChildID: convID}
}

// AgentTool 查询或干预一个在跑的子代理。
func (a *App) AgentTool(call *ToolCall) ToolResult {
	var args struct {
		Action  string `json:"action"`
		ID      string `json:"id"`
		Message string `json:"message"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return ToolResult{Text: err.Error(), IsError: true}
	}
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "status":
		return a.AgentStatusTool(args.ID)
	case "send":
		return a.AgentSendTool(args.ID, args.Message)
	case "":
		return ToolResult{Text: "agent 需要 action：status 或 send。", IsError: true}
	}
	return ToolResult{Text: fmt.Sprintf("未知 action %q；可用 status 或 send。", args.Action), IsError: true}
}

// agentNames 返回子代理名字，供错误信息使用。
func agentNames(list []Agent) []string {
	out := make([]string, 0, len(list))
	for _, def := range list {
		out = append(out, def.Name)
	}
	return out
}

// decodeToolArgs 是 internal/tool 参数解码的薄封装。
func decodeToolArgs(raw string, v any) error { return tool.DecodeArgs(raw, v) }

// ArgString 读取一个字符串参数，缺失或类型不符时返回空串。
func ArgString(raw, key string) string { return tool.ArgString(raw, key) }

// TruncateToolText 把结果控制在模型的预算内，在 rune 边界处截断并注明。
func TruncateToolText(s string) string {
	if len(s) <= ToolResultLimit {
		return s
	}
	cut := ToolResultLimit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	logx.Verbosef("tool", "result truncated from %d to %d bytes", len(s), cut)
	return s[:cut] + "\n…（结果过长，已截断）"
}

// toolPathInside 报告路径参数是否解析到工作区内。只解析路径，不触碰
// 文件。
func (a *App) toolPathInside(path string) bool {
	_, inside := a.ResolveToolPath(path)
	return inside
}

// ToolSpecs 返回给定模式下下发给模型的工具集，供测试与命令查看复用。
func (a *App) ToolSpecs(planMode bool) []ToolSpec { return a.toolSpecs(planMode) }
