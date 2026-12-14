package app_test

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLLMConfigRoundTrip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix file modes")
	}
	path := filepath.Join(t.TempDir(), "config.json")
	want := llmConfig{Providers: []ProviderConfig{
		{
			Name:     "OpenAI",
			ID:       "openai",
			Protocol: protocolOpenAIResponses,
			BaseURL:  "https://example.test/v1",
			APIKey:   "sk-test",
			Models: []ModelConfig{
				{Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000, Efforts: []string{"低", "中", "高", "极高"}},
			},
		},
		{
			Name:     "Claude",
			ID:       "claude",
			Protocol: protocolAnthropicMessages,
			APIKey:   "sk-ant-test",
			Models: []ModelConfig{
				{Name: "Claude Opus 4.5", ID: "claude-opus-4-5", Context: 200000, Output: 64000, Efforts: []string{"简单", "中度", "深度"}},
			},
		},
	}}
	if err := writeLLMConfig(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := readLLMConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read %+v, want %+v", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode %o, want 600", perm)
	}
}

func TestReadLLMConfigMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if _, err := readLLMConfig(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err %v, want not exist", err)
	}
}

func TestParseModelList(t *testing.T) {
	body := []byte(`{
		"data": [
			{"id": "gpt-5.2"},
			{"id": "claude-sonnet-4.5", "display_name": "Claude Sonnet 4.5", "max_input_tokens": 200000, "max_tokens": 64000},
			{"id": "gateway-model", "name": "Gateway Model", "context_length": 128000, "top_provider": {"max_completion_tokens": 32000}},
			{"id": "gpt-5.2"}
		]
	}`)
	models, err := parseModelList(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 {
		t.Fatalf("models %d, want 3 after the duplicate is dropped", len(models))
	}
	if got := models[0]; got.Name != "gpt-5.2" || got.Context != 0 || len(got.Efforts) != 3 {
		t.Fatalf("bare model %+v", got)
	}
	if got := models[1]; got.Name != "Claude Sonnet 4.5" || got.Context != 200000 || got.Output != 64000 {
		t.Fatalf("anthropic model %+v", got)
	}
	if got := models[2]; got.Name != "Gateway Model" || got.Context != 128000 || got.Output != 32000 {
		t.Fatalf("gateway model %+v", got)
	}
}

func TestParseModelListInvalid(t *testing.T) {
	if _, err := parseModelList([]byte(`not json`)); err == nil {
		t.Fatal("invalid response parsed")
	}
}

func TestProviderRequestHeaders(t *testing.T) {
	req, err := providerRequest(ProviderConfig{
		Name: "Claude", Protocol: protocolAnthropicMessages, APIKey: "sk-ant",
	}, http.MethodGet, "https://example.test/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("x-api-key"); got != "sk-ant" {
		t.Fatalf("x-api-key %q", got)
	}
	if got := req.Header.Get("anthropic-version"); got == "" {
		t.Fatal("no anthropic-version")
	}

	req, err = providerRequest(ProviderConfig{
		Name: "OpenAI", Protocol: protocolOpenAIChat, APIKey: "sk-test",
	}, http.MethodGet, "https://example.test/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer sk-test" {
		t.Fatalf("authorization %q", got)
	}

	if _, err := providerRequest(ProviderConfig{Name: "OpenAI"}, http.MethodGet, "https://example.test", nil); err == nil {
		t.Fatal("request without a key built")
	}
}

func TestMergeModels(t *testing.T) {
	a := &App{Providers: []ProviderConfig{{
		ID: "p",
		Models: []ModelConfig{
			{Name: "Kept", ID: "m1", Efforts: []string{"简单"}},
		},
	}}}
	added := a.MergeModels(0, []ModelConfig{
		{Name: "From API", ID: "m1", Context: 200000, Output: 64000, Efforts: defaultEfforts()},
		{Name: "New", ID: "m2", Context: 100000, Output: 32000, Efforts: defaultEfforts()},
	})
	if added != 1 {
		t.Fatalf("added %d, want 1", added)
	}
	models := a.Providers[0].Models
	if len(models) != 2 {
		t.Fatalf("models %d", len(models))
	}
	if models[0].Name != "Kept" || models[0].Context != 200000 || models[0].Output != 64000 {
		t.Fatalf("merged existing %+v", models[0])
	}
	if !reflect.DeepEqual(models[0].Efforts, []string{"简单"}) {
		t.Fatalf("existing efforts %v", models[0].Efforts)
	}
	if models[1].Name != "New" || models[1].ID != "m2" {
		t.Fatalf("new model %+v", models[1])
	}
}

func TestParseTokenCount(t *testing.T) {
	cases := []struct {
		text string
		want int
		ok   bool
	}{
		{"", 0, true},
		{"200000", 200000, true},
		{"200k", 200000, true},
		{"200K", 200000, true},
		{"1m", 1000000, true},
		{"1,000", 1000, true},
		{"abc", 0, false},
		{"-5", 0, false},
	}
	for _, c := range cases {
		got, ok := parseTokenCount(c.text)
		if got != c.want || ok != c.ok {
			t.Errorf("parseTokenCount(%q) = %d, %v; want %d, %v", c.text, got, ok, c.want, c.ok)
		}
	}
}

func TestParseEfforts(t *testing.T) {
	got := parseEfforts("低, 中、高/极高")
	want := []string{"低", "中", "高", "极高"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("efforts %v, want %v", got, want)
	}
	if got := parseEfforts(" , "); len(got) != 0 {
		t.Fatalf("empty efforts %v", got)
	}
}

func TestModelsFromConfig(t *testing.T) {
	a := &App{}
	if len(a.Models()) != len(modelList) {
		t.Fatalf("fallback models %d", len(a.Models()))
	}
	a.Providers = []ProviderConfig{{
		Name: "OpenAI",
		Models: []ModelConfig{
			{Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000, Efforts: []string{"低", "中", "高"}},
		},
	}}
	models := a.Models()
	if len(models) != 1 {
		t.Fatalf("models %d", len(models))
	}
	if models[0].Name != "GPT-5.2" || models[0].Provider != "OpenAI" || models[0].Context != 400000 {
		t.Fatalf("model %+v", models[0])
	}
	a.Level = 1
	if got := a.LevelName(); got != "中" {
		t.Fatalf("level %q", got)
	}
}

func TestProviderSettingsNavigation(t *testing.T) {
	a, tt := newTester(t)
	a.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	a.Providers = []ProviderConfig{{
		Name:     "OpenAI",
		ID:       "openai",
		Protocol: protocolOpenAIChat,
		APIKey:   "sk-test",
		Models: []ModelConfig{{
			Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000,
			Efforts: []string{"低", "中", "高", "极高"},
		}},
	}}

	click(t, tt, "设置")
	click(t, tt, "模型")
	if !tt.HasText("OpenAI") {
		t.Fatalf("provider list texts %q", tt.Texts())
	}
	click(t, tt, "OpenAI")
	if !tt.HasText("获取模型列表") || !tt.HasText("GPT-5.2") {
		t.Fatalf("provider editor texts %q", tt.Texts())
	}
	click(t, tt, "添加模型")
	if a.ConfigModel != 1 {
		t.Fatalf("model view %d, want 1", a.ConfigModel)
	}
	if !tt.HasText("思考强度") {
		t.Fatalf("model editor texts %q", tt.Texts())
	}
	click(t, tt, "返回提供商")
	if a.ConfigModel != -1 {
		t.Fatalf("model view %d after back", a.ConfigModel)
	}
	tt.Key(0, ui.KeyEscape)
	if a.SettingsOpen {
		t.Fatal("settings stayed open")
	}

	click(t, tt, "选择模型")
	if !tt.HasText("GPT-5.2") || !tt.HasText("OpenAI") {
		t.Fatalf("model menu texts %q", tt.Texts())
	}
	click(t, tt, "GPT-5.2")
	if a.Model != 0 {
		t.Fatalf("model %d", a.Model)
	}
}

func TestCatalogPicksModels(t *testing.T) {
	a := &App{Providers: []ProviderConfig{{
		ID: "p",
		Models: []ModelConfig{
			{Name: "Already", ID: "a"},
		},
	}}}
	a.OpenProvider(0)
	a.OpenCatalog([]ModelConfig{
		{Name: "Already", ID: "a", Efforts: defaultEfforts()},
		{Name: "New", ID: "b", Efforts: defaultEfforts()},
	})
	if len(a.ConfigCatalog) != 2 || !a.ConfigCatalog[0].Added || a.ConfigCatalog[1].Added {
		t.Fatalf("catalog %+v", a.ConfigCatalog)
	}
	a.ConfigCatalog[1].Picked = true
	a.AddPickedModels()
	if len(a.ConfigDraft.Models) != 2 {
		t.Fatalf("draft models %d, want 2", len(a.ConfigDraft.Models))
	}
	a.SaveConfigPage()
	if len(a.Providers[0].Models) != 2 {
		t.Fatalf("models %d, want 2", len(a.Providers[0].Models))
	}
	if got := a.Providers[0].Models[1].ID; got != "b" {
		t.Fatalf("added %q", got)
	}
	if a.ConfigPage != ConfigPageProvider || len(a.ConfigCatalog) != 0 {
		t.Fatalf("catalog stayed open page=%d entries=%d", a.ConfigPage, len(a.ConfigCatalog))
	}
}

func TestFetchProviderModelsHTTP(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"m1","name":"Model One"},{"id":"m2"}]}`)
	}))
	defer srv.Close()

	models, err := fetchProviderModels(ProviderConfig{
		Name: "OpenAI", Protocol: protocolOpenAIChat, BaseURL: srv.URL + "/v1", APIKey: "sk-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/models" {
		t.Fatalf("path %q", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("auth %q", gotAuth)
	}
	if len(models) != 2 || models[0].Name != "Model One" || models[1].Name != "m2" {
		t.Fatalf("models %+v", models)
	}
}

func TestTestProviderModelHTTP(t *testing.T) {
	cases := []struct {
		protocol string
		path     string
		field    string
	}{
		{protocolOpenAIChat, "/v1/chat/completions", "messages"},
		{protocolOpenAIResponses, "/v1/responses", "input"},
		{protocolAnthropicMessages, "/v1/messages", "messages"},
	}
	for _, c := range cases {
		t.Run(c.protocol, func(t *testing.T) {
			var gotPath string
			var gotBody map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				body, _ := io.ReadAll(r.Body)
				json.Unmarshal(body, &gotBody)
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{}`)
			}))
			defer srv.Close()

			err := testProviderModel(ProviderConfig{
				Name: "Test", Protocol: c.protocol, BaseURL: srv.URL + "/v1", APIKey: "sk-test",
			}, ModelConfig{Name: "M", ID: "model-1"})
			if err != nil {
				t.Fatal(err)
			}
			if gotPath != c.path {
				t.Fatalf("path %q, want %q", gotPath, c.path)
			}
			if gotBody["model"] != "model-1" {
				t.Fatalf("body %+v", gotBody)
			}
			if _, ok := gotBody[c.field]; !ok {
				t.Fatalf("body has no %q: %+v", c.field, gotBody)
			}
		})
	}
}

func TestTestProviderModelError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"Incorrect API key provided"}}`)
	}))
	defer srv.Close()

	err := testProviderModel(ProviderConfig{
		Name: "OpenAI", Protocol: protocolOpenAIChat, BaseURL: srv.URL + "/v1", APIKey: "bad",
	}, ModelConfig{ID: "m1"})
	if err == nil || !strings.Contains(err.Error(), "Incorrect API key provided") {
		t.Fatalf("err %v", err)
	}
}

func TestProviderFieldEditing(t *testing.T) {
	a, tt := newTester(t)
	a.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	a.Providers = []ProviderConfig{{
		Name:     "OpenAI",
		ID:       "openai",
		Protocol: protocolOpenAIChat,
		APIKey:   "sk-test",
		Models: []ModelConfig{{
			Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000,
			Efforts: []string{"低", "中", "高"},
		}},
	}}

	click(t, tt, "设置")
	click(t, tt, "模型")
	click(t, tt, "OpenAI")
	tt.Frame()

	info, ok := tt.AccessByRole(ui.RoleTextField, "名称")
	if !ok {
		t.Fatalf("no name field: texts %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("OpenAI 2")
	tt.Frame()
	click(t, tt, "保存")
	tt.Frame()
	if got := a.Providers[0].Name; got != "OpenAI 2" {
		t.Fatalf("name %q", got)
	}
	cfg, err := readLLMConfig(a.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers[0].Name != "OpenAI 2" || cfg.Providers[0].APIKey != "sk-test" {
		t.Fatalf("saved %+v", cfg.Providers[0])
	}

	click(t, tt, "GPT-5.2")
	tt.Frame()
	info, ok = tt.AccessByRole(ui.RoleTextField, "上下文窗口")
	if !ok {
		t.Fatalf("no context field: texts %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("200k")
	tt.Frame()
	click(t, tt, "保存")
	tt.Frame()
	if got := a.Providers[0].Models[0].Context; got != 200000 {
		t.Fatalf("context %d", got)
	}

	info, ok = tt.AccessByRole(ui.RoleTextField, "思考强度")
	if !ok {
		t.Fatalf("no efforts field: texts %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("低, 高")
	tt.Frame()
	click(t, tt, "保存")
	tt.Frame()
	if got := a.Providers[0].Models[0].Efforts; !reflect.DeepEqual(got, []string{"低", "高"}) {
		t.Fatalf("efforts %v", got)
	}
}

func TestProviderProtocolSelect(t *testing.T) {
	a, tt := newTester(t)
	a.Providers = []ProviderConfig{{
		Name: "P", ID: "p", Protocol: protocolOpenAIChat, APIKey: "k",
	}}
	click(t, tt, "设置")
	click(t, tt, "模型")
	click(t, tt, "P")
	info, ok := tt.AccessByRole(ui.RolePopUpButton, "协议")
	if !ok {
		t.Fatalf("no protocol select: texts %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Frame()
	if !tt.HasText("Claude Messages") {
		t.Fatalf("select popup texts %q", tt.Texts())
	}
	click(t, tt, "Claude Messages")
	click(t, tt, "保存")
	if got := a.Providers[0].Protocol; got != protocolAnthropicMessages {
		t.Fatalf("protocol %q", got)
	}
}

func TestCatalogPicker(t *testing.T) {
	a, tt := newTester(t)
	a.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	a.Providers = []ProviderConfig{{
		Name: "P", ID: "p", Protocol: protocolOpenAIChat, APIKey: "k",
		Models: []ModelConfig{{Name: "Existing", ID: "a"}},
	}}
	click(t, tt, "设置")
	click(t, tt, "模型")
	click(t, tt, "P")
	a.OpenCatalog([]ModelConfig{
		{Name: "Existing", ID: "a", Efforts: defaultEfforts()},
		{Name: "New Model", ID: "b", Efforts: defaultEfforts()},
	})
	tt.Frame()
	if !tt.HasText("可获取的模型") {
		t.Fatalf("catalog texts %q", tt.Texts())
	}
	click(t, tt, "New Model")
	tt.Frame()
	if !a.ConfigCatalog[1].Picked {
		t.Fatal("model was not picked")
	}
	click(t, tt, "添加所选 (1)")
	tt.Frame()
	click(t, tt, "保存")
	if len(a.Providers[0].Models) != 2 {
		t.Fatalf("models %d", len(a.Providers[0].Models))
	}
	if got := a.Providers[0].Models[1].ID; got != "b" {
		t.Fatalf("added %q", got)
	}
	if a.ConfigPage != ConfigPageProvider || len(a.ConfigCatalog) != 0 {
		t.Fatalf("catalog stayed open page=%d entries=%d", a.ConfigPage, len(a.ConfigCatalog))
	}
}
