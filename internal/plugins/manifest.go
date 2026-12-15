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
// 调工具 → 结束」全链路。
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
	// Settings 是插件声明的自带设置项，已去重、按声明顺序排列。宿主据此在
	// 设置页渲染控件，并在激活时把合并后的值交给插件。空切片表示插件没有
	// 可配置项。
	Settings []SettingSpec
	// SettingsUI 控制插件设置入口出现在宿主的哪些位置，以及「设置 → 插件」
	// 列表项里是否展示可展开的「设置」按钮。未声明时：有 settings 默认允许
	// 在插件项内展开，且不往设置左栏、侧栏、右上角额外插入口。
	SettingsUI SettingsUI
	// Mention 控制插件是否允许在输入框里通过 @ 唤出补全列表并被用户点名使用。
	// 默认关闭（Enabled=false），需由插件自己在 plugin.json 里显式开启。
	Mention MentionSpec
}

// MentionSpec 描述插件在输入框 @ 补全列表中的展示与行为。默认关闭；插件在
// plugin.json 中可写 `"mention": true` 或对象形态进行细粒度配置。
type MentionSpec struct {
	Enabled     bool
	Name        string
	Description string
	Icon        string
	Prompt      string
}

// MentionName 返回 @ 唤出时使用的标识名，缺省回落到 Manifest.Name。
func (m Manifest) MentionName() string {
	if name := strings.TrimSpace(m.Mention.Name); name != "" {
		return name
	}
	return m.Name
}

// SettingsEntrySlot 是插件设置入口可以挂靠的宿主位置。插件可以全部声明，
// 也可以只选其中任意几个。
type SettingsEntrySlot string

const (
	// EntrySettings 在设置对话框左侧分区列表里增加一项独立入口。
	EntrySettings SettingsEntrySlot = "settings"
	// EntrySidebar 在主窗口左侧导航栏底部增加一项入口。
	EntrySidebar SettingsEntrySlot = "sidebar"
	// EntryTopRight 在主窗口右上角图标区增加一枚图标按钮。
	EntryTopRight SettingsEntrySlot = "topRight"
)

// SettingsEntrySlots 是全部合法的入口位置，顺序固定便于诊断与测试。
var SettingsEntrySlots = []SettingsEntrySlot{EntrySettings, EntrySidebar, EntryTopRight}

// ValidSettingsEntrySlot 报告 slot 是否是已知的设置入口位置。
func ValidSettingsEntrySlot(slot SettingsEntrySlot) bool {
	for _, known := range SettingsEntrySlots {
		if slot == known {
			return true
		}
	}
	return false
}

// SettingsUI 描述插件希望在宿主界面哪些位置提供设置入口。
type SettingsUI struct {
	// Title 是入口显示的标题；缺省时回落到 Manifest.Name。
	Title string
	// Icon 是入口使用的图标名（对应 kit 的白名单名）；空串或未知名字由
	// 界面回落到默认拼图图标。
	Icon string
	// Entries 是插件声明的外部入口位置，已去重并保留首次声明顺序。
	Entries []SettingsEntrySlot
	// Inline 控制「设置 → 插件」列表里该插件卡片是否显示可展开的「设置」
	// 入口。插件未显式配置时，声明了 settings 默认为 true，否则为 false。
	Inline bool
}

// HasSettingsEntry 报告清单是否在指定位置声明了设置入口。
func (m Manifest) HasSettingsEntry(slot SettingsEntrySlot) bool {
	for _, item := range m.SettingsUI.Entries {
		if item == slot {
			return true
		}
	}
	return false
}

// HasInlineSettings 报告「设置 → 插件」里的插件卡片是否应当展示可展开的
// 设置区域：既需要插件允许内联展示，也需要至少有一项声明的设置。
func (m Manifest) HasInlineSettings() bool {
	return m.SettingsUI.Inline && len(m.Settings) > 0
}

// SettingsDisplayTitle 返回入口展示用的标题，缺省回落到插件名。
func (m Manifest) SettingsDisplayTitle() string {
	if title := strings.TrimSpace(m.SettingsUI.Title); title != "" {
		return title
	}
	return m.Name
}

// SettingType 是设置项的值类型，决定宿主渲染什么控件、以及如何校验写入值。
type SettingType string

const (
	// SettingString 是一段单行文本。
	SettingString SettingType = "string"
	// SettingBool 是开关。
	SettingBool SettingType = "bool"
	// SettingInt 是整数，可带 Min / Max 区间。
	SettingInt SettingType = "int"
	// SettingPath 是一个路径，界面上按文本渲染但提示它是路径。宿主不校验
	// 路径是否存在：设置值可能指向还没创建的目录。
	SettingPath SettingType = "path"
	// SettingModel 是从 JAgent 大模型列表里选定的一款模型：空串表示跟随
	// 当前默认模型，非空串为稳定的「提供商ID/模型ID」引用。
	SettingModel SettingType = "model"
)

// SettingTypes 是全部合法的设置类型，顺序固定便于诊断与测试。
var SettingTypes = []SettingType{SettingString, SettingBool, SettingInt, SettingPath, SettingModel}

var settingKeyPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)

// SettingSpec 是插件声明的一个设置项。值本身不在这里，而在插件设置文件里；
// Default 只在插件没有设置过该键时用于填充。
type SettingSpec struct {
	// Key 是设置项的稳定名字，插件与宿主都用它索引值。
	Key string
	// Type 决定控件与校验方式。
	Type SettingType
	// Title 是给人看的中文标签，缺省时用 Key。
	Title string
	// Description 是可选的一行说明，显示在控件下方。
	Description string
	// Default 是没设置过时的值；类型由 Type 决定（string / bool / int）。
	Default any
	// Min 与 Max 是 int 类型的取值范围，零值表示不限。
	Min int
	Max int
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
	Settings   []rawSetting            `json:"settings"`
	SettingsUI *rawSettingsUI          `json:"settingsUI"`
	Mention    json.RawMessage         `json:"mention"`
}

// rawMention 是 plugin.json 里 mention 对象形态的磁盘结构。Enabled 用指针
// 区分「对象里没写（默认开启）」与「显式关闭 enabled: false」。
type rawMention struct {
	Enabled     *bool  `json:"enabled"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Prompt      string `json:"prompt"`
}

// rawSettingsUI 是 plugin.json 里 settingsUI 对象的磁盘结构。Inline 用指针
// 区分「没写（按是否有 settings 自动决定）」与「显式关闭 inline: false」。
type rawSettingsUI struct {
	Title   string   `json:"title"`
	Icon    string   `json:"icon"`
	Entries []string `json:"entries"`
	Inline  *bool    `json:"inline"`
}

// rawSetting 是 plugin.json 里 settings 数组的一项。Default 用 json.RawMessage
// 保留原始 JSON，解析时再按 Type 校验，这样 bool 写成字符串能报出准确原因。
type rawSetting struct {
	Key         string          `json:"key"`
	Type        string          `json:"type"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Default     json.RawMessage `json:"default"`
	Min         *int            `json:"min"`
	Max         *int            `json:"max"`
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

	m.Settings = parseSettings(add, raw.Settings)
	m.SettingsUI = parseSettingsUI(add, m.Name, len(m.Settings) > 0, raw.SettingsUI)
	m.Mention = parseMention(add, m, raw.Mention)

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

// parseSettings 解析并校验清单里声明的设置项。任何一项非法都记一条错误
// 诊断（阻止加载），因为宿主与插件对同一份声明的理解必须一致：放过去会让
// 插件读到一个它以为是别的类型的值。
//
// key 必须匹配 [A-Za-z][A-Za-z0-9._-]*，且不能重复；type 只能是四种之一；
// default 必须与 type 匹配（缺省时按类型给零值）。
func parseSettings(add func(field, problem string), raws []rawSetting) []SettingSpec {
	if len(raws) == 0 {
		return nil
	}
	out := make([]SettingSpec, 0, len(raws))
	seen := make(map[string]bool, len(raws))
	for i, raw := range raws {
		field := fmt.Sprintf("settings[%d]", i)
		key := strings.TrimSpace(raw.Key)
		if key == "" {
			add(field+".key", "必填")
			continue
		}
		if !settingKeyPattern.MatchString(key) {
			add(field+".key", fmt.Sprintf("%q 不合法，应匹配 %s", key, settingKeyPattern.String()))
			continue
		}
		if seen[key] {
			add(field+".key", fmt.Sprintf("%q 重复声明", key))
			continue
		}
		seen[key] = true

		spec := SettingSpec{
			Key:         key,
			Type:        SettingType(strings.TrimSpace(raw.Type)),
			Title:       strings.TrimSpace(raw.Title),
			Description: strings.TrimSpace(raw.Description),
		}
		if spec.Title == "" {
			spec.Title = key
		}
		if !validSettingType(spec.Type) {
			add(field+".type", fmt.Sprintf("%q 不支持，只能是 %s", raw.Type, settingTypeNames()))
			continue
		}

		defaultValue, ok := settingDefault(add, field, spec.Type, raw)
		if !ok {
			continue
		}
		spec.Default = defaultValue
		if spec.Type == SettingInt {
			if raw.Min != nil {
				spec.Min = *raw.Min
			}
			if raw.Max != nil {
				spec.Max = *raw.Max
			}
			if raw.Min != nil && raw.Max != nil && spec.Min > spec.Max {
				add(field, fmt.Sprintf("min %d 大于 max %d", spec.Min, spec.Max))
				continue
			}
			// 默认值也要落在区间内，否则用户第一次打开就有一个越界值。
			if n, isInt := spec.Default.(int); isInt {
				if (raw.Min != nil && n < spec.Min) || (raw.Max != nil && n > spec.Max) {
					add(field+".default", fmt.Sprintf("%d 不在 [%d, %d] 内", n, spec.Min, spec.Max))
					continue
				}
			}
		}
		out = append(out, spec)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// settingDefault 按声明的类型解析默认值。没写 default 时给类型零值（空串、
// false、0），因此插件可以依赖「default 一定非 nil」。
func settingDefault(add func(field, problem string), field string, typ SettingType, raw rawSetting) (any, bool) {
	if len(raw.Default) == 0 || string(raw.Default) == "null" {
		switch typ {
		case SettingBool:
			return false, true
		case SettingInt:
			return 0, true
		default:
			return "", true
		}
	}
	switch typ {
	case SettingBool:
		var b bool
		if err := json.Unmarshal(raw.Default, &b); err != nil {
			add(field+".default", "type 为 bool 时 default 必须是 true / false")
			return nil, false
		}
		return b, true
	case SettingInt:
		var n int
		if err := json.Unmarshal(raw.Default, &n); err != nil {
			add(field+".default", "type 为 int 时 default 必须是整数")
			return nil, false
		}
		return n, true
	default:
		var s string
		if err := json.Unmarshal(raw.Default, &s); err != nil {
			add(field+".default", "type 为 "+string(typ)+" 时 default 必须是字符串")
			return nil, false
		}
		return s, true
	}
}

// validSettingType 报告 typ 是否在设置类型白名单里。
func validSettingType(typ SettingType) bool {
	for _, known := range SettingTypes {
		if typ == known {
			return true
		}
	}
	return false
}

// settingTypeNames 把合法类型拼成一行，供诊断说明可选项。
func settingTypeNames() string {
	names := make([]string, 0, len(SettingTypes))
	for _, typ := range SettingTypes {
		names = append(names, string(typ))
	}
	return strings.Join(names, "、")
}

// parseSettingsUI 解析并校验清单里的 settingsUI 字段。未知入口位置记错误
// 诊断，重复位置静默去重；未写 settingsUI 时，有 settings 默认开启插件卡片
// 内的可展开设置，没有 settings 时默认关闭。
func parseSettingsUI(add func(field, problem string), pluginName string, hasSettings bool, raw *rawSettingsUI) SettingsUI {
	ui := SettingsUI{
		Title:  pluginName,
		Inline: hasSettings,
	}
	if raw == nil {
		return ui
	}
	if title := strings.TrimSpace(raw.Title); title != "" {
		ui.Title = title
	}
	ui.Icon = strings.ToLower(strings.TrimSpace(raw.Icon))
	if raw.Inline != nil {
		ui.Inline = *raw.Inline
	}
	seen := make(map[SettingsEntrySlot]bool, len(raw.Entries))
	for _, item := range raw.Entries {
		slot := SettingsEntrySlot(strings.TrimSpace(item))
		if !ValidSettingsEntrySlot(slot) {
			add("settingsUI.entries", fmt.Sprintf("%q 不是已知入口位置（%s）", item, settingsEntrySlotNames()))
			continue
		}
		if seen[slot] {
			continue
		}
		seen[slot] = true
		ui.Entries = append(ui.Entries, slot)
	}
	return ui
}

// settingsEntrySlotNames 把合法入口位置拼成一行，供诊断说明可选项。
func settingsEntrySlotNames() string {
	names := make([]string, 0, len(SettingsEntrySlots))
	for _, slot := range SettingsEntrySlots {
		names = append(names, string(slot))
	}
	return strings.Join(names, "、")
}

// parseMention 解析并校验清单里的 mention 字段。支持两种写法：
//   - 布尔值：true（按插件名、描述与图标启用 @ 唤出）或 false（关闭）；
//   - 对象：{enabled?, name?, description?, icon?, prompt?}，缺省 enabled=true。
//
// 缺省或 null 时默认关闭，确保只有插件自身在清单里声明开启才会进入 @ 列表。
func parseMention(add func(field, problem string), m Manifest, raw json.RawMessage) MentionSpec {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return MentionSpec{}
	}
	var enabled bool
	if err := json.Unmarshal(raw, &enabled); err == nil {
		if !enabled {
			return MentionSpec{}
		}
		return MentionSpec{
			Enabled:     true,
			Name:        m.Name,
			Description: m.Description,
			Icon:        m.SettingsUI.Icon,
		}
	}
	var obj rawMention
	if err := json.Unmarshal(raw, &obj); err != nil {
		add("mention", "必须是布尔值（true/false）或配置对象")
		return MentionSpec{}
	}
	on := true
	if obj.Enabled != nil {
		on = *obj.Enabled
	}
	if !on {
		return MentionSpec{}
	}
	name := strings.TrimSpace(obj.Name)
	if name == "" {
		name = m.Name
	} else if !namePattern.MatchString(name) {
		add("mention.name", fmt.Sprintf("%q 不合法，应匹配 %s", name, namePattern.String()))
		return MentionSpec{}
	}
	desc := strings.TrimSpace(obj.Description)
	if desc == "" {
		desc = m.Description
	}
	icon := strings.ToLower(strings.TrimSpace(obj.Icon))
	if icon == "" {
		icon = m.SettingsUI.Icon
	}
	return MentionSpec{
		Enabled:     true,
		Name:        name,
		Description: desc,
		Icon:        icon,
		Prompt:      strings.TrimSpace(obj.Prompt),
	}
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
	"settings":    true,
	"settingsUI":  true,
	"mention":     true,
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
