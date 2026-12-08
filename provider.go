package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The protocols a provider can speak. The values are what the config file
// stores; the labels are what the settings dialog shows.
const (
	protocolOpenAIChat        = "openai-chat"
	protocolOpenAIResponses   = "openai-responses"
	protocolAnthropicMessages = "anthropic-messages"
)

// protocolInfo names a protocol and the endpoint its requests default to.
type protocolInfo struct {
	Value   string
	Label   string
	BaseURL string
}

// protocolList is every protocol the app can talk to.
var protocolList = []protocolInfo{
	{Value: protocolOpenAIChat, Label: "OpenAI Chat", BaseURL: "https://api.openai.com/v1"},
	{Value: protocolOpenAIResponses, Label: "OpenAI Responses", BaseURL: "https://api.openai.com/v1"},
	{Value: protocolAnthropicMessages, Label: "Claude Messages", BaseURL: "https://api.anthropic.com/v1"},
}

// protocolInfoOf finds a protocol, falling back to the first.
func protocolInfoOf(value string) protocolInfo {
	for _, p := range protocolList {
		if p.Value == value {
			return p
		}
	}
	return protocolList[0]
}

// protocolLabel is the display name of a protocol value.
func protocolLabel(value string) string {
	return protocolInfoOf(value).Label
}

// protocolValue turns a display name back into its stored value.
func protocolValue(label string) string {
	for _, p := range protocolList {
		if p.Label == label {
			return p.Value
		}
	}
	return protocolOpenAIChat
}

// protocolLabels is the list the protocol select shows.
func protocolLabels() []string {
	labels := make([]string, len(protocolList))
	for i, p := range protocolList {
		labels[i] = p.Label
	}
	return labels
}

// defaultEfforts are the reasoning levels a new model starts with.
func defaultEfforts() []string {
	return []string{"低", "中", "高"}
}

// modelConfig is one model a provider offers.
type modelConfig struct {
	Name    string   `json:"name"`
	ID      string   `json:"id"`
	Context int      `json:"context,omitempty"`
	Output  int      `json:"output,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
}

// providerConfig is one provider account: what it is called, how to reach
// it, the key it authenticates with, and the models chosen from it.
type providerConfig struct {
	Name     string        `json:"name"`
	ID       string        `json:"id"`
	Protocol string        `json:"protocol"`
	BaseURL  string        `json:"base_url,omitempty"`
	APIKey   string        `json:"api_key,omitempty"`
	Models   []modelConfig `json:"models,omitempty"`
}

// mcpServerConfig is one MCP server the app can connect to: a local
// command over stdio, or a Streamable HTTP endpoint.
type mcpServerConfig struct {
	Name      string            `json:"name"`
	Enabled   bool              `json:"enabled"`
	Transport string            `json:"transport,omitempty"` // stdio | http
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
}

// llmConfig is the whole file at ~/.jagent/config.json.
type llmConfig struct {
	Providers  []providerConfig  `json:"providers"`
	MCPServers []mcpServerConfig `json:"mcp_servers,omitempty"`
}

// llmConfigFile returns where the provider settings live. The key sits in
// the file as it is, without encryption.
func llmConfigFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".jagent", "config.json")
}

// readLLMConfig loads the provider settings at path.
func readLLMConfig(path string) (llmConfig, error) {
	var cfg llmConfig
	if path == "" {
		return cfg, fs.ErrNotExist
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// writeLLMConfig saves the provider settings at path, readable by the
// owner alone since it holds the keys.
func writeLLMConfig(path string, cfg llmConfig) error {
	if path == "" {
		return errors.New("没有配置路径")
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return err
	}
	// An existing file keeps its old mode; tighten it.
	return os.Chmod(path, 0o600)
}

// loadConfig reads the provider settings into the app. A missing file
// leaves the built-in demo models in place until a provider is added.
func (a *app) loadConfig() {
	a.configFile = llmConfigFile()
	if a.configFile == "" {
		log.Printf("config: no config path")
		return
	}
	cfg, err := readLLMConfig(a.configFile)
	if errors.Is(err, fs.ErrNotExist) {
		log.Printf("config: %s not found, using demo models", a.configFile)
		return
	}
	if err != nil {
		a.configError = err.Error()
		log.Printf("config: read %s: %v", a.configFile, err)
		return
	}
	a.providers = cfg.Providers
	a.mcpServers = cfg.MCPServers
	models := 0
	for _, p := range a.providers {
		models += len(p.Models)
	}
	log.Printf("config: loaded %d providers, %d models, %d mcp servers from %s",
		len(a.providers), models, len(a.mcpServers), a.configFile)
}

// saveConfig writes the provider settings back, once the app has a file.
func (a *app) saveConfig() {
	if a.configFile == "" {
		log.Printf("config: no path to save")
		return
	}
	if err := writeLLMConfig(a.configFile, llmConfig{Providers: a.providers, MCPServers: a.mcpServers}); err != nil {
		a.configError = err.Error()
		log.Printf("config: save %s: %v", a.configFile, err)
		return
	}
	a.configError = ""
	log.Printf("config: saved %d providers, %d mcp servers to %s", len(a.providers), len(a.mcpServers), a.configFile)
}

// models flattens every configured provider into the list the composer
// and its menus use. Until a provider with models exists, the demo models
// stand in.
func (a *app) models() []modelInfo {
	if len(a.providers) == 0 {
		return modelList
	}
	var out []modelInfo
	for _, p := range a.providers {
		for _, m := range p.Models {
			out = append(out, modelInfo{
				Name:     displayModelName(m),
				ID:       m.ID,
				Provider: displayProviderName(p),
				Context:  m.Context,
				Output:   m.Output,
				Levels:   m.Efforts,
			})
		}
	}
	return out
}

// selectedModel returns the provider and model the composer sends to, in
// the same order models() lists them. It reports false before a provider
// is configured, or when the chosen index has no model behind it.
func (a *app) selectedModel() (providerConfig, modelConfig, bool) {
	if len(a.providers) == 0 {
		return providerConfig{}, modelConfig{}, false
	}
	i := a.model
	if i < 0 {
		i = 0
	}
	for _, p := range a.providers {
		for _, m := range p.Models {
			if i == 0 {
				return p, m, true
			}
			i--
		}
	}
	return providerConfig{}, modelConfig{}, false
}

// displayModelName is the name a model shows by, falling back to its id.
func displayModelName(m modelConfig) string {
	if strings.TrimSpace(m.Name) != "" {
		return m.Name
	}
	if strings.TrimSpace(m.ID) != "" {
		return m.ID
	}
	return "未命名模型"
}

// displayProviderName is the name a provider shows by, falling back to its
// id and then to a generic name.
func displayProviderName(p providerConfig) string {
	if strings.TrimSpace(p.Name) != "" {
		return p.Name
	}
	if strings.TrimSpace(p.ID) != "" {
		return p.ID
	}
	return "未命名提供商"
}

// providerBaseURL is the endpoint a provider's requests go to, empty when
// the protocol's default applies.
func providerBaseURL(p providerConfig) string {
	if base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"); base != "" {
		return base
	}
	return strings.TrimRight(protocolInfoOf(p.Protocol).BaseURL, "/")
}

// providerDefaultBaseURL is the hint the Base URL field shows.
func providerDefaultBaseURL(p providerConfig) string {
	return protocolInfoOf(p.Protocol).BaseURL
}

// mergeModels adds the models a provider returned, keeping what the user
// already set for models that are there and filling what the API knows.
// It returns how many models were added.
func (a *app) mergeModels(pi int, fetched []modelConfig) int {
	if pi < 0 || pi >= len(a.providers) {
		return 0
	}
	p := &a.providers[pi]
	seen := make(map[string]int, len(p.Models))
	for i, m := range p.Models {
		if m.ID != "" {
			seen[m.ID] = i
		}
	}
	added := 0
	for _, m := range fetched {
		if strings.TrimSpace(m.ID) == "" {
			continue
		}
		if i, ok := seen[m.ID]; ok {
			if p.Models[i].Name == "" {
				p.Models[i].Name = m.Name
			}
			if p.Models[i].Context == 0 {
				p.Models[i].Context = m.Context
			}
			if p.Models[i].Output == 0 {
				p.Models[i].Output = m.Output
			}
			if len(p.Models[i].Efforts) == 0 && len(m.Efforts) > 0 {
				p.Models[i].Efforts = append([]string(nil), m.Efforts...)
			}
			continue
		}
		seen[m.ID] = len(p.Models)
		p.Models = append(p.Models, m)
		added++
	}
	a.clampSelectedModel()
	log.Printf("config: merged %d of %d models into %s", added, len(fetched), displayProviderName(*p))
	return added
}

// clampSelectedModel keeps the chosen model and effort inside the list the
// providers now offer.
func (a *app) clampSelectedModel() {
	n := len(a.models())
	if n == 0 {
		a.model = 0
		return
	}
	if a.model < 0 {
		a.model = 0
	}
	if a.model >= n {
		a.model = n - 1
	}
	if levels := a.currentLevels(); len(levels) > 0 && a.level >= len(levels) {
		a.level = len(levels) - 1
	}
}

// formatTokens writes a token count the way model lists read, as 200k or
// 1M, and an em dash for a count that is not set.
func formatTokens(n int) string {
	if n <= 0 {
		return "—"
	}
	switch {
	case n >= 1_000_000:
		return trimDecimal(float64(n)/1_000_000) + "M"
	case n >= 1000:
		return trimDecimal(float64(n)/1000) + "k"
	default:
		return strconv.Itoa(n)
	}
}

func trimDecimal(v float64) string {
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
}

// parseTokenCount reads a token count the user typed, as 200000, 200k or
// 1M. It reports false when the text is not a count.
func parseTokenCount(s string) (int, bool) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer(",", "", "，", "", "_", "", " ", "").Replace(s)
	if s == "" {
		return 0, true
	}
	mult := 1.0
	switch s[len(s)-1] {
	case 'k', 'K':
		mult, s = 1000, s[:len(s)-1]
	case 'm', 'M':
		mult, s = 1_000_000, s[:len(s)-1]
	}
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return int(math.Round(v * mult)), true
}

// parseEfforts splits the thinking levels the user typed, as "低, 中, 高".
func parseEfforts(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case ',', '，', '、', '/', '|':
			return true
		}
		return false
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// modelMeta is the one-line summary of a model's settings.
func modelMeta(m modelConfig) string {
	parts := []string{
		"上下文 " + formatTokens(m.Context),
		"输出 " + formatTokens(m.Output),
	}
	if len(m.Efforts) > 0 {
		parts = append(parts, "思考 "+strings.Join(m.Efforts, "·"))
	}
	return strings.Join(parts, " · ")
}

// providerMeta is the one-line summary of a provider in the list.
func providerMeta(p providerConfig) string {
	parts := []string{protocolLabel(p.Protocol), fmt.Sprintf("%d 个模型", len(p.Models))}
	if strings.TrimSpace(p.APIKey) == "" {
		parts = append(parts, "缺少 API Key")
	}
	return strings.Join(parts, " · ")
}
