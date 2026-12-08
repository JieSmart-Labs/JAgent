package main

import (
	"net/http"

	"jagent/internal/llm"
)

// 提供商 HTTP 的实现定义在 internal/llm；这里保留短名给设置页与测试。
func providerRequest(p providerConfig, method, url string, body []byte) (*http.Request, error) {
	return llm.ProviderRequest(p, method, url, body)
}

func providerDo(req *http.Request) ([]byte, error) { return llm.ProviderDo(req) }

func fetchProviderModels(p providerConfig) ([]modelConfig, error) { return llm.FetchModels(p) }

func testProviderModel(p providerConfig, m modelConfig) error { return llm.TestModel(p, m) }

func parseModelList(body []byte) ([]modelConfig, error) { return llm.ParseModelList(body) }
