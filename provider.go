package main

import (
	"errors"
	"io/fs"
	"strings"

	"jagent/internal/config"
	"jagent/internal/logx"
)

// 配置类型与协议元数据定义在 internal/config；这里保留短名与 app 状态
// 相关的薄层。
type (
	llmConfig       = config.LLMConfig
	providerConfig  = config.Provider
	modelConfig     = config.Model
	mcpServerConfig = config.MCPServer
	protocolInfo    = config.ProtocolInfo
)

const (
	protocolOpenAIChat        = config.ProtocolOpenAIChat
	protocolOpenAIResponses   = config.ProtocolOpenAIResponses
	protocolAnthropicMessages = config.ProtocolAnthropicMessages
)

func protocolInfoOf(value string) config.ProtocolInfo { return config.ProtocolInfoOf(value) }
func protocolLabel(value string) string               { return config.ProtocolLabel(value) }
func protocolValue(label string) string               { return config.ProtocolValue(label) }
func protocolLabels() []string                        { return config.ProtocolLabels() }
func defaultEfforts() []string                        { return config.DefaultEfforts() }

func llmConfigFile() string                           { return config.FilePath() }
func readLLMConfig(path string) (llmConfig, error)    { return config.Read(path) }
func writeLLMConfig(path string, cfg llmConfig) error { return config.Write(path, cfg) }
func displayModelName(m modelConfig) string           { return config.DisplayModelName(m) }
func displayProviderName(p providerConfig) string     { return config.DisplayProviderName(p) }
func providerBaseURL(p providerConfig) string         { return config.ProviderBaseURL(p) }
func providerDefaultBaseURL(p providerConfig) string  { return config.ProviderDefaultBaseURL(p) }
func modelMeta(m modelConfig) string                  { return config.ModelMeta(m) }
func providerMeta(p providerConfig) string            { return config.ProviderMeta(p) }
func formatTokens(n int) string                       { return config.FormatTokens(n) }
func parseTokenCount(s string) (int, bool)            { return config.ParseTokenCount(s) }
func parseEfforts(s string) []string                  { return config.ParseEfforts(s) }

// loadConfig 把提供商设置读进应用。文件缺失时保留内置示例模型，直到用户
// 添加提供商。
func (a *app) loadConfig() {
	a.configFile = llmConfigFile()
	if a.configFile == "" {
		logx.Warnf("config", "no config path")
		return
	}
	cfg, err := readLLMConfig(a.configFile)
	if errors.Is(err, fs.ErrNotExist) {
		logx.Infof("config", "%s not found, using demo models", logx.SafePath(a.configFile))
		return
	}
	if err != nil {
		a.configError = err.Error()
		logx.Warnf("config", "read %s: %v", logx.SafePath(a.configFile), err)
		return
	}
	a.providers = cfg.Providers
	a.mcpServers = cfg.MCPServers
	models := 0
	for _, p := range a.providers {
		models += len(p.Models)
	}
	logx.Infof("config", "loaded %d providers, %d models, %d mcp servers from %s",
		len(a.providers), models, len(a.mcpServers), logx.SafePath(a.configFile))
}

// saveConfig 把提供商设置写回文件。
func (a *app) saveConfig() {
	if a.configFile == "" {
		logx.Warnf("config", "no path to save")
		return
	}
	if err := writeLLMConfig(a.configFile, llmConfig{Providers: a.providers, MCPServers: a.mcpServers}); err != nil {
		a.configError = err.Error()
		logx.Errorf("config", "save %s: %v", logx.SafePath(a.configFile), err)
		return
	}
	a.configError = ""
	logx.Infof("config", "saved %d providers, %d mcp servers to %s", len(a.providers), len(a.mcpServers), logx.SafePath(a.configFile))
}

// models 把每个配置的提供商摊平成输入卡与菜单使用的列表。没有配置
// 提供商时，返回内置示例模型。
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

// selectedModel 返回输入卡发送到的提供商与模型，顺序与 models() 一致。
// 未配置提供商或索引后面没有模型时报告 false。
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

// mergeModels 把提供商返回的模型并进配置：已有模型保留用户设置的字段，
// 只补空缺；新模型追加。返回新增数量。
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
	logx.Noticef("config", "merged %d of %d models into %s", added, len(fetched), displayProviderName(*p))
	return added
}

// clampSelectedModel 把选中的模型与档位收在提供商当前提供的范围内。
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
