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

// ToolResultLimit 是单次工具结果回给模型的字节上限，与执行层共用同一个值。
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
	RiskPlugin       = tool.RiskPlugin
	RiskProtected    = tool.RiskProtected
)

func objectSchema(props map[string]any, required ...string) map[string]any {
	return tool.ObjectSchema(props, required...)
}

func stringProperty(description string) map[string]any  { return tool.StringProperty(description) }
func integerProperty(description string) map[string]any { return tool.IntegerProperty(description) }
func booleanProperty(description string) map[string]any { return tool.BooleanProperty(description) }

func builtinToolSpecs() []ToolSpec { return tool.BuiltinSpecs() }

// toolSpecs 是请求携带的工具目录，取自注册表：内置、MCP 与插件工具都在
// 同一张表里，计划模式会去掉所有可能改动机器的工具。MCP 的工具在每次取表
// 前同步一次，列表没变时是空操作。
func (a *App) toolSpecs(planMode bool) []ToolSpec {
	reg := a.toolRegistry()
	a.syncMCPTools(reg)
	return reg.Specs(planMode)
}

// ToolSpecNamed 按名称查找一个工具。注册表里没有时依次退回内置目录与
// MCP 快照，让「白名单里写了但当前没有注册」的名字仍能拿到 schema。
func (a *App) ToolSpecNamed(name string) (ToolSpec, bool) {
	if entry, ok := a.toolRegistry().Lookup(name); ok {
		return entry.Spec, true
	}
	for _, spec := range builtinToolSpecs() {
		if spec.Name == name {
			return spec, true
		}
	}
	if a.Mcp != nil {
		for _, spec := range a.Mcp.Specs() {
			if spec.Name == name {
				return spec, true
			}
		}
	}
	return ToolSpec{}, false
}

// toolRiskOf 对调用分类，供权限模式决定是否询问。它只读取参数，因此
// 格式错误的调用也能得到合理的风险等级。
//
// 受保护文件优先于其余分类：只要这次调用的落点或命令可能触及 ~/.jagent
// 下的凭据，就一律归为 RiskProtected，由审批层无条件问一次，不随后面的
// 路径内外与命令写法变化。
func (a *App) ToolRiskOf(call *ToolCall, spec ToolSpec) ToolRisk {
	if a.toolTouchesProtected(call, spec) {
		return RiskProtected
	}
	switch {
	case strings.HasPrefix(call.Name, McpToolPrefix):
		return RiskMCP
	case strings.HasPrefix(call.Name, tool.PluginPrefix):
		return RiskPlugin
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
	case spec.Name == "task" || spec.Name == "agent" || spec.Name == "todo_write" || spec.Name == "ask_user":
		// 这几个工具本身不触碰机器；子代理内部的调用会各自重新判定风险。
		return RiskRead
	default:
		if a.toolPathInside(ArgString(call.Arguments, "path")) {
			return RiskRead
		}
		return RiskReadOutside
	}
}

// toolTouchesProtected 报告这次调用是否可能读写受保护文件。bash 看命令文本
// 是否提到受保护目录，其余工具看 path 参数解析后的落点；遍历型工具（glob、
// grep、list_dir）还看根目录是否是受保护目录的祖先——那种情况遍历会走进去。
func (a *App) toolTouchesProtected(call *ToolCall, spec ToolSpec) bool {
	if spec.Name == "bash" {
		return tools.CommandTouchesProtected(ArgString(call.Arguments, "command"))
	}
	path := ArgString(call.Arguments, "path")
	if strings.TrimSpace(path) == "" {
		// 不传 path 时工具默认落在工作区根；工作区是受保护目录祖先的罕见
		// 情形交给遍历型工具的根判断，这里按工作区根算。
		path = "."
	}
	// 原始参数先判一次：模型可能写 ~/.jagent/config.json 这种带 home 简写的
	// 路径，ResolvePath 会把它当成工作区内的相对路径，丢掉 ~ 的原意。
	if tools.IsProtectedPath(path) {
		return true
	}
	abs, _ := a.ResolveToolPath(path)
	if spec.Name == "glob" || spec.Name == "grep" || spec.Name == "list_dir" {
		return tools.ReachesProtected(abs)
	}
	return tools.IsProtectedPath(abs)
}

// NeedsApproval 是 internal/tool 审批策略的薄封装。
func NeedsApproval(mode int, risk ToolRisk, spec ToolSpec, call *ToolCall) bool {
	return tool.NeedsApproval(mode, risk, spec, call.Name, call.Arguments)
}

// requiresApproval 是主回合与子代理共用的最终判定：策略说要问，且没有被
// 会话级「总是允许」记住。受保护文件的调用不参与后半段——它每次都要问。
func (a *App) requiresApproval(mode int, risk ToolRisk, spec ToolSpec, call *ToolCall) bool {
	if risk == RiskProtected {
		return true
	}
	if !NeedsApproval(mode, risk, spec, call) {
		return false
	}
	return !(tool.CanAlwaysAllow(call.Name, call.Arguments) && a.toolAlwaysAllowed(ApprovalKey(call)))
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
				logx.Panicf("tool", call.Name, r)
				res = ToolResult{Text: fmt.Sprintf("工具崩溃：%v", r), IsError: true}
			}
		}()
		executed, ok := a.executeRegistered(ctx, call, skills)
		if ok {
			res = executed
		} else if strings.HasPrefix(call.Name, McpToolPrefix) {
			// MCP 工具被同名条目挤掉时仍按前缀交给管理器，保持前缀的原有
			// 语义，不因为注册表里的冲突变成「没有实现」。
			res = a.callMCPTool(ctx, call)
		} else {
			res = unimplementedTool(spec.Name)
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

// TaskTool 启动一个子代理并立即返回，把会话标识写进工具卡以便界面跳转。
func (a *App) TaskTool(call *ToolCall) ToolResult {
	return a.taskToolWithContext(context.Background(), call)
}

// taskToolWithContext 从本轮执行上下文读取计划模式/权限快照，并在主线程
// 同步创建子代理，避免后台读取已复位的 a.PlanMode 或并发读写 a.Subagents。
func (a *App) taskToolWithContext(ctx context.Context, call *ToolCall) ToolResult {
	var args struct {
		Description string `json:"description"`
		Prompt      string `json:"prompt"`
		Agent       string `json:"agent"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return ToolResult{Text: err.Error(), IsError: true}
	}
	var opts subagentOptions
	if snap, ok := turnSnapshotFrom(ctx); ok {
		opts = subagentOptions{
			hasPlanMode:   true,
			planMode:      snap.planMode,
			hasPermission: true,
			permission:    snap.permission,
			parentID:      snap.conversationID,
		}
	}
	var res ToolResult
	a.onMainSync(func() {
		def := a.defaultAgent()
		if name := strings.TrimSpace(args.Agent); name != "" {
			found, ok := a.agentByName(name)
			if !ok {
				res = ToolResult{Text: fmt.Sprintf("没有子代理 %q。可用：%s", name, strings.Join(agentNames(a.Agents), "、")), IsError: true}
				return
			}
			def = found
		}
		convID, _, note, err := a.SpawnSubagentWithOptions(def, args.Description, args.Prompt, opts)
		if err != nil {
			res = ToolResult{Text: err.Error(), IsError: true}
			return
		}
		res = ToolResult{Text: note, ChildID: convID}
	})
	return res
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
