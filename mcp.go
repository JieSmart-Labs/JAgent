package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MCP (Model Context Protocol) servers extend the tool list with tools the
// user runs themselves. The client speaks JSON-RPC 2.0 over stdio or the
// Streamable HTTP transport of the 2025-11-25 revision, negotiates the
// version at initialize, lists tools with pagination, and calls them with
// the session's approval policy.

const (
	mcpToolPrefix      = "mcp__"
	mcpProtocolVersion = "2025-11-25"
)

// mcpState is where one server stands.
type mcpState string

const (
	mcpIdle       mcpState = "idle"
	mcpConnecting mcpState = "connecting"
	mcpReady      mcpState = "ready"
	mcpFailed     mcpState = "failed"
)

func (s mcpState) label() string {
	switch s {
	case mcpReady:
		return "已连接"
	case mcpFailed:
		return "连接失败"
	case mcpConnecting:
		return "连接中…"
	}
	return "未连接"
}

// jrpcError is a JSON-RPC error object.
type jrpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *jrpcError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("JSON-RPC 错误 %d", e.Code)
}

// jrpcIncoming is any message the server sends.
type jrpcIncoming struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jrpcError      `json:"error,omitempty"`
}

// rpcIDKey canonicalizes a request id so a response matches it whether the
// server echoes it as a number or a string.
func rpcIDKey(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return strings.TrimSpace(string(raw))
	}
	switch v := value.(type) {
	case float64:
		return strconv.FormatInt(int64(v), 10)
	case string:
		return v
	}
	return strings.TrimSpace(string(raw))
}

// mcpTransport is what the two transports provide: request/response,
// notifications, and server-to-client requests.
type mcpTransport interface {
	Request(ctx context.Context, method string, params any, out any) error
	Notify(ctx context.Context, method string, params any) error
	// SetVersion applies the version negotiated at initialize; the HTTP
	// transport uses it for the MCP-Protocol-Version header.
	SetVersion(version string)
	Close() error
}

// mcpTool is one tool a server lists.
type mcpTool struct {
	Name        string
	Title       string
	Description string
	InputSchema map[string]any
	ReadOnly    bool
	Destructive bool
}

// mcpClient is one connected server: its transport, its tools and its
// state. Requests are serialized so a tools/list refresh cannot interleave
// with a tool call.
type mcpClient struct {
	cfg       mcpServerConfig
	workspace string
	changed   func()

	reqMu     sync.Mutex
	transport mcpTransport
	version   string

	mu    sync.Mutex
	state mcpState
	err   string
	tools []mcpTool
}

func newMCPClient(cfg mcpServerConfig, workspace string, changed func()) *mcpClient {
	return &mcpClient{cfg: cfg, workspace: workspace, changed: changed, state: mcpConnecting}
}

// connect starts the transport and runs the initialize handshake.
func (c *mcpClient) connect(ctx context.Context) error {
	start := time.Now()
	transport, err := newMCPTransport(c.cfg, c.workspace, c.handleNotification, c.handleServerRequest)
	if err != nil {
		c.fail(err)
		return err
	}
	c.transport = transport
	handshakeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var init struct {
		ProtocolVersion string          `json:"protocolVersion"`
		Capabilities    json.RawMessage `json:"capabilities"`
		ServerInfo      struct {
			Name        string `json:"name"`
			Version     string `json:"version"`
			Description string `json:"description"`
		} `json:"serverInfo"`
		Instructions string `json:"instructions"`
	}
	params := map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities": map[string]any{
			"roots":       map[string]any{"listChanged": false},
			"elicitation": map[string]any{},
		},
		"clientInfo": map[string]any{"name": "JAgent", "version": appVersion()},
	}
	if err := transport.Request(handshakeCtx, "initialize", params, &init); err != nil {
		c.fail(err)
		transport.Close()
		return err
	}
	c.version = init.ProtocolVersion
	if c.version == "" {
		c.version = mcpProtocolVersion
	}
	transport.SetVersion(c.version)
	if err := transport.Notify(handshakeCtx, "notifications/initialized", nil); err != nil {
		c.fail(err)
		transport.Close()
		return err
	}
	if err := c.refreshTools(handshakeCtx); err != nil {
		c.fail(err)
		transport.Close()
		return err
	}
	c.setState(mcpReady, "")
	name := c.cfg.Name
	if name == "" {
		name = c.cfg.Command
	}
	log.Printf("mcp: %s connected version=%s server=%s tools=%d in %v",
		name, c.version, init.ServerInfo.Name, c.toolCount(), time.Since(start))
	return nil
}

// request sends a JSON-RPC request, retrying once through a fresh session
// when the HTTP server expired it.
func (c *mcpClient) request(ctx context.Context, method string, params any, out any) error {
	c.reqMu.Lock()
	defer c.reqMu.Unlock()
	if c.transport == nil {
		return errors.New("MCP 未连接")
	}
	err := c.transport.Request(ctx, method, params, out)
	if errors.Is(err, errMCPSessionExpired) {
		log.Printf("mcp: %s session expired, reconnecting", c.cfg.Name)
		if rerr := c.restartLocked(ctx); rerr != nil {
			return rerr
		}
		err = c.transport.Request(ctx, method, params, out)
	}
	return err
}

// restartLocked rebuilds the transport and handshakes again. The caller
// holds reqMu.
func (c *mcpClient) restartLocked(ctx context.Context) error {
	if c.transport != nil {
		c.transport.Close()
	}
	transport, err := newMCPTransport(c.cfg, c.workspace, c.handleNotification, c.handleServerRequest)
	if err != nil {
		c.fail(err)
		return err
	}
	c.transport = transport
	var init struct {
		ProtocolVersion string          `json:"protocolVersion"`
		Capabilities    json.RawMessage `json:"capabilities"`
	}
	params := map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities": map[string]any{
			"roots":       map[string]any{"listChanged": false},
			"elicitation": map[string]any{},
		},
		"clientInfo": map[string]any{"name": "JAgent", "version": appVersion()},
	}
	if err := transport.Request(ctx, "initialize", params, &init); err != nil {
		return err
	}
	c.version = init.ProtocolVersion
	if c.version == "" {
		c.version = mcpProtocolVersion
	}
	transport.SetVersion(c.version)
	if err := transport.Notify(ctx, "notifications/initialized", nil); err != nil {
		return err
	}
	return nil
}

// refreshTools lists the server's tools, following pagination cursors.
func (c *mcpClient) refreshTools(ctx context.Context) error {
	cursor := ""
	var tools []mcpTool
	for page := 0; page < 20; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var result struct {
			Tools []struct {
				Name        string         `json:"name"`
				Title       string         `json:"title"`
				Description string         `json:"description"`
				InputSchema map[string]any `json:"inputSchema"`
				Annotations struct {
					ReadOnlyHint    *bool `json:"readOnlyHint"`
					DestructiveHint *bool `json:"destructiveHint"`
				} `json:"annotations"`
			} `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := c.request(ctx, "tools/list", params, &result); err != nil {
			return err
		}
		for _, tool := range result.Tools {
			if strings.TrimSpace(tool.Name) == "" {
				continue
			}
			schema := tool.InputSchema
			if schema == nil {
				schema = objectSchema(map[string]any{})
			}
			readOnly := tool.Annotations.ReadOnlyHint != nil && *tool.Annotations.ReadOnlyHint
			destructive := tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint
			tools = append(tools, mcpTool{
				Name:        tool.Name,
				Title:       tool.Title,
				Description: tool.Description,
				InputSchema: schema,
				ReadOnly:    readOnly,
				Destructive: destructive,
			})
		}
		if result.NextCursor == "" || len(tools) >= 1000 {
			break
		}
		cursor = result.NextCursor
	}
	c.mu.Lock()
	c.tools = tools
	c.mu.Unlock()
	return nil
}

// callTool runs one tool and turns its content into text for the model.
func (c *mcpClient) callTool(ctx context.Context, name string, arguments json.RawMessage) toolResult {
	params := map[string]any{"name": name}
	if len(arguments) > 0 {
		var args any
		if err := json.Unmarshal(arguments, &args); err != nil {
			return toolResult{Text: fmt.Sprintf("MCP 参数不是合法 JSON：%v", err), IsError: true}
		}
		params["arguments"] = args
	}
	var result struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Data     string `json:"data"`
			MIMEType string `json:"mimeType"`
			URI      string `json:"uri"`
			Name     string `json:"name"`
			Resource *struct {
				URI      string `json:"uri"`
				MIMEType string `json:"mimeType"`
				Text     string `json:"text"`
			} `json:"resource"`
		} `json:"content"`
		StructuredContent any  `json:"structuredContent"`
		IsError           bool `json:"isError"`
	}
	if err := c.request(ctx, "tools/call", params, &result); err != nil {
		return toolResult{Text: fmt.Sprintf("MCP 调用 %s 失败：%v", name, err), IsError: true}
	}
	parts := make([]string, 0, len(result.Content)+1)
	for _, item := range result.Content {
		switch item.Type {
		case "text":
			if item.Text != "" {
				parts = append(parts, item.Text)
			}
		case "image":
			parts = append(parts, fmt.Sprintf("[图片：%s，%d 字节（未显示）]", item.MIMEType, len(item.Data)))
		case "audio":
			parts = append(parts, fmt.Sprintf("[音频：%s，%d 字节（未播放）]", item.MIMEType, len(item.Data)))
		case "resource":
			if item.Resource != nil {
				if item.Resource.Text != "" {
					parts = append(parts, item.Resource.Text)
				} else {
					parts = append(parts, "[资源："+item.Resource.URI+"]")
				}
			}
		case "resource_link":
			parts = append(parts, fmt.Sprintf("[链接：%s %s]", item.Name, item.URI))
		}
	}
	if result.StructuredContent != nil {
		if b, err := json.MarshalIndent(result.StructuredContent, "", "  "); err == nil {
			parts = append(parts, "结构化结果：\n"+string(b))
		}
	}
	text := strings.Join(parts, "\n\n")
	if strings.TrimSpace(text) == "" {
		text = "（MCP 工具没有返回内容）"
	}
	return toolResult{Text: text, IsError: result.IsError}
}

// handleNotification reacts to the server's notifications. Only the tool
// list is acted on; the rest are logged.
func (c *mcpClient) handleNotification(method string, _ json.RawMessage) {
	switch method {
	case "notifications/tools/list_changed":
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := c.refreshTools(ctx); err != nil {
				log.Printf("mcp: %s tools/list_changed: %v", c.cfg.Name, err)
				return
			}
			if c.changed != nil {
				c.changed()
			}
		}()
	}
}

// handleServerRequest answers the requests a client should: roots, ping,
// and a declined elicitation. Everything else is unsupported.
func (c *mcpClient) handleServerRequest(_ context.Context, method string, _ json.RawMessage) (any, *jrpcError) {
	switch method {
	case "ping":
		return map[string]any{}, nil
	case "roots/list":
		uri := "file://" + filepath.ToSlash(c.workspace)
		if parsed, err := url.Parse("file://" + filepath.ToSlash(c.workspace)); err == nil {
			uri = parsed.String()
		}
		return map[string]any{
			"roots": []map[string]any{{
				"uri":  uri,
				"name": filepath.Base(c.workspace),
			}},
		}, nil
	case "elicitation/create":
		return map[string]any{"action": "decline"}, nil
	}
	return nil, &jrpcError{Code: -32601, Message: "JAgent 不支持 " + method}
}

func (c *mcpClient) setState(state mcpState, errText string) {
	c.mu.Lock()
	c.state = state
	c.err = errText
	c.mu.Unlock()
}

func (c *mcpClient) fail(err error) {
	message := "MCP 连接失败"
	if err != nil {
		message = err.Error()
	}
	c.setState(mcpFailed, message)
	label := c.cfg.Name
	if label == "" {
		label = c.cfg.Command
	}
	log.Printf("mcp: %s failed: %v", label, err)
}

func (c *mcpClient) toolCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.tools)
}

func (c *mcpClient) status() (mcpState, string, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state, c.err, len(c.tools)
}

func (c *mcpClient) toolsSnapshot() []mcpTool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]mcpTool(nil), c.tools...)
}

func (c *mcpClient) close() {
	c.reqMu.Lock()
	if c.transport != nil {
		c.transport.Close()
		c.transport = nil
	}
	c.reqMu.Unlock()
	c.setState(mcpFailed, "已断开")
}

// ---------------------------------------------------------------------------
// Manager

// mcpRoute is one exposed tool: which client and server tool it maps to.
type mcpRoute struct {
	client *mcpClient
	tool   string
	spec   toolSpec
}

// mcpManager owns the configured servers, their clients, and the merged
// tool list. It survives configuration reloads by generation.
type mcpManager struct {
	workspace string
	changed   func()

	mu         sync.Mutex
	generation int
	servers    []mcpServerConfig
	clients    []*mcpClient
	routes     map[string]mcpRoute
	specList   []toolSpec
}

func newMCPManager(workspace string, changed func()) *mcpManager {
	return &mcpManager{workspace: workspace, changed: changed, routes: map[string]mcpRoute{}}
}

// start connects the enabled servers in the background.
func (m *mcpManager) start(servers []mcpServerConfig) {
	m.reload(servers)
}

// reload drops the current clients and connects the new configuration.
func (m *mcpManager) reload(servers []mcpServerConfig) {
	m.mu.Lock()
	m.generation++
	gen := m.generation
	old := m.clients
	m.clients = make([]*mcpClient, len(servers))
	m.servers = append([]mcpServerConfig(nil), servers...)
	m.routes = map[string]mcpRoute{}
	m.specList = nil
	m.mu.Unlock()
	go func() {
		for _, client := range old {
			if client != nil {
				go client.close()
			}
		}
		for i, cfg := range servers {
			if !cfg.Enabled {
				continue
			}
			go m.connectAt(gen, i, cfg)
		}
	}()
}

// setWorkspace changes the workspace new clients start in, for stdio's cwd
// and roots/list. Running clients keep theirs until the next reload.
func (m *mcpManager) setWorkspace(root string) {
	m.mu.Lock()
	m.workspace = root
	m.mu.Unlock()
}

// connectAt connects one server and installs it when it is still current.
func (m *mcpManager) connectAt(gen, index int, cfg mcpServerConfig) {
	m.mu.Lock()
	workspace := m.workspace
	m.mu.Unlock()
	client := newMCPClient(cfg, workspace, m.rebuild)
	// A failed connection still gets a client so the settings page can show
	// the error.
	_ = client.connect(context.Background())
	m.mu.Lock()
	if m.generation != gen || index >= len(m.clients) {
		m.mu.Unlock()
		client.close()
		return
	}
	m.clients[index] = client
	m.mu.Unlock()
	m.rebuild()
	m.notifyChanged()
}

// rebuild recomputes the merged tool list from the current clients.
func (m *mcpManager) rebuild() {
	m.mu.Lock()
	defer m.mu.Unlock()
	routes := map[string]mcpRoute{}
	var specs []toolSpec
	used := map[string]int{}
	for _, client := range m.clients {
		if client == nil {
			continue
		}
		server := sanitizeMCPName(client.cfg.Name)
		if server == "" {
			server = sanitizeMCPName(client.cfg.Command)
		}
		if server == "" {
			server = "mcp"
		}
		for _, tool := range client.toolsSnapshot() {
			full := buildMCPToolName(server, tool.Name)
			if n, exists := used[full]; exists {
				used[full] = n + 1
				full = buildMCPToolName(server, tool.Name+"_"+strconv.Itoa(n+1))
			}
			used[full] = 1
			description := strings.TrimSpace(tool.Description)
			if description == "" {
				description = tool.Title
			}
			if description == "" {
				description = tool.Name
			}
			description = fmt.Sprintf("[MCP · %s] %s", client.cfg.Name, description)
			spec := toolSpec{
				Name:        full,
				Description: description,
				InputSchema: tool.InputSchema,
				Mutating:    !tool.ReadOnly,
				ReadOnly:    tool.ReadOnly,
				Destructive: tool.Destructive,
			}
			routes[full] = mcpRoute{client: client, tool: tool.Name, spec: spec}
			specs = append(specs, spec)
		}
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].Name < specs[j].Name })
	m.routes = routes
	m.specList = specs
}

// specs is the merged MCP tool list for a request.
func (m *mcpManager) specs() []toolSpec {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]toolSpec(nil), m.specList...)
}

// call runs a tool by its exposed name.
func (m *mcpManager) call(ctx context.Context, fullName string, arguments string) toolResult {
	m.mu.Lock()
	route, ok := m.routes[fullName]
	m.mu.Unlock()
	if !ok {
		return toolResult{Text: "MCP 工具不存在：" + fullName, IsError: true}
	}
	return route.client.callTool(ctx, route.tool, json.RawMessage(arguments))
}

// statuses describes each configured server for the settings page.
type mcpServerStatus struct {
	Name      string
	Enabled   bool
	Transport string
	State     mcpState
	Error     string
	Tools     int
}

func (m *mcpManager) statuses() []mcpServerStatus {
	m.mu.Lock()
	servers := append([]mcpServerConfig(nil), m.servers...)
	clients := append([]*mcpClient(nil), m.clients...)
	m.mu.Unlock()
	out := make([]mcpServerStatus, len(servers))
	for i, cfg := range servers {
		status := mcpServerStatus{
			Name:      cfg.Name,
			Enabled:   cfg.Enabled,
			Transport: mcpTransportLabel(cfg.Transport),
			State:     mcpFailed,
		}
		if !cfg.Enabled {
			status.State = mcpIdle
			status.Error = "已停用"
		} else if i < len(clients) && clients[i] != nil {
			state, errText, tools := clients[i].status()
			status.State, status.Error, status.Tools = state, errText, tools
		} else {
			status.State = mcpConnecting
		}
		out[i] = status
	}
	return out
}

// statusText is /mcp's Markdown.
func (m *mcpManager) statusText() string {
	statuses := m.statuses()
	var b strings.Builder
	b.WriteString("## MCP\n\n")
	for _, status := range statuses {
		state := status.State.label()
		if !status.Enabled {
			state = "已停用"
		}
		fmt.Fprintf(&b, "- **%s**（%s）：%s", status.Name, status.Transport, state)
		if status.Tools > 0 {
			fmt.Fprintf(&b, "，%d 个工具", status.Tools)
		}
		if status.Error != "" && status.Error != "已停用" {
			fmt.Fprintf(&b, " — %s", truncateRunes(status.Error, 200))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n在设置 → MCP 里管理服务器；`/tools` 查看暴露给模型的工具名。\n")
	return b.String()
}

// notifyChanged asks the view to redraw after connection state or tools
// change.
func (m *mcpManager) notifyChanged() {
	if m.changed != nil {
		m.changed()
	}
}

// close drops every client and marks the manager idle.
func (m *mcpManager) close() {
	m.mu.Lock()
	m.generation++
	clients := m.clients
	m.clients = nil
	m.routes = map[string]mcpRoute{}
	m.specList = nil
	m.mu.Unlock()
	for _, client := range clients {
		if client != nil {
			client.close()
		}
	}
}

// sanitizeMCPName makes a server or tool name safe for a model's function
// name: letters, digits, underscore and dash.
func sanitizeMCPName(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	for strings.Contains(out, "__") {
		out = strings.ReplaceAll(out, "__", "_")
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

// buildMCPToolName is mcp__server__tool, kept within the 64-character limit
// model APIs put on function names.
func buildMCPToolName(server, tool string) string {
	tool = sanitizeMCPName(tool)
	if tool == "" {
		tool = "tool"
	}
	name := mcpToolPrefix + server + "__" + tool
	if len(name) <= 64 {
		return name
	}
	keep := 64 - len(mcpToolPrefix) - len(server) - 2
	if keep < 1 {
		keep = 1
	}
	return mcpToolPrefix + server + "__" + tool[:keep]
}

// splitMCPToolName splits mcp__server__tool into its parts.
func splitMCPToolName(name string) (server, tool string, ok bool) {
	if !strings.HasPrefix(name, mcpToolPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(name, mcpToolPrefix)
	parts := strings.SplitN(rest, "__", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func mcpTransportLabel(transport string) string {
	if strings.EqualFold(transport, "http") {
		return "Streamable HTTP"
	}
	return "stdio"
}

// callMCPTool routes a prefixed call to its server.
func (a *app) callMCPTool(ctx context.Context, call *toolCall) toolResult {
	if a.mcp == nil {
		return toolResult{Text: "MCP 客户端不可用。", IsError: true}
	}
	return a.mcp.call(ctx, call.Name, toolArguments(call))
}

// newMCPTransport builds the transport a server's configuration names.
func newMCPTransport(cfg mcpServerConfig, workspace string, onNotify func(string, json.RawMessage), onRequest func(context.Context, string, json.RawMessage) (any, *jrpcError)) (mcpTransport, error) {
	if strings.EqualFold(strings.TrimSpace(cfg.Transport), "http") {
		return newHTTPTransport(cfg, workspace, onNotify, onRequest)
	}
	return newStdioTransport(cfg, workspace, onNotify, onRequest)
}

// mcpEnvList turns a server's environment map into KEY=VALUE strings.
func mcpEnvList(env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, key+"="+env[key])
	}
	return out
}

// mcpStatuses is the settings page's view of the manager, safe before the
// manager exists (as in a bare test app).
func (a *app) mcpStatuses() []mcpServerStatus {
	if a.mcp == nil {
		return nil
	}
	return a.mcp.statuses()
}

// reloadMCP applies the configured servers to the manager.
func (a *app) reloadMCP() {
	if a.mcp != nil {
		a.mcp.reload(a.mcpServers)
	}
}
