package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestProtocolInfo 检查未知协议回落到第一个，已知协议带出标签与
// 默认端点。
func TestProtocolInfo(t *testing.T) {
	got := protocolInfoOf(ProtocolAnthropicMessages)
	if got.Value != ProtocolAnthropicMessages || got.Label != "Claude Messages" {
		t.Fatalf("anthropic info = %+v", got)
	}
	if got.BaseURL != "https://api.anthropic.com/v1" {
		t.Fatalf("anthropic base = %q", got.BaseURL)
	}

	unknown := protocolInfoOf("not-a-protocol")
	if unknown.Value != ProtocolOpenAIChat || unknown.Label != ProtocolLabel(ProtocolOpenAIChat) {
		t.Fatalf("unknown info = %+v", unknown)
	}
	if ProtocolValue(ProtocolLabel(ProtocolOpenAIResponses)) != ProtocolOpenAIResponses {
		t.Fatal("label/value round trip failed")
	}
}

// TestProviderMetadata 检查转发到配置包的元数据函数：端点回退、
// 摘要字段与体积格式化。
func TestProviderMetadata(t *testing.T) {
	homes := t.TempDir()
	t.Setenv("HOME", homes)
	if got := LlmConfigFile(); !strings.HasPrefix(got, homes) || !strings.HasSuffix(got, filepath.Join(".jagent", "config.json")) {
		t.Fatalf("config file = %q", got)
	}

	p := ProviderConfig{Name: "Claude", Protocol: ProtocolAnthropicMessages}
	if got := providerBaseURL(p); got != "https://api.anthropic.com/v1" {
		t.Fatalf("default base = %q", got)
	}
	p.BaseURL = " https://gateway.test/v1/ "
	if got := providerBaseURL(p); got != "https://gateway.test/v1" {
		t.Fatalf("trimmed base = %q", got)
	}
	if got := ProviderDefaultBaseURL(p); got != "https://api.anthropic.com/v1" {
		t.Fatalf("default for input = %q", got)
	}

	p.Models = []ModelConfig{{ID: "m1"}, {ID: "m2"}}
	meta := ProviderMeta(p)
	if !strings.Contains(meta, "Claude Messages") || !strings.Contains(meta, "2 个模型") {
		t.Fatalf("meta = %q", meta)
	}
	if !strings.Contains(meta, "缺少 API Key") {
		t.Fatalf("meta without key = %q", meta)
	}
	p.APIKey = "sk-test"
	if meta := ProviderMeta(p); strings.Contains(meta, "缺少 API Key") {
		t.Fatalf("meta with key = %q", meta)
	}

	m := ModelConfig{Context: 200000, Output: 64000, Efforts: []string{"低", "高"}}
	modelMeta := ModelMeta(m)
	for _, want := range []string{"上下文 200k", "输出 64k", "思考 低·高"} {
		if !strings.Contains(modelMeta, want) {
			t.Fatalf("model meta = %q, want %q", modelMeta, want)
		}
	}

	cases := []struct {
		n    int
		want string
	}{
		{0, "—"},
		{-1, "—"},
		{999, "999"},
		{1500, "1.5k"},
		{2000000, "2M"},
	}
	for _, c := range cases {
		if got := FormatTokens(c.n); got != c.want {
			t.Errorf("FormatTokens(%d) = %q, want %q", c.n, got, c.want)
		}
	}
	if got, ok := ParseTokenCount("150k"); !ok || got != 150000 {
		t.Fatalf("ParseTokenCount(150k) = %d, %v", got, ok)
	}
	if got := ParseEfforts("低, 高"); len(got) != 2 {
		t.Fatalf("ParseEfforts = %v", got)
	}
	if got := DisplayProviderName(ProviderConfig{}); got != "未命名提供商" {
		t.Fatalf("unnamed provider = %q", got)
	}
	if got := DisplayModelName(ModelConfig{}); got != "" && got != "未命名模型" {
		t.Fatalf("unnamed model = %q", got)
	}
}

// TestLoadConfigBranches 检查缺少文件、无路径、坏 JSON 与正常配置四
// 种读取结果。
func TestLoadConfigBranches(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		a := &App{}
		a.loadConfig()
		if a.ConfigFile != LlmConfigFile() || a.ConfigFile == "" {
			t.Fatalf("config file = %q", a.ConfigFile)
		}
		if len(a.Providers) != 0 || len(a.McpServers) != 0 {
			t.Fatalf("providers=%d mcp=%d from a missing file", len(a.Providers), len(a.McpServers))
		}
		if a.ConfigError != "" {
			t.Fatalf("config error = %q", a.ConfigError)
		}
	})

	t.Run("no path", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("UserHomeDir reads USERPROFILE on Windows")
		}
		t.Setenv("HOME", "")
		a := &App{ConfigFile: "stale"}
		a.loadConfig()
		if a.ConfigFile != "" {
			t.Fatalf("config file = %q, want empty without HOME", a.ConfigFile)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		path := LlmConfigFile()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		a := &App{}
		a.loadConfig()
		if a.ConfigError == "" || !strings.Contains(a.ConfigError, "invalid") {
			t.Fatalf("config error = %q", a.ConfigError)
		}
		if len(a.Providers) != 0 {
			t.Fatalf("providers loaded from invalid json: %+v", a.Providers)
		}
	})

	t.Run("valid config", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		want := LlmConfig{
			Providers: []ProviderConfig{
				{Name: "OpenAI", ID: "openai", Protocol: ProtocolOpenAIChat, Models: []ModelConfig{{ID: "a"}, {ID: "b"}}},
				{Name: "Claude", ID: "claude", Protocol: ProtocolAnthropicMessages, Models: []ModelConfig{{ID: "c"}}},
			},
			MCPServers: []McpServerConfig{{Name: "local", Command: "echo"}},
		}
		if err := WriteLLMConfig(LlmConfigFile(), want); err != nil {
			t.Fatal(err)
		}
		a := &App{}
		a.loadConfig()
		if len(a.Providers) != 2 || len(a.Providers[0].Models) != 2 {
			t.Fatalf("providers = %+v", a.Providers)
		}
		if len(a.McpServers) != 1 || a.McpServers[0].Name != "local" {
			t.Fatalf("mcp servers = %+v", a.McpServers)
		}
		if a.ConfigError != "" {
			t.Fatalf("config error = %q", a.ConfigError)
		}
	})
}

// TestSaveConfig 检查空路径不写、不可写路径记录错误、正常路径落盘
// 后可读回。
func TestSaveConfig(t *testing.T) {
	a := &App{}
	a.SaveConfig()
	if a.ConfigError != "" {
		t.Fatalf("empty path config error = %q", a.ConfigError)
	}

	if runtime.GOOS != "windows" {
		a.ConfigFile = filepath.Join("/dev/null", "zz-cover", "config.json")
		a.SaveConfig()
		if a.ConfigError == "" {
			t.Fatal("unwritable path produced no error")
		}
	}

	a.ConfigFile = filepath.Join(t.TempDir(), "nested", "config.json")
	a.Providers = []ProviderConfig{{Name: "P", ID: "p", Models: []ModelConfig{{Name: "M", ID: "m"}}}}
	a.McpServers = []McpServerConfig{{Name: "mcp", Enabled: true}}
	a.SaveConfig()
	if a.ConfigError != "" {
		t.Fatalf("save error = %q", a.ConfigError)
	}
	got, err := ReadLLMConfig(a.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Providers) != 1 || got.Providers[0].Name != "P" {
		t.Fatalf("saved providers = %+v", got.Providers)
	}
	if len(got.MCPServers) != 1 || got.MCPServers[0].Name != "mcp" {
		t.Fatalf("saved mcp = %+v", got.MCPServers)
	}
}

// TestClampSelectedModel 检查索引在负数、越界、无模型三种情况下都被
// 收进范围，档位也跟着收窄。
func TestClampSelectedModel(t *testing.T) {
	noModels := &App{Providers: []ProviderConfig{{Name: "empty"}}}
	noModels.Model = 4
	noModels.clampSelectedModel()
	if noModels.Model != 0 {
		t.Fatalf("model = %d without any model", noModels.Model)
	}

	a := &App{Providers: []ProviderConfig{{Models: []ModelConfig{
		{ID: "m1", Efforts: []string{"低", "中"}},
		{ID: "m2", Efforts: []string{"低", "中", "高"}},
	}}}}
	a.Model = -2
	a.Level = 5
	a.clampSelectedModel()
	if a.Model != 0 {
		t.Fatalf("negative model = %d", a.Model)
	}
	if a.Level != 1 {
		t.Fatalf("level = %d, want the last level", a.Level)
	}

	a.Model = 9
	a.Level = 5
	a.clampSelectedModel()
	if a.Model != 1 {
		t.Fatalf("model = %d, want the last index", a.Model)
	}
	if a.Level != 2 {
		t.Fatalf("level = %d, want the last level of the selected model", a.Level)
	}

	a.Model = 0
	a.Level = 0
	a.clampSelectedModel()
	if a.Model != 0 || a.Level != 0 {
		t.Fatalf("in-range values changed to %d/%d", a.Model, a.Level)
	}
}

// TestMergeModelsEdges 检查非法下标、空 ID、重复条目与字段补齐。
func TestMergeModelsEdges(t *testing.T) {
	a := &App{Providers: []ProviderConfig{{ID: "p"}}}
	if got := a.MergeModels(-1, []ModelConfig{{ID: "x"}}); got != 0 {
		t.Fatalf("negative provider index added %d", got)
	}
	if got := a.MergeModels(1, []ModelConfig{{ID: "x"}}); got != 0 {
		t.Fatalf("out-of-range provider index added %d", got)
	}
	if len(a.Providers[0].Models) != 0 {
		t.Fatalf("models = %+v", a.Providers[0].Models)
	}

	a.Providers[0].Models = []ModelConfig{{ID: "m1"}}
	added := a.MergeModels(0, []ModelConfig{
		{ID: "  "},
		{ID: "m1", Name: "Filled", Context: 200000, Output: 64000, Efforts: []string{"低", "高"}},
		{ID: "m2", Name: "New", Context: 100000, Output: 32000},
		{ID: "m2", Name: "Duplicate"},
	})
	if added != 1 {
		t.Fatalf("added = %d, want 1 unique model", added)
	}
	m1 := a.Providers[0].Models[0]
	if m1.Name != "Filled" || m1.Context != 200000 || m1.Output != 64000 {
		t.Fatalf("m1 = %+v", m1)
	}
	if len(m1.Efforts) != 2 || m1.Efforts[0] != "低" {
		t.Fatalf("m1 efforts = %v", m1.Efforts)
	}
	if n := len(a.Providers[0].Models); n != 2 {
		t.Fatalf("models = %d, want 2", n)
	}
	if a.Providers[0].Models[1].Name != "New" {
		t.Fatalf("m2 = %+v", a.Providers[0].Models[1])
	}

	// 拉取的档位是拷贝：调用方之后改自己的切片不会影响配置里已有的模型。
	a.Providers[0].Models = append(a.Providers[0].Models, ModelConfig{ID: "m4"})
	fetched := []ModelConfig{{ID: "m4", Efforts: []string{"一", "二"}}}
	a.MergeModels(0, fetched)
	fetched[0].Efforts[0] = "改过"
	models := a.Providers[0].Models
	if got := models[len(models)-1].Efforts[0]; got != "一" {
		t.Fatalf("efforts alias the fetched slice: %q", got)
	}
	if a.Model != 0 || a.Level != 0 {
		t.Fatalf("merge changed selection to %d/%d", a.Model, a.Level)
	}
}

// TestSelectedModelBounds 检查选中的索引超出模型数量时报告 false，
// 负数按第一个模型，没有提供商时同样 false。
func TestSelectedModelBounds(t *testing.T) {
	a := &App{Providers: []ProviderConfig{{
		Name:   "P",
		Models: []ModelConfig{{ID: "m1"}},
	}}}
	a.Model = 5
	if _, _, ok := a.selectedModel(); ok {
		t.Fatal("out-of-range index selected a model")
	}
	a.Model = -3
	p, m, ok := a.selectedModel()
	if !ok || p.Name != "P" || m.ID != "m1" {
		t.Fatalf("negative index = %+v %+v %v", p, m, ok)
	}
	a.Providers = nil
	if _, _, ok := a.selectedModel(); ok {
		t.Fatal("no providers selected a model")
	}
}

// TestProviderDo 检查 HTTP 转发：成功返回正文，非 2xx 返回错误并带
// 服务端的说明。
func TestProviderDo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"ok":true}`))
		case "/bad":
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":{"message":"Invalid API key"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/ok", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := providerDo(req)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(body); got != `{"ok":true}` {
		t.Fatalf("body = %q", got)
	}

	req, err = http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/bad", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = providerDo(req)
	if err == nil || !strings.Contains(err.Error(), "Invalid API key") {
		t.Fatalf("error = %v", err)
	}
}

// TestFetchAndParseModels 检查拉取链路与解析出的模型字段；解析坏
// 响应时报错。
func TestFetchAndParseModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"m1","display_name":"Model One","max_input_tokens":200000,"max_tokens":64000}]}`))
	}))
	defer srv.Close()

	models, err := FetchProviderModels(ProviderConfig{
		Name: "Test", Protocol: ProtocolOpenAIChat, BaseURL: srv.URL + "/v1", APIKey: "sk-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "m1" || models[0].Name != "Model One" {
		t.Fatalf("models = %+v", models)
	}
	if models[0].Context != 200000 || models[0].Output != 64000 {
		t.Fatalf("limits = %+v", models[0])
	}

	parsed, err := ParseModelList([]byte(`{"data":[{"id":"m1"},{"id":"m1"},{"id":"m2","name":"Two"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) != 2 {
		t.Fatalf("parsed = %+v", parsed)
	}
	if models, err := ParseModelList([]byte(`{"models":[]}`)); err != nil || len(models) != 0 {
		t.Fatalf("unexpected response shape: %v %+v", err, models)
	}
	if _, err := ParseModelList([]byte(`not json`)); err == nil {
		t.Fatal("invalid json parsed")
	}

	if err := TestProviderModel(ProviderConfig{}, ModelConfig{}); err == nil {
		t.Fatal("test without a model ID should fail")
	}
}
