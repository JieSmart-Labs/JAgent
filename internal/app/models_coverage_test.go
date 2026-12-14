package app_test

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"jagent/internal/app"
)

// zzWaitFor 轮询等待后台任务写回状态；任务在无窗口时直接在后台协程收尾，
// 没有可供同步的句柄，因此按结果轮询并设上限。
func zzWaitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待超时：%s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// zzDraftApp 在临时 HOME 下构建草稿应用，避免 NewApp 读到真实 ~/.jagent。
func zzDraftApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	return draftApp(t)
}

// zzProviderApp 准备一个指向本地测试服务器的提供商，并打开它的草稿。
func zzProviderApp(t *testing.T, baseURL string) *App {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := NewApp()
	a.SuggestNext = false
	a.HomeDir = home
	a.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	a.Providers = []ProviderConfig{{
		Name: "Fake", ID: "fake", Protocol: protocolOpenAIChat,
		BaseURL: baseURL, APIKey: "sk-test",
		Models: []ModelConfig{{Name: "M1", ID: "m1", Efforts: defaultEfforts()}},
	}}
	a.OpenProvider(0)
	return a
}

// TestConfigDirtyPages 检查各编辑页的未保存判断：打开即干净，改动对应
// 页面后只有该页报告脏。
func TestConfigDirtyPages(t *testing.T) {
	a := zzDraftApp(t)
	if a.ConfigEditing() {
		t.Fatal("列表页不应处于编辑状态")
	}
	a.OpenProvider(0)
	if !a.ConfigEditing() || a.ConfigIsDirty() || a.ConfigPageDirty() {
		t.Fatalf("刚打开就脏：editing=%v dirty=%v page=%v", a.ConfigEditing(), a.ConfigIsDirty(), a.ConfigPageDirty())
	}
	a.ConfigDraft.Name = "改名"
	if !a.ConfigProviderDirty() || !a.ConfigPageDirty() || !a.ConfigIsDirty() {
		t.Fatal("提供商草稿改动没有被算脏")
	}
	a.ConfigDraft.Name = "OpenAI"

	a.OpenModel(0)
	if a.ConfigPageDirty() || a.ConfigModelDirty() {
		t.Fatal("刚打开的模型页不应脏")
	}
	if a.ConfigContext != "400000" || a.ConfigOutput != "128000" {
		t.Fatalf("模型文本草稿 context=%q output=%q", a.ConfigContext, a.ConfigOutput)
	}
	if a.ConfigEfforts != "低, 中, 高" {
		t.Fatalf("思考强度草稿 %q", a.ConfigEfforts)
	}
	a.ConfigDraftModel.Context = 1
	if !a.ConfigModelDirty() || !a.ConfigPageDirty() || !a.ConfigIsDirty() {
		t.Fatal("模型草稿改动没有被算脏")
	}
	a.CloseModel()

	a.OpenProvider(0)
	a.OpenCatalog([]ModelConfig{{ID: "zz"}})
	if a.ConfigPageDirty() || a.ConfigIsDirty() {
		t.Fatal("刚打开的拉取清单不应脏")
	}
	a.ConfigDraft.Models = append(a.ConfigDraft.Models, ModelConfig{ID: "zz"})
	if !a.ConfigPageDirty() || !a.ConfigIsDirty() {
		t.Fatal("拉取清单里的模型改动没有被算脏")
	}

	a.CloseConfigViews()
	if a.ConfigPage != ConfigPageList || a.ConfigIsDirty() || a.ConfigPageDirty() {
		t.Fatalf("close 之后 page=%d dirty=%v pageDirty=%v", a.ConfigPage, a.ConfigIsDirty(), a.ConfigPageDirty())
	}
}

// TestConfigBaselineFallback 检查没有对应已保存提供商时草稿对齐空基线，
// 新提供商对齐只有默认协议的空白模板。
func TestConfigBaselineFallback(t *testing.T) {
	a := zzDraftApp(t)

	a.ConfigPage = ConfigPageProvider
	a.ConfigProvider = 7
	a.ConfigNewProvider = false
	if a.ConfigProviderDirty() {
		t.Fatal("空草稿不应相对空基线算脏")
	}
	a.ConfigDraft.Name = "x"
	if !a.ConfigProviderDirty() {
		t.Fatal("空基线之外的输入没有被算脏")
	}

	a.ConfigNewProvider = true
	a.ConfigDraft = ProviderConfig{Protocol: protocolOpenAIChat}
	if a.ConfigProviderDirty() {
		t.Fatal("空白新提供商不应算脏")
	}
	a.ConfigDraft.BaseURL = "https://example.test/v1"
	if !a.ConfigProviderDirty() {
		t.Fatal("新提供商的输入没有被算脏")
	}
}

// TestConfigOpenAndClosePages 检查越界的打开请求被忽略，以及三个编辑页
// 的关闭路径都退回上一级并清空草稿。
func TestConfigOpenAndClosePages(t *testing.T) {
	a := zzDraftApp(t)

	a.OpenProvider(-1)
	a.OpenProvider(9)
	if a.ConfigPage != ConfigPageList {
		t.Fatalf("越界打开改了页：%d", a.ConfigPage)
	}
	a.OpenCatalog([]ModelConfig{{ID: "x"}})
	a.SaveConfigPage()
	a.BackConfigPage()
	a.RemoveModel()
	a.TestModel(0)
	a.AddModel()
	if a.ConfigPage != ConfigPageList || len(a.Providers) != 1 {
		t.Fatalf("列表页上的编辑请求产生了效果：page=%d providers=%d", a.ConfigPage, len(a.Providers))
	}
	a.CloseModel()
	a.CloseCatalog()

	a.OpenProvider(0)
	a.OpenModel(5)
	if a.ConfigPage != ConfigPageProvider || a.ConfigModel != -1 {
		t.Fatalf("越界打开模型改了页：page=%d model=%d", a.ConfigPage, a.ConfigModel)
	}
	a.OpenModel(0)
	a.ConfigDraftModel.Name = "临时"
	a.CloseModel()
	if a.ConfigPage != ConfigPageProvider || a.ConfigModel != -1 || a.ConfigDraftModel.Name != "" {
		t.Fatalf("关闭模型页后 page=%d model=%d draft=%q", a.ConfigPage, a.ConfigModel, a.ConfigDraftModel.Name)
	}
	a.CloseModel() // 已经不在模型页，再关一次没有效果

	a.OpenCatalog([]ModelConfig{{ID: "gpt-5.2"}})
	a.CloseCatalog()
	if a.ConfigPage != ConfigPageProvider || a.ConfigCatalog != nil || a.ConfigCatalogBase != nil {
		t.Fatalf("关闭拉取清单后 page=%d catalog=%v", a.ConfigPage, a.ConfigCatalog)
	}
	a.CloseCatalog() // 已经不在清单页

	a.CloseProvider()
	if a.ConfigPage != ConfigPageList || a.ConfigProvider != -1 || a.ConfigDraft.Name != "" {
		t.Fatalf("关闭提供商后 page=%d index=%d draft=%q", a.ConfigPage, a.ConfigProvider, a.ConfigDraft.Name)
	}
}

// TestConfigAddModelDefaults 检查新模型带着默认思考强度，并能在关闭时被
// 收回。
func TestConfigAddModelDefaults(t *testing.T) {
	a := zzDraftApp(t)
	a.OpenProvider(0)
	before := len(a.ConfigDraft.Models)
	a.AddModel()
	if len(a.ConfigDraft.Models) != before+1 || !a.ConfigModelNew {
		t.Fatalf("新模型没有追加：%d new=%v", len(a.ConfigDraft.Models), a.ConfigModelNew)
	}
	if a.ConfigEfforts != "低, 中, 高" {
		t.Fatalf("新模型强度 %q", a.ConfigEfforts)
	}
	if a.ConfigIsDirty() {
		t.Fatal("还没填内容的新模型被算脏")
	}
	a.ConfigDraftModel.Name = "填了名字"
	if !a.ConfigIsDirty() {
		t.Fatal("填过内容的新模型没有被算脏")
	}
	a.CloseModel()
	if len(a.ConfigDraft.Models) != before || a.ConfigModelNew {
		t.Fatalf("关闭后空白模型没收走：%d new=%v", len(a.ConfigDraft.Models), a.ConfigModelNew)
	}
}

// TestRequestNewProviderPrompts 检查草稿有输入时新建会先询问，干净时直接
// 打开空白草稿。
func TestRequestNewProviderPrompts(t *testing.T) {
	a := zzDraftApp(t)
	a.RequestNewProvider()
	if !a.ConfigNewProvider || a.ConfigPage != ConfigPageProvider || a.ConfigDraft.Name != "" {
		t.Fatalf("干净草稿没有直接开新页：new=%v page=%d", a.ConfigNewProvider, a.ConfigPage)
	}
	if a.ConfigDraft.Protocol != protocolOpenAIChat {
		t.Fatalf("新草稿协议 %q", a.ConfigDraft.Protocol)
	}
	a.ConfigDraft.Name = "半成品"
	a.RequestNewProvider()
	if !a.ConfigPromptOpen || a.ConfigPromptPending != app.ConfigPendingNew {
		t.Fatalf("脏草稿没有询问：open=%v pending=%d", a.ConfigPromptOpen, a.ConfigPromptPending)
	}

	a.ResolveConfigPrompt(ConfigPromptCancel)
	if a.ConfigPromptOpen || a.ConfigDraft.Name != "半成品" || !a.ConfigNewProvider {
		t.Fatalf("取消后 state open=%v name=%q", a.ConfigPromptOpen, a.ConfigDraft.Name)
	}

	a.RequestNewProvider()
	a.ResolveConfigPrompt(ConfigPromptDiscard)
	if a.ConfigPromptOpen || !a.ConfigNewProvider || a.ConfigDraft.Name != "" {
		t.Fatalf("放弃后草稿没有重置：open=%v new=%v name=%q", a.ConfigPromptOpen, a.ConfigNewProvider, a.ConfigDraft.Name)
	}
}

// TestMergeDraftModelsViaPicker 检查拉取清单并入草稿的规则：已有模型只补
// 空缺、用户填写不覆盖，新模型追加，空白 ID 跳过。
func TestMergeDraftModelsViaPicker(t *testing.T) {
	a := zzDraftApp(t)
	a.OpenProvider(0)
	a.ConfigDraft.Models = []ModelConfig{
		{ID: "m1"},
		{ID: "m2", Name: "自定义", Context: 900, Output: 90, Efforts: []string{"低"}},
	}
	a.OpenCatalog([]ModelConfig{
		{ID: "m1", Name: "一", Context: 1000, Output: 500, Efforts: defaultEfforts()},
		{ID: "m2", Name: "二", Context: 1, Output: 1, Efforts: defaultEfforts()},
	})
	if !a.ConfigCatalog[0].Added || !a.ConfigCatalog[1].Added {
		t.Fatalf("已有模型没有标记：%+v", a.ConfigCatalog)
	}
	// 模拟再次拉取后勾选的条目：Added 为 false，因此可以并入。
	a.ConfigCatalog = append(a.ConfigCatalog,
		CatalogModel{Model: ModelConfig{ID: "   "}, Picked: true},
		CatalogModel{Model: ModelConfig{ID: "m1", Name: "一", Context: 1000, Output: 500, Efforts: []string{"低", "中"}}, Picked: true},
		CatalogModel{Model: ModelConfig{ID: "m2", Name: "二", Context: 1, Output: 1, Efforts: []string{"高"}}, Picked: true},
		CatalogModel{Model: ModelConfig{ID: "m3", Name: "三", Context: 2000, Output: 800}, Picked: true},
	)
	a.AddPickedModels()

	models := a.ConfigDraft.Models
	if len(models) != 3 {
		t.Fatalf("草稿模型 %d，想要 3：%+v", len(models), models)
	}
	if got := models[0]; got.Name != "一" || got.Context != 1000 || got.Output != 500 || len(got.Efforts) != 2 {
		t.Fatalf("空缺没有补齐：%+v", got)
	}
	if got := models[1]; got.Name != "自定义" || got.Context != 900 || got.Output != 90 || len(got.Efforts) != 1 {
		t.Fatalf("用户填写被覆盖：%+v", got)
	}
	if got := models[2]; got.ID != "m3" || got.Context != 2000 {
		t.Fatalf("新模型没有追加：%+v", got)
	}
	note := a.ConfigNotes[app.FetchKey(0)]
	if note.Text != "已添加 1 个模型" || note.Bad {
		t.Fatalf("提示 %+v", note)
	}
	if a.ConfigPage != ConfigPageProvider || a.ConfigCatalog != nil {
		t.Fatalf("并入后没有回到提供商页：page=%d", a.ConfigPage)
	}
}

// TestAddPickedModelsEmpty 检查没有勾选时的提示，以及 notes 为空时重新
// 建立。
func TestAddPickedModelsEmpty(t *testing.T) {
	a := zzDraftApp(t)
	a.OpenProvider(0)
	a.OpenCatalog([]ModelConfig{{ID: "m1"}, {ID: "m2"}})
	a.ConfigNotes = nil
	a.AddPickedModels()
	if a.ConfigPage != ConfigPageProvider {
		t.Fatalf("没有勾选也应回到提供商页：%d", a.ConfigPage)
	}
	if len(a.ConfigDraft.Models) != 1 {
		t.Fatalf("没有勾选却改了草稿：%+v", a.ConfigDraft.Models)
	}
	note := a.ConfigNotes[app.FetchKey(0)]
	if note.Text != "没有选择要添加的模型" || !note.Bad {
		t.Fatalf("提示 %+v", note)
	}
	a.AddPickedModels() // 已经不在清单页
}

// TestRequestSwitchProvider 检查双栏切换提供商：同一下标回到提供商页，
// 脏草稿先询问，越界下标忽略。
func TestRequestSwitchProvider(t *testing.T) {
	a := zzDraftApp(t)
	a.Providers = append(a.Providers, ProviderConfig{
		Name: "Second", ID: "second", Protocol: protocolOpenAIChat, APIKey: "k2",
	})
	a.OpenProvider(0)
	a.RequestSwitchProvider(-1)
	a.RequestSwitchProvider(5)
	if a.ConfigProvider != 0 || a.ConfigPage != ConfigPageProvider {
		t.Fatalf("越界切换改了状态：page=%d provider=%d", a.ConfigPage, a.ConfigProvider)
	}

	a.OpenModel(0)
	a.RequestSwitchProvider(0)
	if a.ConfigPage != ConfigPageProvider {
		t.Fatalf("回到已选提供商应退到提供商页：%d", a.ConfigPage)
	}

	a.RequestSwitchProvider(1)
	if a.ConfigProvider != 1 || a.ConfigDraft.Name != "Second" {
		t.Fatalf("切换失败：provider=%d name=%q", a.ConfigProvider, a.ConfigDraft.Name)
	}

	a.OpenProvider(0)
	a.ConfigDraft.Name = "改过的"
	a.RequestSwitchProvider(1)
	if !a.ConfigPromptOpen || a.ConfigPromptPending != app.ConfigPendingSwitch || a.ConfigPromptTarget != 1 {
		t.Fatalf("脏草稿没有询问：open=%v pending=%d target=%d", a.ConfigPromptOpen, app.ConfigPendingSwitch, a.ConfigPromptTarget)
	}
	a.ResolveConfigPrompt(ConfigPromptSave)
	if a.Providers[0].Name != "改过的" {
		t.Fatalf("保存分支没有写入：%q", a.Providers[0].Name)
	}
	if a.ConfigProvider != 1 || a.ConfigPage != ConfigPageProvider {
		t.Fatalf("保存后没有切到目标：provider=%d page=%d", a.ConfigProvider, a.ConfigPage)
	}
	cfg, err := readLLMConfig(a.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers[0].Name != "改过的" {
		t.Fatalf("配置文件没有落盘：%q", cfg.Providers[0].Name)
	}

	a.ConfigDraft.Name = "第二份草稿"
	a.RequestSwitchProvider(0)
	a.ResolveConfigPrompt(ConfigPromptCancel)
	if !a.ConfigPromptOpen && a.ConfigProvider != 1 {
		t.Fatalf("取消后不应切换：provider=%d", a.ConfigProvider)
	}
	if a.ConfigDraft.Name != "第二份草稿" {
		t.Fatalf("取消丢了草稿：%q", a.ConfigDraft.Name)
	}
}

// TestConfigPromptPendingBranches 检查保存询问的各个目标分支：回列表、
// 回提供商页（来自模型页与拉取清单）、关闭设置。
func TestConfigPromptPendingBranches(t *testing.T) {
	a := zzDraftApp(t)

	// 回列表
	a.OpenProvider(0)
	a.ConfigDraft.Name = "改"
	a.BackConfigPage()
	if !a.ConfigPromptOpen || a.ConfigPromptPending != app.ConfigPendingList {
		t.Fatalf("提供商页返回没有询问列表：pending=%d", a.ConfigPromptPending)
	}
	a.ResolveConfigPrompt(ConfigPromptDiscard)
	if a.ConfigPage != ConfigPageList || a.Providers[0].Name != "OpenAI" {
		t.Fatalf("放弃后 page=%d name=%q", a.ConfigPage, a.Providers[0].Name)
	}

	// 拉取清单 → 提供商页
	a.OpenProvider(0)
	a.OpenCatalog([]ModelConfig{{ID: "zz"}})
	a.ConfigDraft.Models = append(a.ConfigDraft.Models, ModelConfig{ID: "zz"})
	a.BackConfigPage()
	if a.ConfigPromptPending != app.ConfigPendingProvider {
		t.Fatalf("清单页返回目标 %d", a.ConfigPromptPending)
	}
	a.ResolveConfigPrompt(ConfigPromptDiscard)
	if a.ConfigPage != ConfigPageProvider || len(a.ConfigDraft.Models) != 1 || a.ConfigCatalog != nil {
		t.Fatalf("清单放弃后 page=%d models=%d", a.ConfigPage, len(a.ConfigDraft.Models))
	}

	// 模型页（已有模型）→ 提供商页
	a.OpenModel(0)
	a.ConfigDraftModel.Name = "改模型"
	a.BackConfigPage()
	if a.ConfigPromptPending != app.ConfigPendingProvider {
		t.Fatalf("模型页返回目标 %d", a.ConfigPromptPending)
	}
	a.ResolveConfigPrompt(ConfigPromptDiscard)
	if a.ConfigPage != ConfigPageProvider || a.ConfigDraftModel.Name != "" {
		t.Fatalf("模型页放弃后 page=%d draft=%q", a.ConfigPage, a.ConfigDraftModel.Name)
	}
	if a.ConfigDraft.Models[0].Name != "GPT-5.2" {
		t.Fatalf("模型页放弃改了草稿：%q", a.ConfigDraft.Models[0].Name)
	}

	// 模型页（新模型）→ 放弃时收回新模型
	a.AddModel()
	before := len(a.ConfigDraft.Models)
	a.ConfigDraftModel.Name = "新模型"
	a.BackConfigPage()
	a.ResolveConfigPrompt(ConfigPromptDiscard)
	if len(a.ConfigDraft.Models) != before-1 || a.ConfigModelNew {
		t.Fatalf("新模型没有收回：%d new=%v", len(a.ConfigDraft.Models), a.ConfigModelNew)
	}

	// 关闭设置
	a.ConfigDraft.Name = "改"
	a.SettingsOpen = true
	a.RequestCloseSettings()
	if !a.ConfigPromptOpen || a.ConfigPromptPending != app.ConfigPendingClose {
		t.Fatalf("关闭没有询问：pending=%d", a.ConfigPromptPending)
	}
	a.ResolveConfigPrompt(ConfigPromptCancel)
	if !a.SettingsOpen || a.ConfigPromptOpen {
		t.Fatalf("取消关闭后 settings=%v prompt=%v", a.SettingsOpen, a.ConfigPromptOpen)
	}
	a.RequestCloseSettings()
	a.ResolveConfigPrompt(ConfigPromptDiscard)
	if a.SettingsOpen || a.ConfigPage != ConfigPageList {
		t.Fatalf("放弃关闭后 settings=%v page=%d", a.SettingsOpen, a.ConfigPage)
	}

	// 没有待办时的答复不做任何跳转
	a.ConfigPage = ConfigPageProvider
	a.ResolveConfigPrompt(ConfigPromptDiscard)
	if a.ConfigPage != ConfigPageProvider {
		t.Fatalf("空答复改了页：%d", a.ConfigPage)
	}
}

// TestRemoveProviderAndModel 检查三类删除：新提供商只丢草稿、已保存提供商
// 立即落盘、新模型只从草稿收回、已保存模型同步从配置里删掉。
func TestRemoveProviderAndModel(t *testing.T) {
	a := zzDraftApp(t)

	// 新提供商尚未保存：删除等于丢弃草稿。
	a.AddProvider()
	a.ConfigDraft.Name = "草稿"
	a.RemoveProvider()
	if a.ConfigPage != ConfigPageList || a.ConfigNewProvider || len(a.Providers) != 1 {
		t.Fatalf("新提供商删除：page=%d new=%v providers=%d", a.ConfigPage, a.ConfigNewProvider, len(a.Providers))
	}

	// 下标越界时什么也不做。
	a.OpenProvider(0)
	a.ConfigProvider = 9
	a.RemoveProvider()
	if len(a.Providers) != 1 {
		t.Fatalf("越界删除改了配置：%d", len(a.Providers))
	}

	// 新模型：只从草稿收回，配置不动。
	a.OpenProvider(0)
	a.AddModel()
	a.ConfigDraftModel.Name = "新模型"
	a.RemoveModel()
	if len(a.ConfigDraft.Models) != 1 || a.ConfigModelNew || a.ConfigPage != ConfigPageProvider {
		t.Fatalf("新模型删除：models=%d new=%v page=%d", len(a.ConfigDraft.Models), a.ConfigModelNew, a.ConfigPage)
	}
	if len(a.Providers[0].Models) != 1 {
		t.Fatalf("新模型删除动了配置：%d", len(a.Providers[0].Models))
	}

	// 已保存模型：同步从 Providers 与文件里删掉。
	a.OpenModel(0)
	a.RemoveModel()
	if len(a.Providers[0].Models) != 0 || a.ConfigPage != ConfigPageProvider {
		t.Fatalf("已保存模型删除：models=%d page=%d", len(a.Providers[0].Models), a.ConfigPage)
	}
	cfg, err := readLLMConfig(a.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers) != 1 || len(cfg.Providers[0].Models) != 0 {
		t.Fatalf("配置文件里的模型没删：%+v", cfg.Providers)
	}

	// 已保存提供商：立即落盘。
	a.OpenProvider(0)
	a.RemoveProvider()
	if len(a.Providers) != 0 || a.ConfigPage != ConfigPageList {
		t.Fatalf("提供商删除：providers=%d page=%d", len(a.Providers), a.ConfigPage)
	}
	cfg, err = readLLMConfig(a.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers) != 0 {
		t.Fatalf("配置文件里的提供商没删：%+v", cfg.Providers)
	}
}

// TestRemoveModelInvalid 检查模型页之外的删除请求被忽略。
func TestRemoveModelInvalid(t *testing.T) {
	a := zzDraftApp(t)
	a.OpenProvider(0)
	a.RemoveModel()
	if len(a.ConfigDraft.Models) != 1 {
		t.Fatalf("提供商页上的删除动了草稿：%d", len(a.ConfigDraft.Models))
	}
	a.ConfigDraft.Models = nil
	a.OpenModel(0)
	a.RemoveModel()
	if len(a.Providers[0].Models) != 1 {
		t.Fatalf("空草稿上的删除动了配置：%d", len(a.Providers[0].Models))
	}
}

// TestFetchModelsTask 检查后台拉取模型：成功时打开清单并清掉提示，空列表
// 与缺少密钥时报错，同一任务重复启动被忽略。
func TestFetchModelsTask(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"m1","name":"Model One","max_input_tokens":1000},{"id":"m2"}]}`)
	}))
	defer srv.Close()

	a := zzProviderApp(t, srv.URL+"/v1")
	a.ConfigNotes = nil
	a.ConfigRunning = nil
	a.FetchModels()
	key := app.FetchKey(0)
	if !a.ConfigRunning[key] {
		t.Fatal("拉取任务没有标记运行中")
	}
	if note := a.ConfigNotes[key]; note.Text != "获取中…" {
		t.Fatalf("运行提示 %+v", note)
	}
	// 同一 key 已有任务时再次启动被忽略。
	a.ConfigCatalogQuery = "preserved"
	a.FetchModels()
	zzWaitFor(t, "模型清单打开", func() bool { return a.ConfigPage == ConfigPageCatalog })

	if len(a.ConfigCatalog) != 2 || a.ConfigCatalog[0].Model.ID != "m1" {
		t.Fatalf("清单 %+v", a.ConfigCatalog)
	}
	if !a.ConfigCatalog[0].Added || a.ConfigCatalog[1].Added {
		t.Fatalf("已有模型标记 %v/%v", a.ConfigCatalog[0].Added, a.ConfigCatalog[1].Added)
	}
	if a.ConfigCatalogQuery != "" {
		t.Fatalf("清单打开后查询没有清空：%q", a.ConfigCatalogQuery)
	}
	if _, ok := a.ConfigNotes[key]; ok {
		t.Fatalf("成功提示没有清掉：%+v", a.ConfigNotes[key])
	}
	if a.ConfigRunning[key] {
		t.Fatal("任务结束后仍在运行")
	}
}

// TestFetchModelsEmptyAndError 检查空列表与请求失败的提示。
func TestFetchModelsEmptyAndError(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[]}`)
	}))
	defer empty.Close()

	a := zzProviderApp(t, empty.URL+"/v1")
	a.FetchModels()
	key := app.FetchKey(0)
	zzWaitFor(t, "空列表提示", func() bool {
		note, ok := a.ConfigNotes[key]
		return ok && note.Text == "提供商没有返回模型" && !a.ConfigRunning[key]
	})
	if a.ConfigPage != ConfigPageProvider {
		t.Fatalf("空列表打开了清单：%d", a.ConfigPage)
	}

	// 缺少密钥：请求在构造阶段就失败。
	b := zzProviderApp(t, empty.URL+"/v1")
	b.ConfigDraft.APIKey = ""
	b.FetchModels()
	zzWaitFor(t, "缺少密钥提示", func() bool {
		note, ok := b.ConfigNotes[key]
		return ok && note.Bad && strings.Contains(note.Text, "API Key")
	})
}

// TestTestModelTask 检查模型连通性测试的成功与失败提示。
func TestTestModelTask(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{}`)
	}))
	defer srv.Close()

	a := zzProviderApp(t, srv.URL+"/v1")
	a.TestModel(0)
	key := app.TestKey(0, 0)
	if note := a.ConfigNotes[key]; note.Text != "测试中…" || note.Bad {
		t.Fatalf("测试中提示 %+v", note)
	}
	zzWaitFor(t, "测试成功提示", func() bool {
		note, ok := a.ConfigNotes[key]
		return ok && note.Text == "连接成功" && !a.ConfigRunning[key]
	})
	if a.ConfigNotes[key].Bad {
		t.Fatal("成功被标成失败")
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"Incorrect API key provided"}}`)
	}))
	defer bad.Close()
	b := zzProviderApp(t, bad.URL+"/v1")
	b.TestModel(0)
	zzWaitFor(t, "测试失败提示", func() bool {
		note, ok := b.ConfigNotes[key]
		return ok && note.Bad && strings.Contains(note.Text, "Incorrect API key provided")
	})
	if b.ConfigRunning[key] {
		t.Fatal("失败后仍在运行")
	}
}

// TestProviderTaskPanic 检查工作协程 panic 后运行标记被清掉，并留下错误
// 提示，同时恢复摘要写进 Fault。
func TestProviderTaskPanic(t *testing.T) {
	a := zzDraftApp(t)
	a.ConfigNotes = nil
	a.ConfigRunning = nil
	a.ProviderTask("zz-panic", "运行中", func() (func() string, error) {
		panic("boom")
	})
	if !a.ConfigRunning["zz-panic"] {
		t.Fatal("任务没有标记运行中")
	}
	if note := a.ConfigNotes["zz-panic"]; note.Text != "运行中" {
		t.Fatalf("运行提示 %+v", note)
	}
	zzWaitFor(t, "panic 收尾", func() bool {
		return !a.ConfigRunning["zz-panic"] && a.ConfigNotes["zz-panic"].Text == "内部错误，任务已中止"
	})
	if !a.ConfigNotes["zz-panic"].Bad {
		t.Fatal("panic 提示不是错误色")
	}
	if !strings.Contains(a.Fault, "boom") {
		t.Fatalf("故障摘要 %q", a.Fault)
	}
}

// TestProviderTaskRunningGuard 检查同一 key 已有任务时不再启动新的工作。
func TestProviderTaskRunningGuard(t *testing.T) {
	a := zzDraftApp(t)
	a.ConfigRunning["zz-dup"] = true
	started := false
	a.ProviderTask("zz-dup", "运行中", func() (func() string, error) {
		started = true
		return nil, nil
	})
	time.Sleep(20 * time.Millisecond)
	if started {
		t.Fatal("重复任务仍然执行了")
	}
	if _, ok := a.ConfigNotes["zz-dup"]; ok {
		t.Fatalf("重复任务写了提示：%+v", a.ConfigNotes["zz-dup"])
	}
	if !a.ConfigRunning["zz-dup"] {
		t.Fatal("原任务的运行标记被清掉")
	}
	delete(a.ConfigRunning, "zz-dup")
}

// TestProviderTaskAppliesNilText 检查工作成功但回写函数返回空文本时提示
// 被删掉；返回错误的路径在拉取测试里覆盖。
func TestProviderTaskAppliesNilText(t *testing.T) {
	a := zzDraftApp(t)
	a.ProviderTask("zz-ok", "运行中", func() (func() string, error) {
		return func() string { return "" }, nil
	})
	zzWaitFor(t, "空文本提示清理", func() bool {
		_, ok := a.ConfigNotes["zz-ok"]
		return !ok && !a.ConfigRunning["zz-ok"]
	})
}

// TestSaveFromModelPage 检查在模型页保存会把模型草稿并回提供商草稿、清掉
// 新模型标记，并整份落盘。
func TestSaveFromModelPage(t *testing.T) {
	a := zzDraftApp(t)
	a.OpenProvider(0)
	a.AddModel()
	a.ConfigDraftModel = ModelConfig{
		Name: "新模型", ID: "new-model", Context: 1000, Output: 500,
		Efforts: []string{"低"},
	}
	a.SaveConfigPage()
	if a.ConfigModelNew {
		t.Fatal("保存后新模型标记还在")
	}
	models := a.Providers[0].Models
	if len(models) != 2 || models[1].ID != "new-model" || models[1].Context != 1000 {
		t.Fatalf("模型没有并回配置：%+v", models)
	}
	if !reflect.DeepEqual(models[1].Efforts, []string{"低"}) {
		t.Fatalf("思考强度没有保存：%v", models[1].Efforts)
	}
	cfg, err := readLLMConfig(a.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers[0].Models) != 2 {
		t.Fatalf("文件里的模型数 %d", len(cfg.Providers[0].Models))
	}
	if a.ConfigPage != ConfigPageModel {
		t.Fatalf("保存改了当前页：%d", a.ConfigPage)
	}
	if a.ConfigIsDirty() {
		t.Fatal("保存后仍然算脏")
	}
}

// TestSaveNewProvider 检查新提供商保存后才出现在配置里，并获得稳定下标；
// 没有对应提供商的草稿保存不写任何东西。
func TestSaveNewProvider(t *testing.T) {
	a := zzDraftApp(t)
	a.AddProvider()
	a.ConfigDraft.Name = "第二家"
	a.ConfigDraft.Models = []ModelConfig{{Name: "M", ID: "m", Efforts: defaultEfforts()}}
	a.SaveConfigPage()
	if len(a.Providers) != 2 || a.Providers[1].Name != "第二家" {
		t.Fatalf("新提供商没有保存：%+v", a.Providers)
	}
	if a.ConfigProvider != 1 || a.ConfigNewProvider {
		t.Fatalf("保存后 index=%d new=%v", a.ConfigProvider, a.ConfigNewProvider)
	}
	cfg, err := readLLMConfig(a.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers) != 2 || len(cfg.Providers[1].Models) != 1 {
		t.Fatalf("文件里的提供商 %+v", cfg.Providers)
	}

	// 提供商页上的草稿没有任何对应项：保存静默返回。
	b := zzDraftApp(t)
	b.ConfigPage = ConfigPageProvider
	b.ConfigProvider = 9
	b.ConfigNewProvider = false
	b.SaveConfigPage()
	if len(b.Providers) != 1 {
		t.Fatalf("越界草稿保存改了配置：%d", len(b.Providers))
	}
	if _, err := os.Stat(b.ConfigFile); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("越界草稿写出了配置文件：%v", err)
	}
}

// TestBackCleanPages 检查没有输入时返回直接上一级：提供商页回收草稿、模型
// 页与拉取清单各退一层，关闭设置直接关闭。
func TestBackCleanPages(t *testing.T) {
	a := zzDraftApp(t)

	a.OpenProvider(0)
	a.BackConfigPage()
	if a.ConfigPage != ConfigPageList || a.ConfigPromptOpen {
		t.Fatalf("干净的提供商页返回：page=%d prompt=%v", a.ConfigPage, a.ConfigPromptOpen)
	}

	a.OpenProvider(0)
	a.OpenCatalog([]ModelConfig{{ID: "zz"}})
	a.BackConfigPage()
	if a.ConfigPage != ConfigPageProvider || a.ConfigCatalog != nil || a.ConfigPromptOpen {
		t.Fatalf("干净的拉取清单返回：page=%d catalog=%v", a.ConfigPage, a.ConfigCatalog)
	}

	a.OpenModel(0)
	a.BackConfigPage()
	if a.ConfigPage != ConfigPageProvider || a.ConfigModel != -1 {
		t.Fatalf("干净的模型页返回：page=%d model=%d", a.ConfigPage, a.ConfigModel)
	}

	a.ConfigPage = ConfigPageList
	a.SettingsOpen = true
	a.RequestCloseSettings()
	if a.SettingsOpen || a.ConfigPromptOpen {
		t.Fatalf("干净的设置没有直接关闭：open=%v prompt=%v", a.SettingsOpen, a.ConfigPromptOpen)
	}
}

// TestFetchModelsResultAfterLeaving 检查拉取结果回来时编辑器已经离开提供商
// 页或换了提供商，就丢掉结果，不打开清单。
func TestFetchModelsResultAfterLeaving(t *testing.T) {
	release := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"late"}]}`)
	}))
	defer srv.Close()
	defer close(release)

	a := zzProviderApp(t, srv.URL+"/v1")
	a.Providers = append(a.Providers, ProviderConfig{Name: "Other", ID: "other", Protocol: protocolOpenAIChat, APIKey: "k"})
	key := app.FetchKey(0)
	a.FetchModels()
	// 结果回来前切到模型页：清单不应打开。
	a.OpenModel(0)
	release <- struct{}{}
	zzWaitFor(t, "离开编辑页后的任务收尾", func() bool { return !a.ConfigRunning[key] })
	if a.ConfigPage != ConfigPageModel || a.ConfigCatalog != nil {
		t.Fatalf("离开后仍打开了清单：page=%d", a.ConfigPage)
	}
	if _, ok := a.ConfigNotes[key]; ok {
		t.Fatalf("丢弃结果后留下提示：%+v", a.ConfigNotes[key])
	}
}

// TestFetchModelsDiscardsStaleProvider 检查结果回来时下标已经指向别的提供
// 商，以及新提供商草稿被保存后下标对不上时都丢弃结果。
func TestFetchModelsDiscardsStaleProvider(t *testing.T) {
	release := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"late"}]}`)
	}))
	defer srv.Close()
	defer close(release)

	a := zzProviderApp(t, srv.URL+"/v1")
	a.Providers = append(a.Providers, ProviderConfig{Name: "Other", ID: "other", Protocol: protocolOpenAIChat, APIKey: "k"})
	key := app.FetchKey(0)
	a.FetchModels()
	a.ConfigProvider = 1 // 换到另一家，结果属于旧的 0
	a.ConfigPage = ConfigPageProvider
	release <- struct{}{}
	zzWaitFor(t, "换提供商后的任务收尾", func() bool { return !a.ConfigRunning[key] })
	if a.ConfigCatalog != nil || a.ConfigPage != ConfigPageProvider {
		t.Fatalf("过期结果打开了清单：page=%d", a.ConfigPage)
	}
}

// TestFetchModelsNewProviderDraft 检查新提供商草稿的拉取：结果回来时已保存
// （ConfigNewProvider 变 false），下标仍对不上就丢弃。
func TestFetchModelsNewProviderDraft(t *testing.T) {
	release := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"late"}]}`)
	}))
	defer srv.Close()
	defer close(release)

	a := zzDraftApp(t)
	a.AddProvider()
	a.ConfigDraft.BaseURL = srv.URL + "/v1"
	a.ConfigDraft.APIKey = "sk-test"
	key := app.FetchKey(-1)
	a.FetchModels()
	a.ConfigNewProvider = false // 假装草稿已被丢弃
	a.ConfigPage = ConfigPageProvider
	release <- struct{}{}
	zzWaitFor(t, "新提供商草稿的任务收尾", func() bool { return !a.ConfigRunning[key] })
	if a.ConfigCatalog != nil {
		t.Fatal("已丢弃的新提供商草稿打开了清单")
	}
}

// TestFetchModelsIgnoredOutsideEditor 检查不在编辑页时的拉取请求直接返回。
func TestFetchModelsIgnoredOutsideEditor(t *testing.T) {
	a := zzDraftApp(t)
	a.FetchModels()
	if len(a.ConfigRunning) != 0 || len(a.ConfigNotes) != 0 {
		t.Fatalf("列表页上的拉取启动了吗：running=%v notes=%v", a.ConfigRunning, a.ConfigNotes)
	}
}

// TestTestModelOutOfRange 检查越界的模型测试请求被忽略。
func TestTestModelOutOfRange(t *testing.T) {
	a := zzDraftApp(t)
	a.TestModel(-1)
	a.TestModel(9)
	if len(a.ConfigRunning) != 0 || len(a.ConfigNotes) != 0 {
		t.Fatalf("越界测试启动了任务：running=%v notes=%v", a.ConfigRunning, a.ConfigNotes)
	}
}

// TestRemoveModelInvalidIndex 检查模型页里下标与草稿不一致时删除不动数据。
func TestRemoveModelInvalidIndex(t *testing.T) {
	a := zzDraftApp(t)
	a.OpenProvider(0)
	a.OpenModel(0)
	a.ConfigDraft.Models = nil
	a.RemoveModel()
	if len(a.Providers[0].Models) != 1 {
		t.Fatalf("越界下标删了配置里的模型：%d", len(a.Providers[0].Models))
	}
	if a.ConfigPage != ConfigPageModel {
		t.Fatalf("越界下标改了页面：%d", a.ConfigPage)
	}
}
