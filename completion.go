package main

import (
	"path"
	"sort"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// triggerKind 表示斜杠、美元符号或 at 符号打开的列表类型。
type triggerKind int

const (
	triggerNone triggerKind = iota
	triggerCommand
	triggerSkill
	triggerFile
	triggerModelArg
	triggerThinkingArg
)

// completion 是触发词下方列表的状态，跨帧保留。
type completion struct {
	kind       triggerKind
	start, end int
	query      string
	index      int
	suppressed bool
	suppressAt int
	open       bool
}

// completionItem 是补全列表中的一行。
type completionItem struct {
	Title    string
	Detail   string
	Insert   string
	Tag      string
	Category string
	Icon     *ui.SVG
}

const completionLimit = 50

// scanCompletion 读取光标前的词元，并打开它对应的列表。
func (a *app) scanCompletion() {
	anchor, caret := a.doc.Selection()
	if anchor != caret {
		a.completion = completion{}
		return
	}
	text := []rune(a.doc.Text().PlainText())
	if caret < 0 {
		caret = 0
	}
	if caret > len(text) {
		caret = len(text)
	}
	// /model 和 /thinking 从它们打开的列表里取一个参数。
	if kind, query, start, ok := slashArgs(text, caret); ok {
		a.setCompletion(kind, start, caret, query)
		return
	}
	start := caret
	for start > 0 && !unicode.IsSpace(text[start-1]) {
		start--
	}
	token := text[start:caret]
	kind := triggerNone
	if len(token) > 0 {
		switch token[0] {
		case '/':
			kind = triggerCommand
		case '$', '¥', '￥':
			kind = triggerSkill
		case '@':
			kind = triggerFile
		}
	}
	if kind == triggerNone {
		a.completion = completion{}
		return
	}
	a.setCompletion(kind, start, caret, string(token[1:]))
}

// setCompletion 记录触发词的区间和查询，列表变化时重置高亮行。
func (a *app) setCompletion(kind triggerKind, start, end int, query string) {
	if a.completion.suppressed && (start != a.completion.suppressAt || a.completion.kind != kind) {
		a.completion.suppressed = false
	}
	changed := a.completion.kind != kind || a.completion.start != start || a.completion.query != query
	a.completion.kind = kind
	a.completion.start = start
	a.completion.end = end
	a.completion.query = query
	if changed {
		a.completion.index = 0
	}
	a.completion.open = !a.completion.suppressed
	a.clampCompletionIndex()
}

// slashArgs 识别 /model 和 /thinking 的参数：它们从列表里取一个词，而不是
// 作为普通命令留在文本中。
func slashArgs(text []rune, caret int) (triggerKind, string, int, bool) {
	lineStart := caret
	for lineStart > 0 && text[lineStart-1] != '\n' {
		lineStart--
	}
	line := string(text[lineStart:caret])
	commands := []struct {
		name string
		kind triggerKind
	}{
		{"/model", triggerModelArg},
		{"/thinking", triggerThinkingArg},
	}
	for _, cmd := range commands {
		if line != cmd.name && !strings.HasPrefix(line, cmd.name+" ") {
			continue
		}
		arg := strings.TrimSpace(strings.TrimPrefix(line, cmd.name))
		// 命令后的空格开始参数；选定参数后，末尾空格会关闭列表，出现第二个
		// 词则表示已经不在输入该命令。
		if strings.Contains(arg, " ") || (arg != "" && strings.HasSuffix(line, " ")) {
			return triggerNone, "", 0, false
		}
		return cmd.kind, arg, lineStart, true
	}
	return triggerNone, "", 0, false
}

func (a *app) clampCompletionIndex() {
	n := len(a.completionItems())
	if n == 0 {
		a.completion.index = 0
		return
	}
	if a.completion.index < 0 {
		a.completion.index = 0
	}
	if a.completion.index >= n {
		a.completion.index = n - 1
	}
}

// completionItems 按查询过滤对应类型的列表。
func (a *app) completionItems() []completionItem {
	q := strings.ToLower(a.completion.query)
	switch a.completion.kind {
	case triggerCommand:
		items := make([]completionItem, 0, len(commandList))
		for _, cmd := range commandList {
			if q != "" && !matchText(cmd.Name, cmd.Description, q) {
				continue
			}
			items = append(items, completionItem{
				Title:    cmd.Name,
				Detail:   cmd.Description,
				Insert:   cmd.Name,
				Category: "命令",
				Icon:     iconTerminal,
			})
		}
		return limitItems(items)
	case triggerSkill:
		items := make([]completionItem, 0, len(a.skills))
		for _, skill := range a.skills {
			if q != "" && !matchText(skill.Name, skill.Description, q) {
				continue
			}
			items = append(items, completionItem{
				Title:    skill.Name,
				Detail:   skill.Description,
				Insert:   "$" + skill.Name,
				Tag:      "skill",
				Category: "技能",
				Icon:     iconSparkles,
			})
		}
		return limitItems(items)
	case triggerModelArg:
		models := a.models()
		items := make([]completionItem, 0, len(models))
		for _, m := range models {
			if q != "" && !strings.Contains(strings.ToLower(m.Name), q) {
				continue
			}
			detail := "切换到这个模型"
			if m.Name == a.modelName() {
				detail = "当前模型"
			}
			items = append(items, completionItem{
				Title:    m.Name,
				Detail:   detail,
				Insert:   "/model " + m.Name,
				Category: "模型",
				Icon:     iconBulb,
			})
		}
		return limitItems(items)
	case triggerThinkingArg:
		levels := a.currentLevels()
		items := make([]completionItem, 0, len(levels))
		for _, level := range levels {
			if q != "" && !strings.Contains(strings.ToLower(level), q) {
				continue
			}
			items = append(items, completionItem{
				Title:    level,
				Detail:   thinkingDetail(level),
				Insert:   "/thinking " + level,
				Category: "思考",
				Icon:     thinkingIcon(level),
			})
		}
		return limitItems(items)
	case triggerFile:
		return limitItems(a.fileItems(q))
	}
	return nil
}

// thinkingDetail 解释参数列表中的一档推理强度。
func thinkingDetail(level string) string {
	switch level {
	case "简单", "低":
		return "简单思考，响应更快"
	case "中度", "中":
		return "适中思考，平衡速度与质量"
	case "深度", "高":
		return "深入思考，适合复杂任务"
	default:
		return "最高的推理强度"
	}
}

// thinkingIcon 为每档强度返回图标，与参考设计一致。
func thinkingIcon(level string) *ui.SVG {
	switch level {
	case "简单", "低":
		return iconFeather
	case "深度", "高", "极高":
		return iconBrain
	default:
		return iconBulb
	}
}

func matchText(name, detail, q string) bool {
	return strings.Contains(strings.ToLower(name), q) || strings.Contains(strings.ToLower(detail), q)
}

func limitItems(items []completionItem) []completionItem {
	if len(items) > completionLimit {
		return items[:completionLimit]
	}
	return items
}

// fileItems 过滤工作区路径，优先匹配文件名开头，其次匹配更短的路径。
func (a *app) fileItems(q string) []completionItem {
	type match struct {
		path string
		rank int
	}
	matches := make([]match, 0, len(a.files))
	for _, file := range a.files {
		lower := strings.ToLower(file)
		if q != "" && !strings.Contains(lower, q) {
			continue
		}
		rank := 2
		switch {
		case q == "":
			rank = 0
		case strings.HasPrefix(strings.ToLower(path.Base(file)), q):
			rank = 0
		case strings.HasPrefix(lower, q):
			rank = 1
		}
		matches = append(matches, match{path: file, rank: rank})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].rank != matches[j].rank {
			return matches[i].rank < matches[j].rank
		}
		if q == "" {
			return matches[i].path < matches[j].path
		}
		return len(matches[i].path) < len(matches[j].path)
	})
	items := make([]completionItem, 0, len(matches))
	for _, m := range matches {
		items = append(items, completionItem{
			Title:    m.path,
			Insert:   "@" + m.path,
			Tag:      "file",
			Category: "文件",
			Icon:     iconFile,
		})
	}
	return items
}

func (a *app) moveCompletion(delta int) {
	n := len(a.completionItems())
	if n == 0 {
		return
	}
	a.completion.index = (a.completion.index + delta + n) % n
	a.completion.open = true
}

// chooseCompletion 用高亮项替换触发词。它报告 Enter 或 Tab 是否已被消费。
func (a *app) chooseCompletion() bool {
	items := a.completionItems()
	if len(items) == 0 {
		a.dismissCompletion()
		return false
	}
	i := a.completion.index
	if i < 0 || i >= len(items) {
		i = 0
	}
	item := items[i]
	start, end := a.completion.start, a.completion.end
	if item.Insert == "/plan" {
		// Plan 模式是一种状态而非文本：该命令切换状态，并清掉已输入的词元。
		a.planMode = !a.planMode
		a.doc.Edit(func(e *richtext.Edit) {
			e.ReplaceString(start, end, "", richtext.Attributes{})
			e.Select(start, start)
		})
		a.completion = completion{}
		a.composer.Focus()
		return true
	}
	attrs := richtext.Attributes{}
	if item.Tag != "" {
		attrs.Tag = item.Tag
	}
	text := item.Insert + " "
	n := len([]rune(text))
	a.doc.Edit(func(e *richtext.Edit) {
		e.ReplaceString(start, end, text, attrs)
		e.Select(start+n, start+n)
	})
	a.completion = completion{}
	a.composer.Focus()
	return true
}

func (a *app) dismissCompletion() {
	a.completion.open = false
	if a.completion.kind != triggerNone {
		a.completion.suppressed = true
		a.completion.suppressAt = a.completion.start
	}
}

// closeCompletionForMenu 在菜单覆盖列表时隐藏它，并保持隐藏直到触发词移动。
func (a *app) closeCompletionForMenu() {
	a.completion.open = false
	if a.completion.kind != triggerNone {
		a.completion.suppressed = true
		a.completion.suppressAt = a.completion.start
	}
}

// startCompletionAtCaret 从加号菜单插入一个触发词。
func (a *app) startCompletionAtCaret(c *ui.Context, kind triggerKind) {
	anchor, caret := a.doc.Selection()
	start, end := anchor, caret
	if start > end {
		start, end = end, start
	}
	token := "$"
	if kind == triggerFile {
		token = "@"
	}
	a.doc.Edit(func(e *richtext.Edit) {
		e.ReplaceString(start, end, token, richtext.Attributes{})
		e.Select(start+1, start+1)
	})
	a.completion = completion{}
	a.scanCompletion()
	a.composer.Focus(c)
}

// completionPanel 在输入框上方显示过滤后的列表，宽度跟随所属卡片，过窄时
// 使用 640。
func (a *app) completionPanel(c *ui.Context, card ui.Element) {
	if !a.completion.open {
		return
	}
	t := c.Theme()
	wasOpen := a.completion.open
	width := card.Bounds().W
	if width < 300 {
		width = 640
	}
	panel := ui.PopoverBase(c, card, &a.completion.open, func(p ui.Element) {
		p = p.Width(width).MaxHeight(320).Padding(6).Radius(18).
			Shadow(0, 16, 40, 0, ui.RGBA(0, 0, 0, 0.4)).
			AttachTo(card, ui.AnchorTopStart, ui.AnchorBottomStart).
			AttachEdgeMargin(12).
			MarginBottom(8)
		frostPanel(p, t, 24)
		p.Children(func() {
			items := a.completionItems()
			if len(items) == 0 {
				ui.Text(c, "没有匹配项").FontSize(textSmall).TextColor(t.TextMuted).Padding(10, 8)
				return
			}
			ui.Row(c).FillWidth().Padding(2, 6).Children(func() {
				ui.Text(c, completionSection(a.completion.kind)).FontSize(textMeta).FontWeight(500).TextColor(t.TextMuted)
			})
			ui.Scroll(c).Shrink(1).Children(func() {
				for i, item := range items {
					a.completionRow(c, i, item)
				}
			})
		})
	})
	if wasOpen && panel.Dismissed() {
		a.dismissCompletion()
	}
}

// completionSection 返回列表上方分组标题的名称。
func completionSection(kind triggerKind) string {
	switch kind {
	case triggerCommand:
		return "系统命令"
	case triggerSkill:
		return "技能"
	case triggerFile:
		return "文件"
	case triggerModelArg:
		return "模型"
	case triggerThinkingArg:
		return "推理强度"
	default:
		return "建议"
	}
}

func (a *app) completionRow(c *ui.Context, i int, item completionItem) {
	t := c.Theme()
	row := ui.Row(c).Height(36).Padding(0, 8).Gap(10).Radius(10).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if i == a.completion.index {
		selectedPane(row, t)
	} else {
		row.Background(hoverTint(row, ui.Color{}, t.SurfaceHover))
	}
	row.Children(func() {
		commandRow := a.completion.kind == triggerCommand ||
			a.completion.kind == triggerModelArg ||
			a.completion.kind == triggerThinkingArg
		if commandRow {
			ui.Text(c, item.Title).FontSize(textSmall).FontWeight(500).TextColor(t.Text).
				Width(130).SingleLine().Ellipsis("…")
			ui.Text(c, item.Detail).FontSize(textMeta).TextColor(t.TextMuted).
				Grow(1).SingleLine().Ellipsis("…")
			ui.Text(c, item.Category).FontSize(textMeta).TextColor(t.TextMuted).
				Width(64).TextAlign(ui.End).SingleLine()
			return
		}
		ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() {
			if item.Icon != nil {
				appIcon(c, item.Icon, 14, t.TextMuted, row.Hovered())
			}
		})
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, item.Title).FontSize(textSmall).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…")
			if item.Detail != "" {
				ui.Text(c, item.Detail).FontSize(textMeta).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			}
		})
	})
	if i == a.completion.index {
		row.ScrollIntoView()
	}
	if row.Clicked() {
		a.completion.index = i
		a.chooseCompletion()
	}
}
