package chat

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"jagent/internal/app"
	"jagent/internal/textutil"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// chatRow 让消息在输入卡的宽度内居中。
func ChatRow(a *app.App, c *ui.Context, m *app.ChatMessage) {
	ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(768).Children(func() {
			switch m.Role {
			case app.ChatUser:
				userMessage(a, c, m)
			case app.ChatLocal:
				localMessage(a, c, m)
			default:
				assistantMessage(a, c, m)
			}
		})
	})
}

// userMessage 是右侧的气泡，下方带有复制与编辑操作。
func userMessage(a *app.App, c *ui.Context, m *app.ChatMessage) {
	t := c.Theme()
	tint := float32(0.22)
	if !t.Dark {
		tint = 0.20
	}
	ui.Row(c).FillWidth().Children(func() {
		ui.Spacer(c)
		ui.Column(c).MaxWidth(560).Children(func() {
			ui.Text(c, m.Text).FontSize(kit.TextBody).LineHeight(1.5).TextColor(t.Text).
				Padding(9, 14).Radius(18).
				Background(t.Surface.Mix(t.Accent, tint).Alpha(0.88)).
				Border(1, t.Accent.Alpha(0.18)).
				Selectable()
			ui.Row(c).FillWidth().Justify(ui.End).Gap(2).MarginTop(2).Children(func() {
				copyAction(a, c, m)
				editAction(a, c, m)
			})
		})
	})
}

// copyAction 复制消息文本，并短暂显示确认。复制与勾选两个图标叠在一起，
// 用缩放、淡入淡出和模糊互相切换，而不是瞬间换图。
func copyAction(a *app.App, c *ui.Context, m *app.ChatMessage) {
	t := c.Theme()
	copied := a.CopiedKey == m.Key && a.Now.Before(a.CopiedAt)
	label := "复制"
	if copied {
		label = "已复制"
		c.After(200 * time.Millisecond)
	}
	b := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(6).
		AlignItems(ui.Center).Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.45)))
	target := float32(0)
	if copied {
		target = 1
	}
	swap := target
	if kit.MotionEnabled {
		swap = b.Animate("copy-swap", target, 220*time.Millisecond)
	}
	color := t.TextMuted
	if b.Hovered() {
		color = t.Text
	}
	b.Children(func() {
		box := ui.Box(c).Size(13, 13)
		box.Children(func() {
			copyLayer := ui.Box(c).Absolute().Left(0).Top(0).Size(13, 13).
				Opacity(1 - swap)
			copyLayer.Children(func() {
				kit.AppIcon(c, kit.IconCopy, 13, color, b.Hovered())
			})
			checkLayer := ui.Box(c).Absolute().Left(0).Top(0).Size(13, 13).
				Opacity(swap).Scale(0.25+0.75*swap, 0.25+0.75*swap).
				TransformOrigin(6.5, 6.5).Blur((1 - swap) * 4)
			checkLayer.Children(func() {
				kit.AppIcon(c, kit.IconCheck, 13, color, b.Hovered())
			})
		})
	})
	b = kit.PressFeedback(b)
	if b.Clicked() {
		a.CopyText(m.Text)
		a.CopiedKey = m.Key
		a.CopiedAt = a.Now.Add(1200 * time.Millisecond)
		c.After(200 * time.Millisecond)
	}
}

// editAction 把消息重新载入输入卡。回复进行中禁用编辑，避免把正在回复
// 的对话从底下抽走。
func editAction(a *app.App, c *ui.Context, m *app.ChatMessage) {
	b := chatIconAction(c, kit.IconPencil, "编辑", !a.Busy)
	if b.Clicked() {
		a.BeginEdit(m)
	}
}

// chatIconAction 是气泡下方安静的图标按钮；label 同时用于提示与无障碍。
func chatIconAction(c *ui.Context, icon *ui.SVG, label string, enabled bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(6).
		AlignItems(ui.Center).Label(label).Tooltip(label).Cursor(ui.CursorPointer).Disabled(!enabled)
	b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.45)))
	color := t.TextMuted
	switch {
	case !enabled:
		color = t.TextMuted.Alpha(0.45)
	case b.Hovered():
		color = t.Text
	}
	b.Children(func() {
		kit.AppIcon(c, icon, 13, color, enabled && b.Hovered())
	})
	return kit.PressFeedback(b)
}

// assistantMessage 是模型的回合：上方是思考过程，然后按顺序渲染各部分，
// 不画气泡，让页面直接展示回复本身。
func assistantMessage(a *app.App, c *ui.Context, m *app.ChatMessage) {
	t := c.Theme()
	m.EnsureParts()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if strings.TrimSpace(m.Thinking) != "" {
			thinkingBlock(a, c, m)
		}
		// 最后一个文本部分仍在流式输出，更早的轮次都已定型。
		lastText := -1
		for i := range m.Parts {
			if m.Parts[i].Kind == app.PartText {
				lastText = i
			}
		}
		for i := range m.Parts {
			part := &m.Parts[i]
			switch part.Kind {
			case app.PartThinking, app.PartRaw:
				continue
			case app.PartText:
				if part.Text == "" {
					continue
				}
				if m.Status == app.ChatStreaming && i == lastText {
					markdown.Stream(c, part.Text, &a.Md)
				} else {
					markdown.View(c, part.Text, &a.Md)
				}
			case app.PartTool:
				if part.Tool != nil {
					toolCard(a, c, m, part)
				}
			}
		}
		switch {
		case m.Status == app.ChatFailed:
			errorLine(a, c, m.Error)
		case m.Status == app.ChatStreaming && m.Text == "" && len(m.Parts) == 0:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(14, 14).Label("正在生成回复")
				ui.Text(c, "正在生成回复").FontSize(kit.TextSmall).TextColor(t.TextMuted)
			})
		case m.Status == app.ChatStopped && m.Text == "" && len(m.Parts) == 0:
			ui.Text(c, "已停止").FontSize(kit.TextSmall).TextColor(t.TextMuted)
		}
	})
}

// localMessage 是应用在会话里的提示，例如斜杠命令打印的帮助。它不属于
// 模型的历史。
func localMessage(a *app.App, c *ui.Context, m *app.ChatMessage) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			kit.AppIcon(c, kit.IconTerminal, 12, t.TextMuted, false)
			ui.Text(c, "命令").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted)
		})
		if m.Text != "" {
			if m.Status == app.ChatStreaming {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(12, 12).Label("处理中")
					ui.Text(c, m.Text).FontSize(kit.TextSmall).TextColor(t.TextMuted)
				})
			} else {
				markdown.View(c, m.Text, &a.Md)
			}
		}
		if m.Status == app.ChatFailed && m.Error != "" {
			errorLine(a, c, m.Error)
		}
	})
}

// thinkingBlock 是回复背后的推理：一个可折叠标题，展开后是比正文更低调
// 的文本，左侧用线条标识。
func thinkingBlock(a *app.App, c *ui.Context, m *app.ChatMessage) {
	t := c.Theme()
	head := ui.ButtonBase(c).Height(24).Padding(0, 4).Gap(5).Radius(6).
		AlignItems(ui.Center).AlignSelf(ui.Start).Label("思考过程").Cursor(ui.CursorPointer)
	if head.Hovered() {
		head.Background(t.SurfaceHover.Alpha(0.4))
	}
	head.Children(func() {
		chevron := kit.AppIcon(c, kit.IconChevronDown, 11, t.TextMuted, head.Hovered())
		if !m.ThinkingOpen {
			chevron.Rotate(-90)
		}
		ui.Text(c, "思考过程").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted).SingleLine()
		if thinkingLive(m) {
			ui.Spinner(c).Size(11, 11).Label("正在思考")
		}
	})
	if head.Clicked() {
		m.ThinkingOpen = !m.ThinkingOpen
		a.ChatList.HoldPlace()
	}
	if !m.ThinkingOpen {
		return
	}
	ui.Box(c).FillWidth().Padding(0, 0, 0, 10).
		BorderWidth(0, 0, 0, 2).BorderColor(t.Border.Alpha(0.7)).
		MarginTop(2).Children(func() {
		ui.Text(c, m.Thinking).FontSize(kit.TextSmall).LineHeight(1.5).
			TextColor(t.TextMuted).Selectable()
	})
}

// thinkingLive 报告模型此刻是否正在推理：它最后写入的是思考部分，且回复
// 仍在流式输出。
func thinkingLive(m *app.ChatMessage) bool {
	if m.Status != app.ChatStreaming || len(m.Parts) == 0 {
		return false
	}
	return m.Parts[len(m.Parts)-1].Kind == app.PartThinking
}

// errorLine 展示失败或空回复，使用上下文圆环将满时的红色。
func errorLine(a *app.App, c *ui.Context, message string) {
	if strings.TrimSpace(message) == "" {
		message = "请求失败"
	}
	color := ui.Hex("#dc4b41")
	ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Start).Children(func() {
		kit.AppIcon(c, kit.IconCircleAlert, 14, color, false).MarginTop(2)
		ui.Text(c, message).FontSize(kit.TextSmall).TextColor(color).Grow(1)
	})
}

// chatErrorBanner 提示数据库不可用；对话仍在内存中可用，但下次启动不会
// 恢复。
func ChatErrorBanner(a *app.App, c *ui.Context) {
	ui.Row(c).FillWidth().Justify(ui.Center).MarginBottom(8).Children(func() {
		ui.Row(c).FillWidth().MaxWidth(768).Gap(7).AlignItems(ui.Center).
			Padding(8, 12).Radius(kit.RadiusCard).Background(ui.RGBA(220, 75, 65, 0.10)).Children(func() {
			kit.AppIcon(c, kit.IconCircleAlert, 14, ui.Hex("#dc4b41"), false)
			ui.Text(c, "对话存储不可用："+a.ChatError).FontSize(kit.TextMeta).
				TextColor(ui.Hex("#dc4b41")).Grow(1)
		})
	})
}

// toolCard 绘制一次调用。标题行可展开详情；等待批准的调用无需展开就会
// 显示审批按钮。
func toolCard(a *app.App, c *ui.Context, m *app.ChatMessage, part *app.ChatPart) {
	call := part.Tool
	if call == nil {
		return
	}
	t := c.Theme()
	expanded := call.Expanded || call.Status == app.ToolAwaiting
	card := ui.Column(c).FillWidth().Gap(6).Padding(8, 10).Radius(kit.RadiusCard).
		Border(1, t.Border.Alpha(0.55)).Background(t.Surface.Alpha(0.34))
	if call.Status == app.ToolAwaiting {
		card.Border(1, ui.Hex("#f59e0b").Alpha(0.6)).Background(ui.Hex("#f59e0b").Alpha(0.12))
	}
	card.Children(func() {
		head := ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		head.Children(func() {
			kit.AppIcon(c, toolIcon(call), 13, toolTint(call, t), head.Hovered())
			ui.Text(c, toolTitle(call)).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).SingleLine()
			ui.Text(c, toolSummary(call)).FontSize(kit.TextSmall).TextColor(t.TextMuted).Grow(1).SingleLine().Ellipsis("…")
			toolStatusView(a, c, call)
			chevron := kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, head.Hovered())
			if !expanded {
				chevron.Rotate(-90)
			}
		})
		if head.Clicked() && call.Status != app.ToolAwaiting {
			call.Expanded = !call.Expanded
			a.ChatList.HoldPlace()
		}
		if call.Approval != "" && call.Status == app.ToolAwaiting {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				kit.AppIcon(c, kit.IconHand, 12, ui.Hex("#b45309"), false)
				ui.Text(c, call.Approval).FontSize(kit.TextMeta).TextColor(ui.Hex("#b45309")).Grow(1)
			})
		}
		if call.Status == app.ToolAwaiting {
			toolApprovalRow(a, c, m, part)
		}
		if expanded {
			toolDetails(a, c, call)
		}
	})
}

// toolApprovalRow 是暂停中的调用提供的三个答复。
func toolApprovalRow(a *app.App, c *ui.Context, m *app.ChatMessage, part *app.ChatPart) {
	call := part.Tool
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		allow := toolChoiceButton(c, "允许一次", true, false)
		if allow.Clicked() {
			a.ResolveToolApproval(m.Key, part.Round, call.StreamIndex, app.ApprovalAllow)
		}
		always := toolChoiceButton(c, "总是允许", false, false).Tooltip("本次会话内，同名工具或同一类操作不再询问")
		if always.Clicked() {
			a.ResolveToolApproval(m.Key, part.Round, call.StreamIndex, app.ApprovalAlways)
		}
		deny := toolChoiceButton(c, "拒绝", false, true)
		if deny.Clicked() {
			a.ResolveToolApproval(m.Key, part.Round, call.StreamIndex, app.ApprovalDeny)
		}
		ui.Spacer(c)
		ui.Text(c, "总是允许只持续到应用退出").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
	})
}
func toolChoiceButton(c *ui.Context, label string, primary, danger bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(26).Padding(0, 11).Radius(8).
		AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer)
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(0.6)
	switch {
	case primary:
		base, hover = t.Accent.Alpha(0.16), t.Accent.Alpha(0.26)
	case danger:
		base, hover = ui.Hex("#dc4b41").Alpha(0.12), ui.Hex("#dc4b41").Alpha(0.2)
	}
	b.Background(kit.HoverTint(b, base, hover))
	color := t.Text
	if danger {
		color = ui.Hex("#dc4b41")
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(kit.TextMeta).FontWeight(500).TextColor(color).SingleLine()
	})
	return kit.PressFeedback(b)
}

// ToolStatus 绘制行右侧的状态。
func toolStatusView(a *app.App, c *ui.Context, call *app.ToolCall) {
	t := c.Theme()
	switch call.Status {
	case app.ToolAwaiting:
		ui.Text(c, "等待批准").FontSize(kit.TextMeta).TextColor(ui.Hex("#b45309")).SingleLine()
	case app.ToolRunning:
		ui.Spinner(c).Size(12, 12).Label("运行中")
	case app.ToolDone:
		kit.AppIcon(c, kit.IconCheck, 11, ui.Hex("#2f9e68"), false)
	case app.ToolError:
		kit.AppIcon(c, kit.IconCircleAlert, 12, ui.Hex("#dc4b41"), false)
	case app.ToolRejected:
		ui.Text(c, "已拒绝").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
	default:
		kit.AppIcon(c, kit.IconLoader, 12, t.TextMuted, false)
	}
}

// toolDetails 显示参数和结果，各自作为代码块，让调用的读法与它运行的代码
// 一致；错误结果改为红色文本块。
func toolDetails(a *app.App, c *ui.Context, call *app.ToolCall) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(3).Children(func() {
		ui.Text(c, "参数").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted)
		markdown.View(c, fencedCode("json", prettyToolJSON(call.Arguments)), &a.MdTool)
	})
	if call.Result == "" {
		return
	}
	ui.Column(c).FillWidth().Gap(3).MarginTop(2).Children(func() {
		ui.Text(c, "结果").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted)
		ui.Scroll(c).FillWidth().MaxHeight(220).Children(func() {
			if call.IsError {
				// 失败调用的输出就是消息本身：保持卡片周围的警示红，
				// 而不是把它当作代码来读。
				ui.Box(c).FillWidth().Padding(7, 9).Radius(8).
					Background(t.Surface.Alpha(0.5)).Children(func() {
					ui.Text(c, call.Result).Font("SF Mono, Menlo, monospace").FontSize(kit.TextMeta).LineHeight(1.45).
						TextColor(ui.Hex("#dc4b41")).Selectable()
				})
				return
			}
			markdown.View(c, fencedCode(toolResultLanguage(call), call.Result), &a.MdTool)
		})
	})
}

// toolResultLanguage 返回结果最易读的语言：JSON 按 JSON 处理，read_file 的
// 文本按文件名判断，其他输出按普通代码处理。
func toolResultLanguage(call *app.ToolCall) string {
	text := strings.TrimSpace(call.Result)
	if text != "" && (text[0] == '{' || text[0] == '[') && json.Valid([]byte(text)) {
		return "json"
	}
	if call.Name == "read_file" {
		if path := app.ArgString(call.Arguments, "path"); path != "" {
			if lang := editor.LanguageForText(filepath.Base(path), call.Result); lang != nil {
				return strings.ToLower(lang.Name)
			}
		}
	}
	return ""
}

// fencedCode 把代码写成 lang 语言的围栏 Markdown 块，围栏比代码中最长的
// 反引号串更长，使自身含围栏的代码仍能按代码显示。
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

// prettyToolJSON 缩进一次调用的参数；格式错误的文本按原样显示，因为模型和
// 用户都需要看到它本来的样子。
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

// toolTitle 返回行中的动作词。
func toolTitle(call *app.ToolCall) string {
	switch {
	case strings.HasPrefix(call.Name, app.McpToolPrefix):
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
	case call.Name == "Skill":
		return "加载技能"
	}
	return call.Name
}

// toolSummary 返回动作词旁的参数预览。
func toolSummary(call *app.ToolCall) string {
	switch call.Name {
	case "read_file", "write_file", "edit_file":
		return app.ArgString(call.Arguments, "path")
	case "list_dir":
		if path := app.ArgString(call.Arguments, "path"); path != "" {
			return path
		}
		return "工作区"
	case "glob":
		return app.ArgString(call.Arguments, "pattern")
	case "grep":
		pattern := app.ArgString(call.Arguments, "pattern")
		if path := app.ArgString(call.Arguments, "path"); path != "" {
			return pattern + " · " + path
		}
		return pattern
	case "bash":
		return textutil.TruncateRunes(app.ArgString(call.Arguments, "command"), 90)
	case "fetch":
		return textutil.TruncateRunes(app.ArgString(call.Arguments, "url"), 90)
	case "Skill":
		return app.ArgString(call.Arguments, "name")
	}
	if strings.HasPrefix(call.Name, app.McpToolPrefix) {
		if server, tool, ok := app.SplitMCPToolName(call.Name); ok {
			return server + " · " + tool
		}
	}
	return ""
}

// toolIcon 选择表示这类工作的图标。
func toolIcon(call *app.ToolCall) *ui.SVG {
	switch {
	case strings.HasPrefix(call.Name, app.McpToolPrefix):
		return kit.IconBlocks
	case call.Name == "bash":
		return kit.IconTerminal
	case call.Name == "Skill":
		return kit.IconSparkles
	case call.Name == "list_dir":
		return kit.IconFolder
	case call.Name == "write_file", call.Name == "edit_file":
		return kit.IconFileLines
	}
	return kit.IconFile
}

// toolTint 按工具状态为其图标着色。
func toolTint(call *app.ToolCall, t *ui.Theme) ui.Color {
	switch call.Status {
	case app.ToolError, app.ToolRejected:
		return ui.Hex("#dc4b41")
	case app.ToolAwaiting:
		return ui.Hex("#b45309")
	case app.ToolDone:
		return ui.Hex("#2f9e68")
	}
	return t.TextMuted
}

// chatView 是输入卡上方的轮次列表。回复流式输出时它跟随末尾，直到用户
// 向上滚动。
func View(a *app.App, c *ui.Context) {
	a.EnsureMarkdownTheme(c.Theme())
	a.ChatList.Key = func(i int) any { return a.Chat.Messages[i].Key }
	a.ChatList.FollowEnd = true
	a.ChatList.FollowAnimation = &ui.Smooth
	ui.List(c, &a.ChatList, len(a.Chat.Messages), func(i int) {
		ChatRow(a, c, a.Chat.Messages[i])
	}).Grow(1).Padding(12, 0).Gap(20).Justify(ui.End)
}
