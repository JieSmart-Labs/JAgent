package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"jagent/internal/config"
	"jagent/internal/logx"
)

// providerHTTPClient 是所有提供商请求共用的客户端。模型测试只等一条短
// 回复，因此设置一个宽松但有限的超时。
var providerHTTPClient = &http.Client{Timeout: 30 * time.Second}

// ProviderRequest 构造带认证信息的提供商请求。密钥只放在请求头，从不
// 放进 URL。
func ProviderRequest(p config.Provider, method, url string, body []byte) (*http.Request, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "JAgent")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	key := strings.TrimSpace(p.APIKey)
	if key == "" {
		return nil, fmt.Errorf("请先填写「%s」的 API Key", config.DisplayProviderName(p))
	}
	if p.Protocol == config.ProtocolAnthropicMessages {
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
	} else {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return req, nil
}

// ProviderDo 发送请求并返回响应体；非 2xx 响应会转成提供商自己的错误
// 信息。
func ProviderDo(req *http.Request) ([]byte, error) {
	start := time.Now()
	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		logx.Warnf("provider", "%s %s failed: %v", req.Method, logx.SafeURL(req.URL.String()), logx.SafeError(err))
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		logx.Warnf("provider", "%s %s read: %v", req.Method, logx.SafeURL(req.URL.String()), logx.SafeError(err))
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text := providerErrorText(resp.Status, body)
		logx.Warnf("provider", "%s %s -> %s: %s", req.Method, logx.SafeURL(req.URL.String()), resp.Status, logx.SafeText(text, 300))
		return nil, fmt.Errorf("%s", text)
	}
	logx.Verbosef("provider", "%s %s -> %s in %v", req.Method, logx.SafeURL(req.URL.String()), resp.Status, time.Since(start))
	return body, nil
}

// providerErrorText 从错误响应里取出消息，OpenAI 和 Anthropic 的错误
// 结构都带有该字段。
func providerErrorText(status string, body []byte) string {
	var payload struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	text := ""
	if json.Unmarshal(body, &payload) == nil {
		switch {
		case payload.Error.Message != "":
			text = payload.Error.Message
		case payload.Message != "":
			text = payload.Message
		}
	}
	if text == "" {
		text = string(body)
	}
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > 300 {
		text = string(runes[:300]) + "…"
	}
	if text == "" {
		return status
	}
	return status + "：" + text
}

// apiModel 是两种 API 共用的模型结构。id 和 display_name 之外的字段都是
// 可选的；提供这些字段的 OpenAI 兼容网关会填入上下文和输出大小。
type apiModel struct {
	ID               string `json:"id"`
	DisplayName      string `json:"display_name"`
	Name             string `json:"name"`
	ContextWindow    int    `json:"context_window"`
	ContextLength    int    `json:"context_length"`
	MaxContextLength int    `json:"max_context_length"`
	MaxInputTokens   int    `json:"max_input_tokens"`
	MaxOutputTokens  int    `json:"max_output_tokens"`
	MaxTokens        int    `json:"max_tokens"`
	TopProvider      struct {
		MaxCompletionTokens int `json:"max_completion_tokens"`
	} `json:"top_provider"`
}

// FetchModels 列出提供商的模型。OpenAI 及兼容服务器在 /models 列出；
// Anthropic 也在 /models，但需要版本头。
func FetchModels(p config.Provider) ([]config.Model, error) {
	url := config.ProviderBaseURL(p) + "/models"
	if p.Protocol == config.ProtocolAnthropicMessages {
		url += "?limit=1000"
	}
	logx.Noticef("provider", "list models %s (%s)", config.DisplayProviderName(p), config.ProtocolLabel(p.Protocol))
	req, err := ProviderRequest(p, http.MethodGet, url, nil)
	if err != nil {
		logx.Warnf("provider", "list models %s: %v", config.DisplayProviderName(p), logx.SafeError(err))
		return nil, err
	}
	body, err := ProviderDo(req)
	if err != nil {
		return nil, err
	}
	models, err := ParseModelList(body)
	if err != nil {
		logx.Warnf("provider", "list models %s: %v", config.DisplayProviderName(p), logx.SafeError(err))
		return nil, err
	}
	logx.Noticef("provider", "list models %s: %d models", config.DisplayProviderName(p), len(models))
	return models, nil
}

// ParseModelList 解析模型列表响应，得到设置对话框可添加的模型。
func ParseModelList(body []byte) ([]config.Model, error) {
	var payload struct {
		Data []apiModel `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("解析模型列表失败：%w", err)
	}
	var out []config.Model
	seen := make(map[string]bool, len(payload.Data))
	for _, m := range payload.Data {
		if strings.TrimSpace(m.ID) == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		out = append(out, config.Model{
			Name:    firstNonEmpty(m.DisplayName, m.Name, m.ID),
			ID:      m.ID,
			Context: firstPositive(m.MaxInputTokens, m.ContextWindow, m.ContextLength, m.MaxContextLength),
			Output:  firstPositive(m.MaxOutputTokens, m.TopProvider.MaxCompletionTokens, m.MaxTokens),
			Efforts: config.DefaultEfforts(),
		})
	}
	return out, nil
}

// firstNonEmpty 返回第一个非空值。
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// firstPositive 返回第一个大于零的值。
func firstPositive(values ...int) int {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

// TestModel 按应用实际使用的协议向模型发送一条很小的消息，并报告提供
// 商是否正常应答。
func TestModel(p config.Provider, m config.Model) error {
	id := strings.TrimSpace(m.ID)
	if id == "" {
		return fmt.Errorf("请先填写模型 ID")
	}
	logx.Noticef("provider", "test model %s/%s (%s)", config.DisplayProviderName(p), id, config.ProtocolLabel(p.Protocol))
	url := config.ProviderBaseURL(p)
	var payload any
	switch p.Protocol {
	case config.ProtocolAnthropicMessages:
		url += "/messages"
		payload = map[string]any{
			"model":      id,
			"max_tokens": 16,
			"messages": []map[string]string{
				{"role": "user", "content": "Reply with OK."},
			},
		}
	case config.ProtocolOpenAIResponses:
		url += "/responses"
		payload = map[string]any{
			"model":             id,
			"input":             "Reply with OK.",
			"max_output_tokens": 16,
		}
	default:
		url += "/chat/completions"
		payload = map[string]any{
			"model":                 id,
			"messages":              []map[string]string{{"role": "user", "content": "Reply with OK."}},
			"max_completion_tokens": 16,
			"stream":                false,
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := ProviderRequest(p, http.MethodPost, url, body)
	if err != nil {
		logx.Warnf("provider", "test model %s/%s: %v", config.DisplayProviderName(p), id, logx.SafeError(err))
		return err
	}
	if _, err := ProviderDo(req); err != nil {
		return err
	}
	logx.Noticef("provider", "test model %s/%s: ok", config.DisplayProviderName(p), id)
	return nil
}
