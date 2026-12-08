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

func FetchProviderModels(p ProviderConfig) ([]ModelConfig, error) { return llm.FetchModels(p) }

func TestProviderModel(p ProviderConfig, m ModelConfig) error { return llm.TestModel(p, m) }

func ParseModelList(body []byte) ([]ModelConfig, error) { return llm.ParseModelList(body) }
