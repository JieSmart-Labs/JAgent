package app

import (
	"context"

	"jagent/internal/logx"
	"jagent/internal/tool"
)

// 工具注册表是模型可见工具的唯一来源：内置工具在应用构造时一次性注册，
// MCP 与插件带来的工具按来源整体替换。执行侧只按名字查表并调用条目里的
// 执行函数，宿主不再维护第二份清单，也不再按名字 switch。

// toolRegistry 返回应用的注册表，首次调用时登记内置工具。它可以在任意
// goroutine 上调用：注册表自身带锁，首次构造由 sync.Once 保护。
func (a *App) toolRegistry() *tool.Registry {
	a.toolRegOnce.Do(func() {
		reg := tool.NewRegistry()
		a.registerBuiltins(reg)
		a.toolReg = reg
	})
	return a.toolReg
}

// emptyHandler 包装一个忽略 ctx 与技能快照的执行函数。
func emptyHandler(fn func(call *ToolCall) ToolResult) tool.Handler {
	return func(_ context.Context, in tool.Input) tool.Result { return fn(in.Call) }
}

// registerBuiltins 把工具目录登记进注册表。目录本身仍由 internal/tool 的
// BuiltinSpecs 提供，这里只把每个名字绑到对应的执行函数。
func (a *App) registerBuiltins(reg *tool.Registry) {
	handlers := map[string]tool.Handler{
		"read_file":  emptyHandler(a.ReadFileTool),
		"write_file": emptyHandler(a.WriteFileTool),
		"edit_file":  emptyHandler(a.EditFileTool),
		"list_dir":   emptyHandler(a.ListDirTool),
		"glob":       emptyHandler(a.GlobTool),
		"grep":       emptyHandler(a.GrepTool),
		"bash": func(ctx context.Context, in tool.Input) tool.Result {
			return a.BashTool(ctx, in.Call)
		},
		"fetch": func(ctx context.Context, in tool.Input) tool.Result {
			return a.FetchTool(ctx, in.Call)
		},
		"skill": func(_ context.Context, in tool.Input) tool.Result {
			return a.SkillTool(in.Call, in.Skills)
		},
		"task": func(ctx context.Context, in tool.Input) tool.Result {
			return a.taskToolWithContext(ctx, in.Call)
		},
		"agent":        emptyHandler(a.AgentTool),
		"session":      emptyHandler(a.SessionTool),
		"session_list": emptyHandler(a.SessionListTool),
		"todo_write":   emptyHandler(a.TodoWriteTool),
		"ask_user": func(ctx context.Context, in tool.Input) tool.Result {
			return a.AskUserTool(ctx, in.Call)
		},
	}
	for _, spec := range tool.BuiltinSpecs() {
		handle, ok := handlers[spec.Name]
		if !ok {
			// 目录里新增了工具却没绑定执行函数，是构造期的编程错误：
			// 记成致命级但仍然让应用起来，模型调用它时会得到未知工具。
			logx.Criticalf("tool", "builtin %s has no handler", spec.Name)
			continue
		}
		if err := reg.Add(tool.Entry{Spec: spec, Source: tool.SourceBuiltin, Handle: handle}); err != nil {
			logx.Criticalf("tool", "register builtin %s: %v", spec.Name, logx.SafeError(err))
		}
	}
}

// syncMCPTools 把 MCP 管理器当前的工具整批同步进注册表。列表没变时是空
// 操作，因此可以在每次取工具表前无条件调用。
func (a *App) syncMCPTools(reg *tool.Registry) {
	if a.Mcp == nil {
		reg.ReplaceSource(tool.SourceMCP, nil)
		return
	}
	specs := a.Mcp.Specs()
	entries := make([]tool.Entry, 0, len(specs))
	for _, spec := range specs {
		name := spec.Name
		entries = append(entries, tool.Entry{
			Spec:   spec,
			Source: tool.SourceMCP,
			Handle: func(ctx context.Context, in tool.Input) tool.Result {
				return a.callMCPTool(ctx, in.Call)
			},
			Owner: mcpOwnerOf(name),
		})
	}
	for _, skipped := range reg.ReplaceSource(tool.SourceMCP, entries) {
		logx.Warnf("tool", "mcp tool %q skipped: name already registered", skipped)
	}
}

// mcpOwnerOf 从工具名里取服务器名，用作注册表里的 Owner。名字不合前缀格式
// 时保留整个名字，让它以独立块的形式存在，删除某个服务器时不会误伤。
func mcpOwnerOf(name string) string {
	server, _, ok := SplitMCPToolName(name)
	if !ok {
		return name
	}
	return server
}

// executeRegistered 执行注册表里的一条工具，并把 panic 与结果截断收在
// 同一处。返回 false 表示名字没有注册。
func (a *App) executeRegistered(ctx context.Context, call *ToolCall, skills []Skill) (ToolResult, bool) {
	entry, ok := a.toolRegistry().Lookup(call.Name)
	if !ok {
		return ToolResult{}, false
	}
	return entry.Handle(ctx, tool.Input{Call: call, Skills: skills}), true
}

// unimplementedTool 是工具在白名单里但注册表里没有对应条目的兜底文案。
func unimplementedTool(name string) ToolResult {
	return ToolResult{Text: "这个工具还没有实现：" + name, IsError: true}
}
