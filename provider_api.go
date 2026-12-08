package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// providerHTTPClient is the client every provider request uses. A model
// test waits for one short reply, so a generous but finite timeout.
var providerHTTPClient = &http.Client{Timeout: 30 * time.Second}

// providerRequest builds an authenticated request for a provider. The key
// sits in a header, never in a URL.
func providerRequest(p providerConfig, method, url string, body []byte) (*http.Request, error) {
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
		return nil, fmt.Errorf("请先填写「%s」的 API Key", displayProviderName(p))
	}
	if p.Protocol == protocolAnthropicMessages {
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
	} else {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return req, nil
}

// providerDo sends a request and returns the body, turning a non-2xx
// response into the provider's own error message.
func providerDo(req *http.Request) ([]byte, error) {
	start := time.Now()
	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		log.Printf("provider: %s %s failed: %v", req.Method, req.URL, err)
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		log.Printf("provider: %s %s read: %v", req.Method, req.URL, err)
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text := providerErrorText(resp.Status, body)
		log.Printf("provider: %s %s -> %s: %s", req.Method, req.URL, resp.Status, text)
		return nil, fmt.Errorf("%s", text)
	}
	log.Printf("provider: %s %s -> %s in %v", req.Method, req.URL, resp.Status, time.Since(start))
	return body, nil
}

// providerErrorText reads the message out of an error response, as the
// OpenAI and Anthropic error envelopes both carry one.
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

// apiModel is the model shape both APIs return. The fields beyond id and
// display_name are optional; the OpenAI-compatible gateways that offer
// them fill in the context and output sizes.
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

// fetchProviderModels lists the models a provider offers. OpenAI and the
// compatible servers list them at /models; Anthropic at /models too, with
// its version header.
func fetchProviderModels(p providerConfig) ([]modelConfig, error) {
	url := providerBaseURL(p) + "/models"
	if p.Protocol == protocolAnthropicMessages {
		url += "?limit=1000"
	}
	log.Printf("provider: list models %s (%s)", displayProviderName(p), protocolLabel(p.Protocol))
	req, err := providerRequest(p, http.MethodGet, url, nil)
	if err != nil {
		log.Printf("provider: list models %s: %v", displayProviderName(p), err)
		return nil, err
	}
	body, err := providerDo(req)
	if err != nil {
		return nil, err
	}
	models, err := parseModelList(body)
	if err != nil {
		log.Printf("provider: list models %s: %v", displayProviderName(p), err)
		return nil, err
	}
	log.Printf("provider: list models %s: %d models", displayProviderName(p), len(models))
	return models, nil
}

// parseModelList reads the model list response into the models the
// settings dialog can add.
func parseModelList(body []byte) ([]modelConfig, error) {
	var payload struct {
		Data []apiModel `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("解析模型列表失败：%w", err)
	}
	var out []modelConfig
	seen := make(map[string]bool, len(payload.Data))
	for _, m := range payload.Data {
		if strings.TrimSpace(m.ID) == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		out = append(out, modelConfig{
			Name:    firstNonEmpty(m.DisplayName, m.Name, m.ID),
			ID:      m.ID,
			Context: firstPositive(m.MaxInputTokens, m.ContextWindow, m.ContextLength, m.MaxContextLength),
			Output:  firstPositive(m.MaxOutputTokens, m.TopProvider.MaxCompletionTokens, m.MaxTokens),
			Efforts: defaultEfforts(),
		})
	}
	return out, nil
}

// firstNonEmpty returns the first value with text in it.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// firstPositive returns the first value above zero.
func firstPositive(values ...int) int {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

// testProviderModel sends one tiny message to a model the way the app
// would speak to it, and reports whether the provider answered.
func testProviderModel(p providerConfig, m modelConfig) error {
	id := strings.TrimSpace(m.ID)
	if id == "" {
		return fmt.Errorf("请先填写模型 ID")
	}
	log.Printf("provider: test model %s/%s (%s)", displayProviderName(p), id, protocolLabel(p.Protocol))
	url := providerBaseURL(p)
	var payload any
	switch p.Protocol {
	case protocolAnthropicMessages:
		url += "/messages"
		payload = map[string]any{
			"model":      id,
			"max_tokens": 16,
			"messages": []map[string]string{
				{"role": "user", "content": "Reply with OK."},
			},
		}
	case protocolOpenAIResponses:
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
	req, err := providerRequest(p, http.MethodPost, url, body)
	if err != nil {
		log.Printf("provider: test model %s/%s: %v", displayProviderName(p), id, err)
		return err
	}
	if _, err := providerDo(req); err != nil {
		return err
	}
	log.Printf("provider: test model %s/%s: ok", displayProviderName(p), id)
	return nil
}
