package app

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"jagent/internal/logx"
)

// 模型设置分区的页：提供商列表、提供商编辑器、模型编辑器与拉取到的模型
// 清单。页面状态存在 App 上，视图每帧只读它决定画哪一页。
const (
	ConfigPageList = iota
	ConfigPageProvider
	ConfigPageModel
	ConfigPageCatalog
)

// 未保存修改的答复：先取消，再放弃，最后保存。
const (
	ConfigPromptCancel = iota
	ConfigPromptDiscard
	ConfigPromptSave
)

// ConfigPromptPending 是答复保存询问之后要去的页面。
const (
	ConfigPendingNone = iota
	ConfigPendingList
	ConfigPendingProvider
	ConfigPendingClose
	ConfigPendingSwitch
	ConfigPendingNew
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
func FetchKey(pi int) string { return fmt.Sprintf("fetch:%d", pi) }

// TestKey 返回模型测试状态的稳定 key。
func TestKey(pi, mi int) string { return fmt.Sprintf("test:%d:%d", pi, mi) }

// cloneModel 复制一个模型，连同它的思考强度切片。
func cloneModel(m ModelConfig) ModelConfig {
	m.Efforts = append([]string(nil), m.Efforts...)
	return m
}

// cloneProvider 复制一个提供商，连同它的模型列表，使草稿不与配置共享底层
// 数组。
func cloneProvider(p ProviderConfig) ProviderConfig {
	p.Models = append([]ModelConfig(nil), p.Models...)
	for i := range p.Models {
		p.Models[i] = cloneModel(p.Models[i])
	}
	return p
}

// ConfigEditing 报告设置是否停留在模型编辑页（提供商、模型或拉取清单）。
func (a *App) ConfigEditing() bool { return a.ConfigPage != ConfigPageList }

// ConfigIsDirty 报告当前编辑页或它的提供商是否有未保存的输入；关闭设置或
// 切换提供商时用它判断是否需要询问保存。
func (a *App) ConfigIsDirty() bool {
	return a.ConfigProviderDirty() || a.configModelDirty() || a.configCatalogDirty()
}

// ConfigPageDirty 报告离开当前编辑页是否会丢失输入。从模型页返回提供商页
// 只比较模型字段；从拉取清单返回只比较选择；提供商页比较整份草稿。
func (a *App) ConfigPageDirty() bool {
	switch a.ConfigPage {
	case ConfigPageModel:
		return a.configModelDirty()
	case ConfigPageCatalog:
		return a.configCatalogDirty()
	case ConfigPageProvider:
		return a.ConfigProviderDirty()
	}
	return false
}

// ConfigProviderDirty 报告提供商草稿与已保存配置是否不同。新提供商以
// 加了默认协议的空白草稿为基准，打开后没有输入就不算修改；模型页里刚
// 加、还没填内容的空白模型也不把提供商算脏。
func (a *App) ConfigProviderDirty() bool {
	if !a.ConfigEditing() {
		return false
	}
	draft := a.ConfigDraft
	if a.ConfigModelNew && a.ConfigPage == ConfigPageModel &&
		a.ConfigModel == len(draft.Models)-1 {
		draft.Models = draft.Models[:a.ConfigModel]
	}
	return !reflect.DeepEqual(draft, a.configProviderBaseline())
}

// ConfigModelDirty 报告模型草稿相对提供商草稿里的同一模型是否有修改。
func (a *App) ConfigModelDirty() bool { return a.configModelDirty() }

func (a *App) configModelDirty() bool {
	if a.ConfigPage != ConfigPageModel || a.ConfigModel < 0 || a.ConfigModel >= len(a.ConfigDraft.Models) {
		return false
	}
	return !reflect.DeepEqual(a.ConfigDraftModel, a.ConfigDraft.Models[a.ConfigModel])
}

func (a *App) configCatalogDirty() bool {
	if a.ConfigPage != ConfigPageCatalog {
		return false
	}
	return !reflect.DeepEqual(a.ConfigDraft.Models, a.ConfigCatalogBase)
}

// configProviderBaseline 是提供商草稿应当对齐的已保存值；新提供商对齐
// 空白模板，使「打开但没输入」保持干净。
func (a *App) configProviderBaseline() ProviderConfig {
	if a.ConfigNewProvider {
		return ProviderConfig{Protocol: ProtocolOpenAIChat}
	}
	if a.ConfigProvider < 0 || a.ConfigProvider >= len(a.Providers) {
		return ProviderConfig{}
	}
	return a.Providers[a.ConfigProvider]
}

// closeConfigViews 让模型分区回到提供商列表，并清掉草稿与询问。
func (a *App) CloseConfigViews() {
	a.closeProviderNow()
}

// closeProviderNow 回到列表页并释放草稿。
func (a *App) closeProviderNow() {
	a.ConfigPage = ConfigPageList
	a.ConfigProvider = -1
	a.ConfigModel = -1
	a.ConfigCatalog = nil
	a.ConfigCatalogBase = nil
	a.ConfigDraft = ProviderConfig{}
	a.ConfigDraftModel = ModelConfig{}
	a.ConfigNewProvider = false
	a.ConfigModelNew = false
	a.ConfigProtocol = ""
	a.ConfigReveal = false
	a.ConfigPromptOpen = false
	a.ConfigPromptPending = ConfigPendingNone
	a.ConfigPromptTarget = -1
}

// OpenProvider 打开一个已保存提供商，并把它的副本放进草稿；之后的所有输入
// 都只改草稿，直到保存。
func (a *App) OpenProvider(pi int) {
	if pi < 0 || pi >= len(a.Providers) {
		return
	}
	a.ConfigPage = ConfigPageProvider
	a.ConfigProvider = pi
	a.ConfigModel = -1
	a.ConfigNewProvider = false
	a.ConfigModelNew = false
	a.ConfigCatalog = nil
	a.ConfigCatalogBase = nil
	a.ConfigDraft = cloneProvider(a.Providers[pi])
	a.ConfigProtocol = ProtocolLabel(a.Providers[pi].Protocol)
	a.ConfigReveal = false
	a.ConfigPromptOpen = false
}

// RequestNewProvider 打开新的提供商草稿；当前草稿有未保存输入时先询问，
// 避免点加号丢掉正在编辑的内容。
func (a *App) RequestNewProvider() {
	if a.ConfigIsDirty() {
		a.ConfigPromptPending = ConfigPendingNew
		a.ConfigPromptOpen = true
		return
	}
	a.AddProvider()
}

// AddProvider 打开一个空白提供商草稿；点保存才写进配置。列表为空时它在
// 保存后出现，避免把没填完的条目落盘。
func (a *App) AddProvider() {
	a.ConfigPage = ConfigPageProvider
	a.ConfigProvider = -1
	a.ConfigModel = -1
	a.ConfigNewProvider = true
	a.ConfigModelNew = false
	a.ConfigCatalog = nil
	a.ConfigCatalogBase = nil
	a.ConfigDraft = ProviderConfig{Protocol: ProtocolOpenAIChat}
	a.ConfigProtocol = ProtocolLabel(ProtocolOpenAIChat)
	a.ConfigReveal = false
	a.ConfigPromptOpen = false
}

// CloseProvider 返回提供商列表并丢弃草稿；调用前应已处理未保存询问。
func (a *App) CloseProvider() {
	a.closeProviderNow()
}

// OpenModel 打开提供商草稿中的一个模型，并用当前值填充编辑器草稿。
func (a *App) OpenModel(mi int) {
	if mi < 0 || mi >= len(a.ConfigDraft.Models) {
		return
	}
	a.ConfigPage = ConfigPageModel
	a.ConfigModel = mi
	a.ConfigModelNew = false
	a.ConfigDraftModel = cloneModel(a.ConfigDraft.Models[mi])
	a.syncModelDrafts()
	a.ConfigPromptOpen = false
}

// AddModel 在提供商草稿末尾追加一个空白模型并打开它；保存后才会出现在
// 配置里。返回时未填任何内容的空白模型会被收回。
func (a *App) AddModel() {
	if !a.ConfigEditing() {
		return
	}
	a.ConfigDraft.Models = append(a.ConfigDraft.Models, ModelConfig{Efforts: DefaultEfforts()})
	a.ConfigModel = len(a.ConfigDraft.Models) - 1
	a.ConfigModelNew = true
	a.ConfigPage = ConfigPageModel
	a.ConfigDraftModel = cloneModel(a.ConfigDraft.Models[a.ConfigModel])
	a.syncModelDrafts()
	a.ConfigPromptOpen = false
}

// syncModelDrafts 把模型草稿的数值字段转换成编辑器里的文本草稿。
func (a *App) syncModelDrafts() {
	a.ConfigContext = ""
	if a.ConfigDraftModel.Context > 0 {
		a.ConfigContext = strconv.Itoa(a.ConfigDraftModel.Context)
	}
	a.ConfigOutput = ""
	if a.ConfigDraftModel.Output > 0 {
		a.ConfigOutput = strconv.Itoa(a.ConfigDraftModel.Output)
	}
	a.ConfigEfforts = strings.Join(a.ConfigDraftModel.Efforts, ", ")
}

// CloseModel 返回提供商页；模型草稿里的修改如果没有保存就会被丢掉，新加的
// 空白模型同时从草稿里收回。
func (a *App) CloseModel() {
	if a.ConfigPage != ConfigPageModel {
		return
	}
	a.leaveModel()
	a.ConfigPromptOpen = false
}

func (a *App) leaveModel() {
	if a.ConfigModelNew && a.ConfigModel >= 0 && a.ConfigModel < len(a.ConfigDraft.Models) {
		a.ConfigDraft.Models = append(a.ConfigDraft.Models[:a.ConfigModel], a.ConfigDraft.Models[a.ConfigModel+1:]...)
	}
	a.ConfigModelNew = false
	a.ConfigModel = -1
	a.ConfigDraftModel = ModelConfig{}
	a.ConfigPage = ConfigPageProvider
}

// OpenCatalog 用提供商刚列出的模型打开选择清单，并记下打开时的模型快照，
// 放弃选择时按它恢复。added 标记按提供商草稿里的模型 ID 计算。
func (a *App) OpenCatalog(fetched []ModelConfig) {
	if !a.ConfigEditing() {
		return
	}
	existing := make(map[string]bool, len(a.ConfigDraft.Models))
	for _, m := range a.ConfigDraft.Models {
		if m.ID != "" {
			existing[m.ID] = true
		}
	}
	catalog := make([]CatalogModel, len(fetched))
	for i, m := range fetched {
		catalog[i] = CatalogModel{Model: m, Added: existing[m.ID]}
	}
	a.ConfigPage = ConfigPageCatalog
	a.ConfigCatalog = catalog
	a.ConfigCatalogBase = append([]ModelConfig(nil), a.ConfigDraft.Models...)
	for i := range a.ConfigCatalogBase {
		a.ConfigCatalogBase[i] = cloneModel(a.ConfigCatalogBase[i])
	}
	a.ConfigCatalogQuery = ""
	a.ConfigPromptOpen = false
}

// CloseCatalog 从拉取清单返回提供商，不改变草稿里的模型列表。
func (a *App) CloseCatalog() {
	if a.ConfigPage != ConfigPageCatalog {
		return
	}
	a.leaveCatalog()
	a.ConfigPromptOpen = false
}

func (a *App) leaveCatalog() {
	a.ConfigPage = ConfigPageProvider
	a.ConfigCatalog = nil
	a.ConfigCatalogBase = nil
}

// AddPickedModels 把选择器里勾选的模型并进提供商草稿，回到提供商页；保存
// 后模型才写进配置。
func (a *App) AddPickedModels() {
	if a.ConfigPage != ConfigPageCatalog {
		return
	}
	if a.ConfigNotes == nil {
		a.ConfigNotes = map[string]ProviderNote{}
	}
	var picked []ModelConfig
	for _, entry := range a.ConfigCatalog {
		if entry.Picked && !entry.Added {
			picked = append(picked, entry.Model)
		}
	}
	added := a.mergeDraftModels(picked)
	a.leaveCatalog()
	if added == 0 {
		a.ConfigNotes[FetchKey(a.ConfigProvider)] = ProviderNote{Text: "没有选择要添加的模型", Bad: true}
		return
	}
	a.ConfigNotes[FetchKey(a.ConfigProvider)] = ProviderNote{Text: fmt.Sprintf("已添加 %d 个模型", added)}
}

// mergeDraftModels 把拉取的模型并进提供商草稿：已有模型保留用户设置的
// 字段，只补空缺；新模型追加。返回新增数量。
func (a *App) mergeDraftModels(fetched []ModelConfig) int {
	p := &a.ConfigDraft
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
		p.Models = append(p.Models, cloneModel(m))
		seen[m.ID] = len(p.Models) - 1
		added++
	}
	return added
}

// SaveConfigPage 保存当前编辑页：模型页先把模型草稿并回提供商草稿，然后把
// 整份提供商草稿写回配置并落盘。
func (a *App) SaveConfigPage() {
	if !a.ConfigEditing() {
		return
	}
	if a.ConfigPage == ConfigPageModel && a.ConfigModel >= 0 && a.ConfigModel < len(a.ConfigDraft.Models) {
		a.ConfigDraft.Models[a.ConfigModel] = cloneModel(a.ConfigDraftModel)
		a.ConfigModelNew = false
	}
	a.commitConfigDraft()
	a.ConfigPromptPending = ConfigPendingNone
	a.ConfigPromptTarget = -1
}

// commitConfigDraft 把提供商草稿写回 Providers 与 config.json；新提供商
// 在这里获得稳定下标。保存不会改变当前页。
func (a *App) commitConfigDraft() {
	if a.ConfigNewProvider {
		a.Providers = append(a.Providers, cloneProvider(a.ConfigDraft))
		a.ConfigProvider = len(a.Providers) - 1
		a.ConfigNewProvider = false
	} else if a.ConfigProvider >= 0 && a.ConfigProvider < len(a.Providers) {
		a.Providers[a.ConfigProvider] = cloneProvider(a.ConfigDraft)
	} else {
		return
	}
	a.clampSelectedModel()
	a.SaveConfig()
	logx.Infof("config", "provider saved name=%q models=%d", DisplayProviderName(a.ConfigDraft), len(a.ConfigDraft.Models))
}

// BackConfigPage 处理模型分区的返回：当前页有未保存输入时先询问是否保存，
// 否则直接上一级。
func (a *App) BackConfigPage() {
	if !a.ConfigEditing() {
		return
	}
	if a.ConfigPageDirty() {
		a.ConfigPromptPending = a.configBackPending()
		a.ConfigPromptOpen = true
		return
	}
	a.leavePage()
}

// configBackPending 返回当前页上一级的目标：模型页与拉取清单回提供商页，
// 提供商页回列表。
func (a *App) configBackPending() int {
	if a.ConfigPage == ConfigPageProvider {
		return ConfigPendingList
	}
	return ConfigPendingProvider
}

// leavePage 按当前页退回上一级，不询问。
func (a *App) leavePage() {
	switch a.ConfigPage {
	case ConfigPageModel:
		a.leaveModel()
	case ConfigPageCatalog:
		a.leaveCatalog()
	default:
		a.closeProviderNow()
	}
}

// RequestCloseSettings 关闭设置；模型分区的草稿有未保存输入时先询问，
// 即使用户已经切到别的分区，也避免点叉或按 Escape 丢掉修改。
func (a *App) RequestCloseSettings() {
	if a.ConfigIsDirty() {
		a.ConfigPromptPending = ConfigPendingClose
		a.ConfigPromptOpen = true
		return
	}
	a.SettingsOpen = false
	a.closeProviderNow()
}

// RequestSwitchProvider 在双栏布局里切换提供商；当前草稿有未保存输入时
// 先询问。点已选中的提供商等于回到提供商页。
func (a *App) RequestSwitchProvider(pi int) {
	if pi < 0 || pi >= len(a.Providers) {
		return
	}
	if pi == a.ConfigProvider && !a.ConfigNewProvider {
		if a.ConfigPage != ConfigPageProvider {
			a.BackConfigPage()
		}
		return
	}
	if a.ConfigIsDirty() {
		a.ConfigPromptPending = ConfigPendingSwitch
		a.ConfigPromptTarget = pi
		a.ConfigPromptOpen = true
		return
	}
	a.OpenProvider(pi)
}

// ResolveConfigPrompt 处理保存询问的答复：取消留在原处；放弃丢掉本页修改；
// 保存先写回再继续。所有分支都停在询问关闭之后。
func (a *App) ResolveConfigPrompt(choice int) {
	pending := a.ConfigPromptPending
	target := a.ConfigPromptTarget
	a.ConfigPromptOpen = false
	a.ConfigPromptPending = ConfigPendingNone
	a.ConfigPromptTarget = -1
	switch choice {
	case ConfigPromptCancel:
		return
	case ConfigPromptSave:
		a.SaveConfigPage()
	case ConfigPromptDiscard:
		a.discardConfigChanges(pending)
	}
	switch pending {
	case ConfigPendingClose:
		a.SettingsOpen = false
		a.closeProviderNow()
	case ConfigPendingList:
		a.closeProviderNow()
	case ConfigPendingProvider:
		if a.ConfigPage == ConfigPageCatalog {
			a.leaveCatalog()
		}
		if a.ConfigPage == ConfigPageModel {
			a.leaveModel()
		}
	case ConfigPendingSwitch:
		a.OpenProvider(target)
	case ConfigPendingNew:
		a.AddProvider()
	}
}

// discardConfigChanges 丢掉当前页尚未保存的修改。提供商页与关闭设置由后续
// 跳转整体清空草稿；模型页只收回新模型，拉取清单只恢复打开时的模型列表。
func (a *App) discardConfigChanges(pending int) {
	if pending != ConfigPendingProvider {
		return
	}
	switch a.ConfigPage {
	case ConfigPageModel:
		if a.ConfigModelNew && a.ConfigModel >= 0 && a.ConfigModel < len(a.ConfigDraft.Models) {
			a.ConfigDraft.Models = append(a.ConfigDraft.Models[:a.ConfigModel], a.ConfigDraft.Models[a.ConfigModel+1:]...)
		}
		a.ConfigDraftModel = ModelConfig{}
	case ConfigPageCatalog:
		a.ConfigDraft.Models = append([]ModelConfig(nil), a.ConfigCatalogBase...)
		for i := range a.ConfigDraft.Models {
			a.ConfigDraft.Models[i] = cloneModel(a.ConfigDraft.Models[i])
		}
	}
}

// RemoveProvider 删除当前草稿对应的提供商；尚未保存的新提供商只需要丢弃。
// 删除会立即落盘，但草稿里其他未保存的字段保持未保存。
func (a *App) RemoveProvider() {
	if a.ConfigNewProvider {
		a.closeProviderNow()
		return
	}
	pi := a.ConfigProvider
	if pi < 0 || pi >= len(a.Providers) {
		return
	}
	a.Providers = append(a.Providers[:pi], a.Providers[pi+1:]...)
	a.ConfigNotes = map[string]ProviderNote{}
	a.clampSelectedModel()
	a.SaveConfig()
	logx.Noticef("config", "provider removed name=%q", a.ConfirmName)
	a.closeProviderNow()
}

// RemoveModel 删除当前模型页对应的模型：已保存的模型同时从 Providers 与
// 配置文件里删掉，草稿里的新模型只从草稿收回；其他未保存字段不落盘。
func (a *App) RemoveModel() {
	if a.ConfigPage != ConfigPageModel {
		return
	}
	mi := a.ConfigModel
	if mi < 0 || mi >= len(a.ConfigDraft.Models) {
		return
	}
	wasNew := a.ConfigModelNew
	a.ConfigDraft.Models = append(a.ConfigDraft.Models[:mi], a.ConfigDraft.Models[mi+1:]...)
	a.ConfigModelNew = false
	a.ConfigModel = -1
	a.ConfigDraftModel = ModelConfig{}
	a.ConfigPage = ConfigPageProvider
	delete(a.ConfigNotes, TestKey(a.ConfigProvider, mi))
	logx.Noticef("config", "model removed name=%q", a.ConfirmName)
	if wasNew {
		return
	}
	if a.ConfigProvider >= 0 && a.ConfigProvider < len(a.Providers) && mi < len(a.Providers[a.ConfigProvider].Models) {
		models := a.Providers[a.ConfigProvider].Models
		a.Providers[a.ConfigProvider].Models = append(models[:mi], models[mi+1:]...)
		a.clampSelectedModel()
		a.SaveConfig()
	}
}

// FetchModels 向提供商草稿请求模型列表，并用返回结果打开选择清单；编辑器
// 已经离开提供商页时忽略结果。
func (a *App) FetchModels() {
	if !a.ConfigEditing() {
		return
	}
	pi := a.ConfigProvider
	p := cloneProvider(a.ConfigDraft)
	a.ProviderTask(FetchKey(pi), "获取中…", func() (func() string, error) {
		models, err := FetchProviderModels(p)
		if err != nil {
			return nil, err
		}
		return func() string {
			if a.ConfigPage != ConfigPageProvider {
				return ""
			}
			if pi >= 0 && a.ConfigProvider != pi {
				return ""
			}
			if pi < 0 && !a.ConfigNewProvider {
				return ""
			}
			if len(models) == 0 {
				return "提供商没有返回模型"
			}
			a.OpenCatalog(models)
			return ""
		}, nil
	})
}

// TestModel 向模型草稿发送一次请求，并报告它是否应答；用户还没保存的
// 地址与密钥也按草稿里的值测试。
func (a *App) TestModel(mi int) {
	if mi < 0 || mi >= len(a.ConfigDraft.Models) {
		return
	}
	pi := a.ConfigProvider
	p := cloneProvider(a.ConfigDraft)
	m := cloneModel(a.ConfigDraft.Models[mi])
	a.ProviderTask(TestKey(pi, mi), "测试中…", func() (func() string, error) {
		if err := TestProviderModel(p, m); err != nil {
			return nil, err
		}
		return func() string { return "连接成功" }, nil
	})
}

// ProviderTask 在 UI 线程之外执行工作，回到 UI 线程应用结果，并把结果写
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
