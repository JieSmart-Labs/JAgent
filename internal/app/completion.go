package app

import (
	"path"
	"sort"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui/richtext"
)

// TriggerKind 表示斜杠、美元符号或 at 符号打开的列表类型。
type TriggerKind int

const (
	TriggerNone TriggerKind = iota
	TriggerCommand
	TriggerSkill
	TriggerFile
	TriggerSession
	TriggerModelArg
	TriggerThinkingArg
	TriggerAgentArg
)

// Completion 是触发词下方列表的状态，跨帧保留。
type Completion struct {
	Kind       TriggerKind
	start, end int
	query      string
	Index      int
	suppressed bool
	suppressAt int
	Open       bool
}

// PluginTag 是 @ 补全列表里插件项的标记，用于在输入框和补全列表里区分插件、
// 子代理与文件。
const PluginTag = "Plugin"

// CompletionItem 是补全列表中的一行。
type CompletionItem struct {
	Title    string
	Detail   string
	Insert   string
	Tag      string
	Category string
	Icon     string
}

const completionLimit = 50

// scanCompletion 读取光标前的词元，并打开它对应的列表。
func (a *App) ScanCompletion() {
	anchor, caret := a.Doc.Selection()
	if anchor != caret {
		a.Completion = Completion{}
		return
	}
	text := []rune(a.Doc.Text().PlainText())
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
	kind := TriggerNone
	if len(token) > 0 {
		switch token[0] {
		case '/':
			kind = TriggerCommand
		case '$', '¥', '￥':
			kind = TriggerSkill
		case '@':
			kind = TriggerFile
		case '#':
			kind = TriggerSession
		}
	}
	if kind == TriggerNone {
		a.Completion = Completion{}
		return
	}
	a.setCompletion(kind, start, caret, string(token[1:]))
}

// setCompletion 记录触发词的区间和查询，列表变化时重置高亮行。
func (a *App) setCompletion(kind TriggerKind, start, end int, query string) {
	if a.Completion.suppressed && (start != a.Completion.suppressAt || a.Completion.Kind != kind) {
		a.Completion.suppressed = false
	}
	changed := a.Completion.Kind != kind || a.Completion.start != start || a.Completion.query != query
	a.Completion.Kind = kind
	a.Completion.start = start
	a.Completion.end = end
	a.Completion.query = query
	if changed {
		a.Completion.Index = 0
	}
	a.Completion.Open = !a.Completion.suppressed
	a.clampCompletionIndex()
}

// slashArgs 识别 /model 和 /thinking 的参数：它们从列表里取一个词，而不是
// 作为普通命令留在文本中。
func slashArgs(text []rune, caret int) (TriggerKind, string, int, bool) {
	lineStart := caret
	for lineStart > 0 && text[lineStart-1] != '\n' {
		lineStart--
	}
	line := string(text[lineStart:caret])
	commands := []struct {
		name string
		Kind TriggerKind
	}{
		{"/model", TriggerModelArg},
		{"/thinking", TriggerThinkingArg},
		{"/agent", TriggerAgentArg},
	}
	for _, cmd := range commands {
		if line != cmd.name && !strings.HasPrefix(line, cmd.name+" ") {
			continue
		}
		arg := strings.TrimSpace(strings.TrimPrefix(line, cmd.name))
		// 命令后的空格开始参数；选定参数后，末尾空格会关闭列表，出现第二个
		// 词则表示已经不在输入该命令。
		if strings.Contains(arg, " ") || (arg != "" && strings.HasSuffix(line, " ")) {
			return TriggerNone, "", 0, false
		}
		return cmd.Kind, arg, lineStart, true
	}
	return TriggerNone, "", 0, false
}

func (a *App) clampCompletionIndex() {
	n := len(a.CompletionItems())
	if n == 0 {
		a.Completion.Index = 0
		return
	}
	if a.Completion.Index < 0 {
		a.Completion.Index = 0
	}
	if a.Completion.Index >= n {
		a.Completion.Index = n - 1
	}
}

// CompletionItems 按查询过滤对应类型的列表。
func (a *App) CompletionItems() []CompletionItem {
	q := strings.ToLower(a.Completion.query)
	switch a.Completion.Kind {
	case TriggerCommand:
		items := make([]CompletionItem, 0, len(commandList))
		for _, cmd := range commandList {
			if q != "" && !matchText(cmd.Name, cmd.Description, q) {
				continue
			}
			items = append(items, CompletionItem{
				Title:    cmd.Name,
				Detail:   cmd.Description,
				Insert:   cmd.Name,
				Category: "命令",
			})
		}
		return limitItems(items)
	case TriggerSkill:
		items := make([]CompletionItem, 0, len(a.Skills))
		for _, sk := range a.Skills {
			if q != "" && !matchText(sk.Name, sk.Description, q) {
				continue
			}
			items = append(items, CompletionItem{
				Title:    sk.Name,
				Detail:   sk.Description,
				Insert:   "$" + sk.Name,
				Tag:      "Skill",
				Category: "技能",
			})
		}
		return limitItems(items)
	case TriggerModelArg:
		models := a.Models()
		items := make([]CompletionItem, 0, len(models))
		for _, m := range models {
			if q != "" && !strings.Contains(strings.ToLower(m.Name), q) {
				continue
			}
			detail := "切换到这个模型"
			if m.Name == a.ModelName() {
				detail = "当前模型"
			}
			items = append(items, CompletionItem{
				Title:    m.Name,
				Detail:   detail,
				Insert:   "/model " + m.Name,
				Category: "模型",
			})
		}
		return limitItems(items)
	case TriggerAgentArg:
		items := make([]CompletionItem, 0, len(a.Agents))
		for _, def := range a.Agents {
			if q != "" && !matchText(def.Name, def.Description, q) {
				continue
			}
			items = append(items, CompletionItem{
				Title:    def.Name,
				Detail:   def.Description,
				Insert:   "/agent " + def.Name,
				Category: "子代理",
			})
		}
		return limitItems(items)
	case TriggerThinkingArg:
		levels := a.CurrentLevels()
		items := make([]CompletionItem, 0, len(levels))
		for _, level := range levels {
			if q != "" && !strings.Contains(strings.ToLower(level), q) {
				continue
			}
			items = append(items, CompletionItem{
				Title:    level,
				Detail:   ThinkingDetail(level),
				Insert:   "/thinking " + level,
				Category: "思考",
			})
		}
		return limitItems(items)
	case TriggerFile:
		// 还没输入路径分隔符时，@ 同时提供声明了 mention 的插件与子代理名；
		// 这样用户既能 @插件、@explore，也能照旧 @internal/app/x.go 引用文件。
		if !strings.Contains(q, "/") {
			plugged := a.pluginItems(q)
			agents := a.agentItems(q)
			head := make([]CompletionItem, 0, len(plugged)+len(agents))
			head = append(head, plugged...)
			head = append(head, agents...)
			return limitItems(append(head, a.fileItems(q)...))
		}
		return limitItems(a.fileItems(q))
	case TriggerSession:
		return limitItems(a.sessionItems(q))
	}
	return nil
}

func matchText(name, detail, q string) bool {
	return strings.Contains(strings.ToLower(name), q) || strings.Contains(strings.ToLower(detail), q)
}

func limitItems(items []CompletionItem) []CompletionItem {
	if len(items) > completionLimit {
		return items[:completionLimit]
	}
	return items
}

// pluginItems 过滤在清单中声明了 mention 的可用插件，插在 @ 列表最前面，
// 让用户通过 @ 直接唤出插件列表。未声明 mention、清单非法或已停用的插件不出现。
func (a *App) pluginItems(q string) []CompletionItem {
	var items []CompletionItem
	for _, p := range a.Plugins {
		if !p.Usable() || !p.Manifest.Mention.Enabled {
			continue
		}
		mentionName := p.Manifest.MentionName()
		detail := p.Manifest.Mention.Description
		if detail == "" {
			detail = p.Manifest.Description
		}
		if q != "" &&
			!matchText(mentionName, detail, q) &&
			!matchText(p.Name, p.Manifest.SettingsDisplayTitle(), q) {
			continue
		}
		items = append(items, CompletionItem{
			Title:    mentionName,
			Detail:   detail,
			Insert:   "@" + mentionName,
			Tag:      PluginTag,
			Category: "插件",
			Icon:     p.Manifest.Mention.Icon,
		})
	}
	return items
}

// agentItems 过滤子代理名，插在 @ 列表前面，让委派先被发现。
func (a *App) agentItems(q string) []CompletionItem {
	items := make([]CompletionItem, 0, len(a.Agents))
	for _, def := range a.Agents {
		if q != "" && !matchText(def.Name, def.Description, q) {
			continue
		}
		items = append(items, CompletionItem{
			Title:    def.Name,
			Detail:   def.Description,
			Insert:   "@" + def.Name,
			Tag:      "Agent",
			Category: "子代理",
		})
	}
	return items
}

// fileItems 过滤工作区路径，优先匹配文件名开头，其次匹配更短的路径。
func (a *App) fileItems(q string) []CompletionItem {
	type match struct {
		path string
		rank int
	}
	matches := make([]match, 0, len(a.Files))
	for _, file := range a.Files {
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
	items := make([]CompletionItem, 0, len(matches))
	for _, m := range matches {
		items = append(items, CompletionItem{
			Title:    m.path,
			Insert:   "@" + m.path,
			Tag:      "file",
			Category: "文件",
		})
	}
	return items
}

func (a *App) moveCompletion(delta int) {
	n := len(a.CompletionItems())
	if n == 0 {
		return
	}
	a.Completion.Index = (a.Completion.Index + delta + n) % n
	a.Completion.Open = true
}

// ChooseCompletion 用高亮项替换触发词。它报告 Enter 或 Tab 是否已被消费。
func (a *App) ChooseCompletion() bool {
	items := a.CompletionItems()
	if len(items) == 0 {
		a.DismissCompletion()
		return false
	}
	i := a.Completion.Index
	if i < 0 || i >= len(items) {
		i = 0
	}
	item := items[i]
	start, end := a.Completion.start, a.Completion.end
	if item.Insert == "/plan" {
		// Plan 模式是一种状态而非文本：该命令切换状态，并清掉已输入的词元。
		a.PlanMode = !a.PlanMode
		a.Doc.Edit(func(e *richtext.Edit) {
			e.ReplaceString(start, end, "", richtext.Attributes{})
			e.Select(start, start)
		})
		a.Completion = Completion{}
		a.Composer.Focus()
		return true
	}
	attrs := richtext.Attributes{}
	if item.Tag != "" {
		attrs.Tag = item.Tag
	}
	// 标记只覆盖引用本身，尾随空格不带标记：标了空格之后，删掉引用时光标落在
	// 空格后面，编辑器会把空格的 Tag 继承给新输入的文字，于是普通正文被染成
	// 引用色。两段分开插入即可，光标仍停在末尾。
	ins := item.Insert
	insRunes := len([]rune(ins))
	n := insRunes + 1
	a.Doc.Edit(func(e *richtext.Edit) {
		// 先放整串，再用空属性覆盖末尾空格，避免一次插入把标记扩散到空格。
		e.ReplaceString(start, end, ins+" ", attrs)
		if attrs.Tag != "" {
			e.ReplaceString(start+insRunes, start+n, " ", richtext.Attributes{})
		}
		e.Select(start+n, start+n)
	})
	a.Completion = Completion{}
	a.Composer.Focus()
	return true
}

// DismissCompletion 关闭补全，并抑制当前触发词的再次弹出。
func (a *App) DismissCompletion() {
	a.Completion.Open = false
	if a.Completion.Kind != TriggerNone {
		a.Completion.suppressed = true
		a.Completion.suppressAt = a.Completion.start
	}
}

// CloseCompletionForMenu 在菜单覆盖列表时隐藏它，并保持隐藏直到触发词移动。
func (a *App) CloseCompletionForMenu() {
	a.Completion.Open = false
	if a.Completion.Kind != TriggerNone {
		a.Completion.suppressed = true
		a.Completion.suppressAt = a.Completion.start
	}
}

// ThinkingDetail 解释参数列表中的一档推理强度。
func ThinkingDetail(level string) string {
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
