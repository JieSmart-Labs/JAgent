// Package plugins 发现并校验插件目录：读取 plugin.json，按清单把技能、
// 子代理与 MCP 服务器并入应用，并为可执行组件提供进程、工具与 hook 通道。
//
// 本包只负责协议与生命周期，不起进程、不做信任判断、不决定 hook 的收紧
// 策略；那些在 internal/app。本包不依赖 UI。
package plugins

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"jagent/internal/config"
	"jagent/internal/version"
)

// State 是插件在被宿主发现后的可用状态。前期只有清单层面的三种：正常、
// 清单非法、与应用版本不兼容。
type State string

const (
	// StateOK 表示清单校验通过，声明式组件可以加载。
	StateOK State = "ok"
	// StateInvalid 表示清单不合法；诊断里带具体字段与原因，不加载任何组件。
	StateInvalid State = "invalid"
	// StateIncompatible 表示 engines.jagent 与当前版本不符；同样不加载组件。
	StateIncompatible State = "incompatible"
)

// 插件可用的运行时。exec 表示 main 是自带的可执行文件。
const (
	RuntimeNode = "node"
	RuntimeExec = "exec"
)

// grant 白名单：宿主开放给插件的通道，不是操作系统权限。
const (
	GrantSessionsRead  = "sessions.read"
	GrantSessionsWrite = "sessions.write"
	GrantNotifications = "notifications"
)

// GrantList 是全部合法 grant 值，顺序固定便于展示与测试。
var GrantList = []string{GrantSessionsRead, GrantSessionsWrite, GrantNotifications}

// HookEvent 是插件可以拦截的会话事件名。七个事件覆盖「会话开始 → 提交 →
// 调工具 → 结束」全链路，取值与 docs/specs/plugin-platform/spec.md 第 7 节
// 一致。
type HookEvent string

const (
	// HookSessionStart 在回合开始前触发，插件只能观察，不能阻断。
	HookSessionStart HookEvent = "SessionStart"
	// HookUserPromptSubmit 在用户消息进入回合前触发，可以拒绝提交。
	HookUserPromptSubmit HookEvent = "UserPromptSubmit"
	// HookPreToolUse 在工具审批判定之前触发，可以把调用往严格侧收紧。
	HookPreToolUse HookEvent = "PreToolUse"
	// HookPermissionRequest 在即将询问用户时触发，可以代用户拒绝。
	HookPermissionRequest HookEvent = "PermissionRequest"
	// HookPostToolUse 在工具成功返回、写回结果之前触发，可以改写结果文本。
	HookPostToolUse HookEvent = "PostToolUse"
	// HookPostToolUseFailure 在工具返回错误、写回结果之前触发，可以改写错误
	// 文本。
	HookPostToolUseFailure HookEvent = "PostToolUseFailure"
	// HookStop 在回合即将结束时触发，可以要求再跑一轮。
	HookStop HookEvent = "Stop"
)

// HookEvents 是全部合法 hook 事件，顺序固定便于展示与测试。
var HookEvents = []HookEvent{
	HookSessionStart,
	HookUserPromptSubmit,
	HookPreToolUse,
	HookPermissionRequest,
	HookPostToolUse,
	HookPostToolUseFailure,
	HookStop,
}

// ValidHookEvent 报告 name 是否是一个合法的 hook 事件名。
func ValidHookEvent(name string) bool {
	for _, known := range HookEvents {
		if name == string(known) {
			return true
		}
	}
	return false
}

// hookEventNames 把合法事件拼成一行，供诊断说明可选项。
func hookEventNames() string {
	names := make([]string, 0, len(HookEvents))
	for _, event := range HookEvents {
		names = append(names, string(event))
	}
	return strings.Join(names, "、")
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// Diagnostic 是一条校验诊断。Field 是清单里的字段路径（如
// "mcpServers.demo.command"），Problem 是给人看的中文原因。
//
// Warning 为真表示这条诊断不阻止插件加载，只是提醒清单里有可疑内容（例如
// 拼错的字段名被忽略）。State 仍然是 ok。
type Diagnostic struct {
	Field   string
	Problem string
	Warning bool
}

// String 把诊断写成一行，供 /plugins 与设置页展示。
func (d Diagnostic) String() string {
	if d.Field == "" {
		return d.Problem
	}
	return d.Field + "：" + d.Problem
}

// Manifest 是 plugin.json 的解析结果。Skills、Agents 与 Main 保存相对插件
// 根目录的路径；越界路径在清单非法时被清空，因此调用方拼路径前只看 State
// 就够了。
type Manifest struct {
	Name         string
	Version      string
	Description  string
	EngineJagent string
	Skills       string
	Agents       string
	MCPServers   map[string]config.MCPServer
	Main         string
	Runtime      string
	Grants       []string
	// Hooks 是插件要求拦截的会话事件名，已去重且按首次出现顺序排列。
	Hooks []string
}

// rawManifest 是 plugin.json 的磁盘结构。指针字段用来区分「没写」与「写了
// 空值」，空值按非法处理而不是静默当默认。
type rawManifest struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Engines     struct {
		Jagent string `json:"jagent"`
	} `json:"engines"`
	Skills     string                  `json:"skills"`
	Agents     string                  `json:"agents"`
	MCPServers map[string]rawMCPServer `json:"mcpServers"`
	Main       string                  `json:"main"`
	Runtime    string                  `json:"runtime"`
	Grants     []string                `json:"grants"`
	Hooks      []string                `json:"hooks"`
}

// rawMCPServer 与 config.MCPServer 同构，额外接受 MCP 配置里常见的 type
// 写法作为 transport 的别名。
type rawMCPServer struct {
	Transport string            `json:"transport"`
	Type      string            `json:"type"`
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       map[string]string `json:"env"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	Enabled   *bool             `json:"enabled"`
}

// ParseManifest 解析并校验一份 plugin.json。dirName 是插件目录名，必须与
// 清单里的 name 一致；dir 是插件根目录，用来检查路径越界并解析组件目录。
//
// 返回值中的 Manifest 在非法清单上也保留已解析的字段，便于诊断与展示；
// 调用方必须按 State 决定是否使用组件。
func ParseManifest(dirName, dir string, data []byte) (Manifest, State, []Diagnostic) {
	var raw rawManifest
	if err := json.Unmarshal(data, &raw); err != nil {
		return Manifest{Name: dirName}, StateInvalid, []Diagnostic{{
			Problem: "plugin.json 不是合法 JSON：" + err.Error(),
		}}
	}
	m := Manifest{
		Name:         strings.TrimSpace(raw.Name),
		Version:      strings.TrimSpace(raw.Version),
		Description:  strings.TrimSpace(raw.Description),
		EngineJagent: strings.TrimSpace(raw.Engines.Jagent),
		Skills:       strings.TrimSpace(raw.Skills),
		Agents:       strings.TrimSpace(raw.Agents),
		Main:         strings.TrimSpace(raw.Main),
		Runtime:      strings.TrimSpace(raw.Runtime),
		Grants:       raw.Grants,
	}
	var diags []Diagnostic
	add := func(field, problem string) {
		diags = append(diags, Diagnostic{Field: field, Problem: problem})
	}
	warn := func(field, problem string) {
		diags = append(diags, Diagnostic{Field: field, Problem: problem, Warning: true})
	}

	// 未知的顶层字段只警告不阻止加载，但要指出来：把 hooks 写成 hook、grants
	// 写成 grant 时，插件会静默地什么都不做，作者很难自己找到原因。
	for _, field := range unknownTopLevelFields(data) {
		hint := ""
		if suggestion, ok := closeFieldName(field); ok {
			hint = fmt.Sprintf("（是否想写 %q？）", suggestion)
		}
		warn(field, "未知字段，已忽略"+hint)
	}

	if m.Name == "" {
		add("name", "必填")
	} else if !namePattern.MatchString(m.Name) {
		add("name", fmt.Sprintf("%q 不合法，应匹配 %s", m.Name, namePattern.String()))
	} else if m.Name != dirName {
		add("name", fmt.Sprintf("%q 与目录名 %q 不一致", m.Name, dirName))
	}
	if m.Version == "" {
		m.Version = "0.0.0"
	}

	// 组件路径必须在插件根内；越界路径整体判非法，避免读到目录外。
	m.Skills = checkInside(add, dir, "skills", m.Skills)
	m.Agents = checkInside(add, dir, "agents", m.Agents)
	m.Main = checkInside(add, dir, "main", m.Main)

	if m.Runtime != "" && m.Runtime != RuntimeNode && m.Runtime != RuntimeExec {
		add("runtime", fmt.Sprintf("%q 不支持，只能是 %s 或 %s", m.Runtime, RuntimeNode, RuntimeExec))
	}
	if (m.Main == "") != (m.Runtime == "") {
		add("main", "main 与 runtime 必须同时给出")
	}

	for _, grant := range m.Grants {
		if !validGrant(strings.TrimSpace(grant)) {
			add("grants", fmt.Sprintf("%q 不在白名单（%s）", grant, strings.Join(GrantList, "、")))
		}
	}

	// hook 事件必须是白名单里的名字；去重保留首次出现顺序，重复声明不报错。
	seenHooks := make(map[string]bool, len(raw.Hooks))
	for _, hook := range raw.Hooks {
		name := strings.TrimSpace(hook)
		if !ValidHookEvent(name) {
			add("hooks", fmt.Sprintf("%q 不是已知事件（%s）", hook, hookEventNames()))
			continue
		}
		if seenHooks[name] {
			continue
		}
		seenHooks[name] = true
		m.Hooks = append(m.Hooks, name)
	}

	m.MCPServers = make(map[string]config.MCPServer, len(raw.MCPServers))
	for name, srv := range raw.MCPServers {
		transport := strings.TrimSpace(srv.Transport)
		if transport == "" {
			transport = strings.TrimSpace(srv.Type)
		}
		serverName := strings.TrimSpace(name)
		if serverName == "" {
			add("mcpServers", "服务器名不能为空")
			continue
		}
		enabled := true
		if srv.Enabled != nil {
			enabled = *srv.Enabled
		}
		m.MCPServers[serverName] = config.MCPServer{
			Name:      serverName,
			Enabled:   enabled,
			Transport: transport,
			Command:   strings.TrimSpace(srv.Command),
			Args:      srv.Args,
			Env:       srv.Env,
			URL:       strings.TrimSpace(srv.URL),
			Headers:   srv.Headers,
		}
	}

	// 只有非警告的诊断阻止加载；警告随清单一起返回，但清单仍然可用。
	hasError := false
	for _, diag := range diags {
		if !diag.Warning {
			hasError = true
			break
		}
	}
	if hasError {
		return m, StateInvalid, diags
	}
	if m.EngineJagent != "" {
		ok, err := EngineSatisfied(m.EngineJagent, version.Number)
		if err != nil {
			return m, StateInvalid, []Diagnostic{{Field: "engines.jagent", Problem: err.Error()}}
		}
		if !ok {
			return m, StateIncompatible, []Diagnostic{{
				Field:   "engines.jagent",
				Problem: fmt.Sprintf("要求 %s，当前应用是 %s", m.EngineJagent, version.Number),
			}}
		}
	}
	return m, StateOK, diags
}

// knownTopLevelFields 是 plugin.json 允许的顶层字段。新增字段时同步这条表，
// 否则它会被当成未知字段警告。
var knownTopLevelFields = map[string]bool{
	"name":        true,
	"version":     true,
	"description": true,
	"engines":     true,
	"skills":      true,
	"agents":      true,
	"mcpServers":  true,
	"main":        true,
	"runtime":     true,
	"grants":      true,
	"hooks":       true,
}

// unknownTopLevelFields 返回清单里本包不认识的顶层字段，按出现顺序。不是对象
// 的 JSON（如数组或标量）返回空，交给 JSON 解码的错误路径处理。
func unknownTopLevelFields(data []byte) []string {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil
	}
	unknown := make([]string, 0)
	for field := range top {
		if !knownTopLevelFields[field] {
			unknown = append(unknown, field)
		}
	}
	sort.Strings(unknown)
	return unknown
}

// closeFieldName 在已知字段里找一个与 misspelled 只差编辑距离 1 的名字，用来
// 在警告里提示「是否想写 hooks」。找不到返回 false。
func closeFieldName(misspelled string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(misspelled))
	if lower == "" {
		return "", false
	}
	for known := range knownTopLevelFields {
		if known == lower {
			return "", false
		}
		if editDistanceAtMostOne(lower, known) {
			return known, true
		}
	}
	return "", false
}

// editDistanceAtMostOne 报告 a 与 b 能否用一次增、删、改或换位变成对方。
func editDistanceAtMostOne(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if len(a) == len(b) {
		// 等长：允许一处替换（跳过这一位后其余必须相同）。
		return a[i+1:] == b[i+1:]
	}
	// 不等长：允许 b 多一个字符。
	return a[i:] == b[i+1:]
}

// checkInside 校验一个相对路径在插件根内，返回 filepath.Clean 之后的相对路径。
// 绝对路径与含 `..` 的越界路径都判非法；越界时返回空串，让调用方不会去读
// 目录外的内容。
func checkInside(add func(field, problem string), dir, field, raw string) string {
	if raw == "" {
		return ""
	}
	if filepath.IsAbs(raw) {
		add(field, "必须是相对插件根目录的路径")
		return ""
	}
	clean := filepath.Clean(raw)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		add(field, fmt.Sprintf("%q 指向插件目录之外", raw))
		return ""
	}
	abs := filepath.Join(dir, clean)
	if !insideDir(dir, abs) {
		add(field, fmt.Sprintf("%q 指向插件目录之外", raw))
		return ""
	}
	return clean
}

// insideDir 报告 abs 是否在 root 之内（含相等）。
func insideDir(root, abs string) bool {
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// SameOrInside 报告 abs 是否等于 root 或在 root 之下。卸载插件时用它确认待
// 删目录确实是插件根下的条目，而不是被改坏的路径。
func SameOrInside(root, abs string) bool {
	return insideDir(root, abs)
}

func validGrant(grant string) bool {
	for _, known := range GrantList {
		if grant == known {
			return true
		}
	}
	return false
}

// EngineSatisfied 报告约束与版本是否匹配。只支持 `^x.y.z`（同主版本且不低于
// 给定版本）与精确 `x.y.z`，不接受范围表达式，解析失败返回错误。
func EngineSatisfied(constraint, current string) (bool, error) {
	constraint = strings.TrimSpace(constraint)
	current = strings.TrimSpace(current)
	cur, err := parseSemver(current)
	if err != nil {
		return false, fmt.Errorf("无法比较：当前版本 %q %v", current, err)
	}
	if strings.HasPrefix(constraint, "^") {
		want, err := parseSemver(strings.TrimSpace(constraint[1:]))
		if err != nil {
			return false, fmt.Errorf("%q 不合法，只支持 ^x.y.z 或 x.y.z", constraint)
		}
		if cur[0] != want[0] {
			return false, nil
		}
		return compareSemver(cur, want) >= 0, nil
	}
	want, err := parseSemver(constraint)
	if err != nil {
		return false, fmt.Errorf("%q 不合法，只支持 ^x.y.z 或 x.y.z", constraint)
	}
	return compareSemver(cur, want) == 0, nil
}

// parseSemver 解析严格三段版本号；前导 v 与预发布后缀不接受。
func parseSemver(v string) ([3]int, error) {
	var out [3]int
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, fmt.Errorf("应为 x.y.z")
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return out, fmt.Errorf("%q 不是数字", part)
		}
		out[i] = n
	}
	return out, nil
}

// compareSemver 按 主、次、修订 的顺序比较。
func compareSemver(a, b [3]int) int {
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// readManifest 读取并解析插件目录下的 plugin.json。清单不存在时报
// StateInvalid，因为插件必须有清单才能被识别。
func readManifest(dirName, dir string) (Manifest, State, []Diagnostic) {
	data, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		return Manifest{Name: dirName}, StateInvalid, []Diagnostic{{
			Field:   "plugin.json",
			Problem: "读取失败：" + err.Error(),
		}}
	}
	return ParseManifest(dirName, dir, data)
}

// sortedServerNames 返回插件声明的 MCP 服务器名，按字典序。
func sortedServerNames(servers map[string]config.MCPServer) []string {
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
