package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"jagent/internal/config"
)

// TestMCPHelperProcess is a fake MCP server for the stdio transport. The
// test binary runs itself with -test.run and this environment variable.
func TestMCPHelperProcess(t *testing.T) {
	if os.Getenv("JAGENT_MCP_HELPER") != "1" {
		return
	}
	outPath := os.Getenv("JAGENT_MCP_OUT")
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	write := func(value any) {
		body, err := json.Marshal(value)
		if err != nil {
			os.Exit(1)
		}
		os.Stdout.Write(append(body, '\n'))
	}
	initialized := false
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var message struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(line, &message); err != nil {
			continue
		}
		if message.Method == "" && len(message.ID) > 0 {
			// The client's answer to our roots/list.
			if outPath != "" {
				_ = os.WriteFile(outPath, append([]byte(nil), line...), 0o644)
			}
			continue
		}
		switch message.Method {
		case "initialize":
			write(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(message.ID),
				"result": map[string]any{
					"protocolVersion": "2025-11-25",
					"capabilities":    map[string]any{},
					"serverInfo":      map[string]any{"name": "fake", "version": "1.0"},
					"instructions":    "Be brief.",
				},
			})
		case "notifications/initialized":
			if !initialized {
				initialized = true
				write(map[string]any{"jsonrpc": "2.0", "id": 99, "method": "roots/list"})
			}
		case "tools/list":
			write(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(message.ID),
				"result": map[string]any{"tools": []map[string]any{{
					"name":        "echo",
					"description": "Echo text",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{"text": map[string]any{"type": "string"}},
					},
					"annotations": map[string]any{"readOnlyHint": true},
				}}},
			})
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(message.Params, &params)
			text := fmt.Sprint(params.Arguments["text"])
			write(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(message.ID),
				"result": map[string]any{
					"content": []map[string]any{{"type": "text", "text": "echo: " + text}},
				},
			})
		case "ping":
			write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(message.ID), "result": map[string]any{}})
		}
	}
	os.Exit(0)
}

// mcpHelperConfig points a stdio server at the test binary's helper.
func mcpHelperConfig(t *testing.T) (config.MCPServer, string) {
	t.Helper()
	out := t.TempDir() + "/roots.json"
	return config.MCPServer{
		Name:      "fake",
		Enabled:   true,
		Transport: "stdio",
		Command:   os.Args[0],
		Args:      []string{"-test.run=TestMCPHelperProcess"},
		Env: map[string]string{
			"JAGENT_MCP_HELPER": "1",
			"JAGENT_MCP_OUT":    out,
		},
	}, out
}

func TestMCPStdioClient(t *testing.T) {
	cfg, rootsOut := mcpHelperConfig(t)
	client := newMCPClient(cfg, t.TempDir(), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.connect(ctx); err != nil {
		t.Fatal(err)
	}
	defer client.close()

	state, errText, count := client.status()
	if state != StateReady || errText != "" || count != 1 {
		t.Fatalf("state %q err %q tools %d", state, errText, count)
	}
	tools := client.toolsSnapshot()
	if len(tools) != 1 || tools[0].Name != "echo" || !tools[0].ReadOnly {
		t.Fatalf("tools %+v", tools)
	}
	res := client.callTool(ctx, "echo", json.RawMessage(`{"text":"hi"}`))
	if res.IsError || !strings.Contains(res.Text, "echo: hi") {
		t.Fatalf("call %+v", res)
	}

	// The helper asked roots/list; the client's answer names the workspace.
	deadline := time.Now().Add(3 * time.Second)
	for {
		data, err := os.ReadFile(rootsOut)
		if err == nil && len(data) > 0 {
			if !strings.Contains(string(data), "file://") {
				t.Fatalf("roots answer %s", data)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("roots/list was not answered")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestMCPManagerMergesTools(t *testing.T) {
	cfg, _ := mcpHelperConfig(t)
	m := NewManager(t.TempDir(), nil)
	defer m.Close()
	m.Start([]config.MCPServer{cfg})

	deadline := time.Now().Add(10 * time.Second)
	var status ServerStatus
	for {
		statuses := m.Statuses()
		status = statuses[0]
		if status.State == StateReady || status.State == StateFailed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("server did not settle")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status.State != StateReady {
		t.Fatalf("status %+v", status)
	}
	specs := m.Specs()
	if len(specs) != 1 || specs[0].Name != "mcp__fake__echo" {
		t.Fatalf("specs %+v", specs)
	}
	if !specs[0].ReadOnly || specs[0].Mutating {
		t.Fatalf("annotations %+v", specs[0])
	}
	res := m.Call(context.Background(), "mcp__fake__echo", `{"text":"manager"}`)
	if res.IsError || !strings.Contains(res.Text, "echo: manager") {
		t.Fatalf("call %+v", res)
	}
	if !strings.Contains(m.StatusText(), "fake") {
		t.Fatalf("status text %q", m.StatusText())
	}
}

func TestMCPHTTPClient(t *testing.T) {
	var mu sync.Mutex
	var versions, sessions []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var message struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
		}
		if err := json.Unmarshal(body, &message); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if message.Method == "initialize" {
			w.Header().Set("Mcp-Session-Id", "sess-1")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{},"serverInfo":{"name":"http-fake"}}}`, message.ID)
			return
		}
		mu.Lock()
		versions = append(versions, r.Header.Get("MCP-Protocol-Version"))
		sessions = append(sessions, r.Header.Get("Mcp-Session-Id"))
		mu.Unlock()
		switch message.Method {
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"tools\":[{\"name\":\"web_echo\",\"description\":\"Echo\",\"inputSchema\":{\"type\":\"object\",\"properties\":{\"text\":{\"type\":\"string\"}}}}]}}\n\n", message.ID)
		case "tools/call":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"http: hi"}],"isError":false}}`, message.ID)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{}}`, message.ID)
		}
	}))
	defer server.Close()

	cfg := config.MCPServer{Name: "remote", Enabled: true, Transport: "http", URL: server.URL}
	client := newMCPClient(cfg, "", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.connect(ctx); err != nil {
		t.Fatal(err)
	}
	defer client.close()

	tools := client.toolsSnapshot()
	if len(tools) != 1 || tools[0].Name != "web_echo" {
		t.Fatalf("tools %+v", tools)
	}
	res := client.callTool(ctx, "web_echo", json.RawMessage(`{"text":"hi"}`))
	if res.IsError || !strings.Contains(res.Text, "http: hi") {
		t.Fatalf("call %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(versions) < 2 {
		t.Fatalf("requests %+v", versions)
	}
	for i, version := range versions {
		if version != "2025-11-25" {
			t.Fatalf("request %d version %q", i, version)
		}
		if sessions[i] != "sess-1" {
			t.Fatalf("request %d session %q", i, sessions[i])
		}
	}
}

func TestMCPSessionExpiryRetries(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var message struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
		}
		_ = json.Unmarshal(body, &message)
		switch message.Method {
		case "initialize":
			calls++
			w.Header().Set("Mcp-Session-Id", "sess-"+strconv.Itoa(calls))
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{}}}`, message.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			if calls == 1 {
				// First session expires before the list.
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"t","inputSchema":{"type":"object"}}]}}`, message.ID)
		case "tools/call":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"ok"}]}}`, message.ID)
		}
	}))
	defer server.Close()

	cfg := config.MCPServer{Name: "expiry", Transport: "http", URL: server.URL}
	client := newMCPClient(cfg, "", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.connect(ctx); err != nil {
		t.Fatal(err)
	}
	defer client.close()
	if calls < 2 {
		t.Fatalf("initialize calls %d", calls)
	}
	if len(client.toolsSnapshot()) != 1 {
		t.Fatalf("tools %+v", client.toolsSnapshot())
	}
}

func TestMCPSanitizeAndNames(t *testing.T) {
	if got := sanitizeMCPName("my server/工具"); got != "my_server" {
		t.Fatalf("sanitize %q", got)
	}
	name := buildMCPToolName("server", strings.Repeat("x", 100))
	if len(name) > 64 || !strings.HasPrefix(name, "mcp__server__") {
		t.Fatalf("name %q (%d)", name, len(name))
	}
	server, tool, ok := SplitToolName("mcp__fake__echo")
	if !ok || server != "fake" || tool != "echo" {
		t.Fatalf("split %q %q %v", server, tool, ok)
	}
	if _, _, ok := SplitToolName("mcp__missing"); ok {
		t.Fatal("split accepted a malformed name")
	}
}
