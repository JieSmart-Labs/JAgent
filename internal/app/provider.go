package app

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
	LlmConfig       = config.LLMConfig
	ProviderConfig  = config.Provider
	ModelConfig     = config.Model
	McpServerConfig = config.MCPServer
	IMChannel       = config.IMChannel
	ProtocolInfo    = config.ProtocolInfo
)

const (
	ProtocolOpenAIChat        = config.ProtocolOpenAIChat
	ProtocolOpenAIResponses   = config.ProtocolOpenAIResponses
	ProtocolAnthropicMessages = config.ProtocolAnthropicMessages
)

func protocolInfoOf(value string) config.ProtocolInfo { return config.ProtocolInfoOf(value) }

// ProtocolLabel 返回协议值对应的显示标签。
func ProtocolLabel(value string) string { return config.ProtocolLabel(value) }

// ProtocolValue 把显示标签还原为协议值。
func ProtocolValue(label string) string { return config.ProtocolValue(label) }

// ProtocolLabels 返回全部协议显示标签。
func ProtocolLabels() []string { return config.ProtocolLabels() }

// DefaultEfforts 返回默认推理强度档位。
func DefaultEfforts() []string { return config.DefaultEfforts() }

// LlmConfigFile 返回模型配置文件的默认路径。
func LlmConfigFile() string { return config.FilePath() }

// ReadLLMConfig 读取模型配置。
func ReadLLMConfig(path string) (LlmConfig, error) { return config.Read(path) }

// WriteLLMConfig 写出模型配置。
func WriteLLMConfig(path string, cfg LlmConfig) error { return config.Write(path, cfg) }

// DisplayModelName 返回模型的显示名称。
func DisplayModelName(m ModelConfig) string { return config.DisplayModelName(m) }

// DisplayProviderName 返回提供商的显示名称。
func DisplayProviderName(p ProviderConfig) string { return config.DisplayProviderName(p) }
func providerBaseURL(p ProviderConfig) string     { return config.ProviderBaseURL(p) }

// ProviderDefaultBaseURL 返回协议对应的默认端点。
func ProviderDefaultBaseURL(p ProviderConfig) string { return config.ProviderDefaultBaseURL(p) }

// ModelMeta 返回模型的协议与上下文摘要。
func ModelMeta(m ModelConfig) string { return config.ModelMeta(m) }

// ProviderMeta 返回提供商的协议与地址摘要。
func ProviderMeta(p ProviderConfig) string { return config.ProviderMeta(p) }

// FormatTokens 把 token 数格式化成便于阅读的字符串。
func FormatTokens(n int) string { return config.FormatTokens(n) }

// ParseTokenCount 解析 token 数量文本。
func ParseTokenCount(s string) (int, bool) { return config.ParseTokenCount(s) }

// ParseEfforts 拆分推理强度档位文本。
func ParseEfforts(s string) []string { return config.ParseEfforts(s) }

// loadConfig 把提供商设置读进应用。文件缺失时保留内置示例模型，直到用户
// 添加提供商。
func (a *App) loadConfig() {
	a.ConfigFile = LlmConfigFile()
	if a.ConfigFile == "" {
		logx.Warnf("config", "no config path")
		return
	}
	cfg, err := ReadLLMConfig(a.ConfigFile)
	if errors.Is(err, fs.ErrNotExist) {
		logx.Infof("config", "%s not found, using demo models", logx.SafePath(a.ConfigFile))
		return
	}
	if err != nil {
		a.ConfigError = err.Error()
		logx.Warnf("config", "read %s: %v", logx.SafePath(a.ConfigFile), logx.SafeError(err))
		return
	}
	a.Providers = cfg.Providers
	a.McpServers = cfg.MCPServers
	a.IMChannels = cfg.IMChannels
	models := 0
	for _, p := range a.Providers {
		models += len(p.Models)
	}
	logx.Infof("config", "loaded %d providers, %d models, %d mcp servers from %s",
		len(a.Providers), models, len(a.McpServers), logx.SafePath(a.ConfigFile))
}

// SaveConfig 把提供商设置写回文件。
func (a *App) SaveConfig() {
	if a.ConfigFile == "" {
		logx.Warnf("config", "no path to save")
		return
	}
	cfg := LlmConfig{Providers: a.Providers, MCPServers: a.McpServers, IMChannels: a.IMChannels}
	if err := WriteLLMConfig(a.ConfigFile, cfg); err != nil {
		a.ConfigError = err.Error()
		logx.Errorf("config", "save %s: %v", logx.SafePath(a.ConfigFile), logx.SafeError(err))
		return
	}
	a.ConfigError = ""
	logx.Infof("config", "saved %d providers, %d mcp servers, %d im channels to %s", len(a.Providers), len(a.McpServers), len(a.IMChannels), logx.SafePath(a.ConfigFile))
}

// models 把每个配置的提供商摊平成输入卡与菜单使用的列表。没有配置
// 提供商时，返回内置示例模型。
func (a *App) Models() []modelInfo {
	if len(a.Providers) == 0 {
		return ModelList
	}
	var out []modelInfo
	for _, p := range a.Providers {
		for _, m := range p.Models {
			out = append(out, modelInfo{
				Name:     DisplayModelName(m),
				ID:       m.ID,
				Provider: DisplayProviderName(p),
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
func (a *App) selectedModel() (ProviderConfig, ModelConfig, bool) {
	if len(a.Providers) == 0 {
		return ProviderConfig{}, ModelConfig{}, false
	}
	i := a.Model
	if i < 0 {
		i = 0
	}
	for _, p := range a.Providers {
		for _, m := range p.Models {
			if i == 0 {
				return p, m, true
			}
			i--
		}
	}
	return ProviderConfig{}, ModelConfig{}, false
}

// mergeModels 把提供商返回的模型并进配置：已有模型保留用户设置的字段，
// 只补空缺；新模型追加。返回新增数量。
func (a *App) MergeModels(pi int, fetched []ModelConfig) int {
	if pi < 0 || pi >= len(a.Providers) {
		return 0
	}
	p := &a.Providers[pi]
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
	logx.Noticef("config", "merged %d of %d models into %s", added, len(fetched), DisplayProviderName(*p))
	return added
}

// clampSelectedModel 把选中的模型与档位收在提供商当前提供的范围内。
func (a *App) clampSelectedModel() {
	n := len(a.Models())
	if n == 0 {
		a.Model = 0
		return
	}
	if a.Model < 0 {
		a.Model = 0
	}
	if a.Model >= n {
		a.Model = n - 1
	}
	if levels := a.CurrentLevels(); len(levels) > 0 && a.Level >= len(levels) {
		a.Level = len(levels) - 1
	}
}
