package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"jagent/internal/logx"
	"jagent/internal/tool"
)

// Tools 是宿主与一个插件进程之间的工具通道：拉取工具表、执行工具，并在
// 插件报告工具表变化时通知宿主。
//
// 工具名保持插件给出的原名，加 plugin__<插件>__ 前缀是 app 层的事。
type Tools struct {
	proc *Process

	mu      sync.Mutex
	changed func()
}

// NewTools 在一个插件进程上建立工具通道，并接管它的工具变更通知。调用方
// 应在 Start 之前创建它，这样激活后立即可以拉表。
func NewTools(proc *Process) *Tools {
	t := &Tools{proc: proc}
	proc.mu.Lock()
	proc.toolsChanged = t.dispatch
	proc.mu.Unlock()
	return t
}

// OnToolsChanged 注册工具表变化的回调，宿主据此重建注册表。Process 已经
// 在独立 goroutine 里调用并加了 panic 守卫；传 nil 取消注册。
func (t *Tools) OnToolsChanged(fn func()) {
	t.mu.Lock()
	t.changed = fn
	t.mu.Unlock()
}

// dispatch 是插件 notifications/tools/list_changed 的落点：交给当前注册的
// 回调；没有回调时只记一行日志。
func (t *Tools) dispatch() {
	t.mu.Lock()
	fn := t.changed
	t.mu.Unlock()
	if fn == nil {
		logx.Verbosef("plugin", "%s tools changed notification received", t.proc.plugin.Name)
		return
	}
	fn()
}

// List 向插件请求工具表，解码成 []tool.Spec。工具名保持原名，描述为空时
// 用插件名兜底，便于模型区分来源。
func (t *Tools) List(ctx context.Context) ([]tool.Spec, error) {
	transport := t.proc.Transport()
	if transport == nil {
		return nil, fmt.Errorf("插件 %s 未运行", t.proc.plugin.Name)
	}
	var result struct {
		Tools []struct {
			Name            string         `json:"name"`
			Description     string         `json:"description"`
			InputSchema     map[string]any `json:"inputSchema"`
			Mutating        bool           `json:"mutating"`
			Network         bool           `json:"network"`
			ReadOnly        bool           `json:"readOnly"`
			Destructive     bool           `json:"destructive"`
			ReadOnlyHint    bool           `json:"readOnlyHint"`
			DestructiveHint bool           `json:"destructiveHint"`
		} `json:"tools"`
	}
	if err := transport.Request(ctx, "tools/list", nil, &result); err != nil {
		logx.Warnf("plugin", "%s tools/list failed: %s", t.proc.plugin.Name, logx.SafeError(err))
		return nil, fmt.Errorf("插件 %s 工具列表：%w", t.proc.plugin.Name, err)
	}
	specs := make([]tool.Spec, 0, len(result.Tools))
	for _, item := range result.Tools {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		description := strings.TrimSpace(item.Description)
		if description == "" {
			description = "插件 " + t.proc.plugin.Name + " 提供的工具 " + name
		}
		// 输入 schema 是模型 API 的必需字段：插件没给时补一个空对象 schema，
		// 否则请求体里会出现 "parameters": null，整轮请求被服务端拒绝。与 MCP
		// 工具的空值兜底同一规则。
		schema := item.InputSchema
		if schema == nil {
			schema = tool.ObjectSchema(map[string]any{})
		}
		readOnly := item.ReadOnly || item.ReadOnlyHint
		spec := tool.Spec{
			Name:        name,
			Description: description,
			InputSchema: schema,
			// 插件没标只读时按 MCP 的规则视为会修改，计划模式就不放它进去。
			Mutating:    item.Mutating || !readOnly,
			Network:     item.Network,
			ReadOnly:    readOnly,
			Destructive: item.Destructive || item.DestructiveHint,
		}
		specs = append(specs, spec)
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].Name < specs[j].Name })
	logx.Verbosef("plugin", "%s tools/list returned %d tools", t.proc.plugin.Name, len(specs))
	return specs, nil
}

// Call 执行一个工具。取消由调用方的 ctx 控制：C1 在 ctx 取消时会向插件
// 发 notifications/cancelled 并让本次等待立刻返回。
//
// arguments 是模型给出的原始 JSON 文本；空串按空对象发送。执行失败作为
// tool.Result 的 IsError 返回，与内置工具和 MCP 工具的约定一致。
func (t *Tools) Call(ctx context.Context, name string, arguments string) tool.Result {
	transport := t.proc.Transport()
	if transport == nil {
		return tool.Result{Text: "插件 " + t.proc.plugin.Name + " 未运行", IsError: true}
	}
	params := map[string]any{"name": name}
	if strings.TrimSpace(arguments) != "" {
		var args any
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return tool.Result{Text: "工具参数不是合法 JSON：" + err.Error(), IsError: true}
		}
		params["arguments"] = args
	}
	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Text    string `json:"text"`
		IsError bool   `json:"isError"`
	}
	logx.Verbosef("plugin", "%s tools/call %s", t.proc.plugin.Name, name)
	if err := transport.Request(ctx, "tools/call", params, &result); err != nil {
		logx.Warnf("plugin", "%s tools/call %s failed: %s", t.proc.plugin.Name, name, logx.SafeError(err))
		return tool.Result{Text: "插件 " + t.proc.plugin.Name + " 调用 " + name + " 失败：" + err.Error(), IsError: true}
	}
	parts := make([]string, 0, len(result.Content)+1)
	for _, item := range result.Content {
		if item.Type == "text" && item.Text != "" {
			parts = append(parts, item.Text)
		}
	}
	if result.Text != "" {
		parts = append(parts, result.Text)
	}
	text := strings.Join(parts, "\n\n")
	if strings.TrimSpace(text) == "" {
		if result.IsError {
			text = "工具返回错误但没有说明"
		} else {
			text = "（工具没有返回内容）"
		}
	}
	return tool.Result{Text: text, IsError: result.IsError}
}
