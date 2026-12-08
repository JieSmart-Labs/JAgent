package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// catalogModel 是提供商列出的一款模型，并记录它是否已在提供商的模型列表
// 中、选择器是否选中它。
type catalogModel struct {
	Model  modelConfig
	Added  bool
	Picked bool
}

// providerNote 是设置中显示的获取或测试结果。
type providerNote struct {
	Text string
	Bad  bool
}

// configButtonStyle 决定小设置按钮的着色方式。
type configButtonStyle int

const (
	configNeutral configButtonStyle = iota
	configPrimary
	configDanger
)

// fetchKey 和 testKey 命名提供商或模型的任务与提示。索引表示设置对话框当前
// 查看的位置，不是身份标识。
func fetchKey(pi int) string    { return fmt.Sprintf("fetch:%d", pi) }
func testKey(pi, mi int) string { return fmt.Sprintf("test:%d:%d", pi, mi) }

// closeConfigViews 让模型分区回到提供商列表。
func (a *app) closeConfigViews() {
	a.configProvider = -1
	a.configModel = -1
	a.configFetched = -1
	a.configCatalog = nil
	a.configConfirm = false
	a.configReveal = false
}

// openProvider 显示提供商的字段和模型。
func (a *app) openProvider(pi int) {
	if pi < 0 || pi >= len(a.providers) {
		return
	}
	a.configProvider = pi
	a.configModel = -1
	a.configFetched = -1
	a.configCatalog = nil
	a.configConfirm = false
	a.configReveal = false
	a.configProtocol = protocolLabel(a.providers[pi].Protocol)
}

// closeProvider 返回提供商列表。
func (a *app) closeProvider() {
	a.configProvider = -1
	a.configModel = -1
	a.configFetched = -1
	a.configCatalog = nil
	a.configConfirm = false
}

// openModel 显示一个模型的字段，并用当前值填充存放用户输入的草稿。
func (a *app) openModel(pi, mi int) {
	if pi < 0 || pi >= len(a.providers) || mi < 0 || mi >= len(a.providers[pi].Models) {
		return
	}
	m := a.providers[pi].Models[mi]
	a.configProvider = pi
	a.configModel = mi
	a.configFetched = -1
	a.configCatalog = nil
	a.configConfirm = false
	a.configContext = ""
	if m.Context > 0 {
		a.configContext = strconv.Itoa(m.Context)
	}
	a.configOutput = ""
	if m.Output > 0 {
		a.configOutput = strconv.Itoa(m.Output)
	}
	a.configEfforts = strings.Join(m.Efforts, ", ")
}

// closeModel 返回提供商的模型列表。
func (a *app) closeModel() {
	a.configModel = -1
	a.configConfirm = false
}

// addProvider 追加一个空白提供商并打开它以便填写。
func (a *app) addProvider() {
	a.providers = append(a.providers, providerConfig{Protocol: protocolOpenAIChat})
	a.saveConfig()
	a.openProvider(len(a.providers) - 1)
}

// addModel 为提供商追加一个模型并打开它。
func (a *app) addModel(pi int) {
	if pi < 0 || pi >= len(a.providers) {
		return
	}
	a.providers[pi].Models = append(a.providers[pi].Models, modelConfig{Efforts: defaultEfforts()})
	a.saveConfig()
	a.openModel(pi, len(a.providers[pi].Models)-1)
}

// removeProvider 删除索引 pi 的提供商及其相关的提示。
func (a *app) removeProvider(pi int) {
	if pi < 0 || pi >= len(a.providers) {
		return
	}
	a.providers = append(a.providers[:pi], a.providers[pi+1:]...)
	a.configNotes = map[string]providerNote{}
	a.clampSelectedModel()
	a.saveConfig()
	a.closeProvider()
}

// removeModel 从索引 pi 的提供商中删除一个模型。
func (a *app) removeModel(pi, mi int) {
	if pi < 0 || pi >= len(a.providers) || mi < 0 || mi >= len(a.providers[pi].Models) {
		return
	}
	models := a.providers[pi].Models
	a.providers[pi].Models = append(models[:mi], models[mi+1:]...)
	delete(a.configNotes, testKey(pi, mi))
	a.clampSelectedModel()
	a.saveConfig()
	a.closeModel()
}

// openCatalog 显示提供商刚列出的模型。
func (a *app) openCatalog(pi int, fetched []modelConfig) {
	if pi < 0 || pi >= len(a.providers) {
		return
	}
	existing := make(map[string]bool, len(a.providers[pi].Models))
	for _, m := range a.providers[pi].Models {
		if m.ID != "" {
			existing[m.ID] = true
		}
	}
	catalog := make([]catalogModel, len(fetched))
	for i, m := range fetched {
		catalog[i] = catalogModel{Model: m, Added: existing[m.ID]}
	}
	a.configProvider = pi
	a.configModel = -1
	a.configFetched = pi
	a.configCatalog = catalog
}

// closeCatalog 从获取的模型列表返回提供商。
func (a *app) closeCatalog() {
	a.configFetched = -1
	a.configCatalog = nil
}

// addPickedModels 把选择器中选中的模型加入提供商。
func (a *app) addPickedModels(pi int) {
	if a.configNotes == nil {
		a.configNotes = map[string]providerNote{}
	}
	var picked []modelConfig
	for _, entry := range a.configCatalog {
		if entry.Picked && !entry.Added {
			picked = append(picked, entry.Model)
		}
	}
	added := a.mergeModels(pi, picked)
	a.saveConfig()
	a.closeCatalog()
	if added == 0 {
		a.configNotes[fetchKey(pi)] = providerNote{Text: "没有选择要添加的模型", Bad: true}
		return
	}
	a.configNotes[fetchKey(pi)] = providerNote{Text: fmt.Sprintf("已添加 %d 个模型", added)}
}

// fetchModels 向提供商请求模型列表，并用返回结果打开选择器。
func (a *app) fetchModels(pi int) {
	if pi < 0 || pi >= len(a.providers) {
		return
	}
	p := a.providers[pi]
	a.providerTask(fetchKey(pi), "获取中…", func() (func() string, error) {
		models, err := fetchProviderModels(p)
		if err != nil {
			return nil, err
		}
		return func() string {
			if pi >= len(a.providers) || a.providers[pi].ID != p.ID {
				return ""
			}
			if len(models) == 0 {
				return "提供商没有返回模型"
			}
			a.openCatalog(pi, models)
			return ""
		}, nil
	})
}

// testModel 向一个模型发送一次请求，并报告它是否应答。
func (a *app) testModel(pi, mi int) {
	if pi < 0 || pi >= len(a.providers) || mi < 0 || mi >= len(a.providers[pi].Models) {
		return
	}
	p := a.providers[pi]
	m := p.Models[mi]
	a.providerTask(testKey(pi, mi), "测试中…", func() (func() string, error) {
		if err := testProviderModel(p, m); err != nil {
			return nil, err
		}
		return func() string { return "连接成功" }, nil
	})
}

// providerTask 在 UI 线程之外执行工作，回到 UI 线程应用结果，并把结果写
// 到 key 下。同一 key 已有任务运行时，再次启动会被忽略。
func (a *app) providerTask(key, running string, work func() (func() string, error)) {
	if a.configRunning == nil {
		a.configRunning = map[string]bool{}
	}
	if a.configNotes == nil {
		a.configNotes = map[string]providerNote{}
	}
	if a.configRunning[key] {
		return
	}
	a.configRunning[key] = true
	a.configNotes[key] = providerNote{Text: running}
	go func() {
		apply, err := work()
		finish := func() {
			delete(a.configRunning, key)
			if err != nil {
				a.configNotes[key] = providerNote{Text: err.Error(), Bad: true}
				return
			}
			text := ""
			if apply != nil {
				text = apply()
			}
			if text == "" {
				delete(a.configNotes, key)
				return
			}
			a.configNotes[key] = providerNote{Text: text}
		}
		if a.win != nil {
			a.win.Update(finish)
			return
		}
		finish()
	}()
}

// providerSettings 是设置对话框的模型分区：提供商列表，或用户打开的
// 提供商、模型列表或模型。
func (a *app) providerSettings(c *ui.Context) {
	if a.configProvider >= len(a.providers) {
		a.closeConfigViews()
	}
	if a.configProvider >= 0 && a.configModel >= len(a.providers[a.configProvider].Models) {
		a.configModel = -1
	}
	switch {
	case a.configProvider >= 0 && a.configFetched == a.configProvider:
		a.catalogView(c, a.configProvider)
	case a.configProvider >= 0 && a.configModel >= 0:
		a.modelEditor(c, a.configProvider, a.configModel)
	case a.configProvider >= 0:
		a.providerEditor(c, a.configProvider)
	default:
		a.providerList(c)
	}
}

// providerList 是提供商列表，带有添加按钮。
func (a *app) providerList(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "模型提供商").FontSize(textSection).FontWeight(600).TextColor(t.Text)
			ui.Text(c, "配置模型来源，新对话从这些模型中选择。").
				FontSize(textSmall).TextColor(t.TextMuted)
		})
		add := configButton(c, "添加提供商", configPrimary, false)
		if add.Clicked() {
			a.addProvider()
		}
	})

	if a.configError != "" {
		ui.Text(c, a.configError).FontSize(textMeta).TextColor(t.Danger).
			MarginTop(8).SingleLine().Ellipsis("…").Tooltip(a.configError)
	}

	ui.Scroll(c).FillWidth().Grow(1).MarginTop(14).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			if len(a.providers) == 0 {
				ui.Column(c).FillWidth().Padding(16).Gap(4).Radius(radiusCard).
					Background(t.Surface.Alpha(0.3)).Border(1, t.Border.Alpha(0.5)).
					Children(func() {
						ui.Text(c, "还没有配置提供商").FontSize(textSmall).FontWeight(500).
							TextColor(t.Text)
						ui.Text(c, "支持 OpenAI Chat、OpenAI Responses 与 Claude Messages。").
							FontSize(textMeta).TextColor(t.TextMuted)
					})
			}
			for i, p := range a.providers {
				a.providerRow(c, i, p)
			}
			if len(a.providers) == 0 {
				ui.Text(c, "未配置提供商时，输入框使用内置示例模型。").
					FontSize(textMeta).TextColor(t.TextMuted).MarginTop(4)
			}
			ui.Text(c, "配置以明文 JSON 保存在 ~/.jagent/config.json。").
				FontSize(textMeta).TextColor(t.TextMuted).MarginTop(4)
		})
	})
}

// providerRow 是提供商列表中的一行。
func (a *app) providerRow(c *ui.Context, i int, p providerConfig) {
	t := c.Theme()
	name := displayProviderName(p)
	row := ui.ButtonBase(c).FillWidth().Height(56).Padding(10, 12).Gap(10).Radius(10).
		AlignItems(ui.Center).Label(name).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(t.SurfaceHover.Alpha(0.5))
	} else {
		row.Background(t.Surface.Alpha(0.2))
	}
	row.Children(func() {
		ui.Box(c).Size(28, 28).Radius(8).Center().
			Background(t.Accent.Alpha(0.12)).Children(func() {
			appIcon(c, iconBrain, 15, t.Accent, row.Hovered())
		})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(textSmall).FontWeight(500).TextColor(t.Text).
				SingleLine().Ellipsis("…")
			ui.Text(c, providerMeta(p)).FontSize(textMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…")
		})
		appIcon(c, iconChevronDown, 10, t.TextMuted, row.Hovered())
	})
	if row.Clicked() {
		a.openProvider(i)
	}
}

// providerEditor 是一个提供商的字段和模型。
func (a *app) providerEditor(c *ui.Context, pi int) {
	t := c.Theme()
	p := &a.providers[pi]
	if a.configProtocol == "" {
		a.configProtocol = protocolLabel(p.Protocol)
	}

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		back := configButton(c, "返回", configNeutral, false)
		if back.Clicked() {
			a.closeProvider()
		}
		ui.Text(c, displayProviderName(*p)).FontSize(textSection).FontWeight(600).
			TextColor(t.Text).Grow(1).SingleLine().Ellipsis("…")
	})

	ui.Row(c).FillWidth().Gap(10).MarginTop(14).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "名称")
			name := configInput(c, fmt.Sprintf("provider-%d-name", pi), "名称", "例如 OpenAI", &p.Name)
			if name.Changed() {
				a.saveConfig()
			}
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "ID")
			id := configInput(c, fmt.Sprintf("provider-%d-id", pi), "ID", "例如 openai", &p.ID)
			if id.Changed() {
				a.saveConfig()
			}
		})
	})

	ui.Row(c).FillWidth().Gap(10).MarginTop(10).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "协议")
			sel := ui.Select(c, &a.configProtocol, protocolLabels()).
				FillWidth().Height(32).Label("协议")
			if sel.Changed() {
				p.Protocol = protocolValue(a.configProtocol)
				a.saveConfig()
			}
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "Base URL")
			base := configInput(c, fmt.Sprintf("provider-%d-base", pi), "Base URL", providerDefaultBaseURL(*p), &p.BaseURL)
			if base.Changed() {
				a.saveConfig()
			}
		})
	})

	ui.Column(c).FillWidth().Gap(4).MarginTop(10).Children(func() {
		configLabel(c, "API Key")
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			key := configInput(c, fmt.Sprintf("provider-%d-key", pi), "API Key", "sk-…", &p.APIKey).Grow(1)
			if !a.configReveal {
				key.Password()
			}
			if key.Changed() {
				a.saveConfig()
			}
			reveal := "显示"
			if a.configReveal {
				reveal = "隐藏"
			}
			if configButton(c, reveal, configNeutral, false).Clicked() {
				a.configReveal = !a.configReveal
			}
		})
	})

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(14).Children(func() {
		ui.Textf(c, "模型 %d", len(p.Models)).FontSize(textSmall).FontWeight(600).
			TextColor(t.Text).Grow(1)
		running := a.configRunning[fetchKey(pi)]
		fetchLabel := "获取模型列表"
		if running {
			fetchLabel = "获取中…"
		}
		if configButton(c, fetchLabel, configNeutral, running).Clicked() {
			a.fetchModels(pi)
		}
		if configButton(c, "添加模型", configPrimary, false).Clicked() {
			a.addModel(pi)
		}
	})
	if note, ok := a.configNotes[fetchKey(pi)]; ok {
		color := t.TextMuted
		if note.Bad {
			color = t.Danger
		}
		ui.Text(c, note.Text).FontSize(textMeta).TextColor(color).
			MarginTop(4).SingleLine().Ellipsis("…").Tooltip(note.Text)
	}

	ui.Scroll(c).FillWidth().Grow(1).MarginTop(6).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			if len(p.Models) == 0 {
				ui.Text(c, "还没有模型。点「获取模型列表」从提供商拉取，或手动添加。").
					FontSize(textMeta).TextColor(t.TextMuted).Padding(4, 2)
			}
			for mi := range p.Models {
				a.modelRow(c, pi, mi)
			}
		})
	})

	ui.Row(c).FillWidth().MarginTop(8).Children(func() {
		label := "删除提供商"
		if a.configConfirm {
			label = "确认删除提供商"
		}
		if configButton(c, label, configDanger, false).Clicked() {
			if a.configConfirm {
				a.removeProvider(pi)
			} else {
				a.configConfirm = true
			}
		}
	})
}

// modelRow 是提供商模型列表中的一行，带有测试按钮和上次测试结果。
func (a *app) modelRow(c *ui.Context, pi, mi int) {
	t := c.Theme()
	m := &a.providers[pi].Models[mi]
	note, hasNote := a.configNotes[testKey(pi, mi)]
	running := a.configRunning[testKey(pi, mi)]

	row := ui.Row(c).FillWidth().Padding(8, 10).Gap(8).Radius(10).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(t.SurfaceHover.Alpha(0.5))
	}
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, displayModelName(*m)).FontSize(textSmall).FontWeight(500).
				TextColor(t.Text).SingleLine().Ellipsis("…")
			meta := modelMeta(*m)
			if m.ID != "" {
				meta = m.ID + " · " + meta
			}
			ui.Text(c, meta).FontSize(textMeta).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…")
			if hasNote {
				color := t.TextMuted
				if note.Bad {
					color = t.Danger
				}
				ui.Text(c, note.Text).FontSize(textMeta).TextColor(color).
					SingleLine().Ellipsis("…").Tooltip(note.Text)
			}
		})
		label := "测试"
		if running {
			label = "测试中…"
		}
		if configButton(c, label, configNeutral, running).Clicked() {
			a.testModel(pi, mi)
		}
	})
	if row.Clicked() {
		a.openModel(pi, mi)
	}
}

// modelEditor 是一个模型的字段。
func (a *app) modelEditor(c *ui.Context, pi, mi int) {
	t := c.Theme()
	p := &a.providers[pi]
	m := &p.Models[mi]

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		back := configButton(c, "返回", configNeutral, false)
		if back.Clicked() {
			a.closeModel()
		}
		ui.Text(c, displayModelName(*m)).FontSize(textSection).FontWeight(600).
			TextColor(t.Text).Grow(1).SingleLine().Ellipsis("…")
	})

	ui.Row(c).FillWidth().Gap(10).MarginTop(14).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "名称")
			name := configInput(c, fmt.Sprintf("model-%d-%d-name", pi, mi), "名称", "例如 GPT-5.2", &m.Name)
			if name.Changed() {
				a.saveConfig()
			}
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "模型 ID")
			id := configInput(c, fmt.Sprintf("model-%d-%d-id", pi, mi), "模型 ID", "例如 gpt-5.2", &m.ID)
			if id.Changed() {
				a.saveConfig()
			}
		})
	})

	ui.Row(c).FillWidth().Gap(10).MarginTop(10).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "上下文窗口")
			in := configInput(c, fmt.Sprintf("model-%d-%d-context", pi, mi), "上下文窗口", "例如 200000 或 200k", &a.configContext)
			if in.Changed() {
				if v, ok := parseTokenCount(a.configContext); ok {
					m.Context = v
				}
				a.saveConfig()
			}
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "最大输出")
			in := configInput(c, fmt.Sprintf("model-%d-%d-output", pi, mi), "最大输出", "例如 128000 或 128k", &a.configOutput)
			if in.Changed() {
				if v, ok := parseTokenCount(a.configOutput); ok {
					m.Output = v
				}
				a.saveConfig()
			}
		})
	})

	ui.Column(c).FillWidth().Gap(4).MarginTop(10).Children(func() {
		configLabel(c, "思考强度")
		in := configInput(c, fmt.Sprintf("model-%d-%d-efforts", pi, mi), "思考强度", "低, 中, 高", &a.configEfforts)
		if in.Changed() {
			m.Efforts = parseEfforts(a.configEfforts)
			a.saveConfig()
		}
		ui.Text(c, "用逗号分隔，输入框的强度滑杆按这里的顺序显示。").
			FontSize(textMeta).TextColor(t.TextMuted)
	})

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(14).Children(func() {
		running := a.configRunning[testKey(pi, mi)]
		label := "测试模型"
		if running {
			label = "测试中…"
		}
		if configButton(c, label, configPrimary, running).Clicked() {
			a.testModel(pi, mi)
		}
		ui.Spacer(c)
		delLabel := "删除模型"
		if a.configConfirm {
			delLabel = "确认删除模型"
		}
		if configButton(c, delLabel, configDanger, false).Clicked() {
			if a.configConfirm {
				a.removeModel(pi, mi)
			} else {
				a.configConfirm = true
			}
		}
	})
	if note, ok := a.configNotes[testKey(pi, mi)]; ok {
		color := t.TextMuted
		if note.Bad {
			color = t.Danger
		}
		ui.Text(c, note.Text).FontSize(textMeta).TextColor(color).
			MarginTop(6).SingleLine().Ellipsis("…").Tooltip(note.Text)
	}
}

// catalogView 是获取到的模型列表，用户在这里选择要添加的模型。
func (a *app) catalogView(c *ui.Context, pi int) {
	t := c.Theme()
	p := &a.providers[pi]
	selected := 0
	for _, entry := range a.configCatalog {
		if entry.Picked && !entry.Added {
			selected++
		}
	}

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		back := configButton(c, "返回", configNeutral, false)
		if back.Clicked() {
			a.closeCatalog()
		}
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "可获取的模型").FontSize(textSection).FontWeight(600).TextColor(t.Text)
			ui.Textf(c, "来自 %s · 共 %d 个", displayProviderName(*p), len(a.configCatalog)).
				FontSize(textMeta).TextColor(t.TextMuted)
		})
	})

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(10).Children(func() {
		if configButton(c, "全选", configNeutral, false).Clicked() {
			for i := range a.configCatalog {
				if !a.configCatalog[i].Added {
					a.configCatalog[i].Picked = true
				}
			}
		}
		if configButton(c, "清除选择", configNeutral, false).Clicked() {
			for i := range a.configCatalog {
				a.configCatalog[i].Picked = false
			}
		}
		ui.Spacer(c)
		addLabel := "添加所选"
		if selected > 0 {
			addLabel = fmt.Sprintf("添加所选 (%d)", selected)
		}
		if configButton(c, addLabel, configPrimary, selected == 0).Clicked() && selected > 0 {
			a.addPickedModels(pi)
		}
	})

	ui.Scroll(c).FillWidth().Grow(1).MarginTop(8).Children(func() {
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			if len(a.configCatalog) == 0 {
				ui.Text(c, "提供商没有返回模型").FontSize(textMeta).TextColor(t.TextMuted).Padding(4, 2)
			}
			for i := range a.configCatalog {
				a.catalogRow(c, pi, i)
			}
		})
	})
}

// catalogRow 是一款获取到的模型：复选框，或一条说明它已在提供商模型中的
// 提示。
func (a *app) catalogRow(c *ui.Context, pi, i int) {
	t := c.Theme()
	entry := &a.configCatalog[i]
	name := displayModelName(entry.Model)
	if entry.Added {
		row := ui.Row(c).FillWidth().Height(34).Padding(0, 8).Gap(8).
			AlignItems(ui.Center)
		row.Children(func() {
			appIcon(c, iconCheck, 13, t.Accent, false)
			ui.Text(c, name).FontSize(textSmall).TextColor(t.TextMuted).
				Grow(1).SingleLine().Ellipsis("…")
			ui.Text(c, "已添加").FontSize(textMeta).TextColor(t.TextMuted).SingleLine()
		})
		return
	}

	cb := ui.CheckboxBase(c.Key(fmt.Sprintf("catalog-%d-%d", pi, i)), &entry.Picked).
		FillWidth().Height(34).Padding(0, 8).Gap(8).Radius(8).Label(name)
	if cb.Hovered() {
		cb.Background(t.SurfaceHover.Alpha(0.5))
	}
	cb.Children(func() {
		box := ui.Box(c).Size(16, 16).Radius(5).Border(1, t.Border)
		if entry.Picked {
			box.Background(t.Accent)
		}
		box.Children(func() {
			if entry.Picked {
				appIcon(c, iconCheck, 10, t.AccentText, false)
			}
		})
		ui.Text(c, name).FontSize(textSmall).TextColor(t.Text).
			Grow(1).SingleLine().Ellipsis("…")
		if entry.Model.ID != "" {
			ui.Text(c, entry.Model.ID).FontSize(textMeta).TextColor(t.TextMuted).
				MaxWidth(160).SingleLine().Ellipsis("…")
		}
	})
}

// configLabel 是设置字段上方的说明。
func configLabel(c *ui.Context, label string) {
	ui.Text(c, label).FontSize(textMeta).TextColor(c.Theme().TextMuted)
}

// configInput 是使用设置圆角表面的文本输入框。
func configInput(c *ui.Context, key, label, placeholder string, value *string) ui.Element {
	t := c.Theme()
	in := ui.TextInputBase(c.Key(key), value).
		FillWidth().Height(32).Padding(4, 9).Radius(8).
		Background(t.Surface.Alpha(0.35)).
		Border(1, t.Border.Alpha(0.7)).
		Placeholder(placeholder).Label(label)
	if in.Focused() {
		in.Border(1, t.Accent.Alpha(0.8))
	}
	return in
}

// configButton 是设置模型分区中的小胶囊按钮。
func configButton(c *ui.Context, label string, style configButtonStyle, disabled bool) ui.Element {
	t := c.Theme()
	text := t.Text
	bg := t.SurfaceHover.Alpha(0.55)
	switch style {
	case configPrimary:
		text = t.Accent
		bg = t.Accent.Alpha(0.14)
	case configDanger:
		text = t.Danger
		bg = t.Danger.Alpha(0.10)
	}
	b := ui.ButtonBase(c).Height(26).Padding(0, 10).Radius(13).
		Label(label).Cursor(ui.CursorPointer).Disabled(disabled)
	hover := bg
	if disabled {
		text = t.TextMuted
		bg = t.SurfaceHover.Alpha(0.3)
	} else {
		switch style {
		case configPrimary:
			hover = t.Accent.Alpha(0.22)
		case configDanger:
			hover = t.Danger.Alpha(0.18)
		default:
			hover = t.SurfaceHover.Alpha(0.9)
		}
	}
	b.Background(hoverTint(b, bg, hover))
	b.Children(func() {
		ui.Text(c, label).FontSize(textSmall).FontWeight(500).TextColor(text).SingleLine()
	})
	return pressFeedback(b)
}
