package app

import (
	"net/http"

	"jagent/internal/llm"
)

// 提供商 HTTP 的实现定义在 internal/llm；这里保留短名给设置页与测试。
func ProviderRequest(p ProviderConfig, method, url string, body []byte) (*http.Request, error) {
	return llm.ProviderRequest(p, method, url, body)
}

func providerDo(req *http.Request) ([]byte, error) { return llm.ProviderDo(req) }

// FetchProviderModels 拉取提供商可用的模型列表。
func FetchProviderModels(p ProviderConfig) ([]ModelConfig, error) { return llm.FetchModels(p) }

// TestProviderModel 用一次最小请求测试模型连通性。
func TestProviderModel(p ProviderConfig, m ModelConfig) error { return llm.TestModel(p, m) }

// ParseModelList 解析模型列表响应。
func ParseModelList(body []byte) ([]ModelConfig, error) { return llm.ParseModelList(body) }
