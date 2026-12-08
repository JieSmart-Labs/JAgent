package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"
)

// The app's tools are what the model can call beside talking: files, search,
// a shell, the network, skills, and whatever MCP servers offer. Each one
// carries the schema the model reads and the risk the approval policy uses.

const toolResultLimit = 32 << 10

// permissionAsk, permissionAuto and permissionFull are the three approval
// modes the composer's pill chooses.
const (
	permissionAsk  = 0
	permissionAuto = 1
	permissionFull = 2
)

// toolSpec is one tool as the model sees it, plus what the app needs to know
// before running it.
type toolSpec struct {
	Name        string
	Description string
	InputSchema map[string]any
	// Mutating marks a tool that changes files or runs commands; plan mode
	// leaves those out of the request.
	Mutating bool
	// Network marks a tool that reaches the internet.
	Network bool
	// ReadOnly is the MCP readOnlyHint; MCP tools without it are mutating.
	ReadOnly bool
	// Destructive is the MCP destructiveHint, which always asks in the
	// auto-approval mode.
	Destructive bool
}

// toolResult is what a tool hands back. A tool that fails to run says so as
// a result, so the model can correct itself instead of the turn dying.
type toolResult struct {
	Text    string
	IsError bool
}

// toolRisk is the category an approval decision is made from.
type toolRisk int

const (
	riskRead toolRisk = iota
	riskReadOutside
	riskWrite
	riskWriteOutside
	riskExec
	riskNetwork
	riskMCP
)

func (r toolRisk) label() string {
	switch r {
	case riskRead:
		return "读取工作区"
	case riskReadOutside:
		return "读取工作区外"
	case riskWrite:
		return "写入工作区"
	case riskWriteOutside:
		return "写入工作区外"
	case riskExec:
		return "执行命令"
	case riskNetwork:
		return "访问网络"
	case riskMCP:
		return "MCP 工具"
	}
	return "工具"
}

// objectSchema is a JSON Schema object for a tool's parameters.
func objectSchema(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func stringProperty(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func integerProperty(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func booleanProperty(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

// builtinToolSpecs is every tool the app ships. The descriptions follow the
// model's idiom: what the tool does, what it returns, and when to use it.
func builtinToolSpecs() []toolSpec {
	return []toolSpec{
		{
			Name:        "read_file",
			Description: "Read a text file from the workspace and return its lines with line numbers. Use it before editing a file.",
			InputSchema: objectSchema(map[string]any{
				"path":   stringProperty("File path, relative to the workspace or absolute."),
				"offset": integerProperty("Zero-based line to start at. Defaults to 0."),
				"limit":  integerProperty("Maximum lines to return. Defaults to 2000."),
			}, "path"),
			ReadOnly: true,
		},
		{
			Name:        "write_file",
			Description: "Create or overwrite a text file with the given content. Parent directories are created; the write replaces the file atomically.",
			InputSchema: objectSchema(map[string]any{
				"path":    stringProperty("File path, relative to the workspace or absolute."),
				"content": stringProperty("The complete new contents of the file."),
			}, "path", "content"),
			Mutating: true,
		},
		{
			Name:        "edit_file",
			Description: "Replace an exact string in a text file. Fails when old_string is missing, and fails when it appears more than once unless replace_all is true.",
			InputSchema: objectSchema(map[string]any{
				"path":        stringProperty("File path, relative to the workspace or absolute."),
				"old_string":  stringProperty("The exact text to replace."),
				"new_string":  stringProperty("The replacement text."),
				"replace_all": booleanProperty("Replace every occurrence instead of requiring a unique match."),
			}, "path", "old_string", "new_string"),
			Mutating: true,
		},
		{
			Name:        "list_dir",
			Description: "List a directory's entries, with a trailing slash on directories.",
			InputSchema: objectSchema(map[string]any{
				"path": stringProperty("Directory path, relative to the workspace. Defaults to the workspace root."),
			}),
			ReadOnly: true,
		},
		{
			Name:        "glob",
			Description: "Find files by glob pattern, for example **/*.go or cmd/*.sh. Matches paths relative to the workspace.",
			InputSchema: objectSchema(map[string]any{
				"pattern": stringProperty("Glob pattern. ** crosses directories."),
				"path":    stringProperty("Directory to search in. Defaults to the workspace root."),
			}, "pattern"),
			ReadOnly: true,
		},
		{
			Name:        "grep",
			Description: "Search file contents with a regular expression and return matching lines as path:line: text.",
			InputSchema: objectSchema(map[string]any{
				"pattern":     stringProperty("Regular expression (Go RE2 syntax)."),
				"path":        stringProperty("File or directory to search. Defaults to the workspace root."),
				"glob":        stringProperty("Only search files whose relative path matches this glob, for example **/*.go."),
				"ignore_case": booleanProperty("Match case-insensitively."),
			}, "pattern"),
			ReadOnly: true,
		},
		{
			Name:        "bash",
			Description: "Run a shell command in the workspace and return its exit code and combined output. Prefer file tools when they do the job; commands that change the machine are subject to approval.",
			InputSchema: objectSchema(map[string]any{
				"command":    stringProperty("The command line to run."),
				"timeout_ms": integerProperty("Timeout in milliseconds. Defaults to 120000, maximum 600000."),
			}, "command"),
			Mutating: true,
		},
		{
			Name:        "fetch",
			Description: "Fetch a URL over HTTP(S) and return its status, content type and text. HTML is reduced to readable text.",
			InputSchema: objectSchema(map[string]any{
				"url": stringProperty("The absolute http:// or https:// URL to fetch."),
			}, "url"),
			Network:  true,
			ReadOnly: true,
		},
		{
			Name:        "skill",
			Description: "Load the full instructions of a skill by name. Call it when a skill's description matches the task, or when the user names a skill.",
			InputSchema: objectSchema(map[string]any{
				"name": stringProperty("The skill's name, as listed in the system prompt."),
			}, "name"),
			ReadOnly: true,
		},
	}
}

// toolSpecs is the catalog a request carries: built-ins plus MCP tools. Plan
// mode drops everything that could change the machine.
func (a *app) toolSpecs(planMode bool) []toolSpec {
	specs := builtinToolSpecs()
	if a.mcp != nil {
		specs = append(specs, a.mcp.specs()...)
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

// toolSpecNamed finds one tool by name.
func (a *app) toolSpecNamed(name string) (toolSpec, bool) {
	for _, spec := range a.toolSpecs(false) {
		if spec.Name == name {
			return spec, true
		}
	}
	return toolSpec{}, false
}

// toolRiskOf classifies a call so the permission mode can decide whether to
// ask. It reads arguments, so a malformed call still gets a plausible risk.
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

// needsApproval applies the three modes to a risk. Workspace reads and writes
// run unattended; outside access, commands and the network are what the modes
// moderate.
func needsApproval(mode int, risk toolRisk, spec toolSpec, call *toolCall) bool {
	if mode >= permissionFull {
		return false
	}
	switch risk {
	case riskRead, riskWrite:
		return false
	case riskReadOutside:
		return mode == permissionAsk
	case riskWriteOutside:
		return mode <= permissionAuto
	case riskExec:
		if mode == permissionAsk {
			return true
		}
		return riskyCommand(argString(call.Arguments, "command"))
	case riskNetwork:
		return mode == permissionAsk
	case riskMCP:
		if mode == permissionAsk {
			return true
		}
		return spec.Destructive
	}
	return true
}

// approvalKey names what "always allow" covers: a tool, a command's first
// word, a host, or one MCP tool. Session-wide, so a broad key stays visible
// by its effect on the next call.
func approvalKey(call *toolCall) string {
	switch {
	case strings.HasPrefix(call.Name, mcpToolPrefix):
		return call.Name
	case call.Name == "bash":
		fields := strings.Fields(argString(call.Arguments, "command"))
		if len(fields) == 0 {
			return "bash"
		}
		return "bash:" + strings.ToLower(fields[0])
	case call.Name == "fetch":
		if host := fetchHost(argString(call.Arguments, "url")); host != "" {
			return "fetch:" + host
		}
		return "fetch"
	}
	return call.Name
}

// riskyCommands are the words that make an auto-approved shell command ask
// instead. The list is a floor, not a sandbox: full access mode has none.
var riskyCommands = []string{
	"rm ", "rmdir", "sudo", "dd ", "mkfs", "shutdown", "reboot", "halt",
	"chmod", "chown", "kill", "pkill", "truncate", "mv ",
	"git push", "git reset --hard", "git clean",
	"> /dev/", "| sh", "| bash", "|sh", "|bash", "curl ", "wget ",
}

func riskyCommand(command string) bool {
	command = " " + strings.ToLower(strings.TrimSpace(command)) + " "
	for _, word := range riskyCommands {
		if strings.Contains(command, " "+word) || strings.HasPrefix(strings.TrimSpace(command), word) {
			return true
		}
	}
	return false
}

// executeTool runs one call and reports the outcome. A panic in a tool must
// not take the app down.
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
	status := "ok"
	if res.IsError {
		status = "error"
	}
	log.Printf("tool: %s status=%s took=%v bytes=%d", call.Name, status, time.Since(start), len(res.Text))
	return res
}

// runBuiltinTool dispatches the app's own tools.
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

// decodeToolArgs reads a call's arguments into v. Empty arguments mean an
// empty object, which is what no-argument tools take.
func decodeToolArgs(raw string, v any) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "{}"
	}
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		return fmt.Errorf("工具参数不是合法 JSON：%w", err)
	}
	return nil
}

// argString peeks at one string argument without failing the whole call.
func argString(raw, key string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

// truncateToolText keeps a result inside the model's budget, cutting at a
// rune boundary and saying so.
func truncateToolText(s string) string {
	if len(s) <= toolResultLimit {
		return s
	}
	cut := toolResultLimit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n…（结果过长，已截断）"
}

// toolPathInside reports whether a path argument resolves inside the
// workspace. The path is only read; no file is touched.
func (a *app) toolPathInside(path string) bool {
	_, inside := a.resolveToolPath(path)
	return inside
}
