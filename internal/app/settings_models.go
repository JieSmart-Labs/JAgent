package app

import (
	"fmt"
	"strconv"
	"strings"
)

// CatalogModel 是提供商列出的一款模型，并记录它是否已在提供商的模型列表
// 中、选择器是否选中它。
type CatalogModel struct {
	Model  ModelConfig
	Added  bool
	Picked bool
}

// ProviderNote 是设置中显示的获取或测试结果。
type ProviderNote struct {
	Text string
	Bad  bool
}

// FetchKey 和 TestKey 命名提供商或模型的任务与提示。索引表示设置对话框当前
// 查看的位置，不是身份标识。
func FetchKey(pi int) string    { return fmt.Sprintf("fetch:%d", pi) }
func TestKey(pi, mi int) string { return fmt.Sprintf("test:%d:%d", pi, mi) }

// closeConfigViews 让模型分区回到提供商列表。
func (a *App) CloseConfigViews() {
	a.ConfigProvider = -1
	a.ConfigModel = -1
	a.ConfigFetched = -1
	a.ConfigCatalog = nil
	a.ConfigConfirm = false
	a.ConfigReveal = false
}

// openProvider 显示提供商的字段和模型。
func (a *App) OpenProvider(pi int) {
	if pi < 0 || pi >= len(a.Providers) {
		return
	}
	a.ConfigProvider = pi
	a.ConfigModel = -1
	a.ConfigFetched = -1
	a.ConfigCatalog = nil
	a.ConfigConfirm = false
	a.ConfigReveal = false
	a.ConfigProtocol = ProtocolLabel(a.Providers[pi].Protocol)
}

// closeProvider 返回提供商列表。
func (a *App) CloseProvider() {
	a.ConfigProvider = -1
	a.ConfigModel = -1
	a.ConfigFetched = -1
	a.ConfigCatalog = nil
	a.ConfigConfirm = false
}

// openModel 显示一个模型的字段，并用当前值填充存放用户输入的草稿。
func (a *App) OpenModel(pi, mi int) {
	if pi < 0 || pi >= len(a.Providers) || mi < 0 || mi >= len(a.Providers[pi].Models) {
		return
	}
	m := a.Providers[pi].Models[mi]
	a.ConfigProvider = pi
	a.ConfigModel = mi
	a.ConfigFetched = -1
	a.ConfigCatalog = nil
	a.ConfigConfirm = false
	a.ConfigContext = ""
	if m.Context > 0 {
		a.ConfigContext = strconv.Itoa(m.Context)
	}
	a.ConfigOutput = ""
	if m.Output > 0 {
		a.ConfigOutput = strconv.Itoa(m.Output)
	}
	a.ConfigEfforts = strings.Join(m.Efforts, ", ")
}

// closeModel 返回提供商的模型列表。
func (a *App) CloseModel() {
	a.ConfigModel = -1
	a.ConfigConfirm = false
}

// addProvider 追加一个空白提供商并打开它以便填写。
func (a *App) AddProvider() {
	a.Providers = append(a.Providers, ProviderConfig{Protocol: ProtocolOpenAIChat})
	a.SaveConfig()
	a.OpenProvider(len(a.Providers) - 1)
}

// addModel 为提供商追加一个模型并打开它。
func (a *App) AddModel(pi int) {
	if pi < 0 || pi >= len(a.Providers) {
		return
	}
	a.Providers[pi].Models = append(a.Providers[pi].Models, ModelConfig{Efforts: DefaultEfforts()})
	a.SaveConfig()
	a.OpenModel(pi, len(a.Providers[pi].Models)-1)
}

// removeProvider 删除索引 pi 的提供商及其相关的提示。
func (a *App) RemoveProvider(pi int) {
	if pi < 0 || pi >= len(a.Providers) {
		return
	}
	a.Providers = append(a.Providers[:pi], a.Providers[pi+1:]...)
	a.ConfigNotes = map[string]ProviderNote{}
	a.clampSelectedModel()
	a.SaveConfig()
	a.CloseProvider()
}

// removeModel 从索引 pi 的提供商中删除一个模型。
func (a *App) RemoveModel(pi, mi int) {
	if pi < 0 || pi >= len(a.Providers) || mi < 0 || mi >= len(a.Providers[pi].Models) {
		return
	}
	models := a.Providers[pi].Models
	a.Providers[pi].Models = append(models[:mi], models[mi+1:]...)
	delete(a.ConfigNotes, TestKey(pi, mi))
	a.clampSelectedModel()
	a.SaveConfig()
	a.CloseModel()
}

// openCatalog 显示提供商刚列出的模型。
func (a *App) OpenCatalog(pi int, fetched []ModelConfig) {
	if pi < 0 || pi >= len(a.Providers) {
		return
	}
	existing := make(map[string]bool, len(a.Providers[pi].Models))
	for _, m := range a.Providers[pi].Models {
		if m.ID != "" {
			existing[m.ID] = true
		}
	}
	catalog := make([]CatalogModel, len(fetched))
	for i, m := range fetched {
		catalog[i] = CatalogModel{Model: m, Added: existing[m.ID]}
	}
	a.ConfigProvider = pi
	a.ConfigModel = -1
	a.ConfigFetched = pi
	a.ConfigCatalog = catalog
}

// closeCatalog 从获取的模型列表返回提供商。
func (a *App) CloseCatalog() {
	a.ConfigFetched = -1
	a.ConfigCatalog = nil
}

// addPickedModels 把选择器中选中的模型加入提供商。
func (a *App) AddPickedModels(pi int) {
	if a.ConfigNotes == nil {
		a.ConfigNotes = map[string]ProviderNote{}
	}
	var picked []ModelConfig
	for _, entry := range a.ConfigCatalog {
		if entry.Picked && !entry.Added {
			picked = append(picked, entry.Model)
		}
	}
	added := a.MergeModels(pi, picked)
	a.SaveConfig()
	a.CloseCatalog()
	if added == 0 {
		a.ConfigNotes[FetchKey(pi)] = ProviderNote{Text: "没有选择要添加的模型", Bad: true}
		return
	}
	a.ConfigNotes[FetchKey(pi)] = ProviderNote{Text: fmt.Sprintf("已添加 %d 个模型", added)}
}

// fetchModels 向提供商请求模型列表，并用返回结果打开选择器。
func (a *App) FetchModels(pi int) {
	if pi < 0 || pi >= len(a.Providers) {
		return
	}
	p := a.Providers[pi]
	a.ProviderTask(FetchKey(pi), "获取中…", func() (func() string, error) {
		models, err := FetchProviderModels(p)
		if err != nil {
			return nil, err
		}
		return func() string {
			if pi >= len(a.Providers) || a.Providers[pi].ID != p.ID {
				return ""
			}
			if len(models) == 0 {
				return "提供商没有返回模型"
			}
			a.OpenCatalog(pi, models)
			return ""
		}, nil
	})
}

// testModel 向一个模型发送一次请求，并报告它是否应答。
func (a *App) TestModel(pi, mi int) {
	if pi < 0 || pi >= len(a.Providers) || mi < 0 || mi >= len(a.Providers[pi].Models) {
		return
	}
	p := a.Providers[pi]
	m := p.Models[mi]
	a.ProviderTask(TestKey(pi, mi), "测试中…", func() (func() string, error) {
		if err := TestProviderModel(p, m); err != nil {
			return nil, err
		}
		return func() string { return "连接成功" }, nil
	})
}

// providerTask 在 UI 线程之外执行工作，回到 UI 线程应用结果，并把结果写
// 到 key 下。同一 key 已有任务运行时，再次启动会被忽略。
func (a *App) ProviderTask(key, running string, work func() (func() string, error)) {
	if a.ConfigRunning == nil {
		a.ConfigRunning = map[string]bool{}
	}
	if a.ConfigNotes == nil {
		a.ConfigNotes = map[string]ProviderNote{}
	}
	if a.ConfigRunning[key] {
		return
	}
	a.ConfigRunning[key] = true
	a.ConfigNotes[key] = ProviderNote{Text: running}
	go func() {
		// panic 也要把 running 标记清掉，否则同一任务永远无法重试。
		defer func() {
			if r := recover(); r != nil {
				a.reportFault("settings", "提供商任务", r)
				if a.Win != nil {
					a.Win.Update(func() {
						delete(a.ConfigRunning, key)
						a.ConfigNotes[key] = ProviderNote{Text: "内部错误，任务已中止", Bad: true}
					})
					return
				}
				delete(a.ConfigRunning, key)
				a.ConfigNotes[key] = ProviderNote{Text: "内部错误，任务已中止", Bad: true}
			}
		}()
		apply, err := work()
		finish := func() {
			delete(a.ConfigRunning, key)
			if err != nil {
				a.ConfigNotes[key] = ProviderNote{Text: err.Error(), Bad: true}
				return
			}
			text := ""
			if apply != nil {
				text = apply()
			}
			if text == "" {
				delete(a.ConfigNotes, key)
				return
			}
			a.ConfigNotes[key] = ProviderNote{Text: text}
		}
		if a.Win != nil {
			a.Win.Update(finish)
			return
		}
		finish()
	}()
}
