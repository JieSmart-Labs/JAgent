package app_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMCPSettingsDraftsAndPages(t *testing.T) {
	a, tt := newTester(t)
	a.OpenSettingsTab(settingsMCP)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("添加服务器") || !tt.HasText("MCP") {
		t.Fatalf("texts %q", tt.Texts())
	}
	click(t, tt, "添加服务器")
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if len(a.McpServers) != 1 || a.McpEditor != 0 {
		t.Fatalf("servers %d editor %d", len(a.McpServers), a.McpEditor)
	}
	if !tt.HasText("重新连接") || !tt.HasText("命令") || !tt.HasText("格式化") || !tt.HasText("JSON") {
		t.Fatalf("texts %q", tt.Texts())
	}

	srv := &a.McpServers[0]
	srv.Name = "demo"
	srv.Command = "npx"
	a.McpTransport = 0
	a.McpArgs = []string{"-y", "@modelcontextprotocol/server-everything"}
	a.McpEnvRows = []McpPairRow{{ID: 1, Key: "TOKEN", Value: "abc"}}
	a.McpHeaderRows = []McpPairRow{{ID: 2, Key: "Authorization", Value: "Bearer x"}}
	a.ApplyMCPDrafts(srv)
	if srv.Transport != "stdio" || len(srv.Args) != 2 || srv.Env["TOKEN"] != "abc" || len(srv.Env) != 1 {
		t.Fatalf("drafts %+v", srv)
	}
	if srv.Headers["Authorization"] != "Bearer x" {
		t.Fatalf("headers %+v", srv.Headers)
	}

	a.McpTransport = 1
	a.ApplyMCPDrafts(srv)
	if srv.Transport != "http" {
		t.Fatalf("transport %q", srv.Transport)
	}

	a.RemoveMCPServer(0)
	if len(a.McpServers) != 0 || a.McpEditor != -1 {
		t.Fatalf("after remove servers %d editor %d", len(a.McpServers), a.McpEditor)
	}
}

func TestMCPConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := llmConfig{
		Providers: []ProviderConfig{{Name: "P", ID: "p", Protocol: protocolOpenAIChat}},
		MCPServers: []McpServerConfig{{
			Name: "demo", Enabled: true, Transport: "http", URL: "https://example.com/mcp",
			Headers: map[string]string{"Authorization": "Bearer x"},
		}},
	}
	if err := writeLLMConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := readLLMConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.MCPServers) != 1 || loaded.MCPServers[0].URL != cfg.MCPServers[0].URL ||
		loaded.MCPServers[0].Headers["Authorization"] != "Bearer x" {
		t.Fatalf("loaded %+v", loaded.MCPServers)
	}
}

func TestParseMCPJSON(t *testing.T) {
	servers, err := parseMCPJSON(`{"mcpServers":{"fs":{"command":"npx","args":["-y","server"],"env":{"A":"1"}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 {
		t.Fatalf("servers %d", len(servers))
	}
	if s := servers[0]; s.Name != "fs" || s.Transport != "stdio" || s.Command != "npx" ||
		len(s.Args) != 2 || s.Env["A"] != "1" || !s.Enabled {
		t.Fatalf("stdio server %+v", servers[0])
	}

	servers, err = parseMCPJSON(`{"remote":{"url":"https://example.com/mcp","headers":{"Authorization":"Bearer x"},"type":"streamable-http"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if s := servers[0]; s.Transport != "http" || s.URL != "https://example.com/mcp" || s.Headers["Authorization"] != "Bearer x" {
		t.Fatalf("http server %+v", servers[0])
	}

	servers, err = parseMCPJSON(`{"name":"fs","command":"npx"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0].Name != "fs" || servers[0].Transport != "stdio" {
		t.Fatalf("single server %+v", servers)
	}

	servers, err = parseMCPJSON(`{"mcpServers":{"fs":{"command":"npx","disabled":true}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if servers[0].Enabled {
		t.Fatal("disabled server came back enabled")
	}

	for _, bad := range []string{
		"",
		"[]",
		`{"mcpServers":{"bad":{"args":["x"]}}}`,
		`{"mcpServers":{"bad":{"url":""}}}`,
		`not json`,
	} {
		if _, err := parseMCPJSON(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestMCPJSONView(t *testing.T) {
	a, tt := newTester(t)
	a.OpenSettingsTab(settingsMCP)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	click(t, tt, "添加服务器")
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	click(t, tt, "JSON")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("示例") || !tt.HasText("my-server") {
		t.Fatalf("json view missing: %q", tt.Texts())
	}

	a.McpJSONText = `{"mcpServers":{"fs":{"command":"npx","args":["-y","server"],"env":{"A":"1"}}}}`
	a.ApplyMCPJSONText(&a.McpServers[0])
	srv := a.McpServers[0]
	if srv.Name != "fs" || srv.Transport != "stdio" || srv.Command != "npx" ||
		len(srv.Args) != 2 || srv.Env["A"] != "1" || !srv.Enabled {
		t.Fatalf("parsed %+v", srv)
	}
	if len(a.McpArgs) != 2 || len(a.McpEnvRows) != 1 || a.McpEnvRows[0].Key != "A" {
		t.Fatalf("drafts args=%v env=%v", a.McpArgs, a.McpEnvRows)
	}
	tt.Frame()
	if !tt.HasText("npx") || !tt.HasText("-y") {
		t.Fatalf("formatted view missing parsed values: %q", tt.Texts())
	}

	// 缺省的 enabled 不覆盖头部开关。
	a.McpServers[0].Enabled = false
	a.McpJSONText = `{"mcpServers":{"fs":{"command":"npx"}}}`
	a.ApplyMCPJSONText(&a.McpServers[0])
	if a.McpServers[0].Enabled {
		t.Fatal("json without enabled reset the switch")
	}

	// 多服务器在单服务器视图里给出错误，不取第一个。
	a.McpJSONText = `{"mcpServers":{"a":{"command":"npx"},"b":{"command":"node"}}}`
	a.ApplyMCPJSONText(&a.McpServers[0])
	if !a.McpJSONBad || a.McpServers[0].Name != "fs" {
		t.Fatalf("multi-server accepted: bad=%v server=%+v", a.McpJSONBad, a.McpServers[0])
	}

	a.McpJSONText = `{"wrong":true}`
	a.ApplyMCPJSONText(&a.McpServers[0])
	if !a.McpJSONBad {
		t.Fatal("bad json accepted")
	}
}

func TestMCPJSONText(t *testing.T) {
	stdio := mcpJSONText(McpServerConfig{
		Name: "fs", Transport: "stdio", Command: "npx",
		Args: []string{"-y", "server"}, Env: map[string]string{"A": "1"},
	})
	if !strings.Contains(stdio, `"mcpServers"`) || !strings.Contains(stdio, `"command": "npx"`) ||
		!strings.Contains(stdio, `"args": ["-y", "server"]`) {
		t.Fatalf("stdio json %s", stdio)
	}
	http := mcpJSONText(McpServerConfig{
		Name: "remote", Transport: "http", URL: "https://example.com/mcp",
		Headers: map[string]string{"Authorization": "Bearer x"},
	})
	if !strings.Contains(http, `"type": "http"`) || !strings.Contains(http, `"url": "https://example.com/mcp"`) {
		t.Fatalf("http json %s", http)
	}
}

func TestMCPUnconfiguredServer(t *testing.T) {
	m := newMCPManager("", func() {})
	defer m.Close()
	m.Reload([]McpServerConfig{
		{Name: "stdio-empty", Enabled: true, Transport: "stdio"},
		{Name: "http-empty", Enabled: true, Transport: "http"},
	})
	deadline := time.Now().Add(2 * time.Second)
	for {
		statuses := m.Statuses()
		if len(statuses) == 2 && statuses[0].State == mcpUnconfigured && statuses[1].State == mcpUnconfigured {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("statuses %+v", statuses)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
