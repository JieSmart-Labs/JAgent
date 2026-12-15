package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jagent/internal/plugins"
	"jagent/internal/tool"

	"github.com/egoist/mygo/ui/richtext"
)

// TestPluginMentionCompletionAndFiltering 验证只有清单里开启了 mention 且当前
// 可用的插件才会出现在 @ 补全列表，支持按别名/名称/说明过滤，输入 / 后只留文件。
func TestPluginMentionCompletionAndFiltering(t *testing.T) {
	a := trustTestApp(t)
	a.Files = []string{"main.go", "internal/app/main.go"}
	a.Plugins = []plugins.Plugin{
		{
			Name:  "weather",
			State: plugins.StateOK,
			Manifest: plugins.Manifest{
				Name:        "weather",
				Version:     "1.0.0",
				Description: "查询天气",
				Mention: plugins.MentionSpec{
					Enabled:     true,
					Name:        "tianqi",
					Description: "实时天气查询助手",
					Icon:        "sun",
					Prompt:      "优先调用天气工具",
				},
			},
		},
		{
			Name:  "silent-plugin",
			State: plugins.StateOK,
			Manifest: plugins.Manifest{
				Name:        "silent-plugin",
				Version:     "1.0.0",
				Description: "未开启 @ 唤出",
			},
		},
		{
			Name:     "disabled-mention",
			State:    plugins.StateOK,
			Disabled: true,
			Manifest: plugins.Manifest{
				Name:    "disabled-mention",
				Version: "1.0.0",
				Mention: plugins.MentionSpec{Enabled: true, Name: "disabled-mention"},
			},
		},
	}

	// 输入 @：列表首项应为开启了 mention 的 tianqi，不包含未开启或已停用的插件。
	a.Doc.SetText(richtext.NewText("@"))
	a.Doc.Edit(func(e *richtext.Edit) { e.Select(1, 1) })
	a.ScanCompletion()
	if !a.Completion.Open || a.Completion.Kind != TriggerFile {
		t.Fatalf("输入 @ 应打开补全：%+v", a.Completion)
	}
	items := a.CompletionItems()
	if len(items) == 0 || items[0].Tag != PluginTag || items[0].Title != "tianqi" || items[0].Insert != "@tianqi" || items[0].Icon != "sun" {
		t.Fatalf("首项应为插件 tianqi，实际 %+v", items)
	}
	for _, it := range items {
		if it.Title == "silent-plugin" || it.Title == "disabled-mention" {
			t.Fatalf("未开启 mention 或已停用的插件不应出现在 @ 列表：%+v", it)
		}
	}

	// 输入 @天气：可按中文说明命中。
	a.Doc.SetText(richtext.NewText("@天气"))
	a.Doc.Edit(func(e *richtext.Edit) { e.Select(3, 3) })
	a.ScanCompletion()
	items2 := a.CompletionItems()
	if len(items2) != 1 || items2[0].Title != "tianqi" {
		t.Fatalf("按说明过滤应只命中 tianqi，实际 %+v", items2)
	}

	// 选择补全项：插入 "@tianqi " 且仅引用本体带 PluginTag。
	if !a.ChooseCompletion() {
		t.Fatal("ChooseCompletion 应返回 true")
	}
	if got := a.Doc.Text().PlainText(); got != "@tianqi " {
		t.Fatalf("插入文本 = %q, want %q", got, "@tianqi ")
	}
	if names := a.NamedPluginsFromDoc(); len(names) != 1 || names[0] != "weather" {
		t.Fatalf("NamedPluginsFromDoc = %v, want [weather]", names)
	}

	// 输入路径分隔符 @internal/ 后不再混入插件，只列文件。
	a.Doc.SetText(richtext.NewText("@internal/"))
	a.Doc.Edit(func(e *richtext.Edit) { e.Select(10, 10) })
	a.ScanCompletion()
	for _, it := range a.CompletionItems() {
		if it.Tag == PluginTag {
			t.Fatalf("输入路径时不应再列出插件：%+v", it)
		}
	}
}

// TestPluginMentionPromptAndSkillInjection 验证在消息中 @ 点名插件时，会忽略
// 邮箱与代码块里的伪 @，并把该插件的技能、工具名与自定义 prompt 注入系统提示。
func TestPluginMentionPromptAndSkillInjection(t *testing.T) {
	a := trustTestApp(t)
	pDir := filepath.Join(a.HomeDir, ".jagent", "plugins", "helper")
	skillDir := filepath.Join(pDir, "skills", "helper-guide")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "plugin.json"), []byte(`{
		"name": "helper",
		"version": "1.0.0",
		"description": "辅助插件",
		"skills": "skills",
		"mention": {"enabled": true, "prompt": "回答请简洁"}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"),
		[]byte("---\nname: helper-guide\ndescription: 辅助指南\n---\n指南正文"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.LoadPlugins()
	a.LoadSkills()
	a.toolRegistry().ReplaceSource(tool.SourcePlugin, []tool.Entry{{
		Spec:   tool.Spec{Name: plugins.PluginToolName("helper", "ping"), Description: "ping"},
		Source: tool.SourcePlugin,
		Owner:  "helper",
		Handle: func(context.Context, tool.Input) tool.Result { return tool.Result{Text: "pong"} },
	}})

	// 邮箱与代码块里的 @helper 不算点名。
	if got := a.NamedPluginsFromText("发邮件给 a@helper.com\n```\n@helper\n```"); len(got) != 0 {
		t.Fatalf("邮箱与代码块不应命中点名：%v", got)
	}

	// 正常点名：提取插件、合并插件技能、生成带工具与提示词的说明段。
	named := a.NamedPluginsFromText("请 @helper 帮我检查")
	if len(named) != 1 || named[0] != "helper" {
		t.Fatalf("NamedPluginsFromText = %v", named)
	}
	mergedSkills := a.mergePluginSkills(nil, named)
	if len(mergedSkills) != 1 || mergedSkills[0] != "helper-guide" {
		t.Fatalf("应自动并入插件技能，实际 %v", mergedSkills)
	}
	promptSuffix := a.PluginMentionPrompt(named)
	for _, want := range []string{"@helper", "辅助插件", "回答请简洁", "plugin__helper__ping"} {
		if !strings.Contains(promptSuffix, want) {
			t.Fatalf("PluginMentionPrompt 缺少 %q：%s", want, promptSuffix)
		}
	}
}
