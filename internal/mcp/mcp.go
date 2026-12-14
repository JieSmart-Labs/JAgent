// Package mcp 把用户自管的 MCP（Model Context Protocol）服务器接入工具
// 列表。客户端通过 stdio 或 2025-11-25 修订版的 Streamable HTTP 传输交换
// JSON-RPC 2.0 消息，在建连 initialize 时协商版本，分页列出工具，并把
// 工具交给上层的审批流程调用。
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"jagent/internal/config"
	"jagent/internal/logx"
	"jagent/internal/textutil"
	"jagent/internal/tool"
	"jagent/internal/version"
)

// mcpProtocolVersion 是客户端在 initialize 中发送的 MCP 协议版本。
const (
	mcpProtocolVersion = "2025-11-25"
)

// State 是一个服务器的连接状态。
type State string

const (
	// StateIdle 表示服务器未连接。
	StateIdle State = "idle"
	// StateConnecting 表示正在建连。
	StateConnecting State = "connecting"
	// StateReady 表示已连接且工具可用。
	StateReady State = "ready"
	// StateFailed 表示连接失败或已断开。
	StateFailed State = "failed"
	// StateUnconfigured 表示缺少 command 或 url，尚未尝试连接。
	StateUnconfigured State = "unconfigured"
)

// Label 返回状态的中文显示名。
func (s State) Label() string {
	switch s {
	case StateReady:
		return "已连接"
	case StateFailed:
		return "连接失败"
	case StateConnecting:
		return "连接中…"
	case StateUnconfigured:
		return "未配置"
	}
	return "未连接"
}

// jrpcError 是 JSON-RPC 错误对象。
type jrpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Error 返回 JSON-RPC 错误对象的说明文字。
func (e *jrpcError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("JSON-RPC 错误 %d", e.Code)
}

// jrpcIncoming 是服务器发来的任意消息。
type jrpcIncoming struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jrpcError      `json:"error,omitempty"`
}

// rpcIDKey 规范化请求 ID，使服务器无论以数字还是字符串回显都能匹配到
// 对应响应。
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

// mcpTransport 是两种传输共同提供的能力：请求/响应、通知和服务器发起
// 的请求。
type mcpTransport interface {
	Request(ctx context.Context, method string, params any, out any) error
	Notify(ctx context.Context, method string, params any) error
	// SetVersion 应用 initialize 协商出的版本；HTTP 传输用它设置
	// MCP-Protocol-Version 头。
	SetVersion(version string)
	Close() error
}

// mcpTool 是服务器列出的一个工具。
type mcpTool struct {
	Name        string
	Title       string
	Description string
	InputSchema map[string]any
	ReadOnly    bool
	Destructive bool
}

// mcpClient 是一个已连接的服务器：传输、工具和状态。请求串行执行，
// 避免 tools/list 刷新与工具调用交错。
type mcpClient struct {
	cfg       config.MCPServer
	workspace string
	changed   func()

	reqMu     sync.Mutex
	transport mcpTransport
	version   string

	mu    sync.Mutex
	state State
	err   string
	tools []mcpTool
}

// newMCPClient 创建客户端，初始状态为连接中。
func newMCPClient(cfg config.MCPServer, workspace string, changed func()) *mcpClient {
	return &mcpClient{cfg: cfg, workspace: workspace, changed: changed, state: StateConnecting}
}

// connect 启动传输，执行 initialize 握手并拉取工具列表，成功后进入
// 就绪状态。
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
		"clientInfo": map[string]any{"name": "JAgent", "version": version.Number},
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
	c.setState(StateReady, "")
	name := c.cfg.Name
	if name == "" {
		name = c.cfg.Command
	}
	logx.Noticef("mcp", "%s connected version=%s server=%s tools=%d in %v",
		name, c.version, init.ServerInfo.Name, c.toolCount(), time.Since(start))
	return nil
}

// request 发送 JSON-RPC 请求；HTTP 服务器使会话过期时，换新会话重试一次。
func (c *mcpClient) request(ctx context.Context, method string, params any, out any) error {
	c.reqMu.Lock()
	defer c.reqMu.Unlock()
	if c.transport == nil {
		return errors.New("MCP 未连接")
	}
	err := c.transport.Request(ctx, method, params, out)
	if errors.Is(err, errMCPSessionExpired) {
		logx.Warnf("mcp", "%s session expired, reconnecting", c.cfg.Name)
		if rerr := c.restartLocked(ctx); rerr != nil {
			return rerr
		}
		logx.Eventf("mcp", "%s reconnected", c.cfg.Name)
		err = c.transport.Request(ctx, method, params, out)
	}
	return err
}

// restartLocked 重建传输并重新握手。调用方必须持有 reqMu。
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
		"clientInfo": map[string]any{"name": "JAgent", "version": version.Number},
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

// refreshTools 列出服务器的工具，并跟随分页游标。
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
		for _, item := range result.Tools {
			if strings.TrimSpace(item.Name) == "" {
				continue
			}
			schema := item.InputSchema
			if schema == nil {
				schema = tool.ObjectSchema(map[string]any{})
			}
			readOnly := item.Annotations.ReadOnlyHint != nil && *item.Annotations.ReadOnlyHint
			destructive := item.Annotations.DestructiveHint != nil && *item.Annotations.DestructiveHint
			tools = append(tools, mcpTool{
				Name:        item.Name,
				Title:       item.Title,
				Description: item.Description,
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
	logx.Eventf("mcp", "%s tools refreshed count=%d", c.cfg.Name, len(tools))
	return nil
}

// callTool 运行一个工具，并把其内容转成模型可读的文本。
func (c *mcpClient) callTool(ctx context.Context, name string, arguments json.RawMessage) tool.Result {
	logx.Noticef("mcp", "%s call %s", c.cfg.Name, name)
	params := map[string]any{"name": name}
	if len(arguments) > 0 {
		var args any
		if err := json.Unmarshal(arguments, &args); err != nil {
			return tool.Result{Text: fmt.Sprintf("MCP 参数不是合法 JSON：%v", err), IsError: true}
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
		logx.Warnf("mcp", "%s call %s failed: %s", c.cfg.Name, name, logx.SafeError(err))
		return tool.Result{Text: fmt.Sprintf("MCP 调用 %s 失败：%v", name, err), IsError: true}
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
	return tool.Result{Text: text, IsError: result.IsError}
}

// handleNotification 处理服务器的通知：只对工具列表变化采取动作，其他
// 通知忽略。
func (c *mcpClient) handleNotification(method string, _ json.RawMessage) {
	switch method {
	case "notifications/tools/list_changed":
		go func() {
			defer func() {
				if r := recover(); r != nil {
					logx.Panicf("mcp", c.cfg.Name+" 刷新工具", r)
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := c.refreshTools(ctx); err != nil {
				logx.Warnf("mcp", "%s tools/list_changed: %v", c.cfg.Name, logx.SafeError(err))
				return
			}
			if c.changed != nil {
				c.changed()
			}
		}()
	}
}

// handleServerRequest 应答客户端应处理的请求：roots、ping，以及明确拒绝
// 的 elicitation；其他方法一律不支持。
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

// setState 更新状态与错误文本。
func (c *mcpClient) setState(state State, errText string) {
	c.mu.Lock()
	c.state = state
	c.err = errText
	c.mu.Unlock()
}

// fail 把客户端标记为失败并记录日志。
func (c *mcpClient) fail(err error) {
	message := "MCP 连接失败"
	if err != nil {
		message = err.Error()
	}
	c.setState(StateFailed, message)
	label := c.cfg.Name
	if label == "" {
		label = c.cfg.Command
	}
	logx.Warnf("mcp", "%s failed: %v", label, logx.SafeError(err))
}

// toolCount 返回当前工具数量。
func (c *mcpClient) toolCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.tools)
}

// status 返回状态、错误文本和工具数量。
func (c *mcpClient) status() (State, string, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state, c.err, len(c.tools)
}

// toolsSnapshot 返回工具列表的副本。
func (c *mcpClient) toolsSnapshot() []mcpTool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]mcpTool(nil), c.tools...)
}

// close 关闭传输，并把客户端标记为已断开。
func (c *mcpClient) close() {
	logx.Noticef("mcp", "%s closed", c.cfg.Name)
	c.reqMu.Lock()
	if c.transport != nil {
		c.transport.Close()
		c.transport = nil
	}
	c.reqMu.Unlock()
	c.setState(StateFailed, "已断开")
}

// ---------------------------------------------------------------------------
// Manager

// mcpRoute 是一个暴露给模型的工具：映射到哪个客户端和服务器工具。
type mcpRoute struct {
	client *mcpClient
	tool   string
	spec   tool.Spec
}

// Manager 管理已配置的服务器、它们的客户端和合并后的工具列表。配置
// 重载时用代数（generation）丢弃过期的连接结果。
type Manager struct {
	workspace string
	changed   func()

	mu         sync.Mutex
	generation int
	servers    []config.MCPServer
	clients    []*mcpClient
	routes     map[string]mcpRoute
	specList   []tool.Spec
}

// NewManager 创建管理器；changed 在连接状态或工具变化后调用。
func NewManager(workspace string, changed func()) *Manager {
	return &Manager{workspace: workspace, changed: changed, routes: map[string]mcpRoute{}}
}

// Start 按配置在后台连接已启用的服务器。
func (m *Manager) Start(servers []config.MCPServer) {
	logx.Noticef("mcp", "manager start servers=%d", len(servers))
	m.Reload(servers)
}

// Reload 关闭现有客户端，并按新配置重新连接。
func (m *Manager) Reload(servers []config.MCPServer) {
	logx.Noticef("mcp", "manager reload servers=%d", len(servers))
	m.mu.Lock()
	m.generation++
	gen := m.generation
	old := m.clients
	m.clients = make([]*mcpClient, len(servers))
	m.servers = append([]config.MCPServer(nil), servers...)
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

// SetWorkspace 设置新客户端启动时使用的工作目录，供 stdio 的 cwd 和
// roots/list 使用。已运行的客户端保持原目录，直到下次重载。
func (m *Manager) SetWorkspace(root string) {
	m.mu.Lock()
	m.workspace = root
	m.mu.Unlock()
}

// Configured 报告服务器是否具备连接所需的字段：HTTP 需要 url，stdio 需要
// command。transport 为空按 stdio 处理。
func Configured(cfg config.MCPServer) bool {
	if strings.EqualFold(strings.TrimSpace(cfg.Transport), "http") {
		return strings.TrimSpace(cfg.URL) != ""
	}
	return strings.TrimSpace(cfg.Command) != ""
}

// connectAt 连接一个服务器，在仍属于当前代数时安装它。缺少 command 或
// url 的服务器标记为未配置，不启动子进程，也不发请求。
func (m *Manager) connectAt(gen, index int, cfg config.MCPServer) {
	m.mu.Lock()
	workspace := m.workspace
	m.mu.Unlock()
	serverName := cfg.Name
	if serverName == "" {
		serverName = cfg.Command
	}
	if serverName == "" {
		serverName = cfg.URL
	}
	if serverName == "" {
		serverName = "未命名服务器"
	}
	client := newMCPClient(cfg, workspace, m.rebuild)
	if !Configured(cfg) {
		logx.Noticef("mcp", "%s skipped: not configured", serverName)
		client.setState(StateUnconfigured, "填写命令或 URL")
	} else {
		logx.Noticef("mcp", "%s connect start transport=%s", serverName, cfg.Transport)
		// 连接失败也保留客户端，设置页才能显示错误。panic 同样落到失败状态，
		// 否则这个条目会一直显示“连接中”。
		func() {
			defer func() {
				if r := recover(); r != nil {
					logx.Panicf("mcp", serverName+" 连接", r)
					client.fail(fmt.Errorf("内部错误：%v", r))
				}
			}()
			_ = client.connect(context.Background())
		}()
	}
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

// rebuild 根据当前客户端重新计算合并后的工具列表。
func (m *Manager) rebuild() {
	m.mu.Lock()
	defer m.mu.Unlock()
	routes := map[string]mcpRoute{}
	var specs []tool.Spec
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
		for _, item := range client.toolsSnapshot() {
			full := buildMCPToolName(server, item.Name)
			if n, exists := used[full]; exists {
				used[full] = n + 1
				full = buildMCPToolName(server, item.Name+"_"+strconv.Itoa(n+1))
			}
			used[full] = 1
			description := strings.TrimSpace(item.Description)
			if description == "" {
				description = item.Title
			}
			if description == "" {
				description = item.Name
			}
			description = fmt.Sprintf("[MCP · %s] %s", client.cfg.Name, description)
			spec := tool.Spec{
				Name:        full,
				Description: description,
				InputSchema: item.InputSchema,
				Mutating:    !item.ReadOnly,
				ReadOnly:    item.ReadOnly,
				Destructive: item.Destructive,
			}
			routes[full] = mcpRoute{client: client, tool: item.Name, spec: spec}
			specs = append(specs, spec)
		}
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].Name < specs[j].Name })
	m.routes = routes
	m.specList = specs
}

// Specs 返回合并后的 MCP 工具列表副本。
func (m *Manager) Specs() []tool.Spec {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]tool.Spec(nil), m.specList...)
}

// Call 按暴露给模型的名称调用工具。
func (m *Manager) Call(ctx context.Context, fullName string, arguments string) tool.Result {
	m.mu.Lock()
	route, ok := m.routes[fullName]
	m.mu.Unlock()
	if !ok {
		return tool.Result{Text: "MCP 工具不存在：" + fullName, IsError: true}
	}
	return route.client.callTool(ctx, route.tool, json.RawMessage(arguments))
}

// ServerStatus 描述设置页展示的一个已配置服务器。
type ServerStatus struct {
	Name      string
	Enabled   bool
	Transport string
	State     State
	Error     string
	Tools     int
}

// Statuses 返回每个已配置服务器的状态。
func (m *Manager) Statuses() []ServerStatus {
	m.mu.Lock()
	servers := append([]config.MCPServer(nil), m.servers...)
	clients := append([]*mcpClient(nil), m.clients...)
	m.mu.Unlock()
	out := make([]ServerStatus, len(servers))
	for i, cfg := range servers {
		status := ServerStatus{
			Name:      cfg.Name,
			Enabled:   cfg.Enabled,
			Transport: TransportLabel(cfg.Transport),
			State:     StateFailed,
		}
		if !cfg.Enabled {
			status.State = StateIdle
			status.Error = "已停用"
		} else if i < len(clients) && clients[i] != nil {
			state, errText, tools := clients[i].status()
			status.State, status.Error, status.Tools = state, errText, tools
		} else {
			status.State = StateConnecting
		}
		out[i] = status
	}
	return out
}

// StatusText 返回 /mcp 命令的 Markdown 文本。
func (m *Manager) StatusText() string {
	statuses := m.Statuses()
	var b strings.Builder
	b.WriteString("## MCP\n\n")
	for _, status := range statuses {
		state := status.State.Label()
		if !status.Enabled {
			state = "已停用"
		}
		fmt.Fprintf(&b, "- **%s**（%s）：%s", status.Name, status.Transport, state)
		if status.Tools > 0 {
			fmt.Fprintf(&b, "，%d 个工具", status.Tools)
		}
		if status.Error != "" && status.Error != "已停用" {
			fmt.Fprintf(&b, " — %s", textutil.TruncateRunes(status.Error, 200))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n在设置 → MCP 里管理服务器；`/tools` 查看暴露给模型的工具名。\n")
	return b.String()
}

// notifyChanged 在连接状态或工具变化后请求视图重绘。
func (m *Manager) notifyChanged() {
	if m.changed != nil {
		m.changed()
	}
}

// Close 关闭所有客户端，并清空工具列表。
func (m *Manager) Close() {
	logx.Noticef("mcp", "manager closed")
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

// sanitizeMCPName 把服务器或工具名规范成模型函数名可用的形式：字母、
// 数字、下划线和连字符。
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

// buildMCPToolName 构造 mcp__server__tool，并限制在模型 API 对函数名的
// 64 字符上限内。
func buildMCPToolName(server, toolName string) string {
	toolName = sanitizeMCPName(toolName)
	if toolName == "" {
		toolName = "tool"
	}
	name := tool.MCPPrefix + server + "__" + toolName
	if len(name) <= 64 {
		return name
	}
	keep := 64 - len(tool.MCPPrefix) - len(server) - 2
	if keep < 1 {
		keep = 1
	}
	return tool.MCPPrefix + server + "__" + toolName[:keep]
}

// SplitToolName 把 mcp__server__tool 拆成服务器和工具名。
func SplitToolName(name string) (server, toolName string, ok bool) {
	if !strings.HasPrefix(name, tool.MCPPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(name, tool.MCPPrefix)
	parts := strings.SplitN(rest, "__", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// TransportLabel 返回传输的显示名。
func TransportLabel(transport string) string {
	if strings.EqualFold(transport, "http") {
		return "Streamable HTTP"
	}
	return "stdio"
}

// newMCPTransport 按服务器配置创建对应传输。
func newMCPTransport(cfg config.MCPServer, workspace string, onNotify func(string, json.RawMessage), onRequest func(context.Context, string, json.RawMessage) (any, *jrpcError)) (mcpTransport, error) {
	if strings.EqualFold(strings.TrimSpace(cfg.Transport), "http") {
		return newHTTPTransport(cfg, workspace, onNotify, onRequest)
	}
	return newStdioTransport(cfg, workspace, onNotify, onRequest)
}

// mcpEnvList 把服务器的环境变量映射转成 KEY=VALUE 列表。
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
