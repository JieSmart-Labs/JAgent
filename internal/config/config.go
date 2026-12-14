// Package config 定义提供商、模型、MCP 服务器与偏好设置，并负责
// ~/.jagent/config.json 的读写。
//
// 密钥按需求以明文保存，文件权限 0600；本包不加密，也不记录任何密钥。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// 提供商可使用的协议。值写入配置文件，标签显示在设置里。
const (
	ProtocolOpenAIChat        = "openai-chat"
	ProtocolOpenAIResponses   = "openai-responses"
	ProtocolAnthropicMessages = "anthropic-messages"
)

// ProtocolInfo 命名一个协议及请求默认使用的端点。
type ProtocolInfo struct {
	Value   string
	Label   string
	BaseURL string
}

// ProtocolList 是应用支持的全部协议。
var ProtocolList = []ProtocolInfo{
	{Value: ProtocolOpenAIChat, Label: "OpenAI Chat", BaseURL: "https://api.openai.com/v1"},
	{Value: ProtocolOpenAIResponses, Label: "OpenAI Responses", BaseURL: "https://api.openai.com/v1"},
	{Value: ProtocolAnthropicMessages, Label: "Claude Messages", BaseURL: "https://api.anthropic.com/v1"},
}

// ProtocolInfoOf 查找一个协议，找不到时回退到第一个。
func ProtocolInfoOf(value string) ProtocolInfo {
	for _, p := range ProtocolList {
		if p.Value == value {
			return p
		}
	}
	return ProtocolList[0]
}

// ProtocolLabel 是协议值的显示名。
func ProtocolLabel(value string) string {
	return ProtocolInfoOf(value).Label
}

// ProtocolValue 把显示名还原成存储值。
func ProtocolValue(label string) string {
	for _, p := range ProtocolList {
		if p.Label == label {
			return p.Value
		}
	}
	return ProtocolOpenAIChat
}

// ProtocolLabels 是协议下拉框显示的列表。
func ProtocolLabels() []string {
	labels := make([]string, len(ProtocolList))
	for i, p := range ProtocolList {
		labels[i] = p.Label
	}
	return labels
}

// DefaultEfforts 是新模型默认的推理档位。
func DefaultEfforts() []string {
	return []string{"低", "中", "高"}
}

// Model 是提供商提供的一个模型。
type Model struct {
	Name    string   `json:"name"`
	ID      string   `json:"id"`
	Context int      `json:"context,omitempty"`
	Output  int      `json:"output,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
}

// Provider 是一个提供商账号：名称、连接方式、密钥，以及从中选用的模型。
type Provider struct {
	Name     string  `json:"name"`
	ID       string  `json:"id"`
	Protocol string  `json:"protocol"`
	BaseURL  string  `json:"base_url,omitempty"`
	APIKey   string  `json:"api_key,omitempty"`
	Models   []Model `json:"models,omitempty"`
}

// MCPServer 是一个可连接的 MCP 服务器：stdio 的本地命令，或
// Streamable HTTP 端点。
type MCPServer struct {
	Name      string            `json:"name"`
	Enabled   bool              `json:"enabled"`
	Transport string            `json:"transport,omitempty"` // stdio | http
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
}

// IMChannel 是一条消息通道的配置。与 MCPServer 同族：带凭据、可开关，
// 因此和它一起放在 0600 的 config.json，而不是 0644 的 settings.json。
type IMChannel struct {
	// Name 是通道显示名，同时作为运行时的唯一键。
	Name string `json:"name"`
	// Kind 是平台：telegram | weixin | feishu | qq。
	Kind string `json:"kind"`
	// Enabled 控制是否在启动时连接。
	Enabled bool `json:"enabled"`
	// Telegram 用 Token。
	Token string `json:"token,omitempty"`
	// 微信 iLink 用扫码得到的 Token，SelfUserID 是机器人自己的 id。
	SelfUserID string `json:"self_user_id,omitempty"`
	// 飞书用 AppID 与 Secret。Domain 是 feishu 或 lark，空表示飞书。
	// QQ 同样用 AppID 与 Secret：两平台的凭据语义一致，复用这两个字段。
	AppID  string `json:"app_id,omitempty"`
	Secret string `json:"secret,omitempty"`
	Domain string `json:"domain,omitempty"`
}

// LLMConfig 是 ~/.jagent/config.json 的整个文件。
type LLMConfig struct {
	Providers  []Provider  `json:"providers"`
	MCPServers []MCPServer `json:"mcp_servers,omitempty"`
	IMChannels []IMChannel `json:"im_channels,omitempty"`
}

// FilePath 返回提供商设置所在的位置。密钥原样保存在文件里，不加密。
func FilePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".jagent", "config.json")
}

// Read 读取 path 处的提供商设置。
func Read(path string) (LLMConfig, error) {
	var cfg LLMConfig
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

// Write 保存提供商设置，文件仅所有者可读，因为里面有密钥。
func Write(path string, cfg LLMConfig) error {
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
	// 已存在的文件保留旧权限；收紧到 0600。
	return os.Chmod(path, 0o600)
}

// DisplayModelName 是模型显示用的名称，回退到 ID。
func DisplayModelName(m Model) string {
	if strings.TrimSpace(m.Name) != "" {
		return m.Name
	}
	if strings.TrimSpace(m.ID) != "" {
		return m.ID
	}
	return "未命名模型"
}

// DisplayProviderName 是提供商显示用的名称，回退到 ID，再回退到通用名。
func DisplayProviderName(p Provider) string {
	if strings.TrimSpace(p.Name) != "" {
		return p.Name
	}
	if strings.TrimSpace(p.ID) != "" {
		return p.ID
	}
	return "未命名提供商"
}

// ProviderBaseURL 是请求实际使用的端点；Base URL 为空时用协议默认值。
func ProviderBaseURL(p Provider) string {
	if base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"); base != "" {
		return base
	}
	return strings.TrimRight(ProtocolInfoOf(p.Protocol).BaseURL, "/")
}

// ProviderDefaultBaseURL 是 Base URL 输入框显示的默认值。
func ProviderDefaultBaseURL(p Provider) string {
	return ProtocolInfoOf(p.Protocol).BaseURL
}

// ModelMeta 是模型设置的一行摘要。
func ModelMeta(m Model) string {
	parts := []string{
		"上下文 " + FormatTokens(m.Context),
		"输出 " + FormatTokens(m.Output),
	}
	if len(m.Efforts) > 0 {
		parts = append(parts, "思考 "+strings.Join(m.Efforts, "·"))
	}
	return strings.Join(parts, " · ")
}

// ProviderMeta 是提供商列表里的一行摘要。
func ProviderMeta(p Provider) string {
	parts := []string{ProtocolLabel(p.Protocol), fmt.Sprintf("%d 个模型", len(p.Models))}
	if strings.TrimSpace(p.APIKey) == "" {
		parts = append(parts, "缺少 API Key")
	}
	return strings.Join(parts, " · ")
}

// FormatTokens 按模型列表的读法写 token 数，如 200k 或 1M；未设置时写破折
// 号。
func FormatTokens(n int) string {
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

// ParseTokenCount 读取用户输入的 token 数，如 200000、200k 或 1M。空串读作
// 0；其余不是数字时报告 false。
func ParseTokenCount(s string) (int, bool) {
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

// ParseEfforts 拆分用户输入的思考档位，如 "低, 中, 高"。
func ParseEfforts(s string) []string {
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
