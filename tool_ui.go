package main

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// Tool cards are how a call reads in the conversation: a quiet row that
// names what ran and what came back, and, when the user must decide, the
// buttons that let the turn continue.

// toolCard draws one call. The header opens the details; an awaiting call
// shows its approval buttons without being opened.
func (a *app) toolCard(c *ui.Context, m *chatMessage, part *chatPart) {
	call := part.Tool
	if call == nil {
		return
	}
	t := c.Theme()
	expanded := call.Expanded || call.Status == toolAwaiting
	card := ui.Column(c).FillWidth().Gap(6).Padding(8, 10).Radius(12).
		Border(1, t.Border.Alpha(0.55)).Background(t.Surface.Alpha(0.34))
	if call.Status == toolAwaiting {
		card.Border(1, ui.Hex("#f59e0b").Alpha(0.6)).Background(ui.Hex("#f59e0b").Alpha(0.12))
	}
	card.Children(func() {
		head := ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		head.Children(func() {
			appIcon(c, toolIcon(call), 13, toolTint(call, t), head.Hovered())
			ui.Text(c, toolTitle(call)).FontSize(textSmall).FontWeight(500).TextColor(t.Text).SingleLine()
			ui.Text(c, toolSummary(call)).FontSize(textSmall).TextColor(t.TextMuted).Grow(1).SingleLine().Ellipsis("…")
			a.toolStatus(c, call)
			chevron := appIcon(c, iconChevronDown, 10, t.TextMuted, head.Hovered())
			if !expanded {
				chevron.Rotate(-90)
			}
		})
		if head.Clicked() && call.Status != toolAwaiting {
			call.Expanded = !call.Expanded
			a.chatList.HoldPlace()
		}
		if call.Approval != "" && call.Status == toolAwaiting {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				appIcon(c, iconHand, 12, ui.Hex("#b45309"), false)
				ui.Text(c, call.Approval).FontSize(textMeta).TextColor(ui.Hex("#b45309")).Grow(1)
			})
		}
		if call.Status == toolAwaiting {
			a.toolApprovalRow(c, m, part)
		}
		if expanded {
			a.toolDetails(c, call)
		}
	})
}

// toolApprovalRow is the three answers a paused call offers.
func (a *app) toolApprovalRow(c *ui.Context, m *chatMessage, part *chatPart) {
	call := part.Tool
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		allow := toolChoiceButton(c, "允许一次", true, false)
		if allow.Clicked() {
			a.resolveToolApproval(m.Key, part.Round, call.StreamIndex, approvalAllow)
		}
		always := toolChoiceButton(c, "总是允许", false, false).Tooltip("本次会话内，同名工具或同一类操作不再询问")
		if always.Clicked() {
			a.resolveToolApproval(m.Key, part.Round, call.StreamIndex, approvalAlways)
		}
		deny := toolChoiceButton(c, "拒绝", false, true)
		if deny.Clicked() {
			a.resolveToolApproval(m.Key, part.Round, call.StreamIndex, approvalDeny)
		}
		ui.Spacer(c)
		ui.Text(c, "总是允许只持续到应用退出").FontSize(textMeta).TextColor(t.TextMuted).SingleLine()
	})
}

func toolChoiceButton(c *ui.Context, label string, primary, danger bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(26).Padding(0, 11).Radius(8).
		AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer)
	switch {
	case primary:
		b.Background(t.Accent.Alpha(0.16))
	case danger:
		b.Background(ui.Hex("#dc4b41").Alpha(0.12))
	}
	if b.Hovered() {
		switch {
		case primary:
			b.Background(t.Accent.Alpha(0.26))
		case danger:
			b.Background(ui.Hex("#dc4b41").Alpha(0.2))
		default:
			b.Background(t.SurfaceHover.Alpha(0.6))
		}
	}
	color := t.Text
	if danger {
		color = ui.Hex("#dc4b41")
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(textMeta).FontWeight(500).TextColor(color).SingleLine()
	})
	return b
}

// toolStatus is the right-hand state of the row.
func (a *app) toolStatus(c *ui.Context, call *toolCall) {
	t := c.Theme()
	switch call.Status {
	case toolAwaiting:
		ui.Text(c, "等待批准").FontSize(textMeta).TextColor(ui.Hex("#b45309")).SingleLine()
	case toolRunning:
		ui.Spinner(c).Size(12, 12).Label("运行中")
	case toolDone:
		appIcon(c, iconCheck, 11, ui.Hex("#2f9e68"), false)
	case toolError:
		appIcon(c, iconCircleAlert, 12, ui.Hex("#dc4b41"), false)
	case toolRejected:
		ui.Text(c, "已拒绝").FontSize(textMeta).TextColor(t.TextMuted).SingleLine()
	default:
		appIcon(c, iconLoader, 12, t.TextMuted, false)
	}
}

// toolDetails shows the arguments and the result, each as a code block,
// so a call reads the way the code it ran does.
func (a *app) toolDetails(c *ui.Context, call *toolCall) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(3).Children(func() {
		ui.Text(c, "参数").FontSize(textMeta).FontWeight(500).TextColor(t.TextMuted)
		markdown.View(c, fencedCode("json", prettyToolJSON(call.Arguments)), &a.mdTool)
	})
	if call.Result == "" {
		return
	}
	ui.Column(c).FillWidth().Gap(3).MarginTop(2).Children(func() {
		ui.Text(c, "结果").FontSize(textMeta).FontWeight(500).TextColor(t.TextMuted)
		ui.Scroll(c).FillWidth().MaxHeight(220).Children(func() {
			if call.IsError {
				// A failed call's output is the message: keep the card's
				// alarm red around it instead of reading as code.
				ui.Box(c).FillWidth().Padding(7, 9).Radius(8).
					Background(t.Surface.Alpha(0.5)).Children(func() {
					ui.Text(c, call.Result).Font("SF Mono, Menlo, monospace").FontSize(textMeta).LineHeight(1.45).
						TextColor(ui.Hex("#dc4b41")).Selectable()
				})
				return
			}
			markdown.View(c, fencedCode(toolResultLanguage(call), call.Result), &a.mdTool)
		})
	})
}

// toolResultLanguage names the language a result reads best in: JSON it
// holds as JSON, a file's text by its name, and other output as plain
// code.
func toolResultLanguage(call *toolCall) string {
	text := strings.TrimSpace(call.Result)
	if text != "" && (text[0] == '{' || text[0] == '[') && json.Valid([]byte(text)) {
		return "json"
	}
	if call.Name == "read_file" {
		if path := argString(call.Arguments, "path"); path != "" {
			if lang := editor.LanguageForText(filepath.Base(path), call.Result); lang != nil {
				return strings.ToLower(lang.Name)
			}
		}
	}
	return ""
}

// fencedCode writes code as a fenced Markdown block of lang, with a fence
// longer than any run of backticks in the code, so that code holding
// fences of its own still reads as code.
func fencedCode(lang, code string) string {
	longest, run := 0, 0
	for _, r := range code {
		if r != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	fence := strings.Repeat("`", max(3, longest+1))
	var b strings.Builder
	b.Grow(len(code) + len(fence)*2 + len(lang) + 3)
	b.WriteString(fence)
	b.WriteString(lang)
	b.WriteByte('\n')
	b.WriteString(code)
	if !strings.HasSuffix(code, "\n") {
		b.WriteByte('\n')
	}
	b.WriteString(fence)
	b.WriteByte('\n')
	return b.String()
}

// prettyToolJSON indents a call's arguments; malformed text is shown as it
// arrived, since that is what the model and the user need to see.
func prettyToolJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "{}"
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return raw
	}
	pretty, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return raw
	}
	return string(pretty)
}

// toolTitle is the verb in the row.
func toolTitle(call *toolCall) string {
	switch {
	case strings.HasPrefix(call.Name, mcpToolPrefix):
		return "MCP"
	case call.Name == "read_file":
		return "读取"
	case call.Name == "write_file":
		return "写入"
	case call.Name == "edit_file":
		return "编辑"
	case call.Name == "list_dir":
		return "列出"
	case call.Name == "glob":
		return "查找"
	case call.Name == "grep":
		return "搜索"
	case call.Name == "bash":
		return "运行命令"
	case call.Name == "fetch":
		return "抓取网页"
	case call.Name == "skill":
		return "加载技能"
	}
	return call.Name
}

// toolSummary is the quiet argument preview beside the verb.
func toolSummary(call *toolCall) string {
	switch call.Name {
	case "read_file", "write_file", "edit_file":
		return argString(call.Arguments, "path")
	case "list_dir":
		if path := argString(call.Arguments, "path"); path != "" {
			return path
		}
		return "工作区"
	case "glob":
		return argString(call.Arguments, "pattern")
	case "grep":
		pattern := argString(call.Arguments, "pattern")
		if path := argString(call.Arguments, "path"); path != "" {
			return pattern + " · " + path
		}
		return pattern
	case "bash":
		return truncateRunes(argString(call.Arguments, "command"), 90)
	case "fetch":
		return truncateRunes(argString(call.Arguments, "url"), 90)
	case "skill":
		return argString(call.Arguments, "name")
	}
	if strings.HasPrefix(call.Name, mcpToolPrefix) {
		if server, tool, ok := splitMCPToolName(call.Name); ok {
			return server + " · " + tool
		}
	}
	return ""
}

// toolIcon picks the glyph that says what kind of work this is.
func toolIcon(call *toolCall) *ui.SVG {
	switch {
	case strings.HasPrefix(call.Name, mcpToolPrefix):
		return iconBlocks
	case call.Name == "bash":
		return iconTerminal
	case call.Name == "skill":
		return iconSparkles
	case call.Name == "list_dir":
		return iconFolder
	case call.Name == "write_file", call.Name == "edit_file":
		return iconFileLines
	}
	return iconFile
}

// toolTint colors a tool's icon by its state.
func toolTint(call *toolCall, t *ui.Theme) ui.Color {
	switch call.Status {
	case toolError, toolRejected:
		return ui.Hex("#dc4b41")
	case toolAwaiting:
		return ui.Hex("#b45309")
	case toolDone:
		return ui.Hex("#2f9e68")
	}
	return t.TextMuted
}
