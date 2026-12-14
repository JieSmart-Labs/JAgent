// Package tool 定义工具目录的公共类型与审批策略：模型看到的参数 schema、
// 执行结果、风险分类，以及三档权限如何决定是否需要询问。
//
// 具体执行器在 internal/tools；MCP 服务器适配同一套类型。本包不依赖 UI。
package tool

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// MCPPrefix 是 MCP 工具名的固定前缀：mcp__<server>__<tool>。
const MCPPrefix = "mcp__"

// PluginPrefix 是插件工具名的固定前缀：plugin__<plugin>__<tool>。
const PluginPrefix = "plugin__"

// 三档审批模式。
const (
	PermissionAsk  = 0
	PermissionAuto = 1
	PermissionFull = 2
)

// Spec 是一个工具在模型眼里的样子，以及运行前应用需要知道的信息。
type Spec struct {
	Name        string
	Description string
	InputSchema map[string]any
	// Mutating 标记会修改文件或运行命令的工具；计划模式不把它们放进请求。
	Mutating bool
	// Network 标记会访问互联网的工具。
	Network bool
	// ReadOnly 是 MCP 的 readOnlyHint；没有它的 MCP 工具视为会修改。
	ReadOnly bool
	// Destructive 是 MCP 的 destructiveHint，在替我审批模式下始终询问。
	Destructive bool
}

// Result 是工具交回的内容。运行失败也作为结果返回，让模型自行调整，而
// 不是让整个回合失败。
type Result struct {
	Text    string
	IsError bool
	// DiffOld 与 DiffNew 是文件写入前后的文本，只供界面展示差异，不发给
	// 模型；超过工具上限时两者都为空。
	DiffOld string
	DiffNew string
	// ChildID 是 task 工具启动的子代理会话标识，只供界面跳转，不发给模型。
	ChildID string
	// TimedOut 表示命令跑满了超时被杀。这类命令是「主线程不会等它跑完」的
	// 长期任务（开发服务器、监听、tail -f 一类），界面不该把它当成一次已完成
	// 的工作记进状态胶囊，否则跑过一次开发服务器胶囊就再也不会消失。只供界面
	// 判断，不发给模型。
	TimedOut bool
}

// Risk 是审批决策依据的风险类别。
type Risk int

const (
	RiskRead Risk = iota
	RiskReadOutside
	RiskWrite
	RiskWriteOutside
	RiskExec
	RiskNetwork
	RiskMCP
	// RiskPlugin 是插件进程提供的工具。它与插件代码同权限、内容不受信任，
	// 按「至少等于执行命令」处理：在替我审批模式下同样按 Destructive 询问。
	RiskPlugin
)

// Label 是显示给用户的风险名称。
func (r Risk) Label() string {
	switch r {
	case RiskRead:
		return "读取工作区"
	case RiskReadOutside:
		return "读取工作区外"
	case RiskWrite:
		return "写入工作区"
	case RiskWriteOutside:
		return "写入工作区外"
	case RiskExec:
		return "执行命令"
	case RiskNetwork:
		return "访问网络"
	case RiskMCP:
		return "MCP 工具"
	case RiskPlugin:
		return "插件工具"
	}
	return "工具"
}

// ObjectSchema 生成工具参数的 JSON Schema 对象。
func ObjectSchema(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// StringProperty 构造一个字符串类型的 JSON Schema 属性。
func StringProperty(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

// IntegerProperty 构造一个整数类型的 JSON Schema 属性。
func IntegerProperty(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

// BooleanProperty 构造一个布尔类型的 JSON Schema 属性。
func BooleanProperty(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

// BuiltinSpecs 是应用自带工具的目录。描述遵循模型惯用的写法：做什么、
// 返回什么、什么时候用。
func BuiltinSpecs() []Spec {
	return []Spec{
		{
			Name:        "read_file",
			Description: "Read a text file from the workspace and return its lines with line numbers. Use it before editing a file.",
			InputSchema: ObjectSchema(map[string]any{
				"path":   StringProperty("File path, relative to the workspace or absolute."),
				"offset": IntegerProperty("Zero-based line to start at. Defaults to 0."),
				"limit":  IntegerProperty("Maximum lines to return. Defaults to 2000."),
			}, "path"),
			ReadOnly: true,
		},
		{
			Name:        "write_file",
			Description: "Create or overwrite a text file with the given content. Parent directories are created; the write replaces the file atomically.",
			InputSchema: ObjectSchema(map[string]any{
				"path":    StringProperty("File path, relative to the workspace or absolute."),
				"content": StringProperty("The complete new contents of the file."),
			}, "path", "content"),
			Mutating: true,
		},
		{
			Name:        "edit_file",
			Description: "Replace an exact string in a text file. Fails when old_string is missing, and fails when it appears more than once unless replace_all is true.",
			InputSchema: ObjectSchema(map[string]any{
				"path":        StringProperty("File path, relative to the workspace or absolute."),
				"old_string":  StringProperty("The exact text to replace."),
				"new_string":  StringProperty("The replacement text."),
				"replace_all": BooleanProperty("Replace every occurrence instead of requiring a unique match."),
			}, "path", "old_string", "new_string"),
			Mutating: true,
		},
		{
			Name:        "list_dir",
			Description: "List a directory's entries, with a trailing slash on directories.",
			InputSchema: ObjectSchema(map[string]any{
				"path": StringProperty("Directory path, relative to the workspace. Defaults to the workspace root."),
			}),
			ReadOnly: true,
		},
		{
			Name:        "glob",
			Description: "Find files by glob pattern, for example **/*.go or cmd/*.sh. Matches paths relative to the workspace.",
			InputSchema: ObjectSchema(map[string]any{
				"pattern": StringProperty("Glob pattern. ** crosses directories."),
				"path":    StringProperty("Directory to search in. Defaults to the workspace root."),
			}, "pattern"),
			ReadOnly: true,
		},
		{
			Name:        "grep",
			Description: "Search file contents with a regular expression and return matching lines as path:line: text.",
			InputSchema: ObjectSchema(map[string]any{
				"pattern":     StringProperty("Regular expression (Go RE2 syntax)."),
				"path":        StringProperty("File or directory to search. Defaults to the workspace root."),
				"glob":        StringProperty("Only search files whose relative path matches this glob, for example **/*.go."),
				"ignore_case": BooleanProperty("Match case-insensitively."),
			}, "pattern"),
			ReadOnly: true,
		},
		{
			Name:        "bash",
			Description: "Run a shell command in the workspace and return its exit code and combined output. Prefer file tools when they do the job; commands that change the machine are subject to approval.",
			InputSchema: ObjectSchema(map[string]any{
				"command": StringProperty("The command line to run."),
				// 参数说明按 ZCode 的写法：说清做什么、不复述命令，这条会直接显示给用户。
				"description": StringProperty("Say what the command does in plain words, in the user's language, such as \"查找滚动事件相关代码\". Do not echo the command's text, its flags, or file paths - the user reads this description, often without seeing the command."),
				"timeout_ms":  IntegerProperty("Timeout in milliseconds. Defaults to 120000, maximum 600000."),
			}, "command", "description"),
			Mutating: true,
		},
		{
			Name:        "fetch",
			Description: "Fetch a URL over HTTP(S) and return its status, content type and text. HTML is reduced to readable text.",
			InputSchema: ObjectSchema(map[string]any{
				"url": StringProperty("The absolute http:// or https:// URL to fetch."),
			}, "url"),
			Network:  true,
			ReadOnly: true,
		},
		{
			Name:        "skill",
			Description: "Load the full instructions of a skill by name. Call it when a skill's description matches the task, or when the user names a skill.",
			InputSchema: ObjectSchema(map[string]any{
				"name": StringProperty("The skill's name, as listed in the system prompt."),
			}, "name"),
			ReadOnly: true,
		},
		{
			Name: "task",
			Description: "Delegate a self-contained task to a subagent and return immediately. The subagent works in its own conversation with its own context; " +
				"its conclusion is reported back into this conversation automatically and starts a new turn. Use it for research or multi-step work " +
				"whose intermediate steps would clutter this conversation.",
			InputSchema: ObjectSchema(map[string]any{
				"description": StringProperty("A short title for this delegated task, shown to the user in their language. Six words at most."),
				"prompt":      StringProperty("The complete, self-contained instructions for the subagent. It cannot see this conversation, so include every fact it needs."),
				"agent":       StringProperty("Subagent name, as listed in the system prompt. Defaults to general."),
			}, "description", "prompt"),
		},
		{
			Name: "agent",
			Description: "Inspect or steer a running subagent. action=status returns its recent steps and whether it is waiting for approval; " +
				"action=send injects a message the subagent reads before its next step.",
			InputSchema: ObjectSchema(map[string]any{
				"action":  StringProperty("Either status or send."),
				"id":      StringProperty("The conversation id returned by task."),
				"message": StringProperty("For action=send: what the subagent should take into account."),
			}, "action", "id"),
			ReadOnly: true,
		},
		{
			Name: "session",
			Description: "Read another conversation the user referenced in the message, by its id or title: its title, workspace and recent messages. " +
				"Use it when the user points at a conversation (as #title) and you need what was said there.",
			InputSchema: ObjectSchema(map[string]any{
				"id":    StringProperty("The conversation id, as session_list returns it. Takes precedence over title."),
				"title": StringProperty("The conversation's title, as the user wrote it after #. Used when id is empty."),
			}),
			ReadOnly: true,
		},
		{
			Name:        "session_list",
			Description: "List the conversations the user can reference, with their ids, titles and projects. Use it to find the id of a conversation by title.",
			InputSchema: ObjectSchema(map[string]any{}),
			ReadOnly:    true,
		},
		{
			Name: "todo_write",
			Description: "Record the task checklist for a multi-step job so the user can follow along. Send the complete list every time, " +
				"with each item's status: pending, active for the one in progress, or done. Send an empty list when the job is finished.",
			InputSchema: ObjectSchema(map[string]any{
				"todos": map[string]any{
					"type":        "array",
					"description": "The complete checklist, in the order the user should read it.",
					"items": ObjectSchema(map[string]any{
						"content": StringProperty("What this step does, in the user's language."),
						"status": map[string]any{
							"type": "string",
							"enum": []string{"pending", "active", "done"},
						},
					}, "content", "status"),
				},
			}, "todos"),
		},
	}
}

// NeedsApproval 把三档权限套到风险上。工作区内读写直接执行；工作区外
// 访问、命令与网络由模式决定。
func NeedsApproval(mode int, risk Risk, spec Spec, name, arguments string) bool {
	if mode >= PermissionFull {
		return false
	}
	switch risk {
	case RiskRead, RiskWrite:
		return false
	case RiskReadOutside:
		return mode == PermissionAsk
	case RiskWriteOutside:
		return mode <= PermissionAuto
	case RiskExec:
		if mode == PermissionAsk {
			return true
		}
		return RiskyCommand(ArgString(arguments, "command"))
	case RiskNetwork:
		return mode == PermissionAsk
	case RiskMCP:
		if mode == PermissionAsk {
			return true
		}
		return spec.Destructive
	case RiskPlugin:
		// 插件工具是插件的任意代码，没办法像命令那样命中风险词表，因此
		// 取「至少等于执行命令」的严格侧：询问与替我审批模式都要问，
		// 完全访问模式在前面已直接放行。
		return true
	}
	return true
}

// ApprovalKey 命名"总是允许"覆盖的范围：一个工具、命令首词、域名，或
// 单个 MCP、插件工具。它是会话级的，宽 key 的效果在下次调用时可见。
func ApprovalKey(name, arguments string) string {
	switch {
	case strings.HasPrefix(name, MCPPrefix), strings.HasPrefix(name, PluginPrefix):
		return name
	case name == "bash":
		fields := strings.Fields(ArgString(arguments, "command"))
		if len(fields) == 0 {
			return "bash"
		}
		return "bash:" + strings.ToLower(fields[0])
	case name == "fetch":
		if host := FetchHost(ArgString(arguments, "url")); host != "" {
			return "fetch:" + host
		}
		return "fetch"
	}
	return name
}

// FetchHost 返回 URL 的主机名，解析失败时返回空串。
func FetchHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

// riskyCommands 是替我审批模式下会转为询问的命令词。它是下限，不是沙箱：
// 完全访问模式没有这些限制。
var riskyCommands = []string{
	"rm ", "rmdir", "sudo", "dd ", "mkfs", "shutdown", "reboot", "halt",
	"chmod", "chown", "kill", "pkill", "truncate", "mv ",
	"git push", "git reset --hard", "git clean",
	"> /dev/", "| sh", "| bash", "|sh", "|bash", "curl ", "wget ",
}

// RiskyCommand 报告命令是否命中风险词表。
func RiskyCommand(command string) bool {
	command = " " + strings.ToLower(strings.TrimSpace(command)) + " "
	for _, word := range riskyCommands {
		if strings.Contains(command, " "+word) || strings.HasPrefix(strings.TrimSpace(command), word) {
			return true
		}
	}
	return false
}

// DecodeArgs 把调用参数解码到 v。空参数表示空对象，即无参数工具接受的
// 形式。
func DecodeArgs(raw string, v any) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "{}"
	}
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		return fmt.Errorf("工具参数不是合法 JSON：%w", err)
	}
	return nil
}

// ArgString 读取一个字符串参数而不让整个调用失败。
func ArgString(raw, key string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}
