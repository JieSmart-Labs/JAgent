package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// 设置对话框的 MCP 分区：服务器列表与编辑器。列表的开关直接启停服务器；
// 编辑器分「格式化」与「JSON」两个视图，共用同一份配置并实时互通。

// McpPairRow 是环境变量或 Headers 的一行草稿。ID 只用于跨帧保持输入焦点，
// 不写进配置。
type McpPairRow struct {
	ID    int
	Key   string
	Value string
}

const (
	McpJSONExampleStdio = `{
  "mcpServers": {
    "my-server": {
      "command": "npx",
      "args": ["-y", "<MCP_SERVER_PACKAGE>"],
      "env": {
        "KEY": "value"
      }
    }
  }
}`

	McpJSONExampleHTTP = `{
  "mcpServers": {
    "remote-server": {
      "type": "http",
      "url": "https://mcp.example.com/mcp",
      "headers": {
        "Authorization": "Bearer <TOKEN>"
      }
    }
  }
}`
)

// mcpStatusFor 返回编辑器当前服务器的状态，并把缺字段的服务器标成未配置。
func (a *App) McpStatusFor(i int) McpServerStatus {
	srv := a.McpServers[i]
	status := McpStatusAt(a.McpStatuses(), i, srv)
	if status.State == McpIdle && status.Enabled && !mcpServerConfigured(srv) {
		status.State = McpUnconfigured
		status.Error = "填写命令或 URL"
	}
	return status
}

// AddMCPArg 在服务器编辑草稿末尾追加一个空参数行。
func (a *App) AddMCPArg(srv *McpServerConfig) {
	value := strings.TrimSpace(a.McpArgInput)
	if value == "" {
		return
	}
	value = strings.Trim(value, `"'`)
	a.McpArgs = append(a.McpArgs, value)
	a.McpArgInput = ""
	a.ApplyMCPDrafts(srv)
	a.SaveConfig()
	a.RefreshMCPJSON(*srv)
}

// openMCPServer 用服务器值填充编辑器草稿。
func (a *App) OpenMCPServer(i int) {
	if i < 0 || i >= len(a.McpServers) {
		return
	}
	a.McpEditor = i
	a.McpView = 0
	a.FillMCPDrafts(a.McpServers[i], true)
}

// fillMCPDrafts 从服务器值重建传输选择、参数与键值行。withJSON 为真时
// 同时生成 JSON 文本，用于打开编辑器；解析 JSON 回写时保留用户正在编辑
// 的文本。
func (a *App) FillMCPDrafts(srv McpServerConfig, withJSON bool) {
	a.McpTransport = 0
	if strings.EqualFold(srv.Transport, "http") {
		a.McpTransport = 1
	}
	a.McpArgs = append([]string(nil), srv.Args...)
	a.McpArgInput = ""
	a.McpEnvRows = a.McpPairRows(srv.Env)
	a.McpHeaderRows = a.McpPairRows(srv.Headers)
	if withJSON {
		a.RefreshMCPJSON(srv)
	}
}

// CloseMCPServer 关闭服务器编辑草稿。
func (a *App) CloseMCPServer() {
	a.McpEditor = -1
	a.McpView = 0
	a.McpJSONNote = ""
	a.McpJSONBad = false
	a.McpArgs = nil
	a.McpArgInput = ""
	a.McpEnvRows = nil
	a.McpHeaderRows = nil
}

// addMCPServer 追加一个本地服务器并打开它。
func (a *App) AddMCPServer() {
	a.McpServers = append(a.McpServers, McpServerConfig{
		Name:      "新服务器",
		Enabled:   true,
		Transport: "stdio",
	})
	a.SaveConfig()
	a.OpenMCPServer(len(a.McpServers) - 1)
}

// removeMCPServer 删除一个服务器并重新连接其余的。
func (a *App) RemoveMCPServer(i int) {
	if i < 0 || i >= len(a.McpServers) {
		return
	}
	a.McpServers = append(a.McpServers[:i], a.McpServers[i+1:]...)
	a.CloseMCPServer()
	a.SaveConfig()
	a.ReloadMCP()
}

// applyMCPDrafts 把编辑器中的传输方式、参数与键值行写回服务器。
func (a *App) ApplyMCPDrafts(srv *McpServerConfig) {
	if a.McpTransport == 1 {
		srv.Transport = "http"
	} else {
		srv.Transport = "stdio"
	}
	srv.Args = append([]string(nil), a.McpArgs...)
	srv.Env = mcpMapFromRows(a.McpEnvRows)
	srv.Headers = mcpMapFromRows(a.McpHeaderRows)
}

// refreshMCPJSON 用配置生成 JSON 视图的文本。
func (a *App) RefreshMCPJSON(srv McpServerConfig) {
	a.McpJSONText = McpJSONText(srv)
	a.McpJSONNote = ""
	a.McpJSONBad = false
}

// applyMCPJSONText 解析 JSON 视图并回写配置；失败时只记录错误。
func (a *App) ApplyMCPJSONText(srv *McpServerConfig) {
	servers, err := ParseMCPJSON(a.McpJSONText)
	if err != nil {
		a.McpJSONNote, a.McpJSONBad = err.Error(), true
		return
	}
	if len(servers) != 1 {
		a.McpJSONNote, a.McpJSONBad = "JSON 视图一次只编辑一个服务器", true
		return
	}
	parsed := servers[0]
	cfg := McpServerConfig{}
	parsed.apply(&cfg)
	if !parsed.NameSet {
		cfg.Name = srv.Name
	}
	if !parsed.EnabledSet {
		cfg.Enabled = srv.Enabled
	}
	*srv = cfg
	a.FillMCPDrafts(*srv, false)
	a.SaveConfig()
	a.McpJSONNote = ""
	a.McpJSONBad = false
}

// mcpPairRows 把配置里的映射摊成有序行；没有值时给一行空行，输入框才能
// 出现。
func (a *App) McpPairRows(values map[string]string) []McpPairRow {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([]McpPairRow, 0, max(1, len(keys)))
	for _, key := range keys {
		rows = append(rows, McpPairRow{
			ID:    a.NewMCPPairID(),
			Key:   key,
			Value: values[key],
		})
	}
	if len(rows) == 0 {
		rows = append(rows, McpPairRow{ID: a.NewMCPPairID()})
	}
	return rows
}

// NewMCPPairID 返回一个未被占用的参数行配对 ID。
func (a *App) NewMCPPairID() int {
	a.McpNextPairID++
	return a.McpNextPairID
}

// mcpMapFromRows 把键值行收回映射，空键忽略。
func mcpMapFromRows(rows []McpPairRow) map[string]string {
	out := map[string]string{}
	for _, row := range rows {
		key := strings.TrimSpace(row.Key)
		if key != "" {
			out[key] = row.Value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// McpJSONText 按官方 mcpServers 结构生成 JSON：stdio 用 command/args/env，
// HTTP 用 type/url/headers；短参数数组保持一行。
func McpJSONText(srv McpServerConfig) string {
	name := strings.TrimSpace(srv.Name)
	if name == "" {
		name = "mcp-server"
	}
	var fields []string
	if strings.EqualFold(strings.TrimSpace(srv.Transport), "http") {
		fields = append(fields, `      "type": "http"`)
		fields = append(fields, `      "url": `+mcpJSONQuote(srv.URL))
		if len(srv.Headers) > 0 {
			fields = append(fields, `      "headers": `+mcpJSONMap(srv.Headers, "      "))
		}
	} else {
		fields = append(fields, `      "command": `+mcpJSONQuote(srv.Command))
		if len(srv.Args) > 0 {
			fields = append(fields, `      "args": `+mcpJSONArray(srv.Args, "      "))
		}
		if len(srv.Env) > 0 {
			fields = append(fields, `      "env": `+mcpJSONMap(srv.Env, "      "))
		}
	}
	return "{\n  \"mcpServers\": {\n    " + mcpJSONQuote(name) + ": {\n" +
		strings.Join(fields, ",\n") + "\n    }\n  }\n}"
}

func mcpJSONQuote(value string) string {
	b, err := json.Marshal(value)
	if err != nil {
		return `""`
	}
	return string(b)
}

func mcpJSONArray(values []string, indent string) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = mcpJSONQuote(value)
	}
	inline := "[" + strings.Join(parts, ", ") + "]"
	if len(inline) <= 72 {
		return inline
	}
	return "[\n" + indent + "  " + strings.Join(parts, ",\n"+indent+"  ") + "\n" + indent + "]"
}

func mcpJSONMap(values map[string]string, indent string) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, key := range keys {
		lines[i] = indent + "  " + mcpJSONQuote(key) + ": " + mcpJSONQuote(values[key])
	}
	return "{\n" + strings.Join(lines, ",\n") + "\n" + indent + "}"
}

// McpJSONServer 是识别出的一个服务器。
type McpJSONServer struct {
	Name       string
	Transport  string
	Command    string
	Args       []string
	Env        map[string]string
	URL        string
	Headers    map[string]string
	Enabled    bool
	NameSet    bool
	EnabledSet bool
}

// apply 把识别结果写进配置。
func (s McpJSONServer) apply(dst *McpServerConfig) {
	dst.Name = s.Name
	dst.Transport = s.Transport
	dst.Command = s.Command
	dst.Args = append([]string(nil), s.Args...)
	dst.Env = cloneMCPMap(s.Env)
	dst.URL = s.URL
	dst.Headers = cloneMCPMap(s.Headers)
	dst.Enabled = s.Enabled
}

// ParseMCPJSON 识别常见 MCP 配置：单个服务器对象、{"mcpServers": {...}}
// 包装，或 {"<name>": {...}} 映射。HTTP 的 type/transport 别名归一到
// stdio / http，缺省时按 command / url 推断。
func ParseMCPJSON(text string) ([]McpJSONServer, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("请粘贴 MCP 服务器 JSON")
	}
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, fmt.Errorf("JSON 格式错误：%w", err)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("需要一个 JSON 对象")
	}
	if servers, ok := obj["mcpServers"].(map[string]any); ok {
		return serversFromJSONMap(servers)
	}
	if looksLikeMCPServer(obj) {
		srv, err := serverFromJSONObject("", obj)
		if err != nil {
			return nil, err
		}
		return []McpJSONServer{srv}, nil
	}
	return serversFromJSONMap(obj)
}

// looksLikeMCPServer 判断对象本身是不是一个服务器，而不是名称到服务器的
// 映射。
func looksLikeMCPServer(obj map[string]any) bool {
	for _, key := range []string{"command", "url", "serverUrl", "type", "transport", "args", "env", "headers"} {
		if _, ok := obj[key]; ok {
			return true
		}
	}
	return false
}

func serversFromJSONMap(m map[string]any) ([]McpJSONServer, error) {
	out := make([]McpJSONServer, 0, len(m))
	for name, value := range m {
		obj, ok := value.(map[string]any)
		if !ok {
			continue
		}
		srv, err := serverFromJSONObject(name, obj)
		if err != nil {
			return nil, fmt.Errorf("%s：%w", name, err)
		}
		out = append(out, srv)
	}
	if len(out) == 0 {
		return nil, errors.New("没有找到可识别的 MCP 服务器")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func serverFromJSONObject(fallbackName string, obj map[string]any) (McpJSONServer, error) {
	srv := McpJSONServer{Name: fallbackName, Enabled: true, NameSet: fallbackName != ""}
	if name, ok := obj["name"].(string); ok {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			srv.Name = trimmed
		}
		srv.NameSet = true
	}
	if command, ok := obj["command"].(string); ok {
		srv.Command = strings.TrimSpace(command)
	}
	if args, ok := obj["args"]; ok {
		srv.Args = jsonStringList(args)
	}
	if env, ok := obj["env"]; ok {
		srv.Env = jsonStringMap(env)
	}
	for _, key := range []string{"url", "serverUrl"} {
		if u, ok := obj[key].(string); ok && strings.TrimSpace(u) != "" {
			srv.URL = strings.TrimSpace(u)
		}
	}
	if headers, ok := obj["headers"]; ok {
		srv.Headers = jsonStringMap(headers)
	}
	var transport string
	for _, key := range []string{"type", "transport"} {
		if v, ok := obj[key].(string); ok {
			transport = v
			break
		}
	}
	srv.Transport = normalizeMCPTransport(transport, srv.Command, srv.URL)
	if disabled, ok := obj["disabled"].(bool); ok {
		srv.Enabled = !disabled
		srv.EnabledSet = true
	}
	if enabled, ok := obj["enabled"].(bool); ok {
		srv.Enabled = enabled
		srv.EnabledSet = true
	}
	if srv.Name == "" {
		srv.Name = "MCP 服务器"
	}
	switch srv.Transport {
	case "stdio":
		if srv.Command == "" {
			return srv, errors.New("stdio 服务器缺少 command")
		}
	case "http":
		if srv.URL == "" {
			return srv, errors.New("HTTP 服务器缺少 url")
		}
	default:
		return srv, errors.New("缺少 command 或 url")
	}
	return srv, nil
}

func normalizeMCPTransport(raw, command, url string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "http", "streamable-http", "streamablehttp", "sse", "remote":
		return "http"
	case "stdio", "local", "process":
		return "stdio"
	}
	if command != "" {
		return "stdio"
	}
	if url != "" {
		return "http"
	}
	return ""
}

func jsonStringList(value any) []string {
	arr, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		switch v := item.(type) {
		case string:
			out = append(out, v)
		case float64:
			out = append(out, fmt.Sprint(v))
		}
	}
	return out
}

func jsonStringMap(value any) map[string]string {
	m, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(m))
	for key, item := range m {
		if item == nil {
			continue
		}
		out[key] = fmt.Sprint(item)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneMCPMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

// McpStatusAt 让行在管理器尚未跟上刚添加的服务器时仍能绘制：配置说明它
// 是什么，状态说明它进行到哪一步。
func McpStatusAt(statuses []McpServerStatus, i int, cfg McpServerConfig) McpServerStatus {
	if i < len(statuses) {
		return statuses[i]
	}
	state := McpIdle
	text := ""
	if cfg.Enabled && !mcpServerConfigured(cfg) {
		state = McpUnconfigured
		text = "填写命令或 URL"
	}
	return McpServerStatus{
		Name:      cfg.Name,
		Enabled:   cfg.Enabled,
		Transport: McpTransportLabel(cfg.Transport),
		State:     state,
		Error:     text,
	}
}
