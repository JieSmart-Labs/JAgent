package app_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// draftApp 构建一个只有一个提供商的 App，配置文件指向临时目录。
func draftApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	a.Providers = []ProviderConfig{{
		Name:     "OpenAI",
		ID:       "openai",
		Protocol: protocolOpenAIChat,
		APIKey:   "k",
		Models: []ModelConfig{{
			Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000,
			Efforts: []string{"低", "中", "高"},
		}},
	}}
	return a
}

func TestConfigDraftOnlySavesOnSave(t *testing.T) {
	a := draftApp(t)
	a.OpenProvider(0)
	a.ConfigDraft.Name = "OpenAI 2"
	if a.Providers[0].Name != "OpenAI" {
		t.Fatalf("draft leaked into config: %q", a.Providers[0].Name)
	}
	if !a.ConfigProviderDirty() {
		t.Fatal("provider draft is not dirty")
	}
	a.SaveConfigPage()
	if a.Providers[0].Name != "OpenAI 2" {
		t.Fatalf("saved name %q", a.Providers[0].Name)
	}
	if a.ConfigIsDirty() {
		t.Fatal("draft stayed dirty after save")
	}
	cfg, err := readLLMConfig(a.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers[0].Name != "OpenAI 2" {
		t.Fatalf("file name %q", cfg.Providers[0].Name)
	}
}

func TestConfigBackPromptsAndDiscards(t *testing.T) {
	a := draftApp(t)
	a.OpenProvider(0)
	a.ConfigDraft.Name = "OpenAI 2"
	a.BackConfigPage()
	if !a.ConfigPromptOpen || a.ConfigPromptPending != ConfigPendingList {
		t.Fatalf("prompt open=%v pending=%d", a.ConfigPromptOpen, a.ConfigPromptPending)
	}
	if a.ConfigPage != ConfigPageProvider {
		t.Fatalf("left page before answering: %d", a.ConfigPage)
	}
	a.ResolveConfigPrompt(ConfigPromptDiscard)
	if a.Providers[0].Name != "OpenAI" {
		t.Fatalf("discard kept %q", a.Providers[0].Name)
	}
	if a.ConfigPage != ConfigPageList {
		t.Fatalf("page %d after back", a.ConfigPage)
	}
}

func TestConfigClosePromptsFromAnyTab(t *testing.T) {
	a := draftApp(t)
	a.OpenProvider(0)
	a.ConfigDraft.Name = "OpenAI 2"
	a.SettingsOpen = true
	a.SettingsTab = SettingsAppearance
	a.RequestCloseSettings()
	if !a.SettingsOpen || !a.ConfigPromptOpen {
		t.Fatalf("close should prompt: open=%v prompt=%v", a.SettingsOpen, a.ConfigPromptOpen)
	}
	a.ResolveConfigPrompt(ConfigPromptDiscard)
	if a.SettingsOpen {
		t.Fatal("settings stayed open after discard")
	}
	if a.Providers[0].Name != "OpenAI" {
		t.Fatalf("discard kept %q", a.Providers[0].Name)
	}
}

func TestConfigEscapeKeepsDirtyDraftAndPrompts(t *testing.T) {
	a, tt := newTester(t)
	a.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	a.Providers = []ProviderConfig{{
		Name: "OpenAI", ID: "openai", Protocol: protocolOpenAIChat, APIKey: "k",
	}}
	click(t, tt, "设置")
	click(t, tt, "模型")
	tt.Frame()
	info, ok := tt.AccessByRole(ui.RoleTextField, "名称")
	if !ok {
		t.Fatalf("no name field: %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("OpenAI 2")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.SettingsOpen || !a.ConfigPromptOpen {
		t.Fatalf("escape should prompt: open=%v prompt=%v", a.SettingsOpen, a.ConfigPromptOpen)
	}
	if a.Providers[0].Name != "OpenAI" {
		t.Fatalf("unsaved change leaked: %q", a.Providers[0].Name)
	}
	click(t, tt, "保存并关闭")
	tt.Frame()
	if a.SettingsOpen {
		t.Fatal("settings stayed open after save")
	}
	if !strings.Contains(a.Providers[0].Name, "OpenAI 2") {
		t.Fatalf("saved name %q", a.Providers[0].Name)
	}
}

func TestConfigPromptEscapeCancelsAndCloseAsksAgain(t *testing.T) {
	a, tt := newTester(t)
	a.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	a.Providers = []ProviderConfig{{
		Name: "OpenAI", ID: "openai", Protocol: protocolOpenAIChat, APIKey: "k",
	}}
	click(t, tt, "设置")
	click(t, tt, "模型")
	tt.Frame()
	info, ok := tt.AccessByRole(ui.RoleTextField, "名称")
	if !ok {
		t.Fatalf("no name field: %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("OpenAI 2")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.ConfigPromptOpen {
		t.Fatal("no save prompt")
	}
	// 询问层在最上面，Escape 只取消询问，设置与草稿都留在原处。
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.SettingsOpen || a.ConfigPromptOpen {
		t.Fatalf("prompt escape: settings=%v prompt=%v", a.SettingsOpen, a.ConfigPromptOpen)
	}
	if a.ConfigDraft.Name != "OpenAI 2" {
		t.Fatalf("draft lost %q", a.ConfigDraft.Name)
	}
	click(t, tt, "关闭设置")
	tt.Frame()
	if !a.ConfigPromptOpen {
		t.Fatal("closing with a dirty draft did not ask")
	}
	click(t, tt, "不保存")
	tt.Frame()
	if a.SettingsOpen {
		t.Fatal("settings stayed open after discard")
	}
	if a.Providers[0].Name != "OpenAI" {
		t.Fatalf("discard kept %q", a.Providers[0].Name)
	}
}

func TestConfigNarrowFallsBackToList(t *testing.T) {
	a := draftApp(t)
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, 900, 700)
	tt.SetDark(true)
	click(t, tt, "设置")
	click(t, tt, "模型")
	tt.Frame()
	if a.ConfigPage != ConfigPageList {
		t.Fatalf("narrow layout opened page %d", a.ConfigPage)
	}
	if !tt.HasText("OpenAI") {
		t.Fatalf("provider list texts %q", tt.Texts())
	}
	click(t, tt, "OpenAI")
	if a.ConfigPage != ConfigPageProvider {
		t.Fatalf("page %d after open", a.ConfigPage)
	}
}

func TestDeleteModelAndMCPServerAskFirst(t *testing.T) {
	a := draftApp(t)
	a.OpenProvider(0)
	a.OpenModel(0)
	a.BeginDeleteModel()
	if !a.ConfirmOpen || a.ConfirmKind != ConfirmModel {
		t.Fatal("model delete did not ask")
	}
	if len(a.Providers[0].Models) != 1 {
		t.Fatalf("models %d before confirm", len(a.Providers[0].Models))
	}
	a.ConfirmDelete()
	if len(a.Providers[0].Models) != 0 || a.ConfigPage != ConfigPageProvider {
		t.Fatalf("models %d page %d after confirm", len(a.Providers[0].Models), a.ConfigPage)
	}

	a.McpServers = []McpServerConfig{{Name: "everything", Enabled: true}}
	a.BeginDeleteMCPServer(0)
	if !a.ConfirmOpen || !strings.Contains(a.ConfirmName, "everything") {
		t.Fatal("mcp delete did not ask")
	}
	a.ConfirmDelete()
	if len(a.McpServers) != 0 {
		t.Fatalf("mcp servers %d after confirm", len(a.McpServers))
	}
}

func TestDeleteProviderAsksFirst(t *testing.T) {
	a, tt := newTester(t)
	a.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	a.Providers = []ProviderConfig{{
		Name: "OpenAI", ID: "openai", Protocol: protocolOpenAIChat, APIKey: "k",
	}}
	click(t, tt, "设置")
	click(t, tt, "模型")
	tt.Frame()
	click(t, tt, "删除提供商")
	tt.Frame()
	if !a.ConfirmOpen || !tt.HasText("删除提供商？") {
		t.Fatalf("delete did not ask: open=%v texts=%q", a.ConfirmOpen, tt.Texts())
	}
	if len(a.Providers) != 1 {
		t.Fatalf("providers %d before confirm", len(a.Providers))
	}
	click(t, tt, "删除")
	tt.Frame()
	if a.ConfirmOpen || len(a.Providers) != 0 {
		t.Fatalf("providers %d after confirm", len(a.Providers))
	}
}
