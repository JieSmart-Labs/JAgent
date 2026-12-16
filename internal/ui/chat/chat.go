package chat

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"jagent/internal/app"
	"jagent/internal/textutil"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// chat 包内的悬停薄膜档位。同一个包内同类元素取同一档，跨包不强行统一：
// 安静的小文字按钮（复制、编辑）用 0.45，与 kit.ChatAction 一致；审批这类
// 需要一眼看见的胶囊按钮用 0.6。
const (
	hoverMuted  float32 = 0.45 // 复制、编辑这类安静的小文字按钮
	hoverAction float32 = 0.6  // 审批答复这类需要看清的胶囊按钮
)

// chatRow 让消息在输入卡的宽度内居中。
func ChatRow(a *app.App, c *ui.Context, m *app.ChatMessage) {
	ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(768).Children(func() {
			switch {
			case m.Role == app.ChatUser && m.Source == "agent":
				agentReport(a, c, m)
			case m.Role == app.ChatUser && m.Source == "agent-intervention":
				localMessage(a, c, m)
			case m.Role == app.ChatUser && strings.HasPrefix(m.Source, "plugin:"):
				pluginMessage(a, c, m)
			case m.Role == app.ChatUser:
				userMessage(a, c, m)
			case m.Role == app.ChatLocal:
				localMessage(a, c, m)
			default:
				assistantMessage(a, c, m)
			}
		})
	})
}

// userMessage 是右侧的气泡，下方带有复制与编辑操作。带 @文件、$技能、
// #会话、/命令 的消息用富文本渲染，让引用保持与输入框一致的胶囊；其余
// 消息仍走普通文本，行高与换行行为不变。
func userMessage(a *app.App, c *ui.Context, m *app.ChatMessage) {
	t := c.Theme()
	ui.Row(c).FillWidth().Children(func() {
		ui.Spacer(c)
		ui.Column(c).MaxWidth(560).Children(func() {
			if m.Source == "call" {
				ui.Row(c).FillWidth().Justify(ui.End).Gap(4).AlignItems(ui.Center).MarginBottom(3).Children(func() {
					kit.AppIcon(c, kit.IconPhone, 11, t.TextMuted, false)
					ui.Text(c, "语音").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
				})
			}
			userBubble(a, c, m)
		})
	})
}

// pluginMessage 是插件经 sessions/send 写进会话的消息。带状态前缀的走状态
// 卡（pluginStatusCard），其余按用户气泡渲染，只在气泡上方加一行来源标注。
func pluginMessage(a *app.App, c *ui.Context, m *app.ChatMessage) {
	if status, body, ok := splitPluginStatus(m.Text); ok {
		pluginStatusCard(a, c, m, status, body)
		return
	}
	t := c.Theme()
	name := strings.TrimPrefix(m.Source, "plugin:")
	ui.Row(c).FillWidth().Children(func() {
		ui.Spacer(c)
		ui.Column(c).MaxWidth(560).Children(func() {
			ui.Row(c).FillWidth().Justify(ui.End).MarginBottom(3).Children(func() {
				ui.Text(c, "来自插件 "+name).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
			})
			userBubble(a, c, m)
		})
	})
}

// 插件状态卡的状态前缀。插件在正文第一行写这三者之一，宿主据此选图标与文字
// 颜色；没有前缀的消息按普通插件消息渲染。
const (
	pluginStatusRunning = "[进行中]"
	pluginStatusDone    = "[完成]"
	pluginStatusFailed  = "[失败]"
)

// splitPluginStatus 拆出状态前缀与剩余正文。返回 ok=false 表示这条消息不是
// 状态卡，调用方按普通插件消息处理。
func splitPluginStatus(text string) (status, body string, ok bool) {
	trimmed := strings.TrimSpace(text)
	for _, candidate := range []string{pluginStatusRunning, pluginStatusDone, pluginStatusFailed} {
		if strings.HasPrefix(trimmed, candidate) {
			return candidate, strings.TrimSpace(strings.TrimPrefix(trimmed, candidate)), true
		}
	}
	return "", "", false
}

// pluginStatusCard 是插件写入的进度状态：一行瘦卡，左侧图标，中间是状态文字
// 与正文，正文里的 http(s) 地址画成可点链接。它不画复制与编辑按钮——这条
// 记录由插件两阶段改写，用户手动编辑会与插件的更新打架。
//
// 材质与圆角对齐同列的 workSegment 与 agentReport：浅 Surface 底、细边、
// kit.RadiusCard，不带浮层投影。它嵌在对话流里，不是浮在别的内容之上，套
// 浮层阴影会把它读成一张弹出来的卡片，与上下两张工作卡割裂。
func pluginStatusCard(a *app.App, c *ui.Context, m *app.ChatMessage, status, body string) {
	t := c.Theme()
	icon, tone := kit.IconLoader, t.TextMuted
	label := "生成中"
	switch status {
	case pluginStatusDone:
		icon, tone, label = kit.IconCircleCheck, t.Accent, "已完成"
	case pluginStatusFailed:
		icon, tone, label = kit.IconCircleAlert, t.Danger, "失败"
	}
	name := strings.TrimPrefix(m.Source, "plugin:")

	card := ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).
		Padding(9, 12).Radius(kit.RadiusCard).
		Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.22))
	card.Children(func() {
		if status == pluginStatusRunning {
			ui.Spinner(c).Size(13, 13).Label(label)
		} else {
			kit.AppIcon(c, icon, 14, tone, false)
		}
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(kit.TextMeta).FontWeight(500).TextColor(tone)
				ui.Text(c, "来自插件 "+name).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
			})
			pluginStatusBody(c, body, tone)
		})
	})
}

// pluginStatusBody 把正文画成一行：其中的 http(s) 地址单独拆成可点链接，
// 其余是灰字说明。没有链接时就是一行普通文字。
func pluginStatusBody(c *ui.Context, body string, tone ui.Color) {
	t := c.Theme()
	if body == "" {
		return
	}
	plain, link := splitFirstURL(body)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		if plain != "" {
			ui.Text(c, plain).FontSize(kit.TextSmall).TextColor(t.TextMuted).SingleLine()
		}
		if link != "" {
			ui.Link(c, link, link).FontSize(kit.TextSmall).TextColor(tone)
		}
	})
}

// splitFirstURL 把正文拆成「链接前的一段」与「第一个 http(s) 地址」。链接之后
// 的内容丢弃：状态卡只留一行，链接放最后最醒目。没有链接时整段都是 plain。
func splitFirstURL(text string) (plain, link string) {
	trimmed := strings.TrimSpace(text)
	for _, prefix := range []string{"https://", "http://"} {
		if i := strings.Index(trimmed, prefix); i >= 0 {
			plain = strings.TrimSpace(strings.TrimRight(trimmed[:i], " ··:"))
			rest := trimmed[i:]
			// 地址在第一个空白处结束，后面的说明不画。
			if j := strings.IndexAny(rest, " \t\n"); j > 0 {
				rest = rest[:j]
			}
			return plain, strings.TrimRight(rest, "。，、）)】」")
		}
	}
	return trimmed, ""
}

// userBubbleTint 是用户气泡的底色：页面底色混一档品牌玫瑰。比例按原先那对
// 硬编码色号（亮 #f2e3ea、暗 #452c38）反推：亮色 0.14、暗色 0.22，混出来的
// 颜色与旧值基本重合。取主题色派生而不是写死色号，品牌色或外观换掉时气泡
// 跟着走，不会留在旧色上。
func userBubbleTint(t *ui.Theme) ui.Color {
	ratio := float32(0.14)
	if t.Dark {
		ratio = 0.22
	}
	return t.Background.Mix(kit.BrandAccent(t), ratio)
}

// userBubble 画用户消息的气泡本体：图片、文字与下方的复制/编辑操作。
func userBubble(a *app.App, c *ui.Context, m *app.ChatMessage) {
	t := c.Theme()
	background := userBubbleTint(t)
	border := t.Accent.Alpha(0.12)
	if t.Dark {
		border = t.Accent.Alpha(0.16)
	}
	titles := a.SessionTitles()
	if len(m.Images) > 0 {
		ui.Row(c).Wrap().Gap(6).Justify(ui.End).Children(func() {
			for _, img := range m.Images {
				messageImage(a, c, img, t)
			}
		})
	}
	if text := strings.TrimSpace(m.Text); text != "" {
		// 带图时文字是图片的说明，铺在图片下面并留一点间距；没有图时它就是
		// 气泡本体。两条路共用同一段渲染：文字里有引用时都要画胶囊。
		caption := len(m.Images) > 0
		bubbleText(c, t, m.Text, titles, background, border, caption)
	}
	ui.Row(c).FillWidth().Justify(ui.End).Gap(2).MarginTop(2).Children(func() {
		copyAction(a, c, m)
		editAction(a, c, m)
	})
}

// bubbleText 画气泡里的一段文字：含 @文件、$技能、#会话、/命令 时走富文本，
// 让引用与输入框一样显示成胶囊；没有引用时走普通文本，行高与换行行为不变。
// caption 为真时这段文字是图片的说明，与图片之间留一点间距。
func bubbleText(c *ui.Context, t *ui.Theme, text string, titles []string, background, border ui.Color, caption bool) {
	hasMention := kit.HasMention(text, titles)
	var el ui.Element
	if hasMention {
		el = ui.RichText(c, kit.MentionSpans(t, text, titles)...)
	} else {
		el = ui.Text(c, text).TextColor(t.Text)
	}
	el.FontSize(kit.TextBody).LineHeight(1.5).
		Padding(9, 14).Radius(kit.RadiusBubble).
		Background(background.Alpha(0.94)).
		Border(1, border).
		Selectable()
	if caption {
		el.MarginTop(6)
	}
	if hasMention {
		// 会话引用画成「气泡 + 标题」：文本里那格是占位空格，图标由内联
		// 对象的位置画上去，与输入框里看到的一致。
		el.DrawObjects(func(p *ui.Painter, _ int, r ui.Rect) {
			p.Image(kit.IconImage(kit.IconMessageSquareDot, kit.MentionColor(t, textutil.TokenSession)), r, ui.Contain)
		})
	}
}

// messageImageMaxSide 是气泡里单张图片的最长边。图片按原比例缩放，但不超过
// 这个尺寸，截图的细节仍看得清。
const messageImageMaxSide = 320

// messageImage 画气泡里的一张图：圆角裁切、细边，右上角没有移除钮——发出去
// 的消息不可再改图。解不出位图时画一个等尺寸的占位方块并写明原因。
func messageImage(a *app.App, c *ui.Context, img app.Image, t *ui.Theme) {
	src := a.MessageImage(img)
	w, h := float32(messageImageMaxSide), float32(messageImageMaxSide)
	if src != nil {
		iw, ih := ui.ImageSize(src)
		if iw > 0 && ih > 0 {
			scale := messageImageMaxSide / max(iw, ih)
			if scale > 1 {
				scale = 1
			}
			w, h = iw*scale, ih*scale
		}
	}
	box := ui.Box(c).Size(w, h).Radius(kit.RadiusCard).Clip().
		Border(1, t.Border.Alpha(0.5))
	box.Children(func() {
		if src == nil {
			ui.Box(c).Fill().Background(t.SurfaceHover.Alpha(0.6)).Center().Children(func() {
				kit.AppIcon(c, kit.IconFileImage, 20, t.TextMuted, box.Hovered())
			})
			return
		}
		ui.Image(c, src).Fill().Fit(ui.Cover)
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
	b := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(kit.RadiusChip).
		AlignItems(ui.Center).Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(hoverMuted)))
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
func chatIconAction(c *ui.Context, icon kit.Icon, label string, enabled bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(kit.RadiusChip).
		AlignItems(ui.Center).Label(label).Tooltip(label).Cursor(ui.CursorPointer).Disabled(!enabled)
	b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(hoverMuted)))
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

// assistantMessage 是模型的回合：工作过程按段折叠，正文直接铺在段落之间。
// 一个回合里，被工具或思考隔开的每段叙述都是独立正文块；每段工作过程是
// 一张自己的折叠卡，因此一次长任务会出现多条摘要行。
func assistantMessage(a *app.App, c *ui.Context, m *app.ChatMessage) {
	m.EnsureParts()
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		if m.Source == "call" {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				kit.AppIcon(c, kit.IconPhone, 11, t.TextMuted, false)
				ui.Text(c, "语音").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
			})
		}
		lastText := -1
		for i := range m.Parts {
			if m.Parts[i].Kind == app.PartText && strings.TrimSpace(m.Parts[i].Text) != "" {
				lastText = i
			}
		}
		// work 记录当前工作段的片段下标；遇到正文就 flush 成一张折叠卡。
		var work []int
		flush := func() {
			if len(work) == 0 {
				return
			}
			workSegment(a, c, m, work)
			work = nil
		}
		for i := range m.Parts {
			part := &m.Parts[i]
			switch part.Kind {
			case app.PartText:
				if strings.TrimSpace(part.Text) == "" {
					continue
				}
				flush()
				if m.Status == app.ChatStreaming && i == lastText {
					markdown.Stream(c, part.Text, &a.Md)
				} else {
					markdown.View(c, part.Text, &a.Md)
				}
			case app.PartThinking:
				if part.Redacted || strings.TrimSpace(part.Text) == "" {
					continue
				}
				work = append(work, i)
			case app.PartTool:
				if part.Tool != nil {
					work = append(work, i)
				}
			}
		}
		flush()
		switch {
		case m.Status == app.ChatFailed:
			errorLine(a, c, m.Error)
		case m.Status == app.ChatStreaming && !m.HasVisibleContent():
			workingStatus(a, c)
		case m.Status == app.ChatStopped && !m.HasVisibleContent():
			ui.Text(c, "已停止").FontSize(kit.TextSmall).TextColor(c.Theme().TextMuted)
		}
		// 生成速率固定在消息最底部一行：流式中显示实时估算，结束后显示
		// 这一轮的平均值。没有起点或内容时整行不出现。
		streamRateLine(a, c, m)
	})
}

// streamRateLine 画消息底部的生成速率。流式中它每帧重算并请求下一帧，
// 数字才跟得上；结束后不再刷新，读的是这一轮的真实平均值。
func streamRateLine(a *app.App, c *ui.Context, m *app.ChatMessage) {
	rate, ok := m.StreamRate(a.Now)
	if !ok {
		return
	}
	t := c.Theme()
	live := m.Status == app.ChatStreaming
	if live {
		// 每帧重算：速率随时间变化，靠下一帧刷新才是有生气的数字。
		c.After(120 * time.Millisecond)
	}
	ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).MarginTop(2).Children(func() {
		label := fmt.Sprintf("%.1f tok/s", rate)
		if rate >= 100 {
			label = fmt.Sprintf("%.0f tok/s", rate)
		}
		ui.Text(c, label).FontSize(kit.TextMeta).
			TextColor(t.TextMuted.Alpha(0.75)).SingleLine()
		ui.Text(c, "·").FontSize(kit.TextMeta).TextColor(t.TextMuted.Alpha(0.45)).SingleLine()
		if live {
			ui.Text(c, "生成中").FontSize(kit.TextMeta).TextColor(t.TextMuted.Alpha(0.75)).SingleLine()
		} else if out := m.Usage.OutputTokens; out > 0 {
			ui.Text(c, fmt.Sprintf("%d tok", out)).FontSize(kit.TextMeta).
				TextColor(t.TextMuted.Alpha(0.75)).SingleLine()
		}
	})
}

// workSegment 绘制一段工作过程：收起时一行状态，展开后按产生顺序列出这段
// 里的思考与工具。段用它首个片段的下标记住展开状态；段内有等待批准的
// 工具时强制展开。
func workSegment(a *app.App, c *ui.Context, m *app.ChatMessage, keys []int) {
	t := c.Theme()
	at := keys[0]
	awaiting := segmentAwaiting(m, keys)
	expanded := m.WorkExpanded(at) || awaiting
	card := ui.Column(c).FillWidth().Gap(4).Padding(6, 10).Radius(kit.RadiusCard).
		Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.22))
	// 段里只有一段思考时，思考行本身就是这张卡的头：再套一层折叠会让
	// 「点开看这次思考」变成点两次。
	if idx := soleThinking(m, keys); idx >= 0 {
		card.Children(func() {
			thinkingRow(a, c, m, idx, m.Parts[idx].Text)
		})
		return
	}
	card.Children(func() {
		// 段头是一枚可折叠的按钮：读屏读出「展开/收起工作过程」与摘要，
		// 展开状态由 Expanded 告诉辅助技术。头行是叶子角色，内层图标与
		// 滚动文字不再各自成节点，名字由标签统一给出。
		head := ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Cursor(ui.CursorPointer).
			Role(ui.RoleButton).Expanded(expanded)
		// 有工具等批准时段头强制展开、点它不收，名字就不说「收起」，
		// 只说这一段在做什么。
		action := toggleAction(expanded, "工作过程")
		if awaiting {
			action = "工作过程"
		}
		summary, _ := segmentLabel(m, keys)
		head.Label(toggleLabel(action, summary))
		head.Children(func() {
			icon, tint := segmentStatusIcon(m, keys, t)
			kit.AppIcon(c, icon, 13, tint, head.Hovered())
			growSegmentHead(c, a, m, keys, expanded, t, head)
			if live := segmentLive(m, keys); live && m.Status == app.ChatStreaming {
				ui.Spinner(c).Size(11, 11).Label("进行中")
			}
			chevron := kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, head.Hovered())
			if !expanded {
				chevron.Rotate(-90)
			}
		})
		if head.Clicked() && !awaiting {
			m.SetWorkOpen(at, !expanded)
			a.ChatList.HoldPlace()
		}
		if !expanded {
			return
		}
		for _, i := range keys {
			part := &m.Parts[i]
			switch part.Kind {
			case app.PartThinking:
				thinkingRow(a, c, m, i, part.Text)
			case app.PartTool:
				toolRow(a, c, m, i, part)
			}
		}
	})
}

// toggleAction 返回折叠头的动作词：收起时是「展开 X」，展开后是「收起 X」。
// 读屏读「展开工作过程」，而不是「工作过程展开按钮」。
func toggleAction(expanded bool, what string) string {
	if expanded {
		return "收起" + what
	}
	return "展开" + what
}

// toggleLabel 把动作词与摘要合成折叠头的无障碍名。没有摘要时只用动作词，
// 名字仍能表达点击会发生什么。
func toggleLabel(action, summary string) string {
	if summary == "" {
		return action
	}
	return action + "，" + summary
}

// soleThinking 报告本段是否只有一段思考，是则返回它的下标，否则 -1。
func soleThinking(m *app.ChatMessage, keys []int) int {
	if len(keys) != 1 {
		return -1
	}
	if m.Parts[keys[0]].Kind != app.PartThinking {
		return -1
	}
	return keys[0]
}

// growSegmentHead 把段的头行文字填进去：收起时是最新一句思考或统计摘要，
// 展开时是「工作过程」与统计。流式中思考还在增长时，收起态用滚动的一行
// 展示最新一句，让「它正在想什么」始终可见。
func growSegmentHead(c *ui.Context, a *app.App, m *app.ChatMessage, keys []int, expanded bool, t *ui.Theme, head ui.Element) {
	if latest := segmentLatestThinking(m, keys); latest != "" && !expanded {
		ui.Text(c, "思考").FontSize(kit.TextSmall).FontWeight(500).
			TextColor(t.TextMuted).Shrink(0)
		kit.RollingText(c, fmt.Sprintf("seg-%d-%d", m.Key, keys[0]), latest,
			kit.TextSmall, t.TextMuted)
		return
	}
	label, _ := segmentLabel(m, keys)
	ui.Text(c, label).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.TextMuted).
		Grow(1).SingleLine().Ellipsis("…")
}

// segmentAwaiting 报告本段是否有工具在等用户批准。
func segmentAwaiting(m *app.ChatMessage, keys []int) bool {
	for _, i := range keys {
		if part := &m.Parts[i]; part.Kind == app.PartTool && part.Tool != nil && part.Tool.Status == app.ToolAwaiting {
			return true
		}
	}
	return false
}

// segmentLive 报告本段是否仍可能产生新内容：流式中且没有结束的统计。
func segmentLive(m *app.ChatMessage, keys []int) bool {
	return m.Status == app.ChatStreaming && len(keys) > 0
}

// segmentLatestThinking 返回本段最后一段非空思考的单行摘要；没有思考时
// 为空。取最后一行，因为思考是逐段增长的，最新的一句在末尾。
func segmentLatestThinking(m *app.ChatMessage, keys []int) string {
	for k := len(keys) - 1; k >= 0; k-- {
		part := &m.Parts[keys[k]]
		if part.Kind != app.PartThinking || part.Redacted {
			continue
		}
		if line := lastNonEmptyLine(part.Text); line != "" {
			return line
		}
	}
	return ""
}

// lastNonEmptyLine 取文本最后一行非空内容。
func lastNonEmptyLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// segmentLabel 返回收起态的一行状态：流式中显示最新动作，结束后显示本段的
// 统计摘要。
func segmentLabel(m *app.ChatMessage, keys []int) (string, bool) {
	if m.Status != app.ChatStreaming {
		return segmentSummary(m, keys), false
	}
	for k := len(keys) - 1; k >= 0; k-- {
		part := &m.Parts[keys[k]]
		switch part.Kind {
		case app.PartThinking:
			if strings.TrimSpace(part.Text) != "" {
				return "正在思考", true
			}
		case app.PartTool:
			if part.Tool == nil {
				continue
			}
			switch part.Tool.Status {
			case app.ToolAwaiting:
				return "等待批准：" + toolHeadline(part.Tool), true
			case app.ToolPending, app.ToolRunning:
				return "正在" + toolHeadline(part.Tool), true
			default:
				return "正在继续", true
			}
		}
	}
	return "正在继续", true
}

// segmentStatusIcon 选择段头左侧的图标与颜色。
func segmentStatusIcon(m *app.ChatMessage, keys []int, t *ui.Theme) (kit.Icon, ui.Color) {
	switch {
	case segmentAwaiting(m, keys):
		return kit.IconHand, t.Warning
	case m.Status == app.ChatStreaming && segmentThinkingLive(m, keys):
		return kit.IconBrain, t.TextMuted
	case m.Status == app.ChatStreaming:
		return kit.IconLoader, t.TextMuted
	default:
		return kit.IconListCheck, t.TextMuted
	}
}

// segmentThinkingLive 报告本段最后写入的片段是否仍是思考。
func segmentThinkingLive(m *app.ChatMessage, keys []int) bool {
	if m.Status != app.ChatStreaming || len(keys) == 0 {
		return false
	}
	return m.Parts[keys[len(keys)-1]].Kind == app.PartThinking
}

// segmentSummary 返回本段的统计摘要，例如「已执行 4 个命令」。
func segmentSummary(m *app.ChatMessage, keys []int) string {
	var read, exec, write, skill, mcp, delegated, other int
	for _, i := range keys {
		part := &m.Parts[i]
		if part.Kind != app.PartTool || part.Tool == nil {
			continue
		}
		switch {
		case strings.HasPrefix(part.Tool.Name, app.McpToolPrefix):
			mcp++
		case part.Tool.Name == "bash":
			exec++
		case part.Tool.Name == "read_file", part.Tool.Name == "list_dir", part.Tool.Name == "glob", part.Tool.Name == "grep":
			read++
		case part.Tool.Name == "write_file", part.Tool.Name == "edit_file":
			write++
		case part.Tool.Name == "skill":
			skill++
		case part.Tool.Name == "task":
			delegated++
		default:
			other++
		}
	}
	var parts []string
	if read > 0 {
		parts = append(parts, fmt.Sprintf("已查阅 %d 项", read))
	}
	if exec > 0 {
		parts = append(parts, fmt.Sprintf("已执行 %d 个命令", exec))
	}
	if write > 0 {
		parts = append(parts, fmt.Sprintf("已修改 %d 个文件", write))
	}
	if skill > 0 {
		parts = append(parts, fmt.Sprintf("已加载 %d 个技能", skill))
	}
	if mcp > 0 {
		parts = append(parts, fmt.Sprintf("已调用 %d 个 MCP 工具", mcp))
	}
	if delegated > 0 {
		parts = append(parts, fmt.Sprintf("已委派 %d 个子代理", delegated))
	}
	if other > 0 {
		parts = append(parts, fmt.Sprintf("已执行 %d 个工具", other))
	}
	if len(parts) == 0 {
		if len(keys) > 0 && m.Parts[keys[0]].Kind == app.PartThinking {
			return "思考"
		}
		return "已完成"
	}
	return strings.Join(parts, "，")
}

// subagentLine 是 task 工具在对话里的一行：子代理身份、任务标题与运行
// 状态。它不铺卡片，也不在这里展开过程——点这一行在右栏开一个只读的
// 子代理标签页，过程、步骤与结论都在那里看。等待批准的调用仍要在这里
// 就地给答复，因为审批不能等用户去开标签。
func subagentLine(a *app.App, c *ui.Context, call *app.ToolCall) {
	t := c.Theme()
	sub := a.SubagentByID(call.ChildID)
	name := agentNameOf(call)
	title := app.ArgString(call.Arguments, "description")
	if title == "" {
		title = "子任务"
	}
	pending := sub != nil && sub.Pending != nil
	openable := call.ChildID != ""

	ui.Column(c).FillWidth().Children(func() {
		// 可开的子代理行是按钮：名字是子代理与任务标题，读屏另外说明「在
		// 右栏查看」。行内没有别的控件，叶子角色不会吞掉任何可点元素。
		head := ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Padding(2, 4).
			Radius(kit.RadiusField).Cursor(ui.CursorPointer)
		if openable {
			head.Background(kit.HoverFilmTint(head, t, ui.Color{}))
			head.Tooltip("在右栏查看子代理过程")
			head.Role(ui.RoleButton).Label(name + "：" + title + "，在右栏查看")
		}
		head.Children(func() {
			kit.AppIcon(c, kit.IconSparkles, 13, subagentTint(sub, call, t), head.Hovered())
			ui.Text(c, name).FontSize(kit.TextSmall).FontWeight(600).
				TextColor(t.Accent).SingleLine().Shrink(0)
			ui.Text(c, title).FontSize(kit.TextSmall).TextColor(t.Text).
				SingleLine().Ellipsis("…").Grow(1)
			subagentStateView(c, sub, call)
			if openable {
				chevron := kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, head.Hovered())
				chevron.Rotate(-90)
			}
		})
		if openable && head.Clicked() {
			a.OpenSubagent(call.ChildID)
		}
		if pending {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(3).Children(func() {
				kit.AppIcon(c, kit.IconHand, 12, t.Warning, false)
				ui.Text(c, "子代理需要批准："+sub.Pending.Detail).
					FontSize(kit.TextMeta).TextColor(t.Warning).Grow(1).SingleLine().Ellipsis("…")
			})
			subagentApprovalRow(a, c, sub)
		}
	})
}

// agentNameOf 读卡片上显示的子代理名：优先运行状态，其次工具结果里的说明。
func agentNameOf(call *app.ToolCall) string {
	if name := app.ArgString(call.Arguments, "agent"); name != "" {
		return name
	}
	return "general"
}

// subagentTint 给卡片图标上色。
func subagentTint(sub *app.Subagent, call *app.ToolCall, t *ui.Theme) ui.Color {
	if sub != nil {
		switch sub.Status {
		case app.SubagentFailed:
			return t.Danger
		case app.SubagentDone:
			return t.Success
		case app.SubagentWaiting:
			return t.Warning
		}
	}
	if call.IsError {
		return t.Danger
	}
	return t.TextMuted
}

// subagentStateView 画卡片右侧的状态。
func subagentStateView(c *ui.Context, sub *app.Subagent, call *app.ToolCall) {
	t := c.Theme()
	if sub == nil {
		if call.Status == app.ToolError {
			kit.AppIcon(c, kit.IconCircleAlert, 12, t.Danger, false)
			return
		}
		kit.AppIcon(c, kit.IconCheck, 11, t.Success, false)
		return
	}
	switch sub.Status {
	case app.SubagentStarting, app.SubagentRunning:
		ui.Spinner(c).Size(12, 12).Label("子代理运行中")
	case app.SubagentWaiting:
		ui.Text(c, "等待批准").FontSize(kit.TextMeta).TextColor(t.Warning).SingleLine()
	case app.SubagentDone:
		kit.AppIcon(c, kit.IconCheck, 11, t.Success, false)
	case app.SubagentFailed:
		kit.AppIcon(c, kit.IconCircleAlert, 12, t.Danger, false)
	case app.SubagentStopped:
		ui.Text(c, "已停止").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
	}
}

// subagentApprovalRow 是子代理待批准时的三个答复，走与主会话相同的入口。
func subagentApprovalRow(a *app.App, c *ui.Context, sub *app.Subagent) {
	if sub == nil || sub.Pending == nil {
		return
	}
	p := sub.Pending
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		if allow := toolChoiceButton(c, "允许一次", true, false); allow.Clicked() {
			a.ResolveSubagentApproval(sub.ConvID, p.Round, p.Index, app.ApprovalAllow)
		}
		if always := toolChoiceButton(c, "总是允许", false, false); always.Clicked() {
			a.ResolveSubagentApproval(sub.ConvID, p.Round, p.Index, app.ApprovalAlways)
		}
		if deny := toolChoiceButton(c, "拒绝", false, true); deny.Clicked() {
			a.ResolveSubagentApproval(sub.ConvID, p.Round, p.Index, app.ApprovalDeny)
		}
		ui.Spacer(c)
	})
}

// agentReport 是子代理结论回到主会话后的卡片。它不是用户的气泡：用淡色
// 卡片、前缀子代理名，并可直接跳进它的会话。
func agentReport(a *app.App, c *ui.Context, m *app.ChatMessage) {
	t := c.Theme()
	body := stripReportHeader(m.Text)
	ui.Row(c).FillWidth().Justify(ui.Start).Children(func() {
		ui.Column(c).MaxWidth(720).FillWidth().Gap(6).Padding(9, 12).Radius(kit.RadiusCard).
			Border(1, t.Accent.Alpha(0.22)).Background(t.Accent.Alpha(0.06)).Children(func() {
			head := ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center)
			head.Children(func() {
				kit.AppIcon(c, kit.IconSparkles, 13, t.Accent, head.Hovered())
				ui.Text(c, "子代理 · "+m.AgentName).FontSize(kit.TextMeta).FontWeight(600).
					TextColor(t.Accent).SingleLine()
				ui.Spacer(c)
				if m.AgentConvID != "" {
					if open := toolChoiceButton(c, "查看过程", false, false); open.Clicked() {
						a.OpenSubagent(m.AgentConvID)
					}
				}
			})
			markdown.View(c, strings.TrimSpace(body), &a.Md)
		})
	})
}

// stripReportHeader 剥掉 deliverReport 写在正文外层的「【子代理 x 汇报】」行与
// `<subagent-report ...>...</subagent-report>` 防注入包装，使卡片内 Markdown 正常渲染。
func stripReportHeader(text string) string {
	s := strings.TrimSpace(text)
	if strings.HasPrefix(s, "【子代理 ") {
		if i := strings.Index(s, "\n\n"); i >= 0 {
			s = strings.TrimSpace(s[i+2:])
		}
	}
	if strings.HasPrefix(s, "<subagent-report") {
		if closeOpen := strings.IndexByte(s, '>'); closeOpen >= 0 {
			s = strings.TrimSpace(s[closeOpen+1:])
			s = strings.TrimSpace(strings.TrimSuffix(s, "</subagent-report>"))
		}
	}
	return s
}

// thinkingRow 是工作过程里的一段思考：折叠时是「思考」标签加一行滚动的
// 最新推理，点开后是完整正文。左侧竖线标识它属于过程而不是回答。
func thinkingRow(a *app.App, c *ui.Context, m *app.ChatMessage, at int, text string) {
	t := c.Theme()
	expanded := m.ThinkingExpanded(at)
	box := ui.Box(c).FillWidth().Padding(0, 0, 0, 10).
		BorderWidth(0, 0, 0, 2).BorderColor(t.Border.Alpha(0.7)).MarginTop(2)
	box.Children(func() {
		ui.Column(c).FillWidth().Gap(3).Padding(0, 0, 0, 8).Children(func() {
			// 思考头同样是可折叠按钮：读屏读「展开思考过程」，展开状态由
			// Expanded 给出；头行是叶子角色，滚动预览不再单独成节点。
			head := ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				Role(ui.RoleButton).Label(toggleAction(expanded, "思考过程")).Expanded(expanded)
			head.Children(func() {
				kit.AppIcon(c, kit.IconBrain, 11, t.TextMuted, head.Hovered())
				ui.Text(c, "思考").FontSize(kit.TextMeta).FontWeight(500).
					TextColor(t.TextMuted).Shrink(0)
				if expanded {
					ui.Spacer(c)
				} else {
					// 折叠时滚动展示最新一句，让「它正在想什么」始终可见。
					kit.RollingText(c, fmt.Sprintf("think-%d-%d", m.Key, at),
						lastNonEmptyLine(text), kit.TextMeta, t.TextMuted)
				}
				chevron := kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, head.Hovered())
				if !expanded {
					chevron.Rotate(-90)
				}
			})
			if head.Clicked() {
				m.SetThinkingOpen(at, !expanded)
				a.ChatList.HoldPlace()
			}
			if expanded {
				ui.Text(c, text).FontSize(kit.TextSmall).LineHeight(1.5).
					TextColor(t.TextMuted).Selectable()
			}
		})
	})
}

// workingPhrases 是发送后、模型第一个片段到达前轮播的工作状态。句子只
// 影响观感，不携带真实进度，因此按固定顺序轮播而不是随机。
var workingPhrases = []string{
	"先搓搓手，准备开工",
	"正在看看项目里有什么",
	"给代码量个体温",
	"先把光标放到该在的位置",
	"正在读，读完就动手",
	"思路正在排队过安检",
	"这段逻辑有点绕，正在解",
	"工具箱打开，找件顺手的",
	"把线索拼一拼",
	"快好了，就差最后一块",
}

// workingLineEvery 是一句文案停留的时长；换句的上下滑动本身交给
// kit.RollingText（其时长取 kit.MotionHover 的两倍）。
const workingLineEvery = 2400 * time.Millisecond

// workingStatus 绘制发送后、首个片段到达前的工作状态：转圈加一句上下轮播
// 的文案。轮播由 kit.RollingText 承担（单行视口里旧句上移、新句从下移入），
// 换句节奏由 workingLineEvery 驱动，到点时请求重绘。
func workingStatus(a *app.App, c *ui.Context) {
	t := c.Theme()
	now := a.Now
	if a.WorkLineAt.IsZero() {
		a.WorkLineAt = now
	} else if now.Sub(a.WorkLineAt) >= workingLineEvery {
		a.WorkLine = (a.WorkLine + 1) % len(workingPhrases)
		a.WorkLineAt = now
	}
	line := workingPhrases[a.WorkLine%len(workingPhrases)]
	if elapsed := now.Sub(a.WorkLineAt); elapsed < workingLineEvery {
		c.After(workingLineEvery - elapsed)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Spinner(c).Size(14, 14).Label("正在工作")
		kit.RollingText(c, "work-status", line, kit.TextSmall, t.TextMuted)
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

// thinkingLive 报告模型此刻是否正在推理：它最后写入的是思考部分，且回复
// 仍在流式输出。
func thinkingLive(m *app.ChatMessage) bool {
	if m.Status != app.ChatStreaming || len(m.Parts) == 0 {
		return false
	}
	return m.Parts[len(m.Parts)-1].Kind == app.PartThinking
}

// errorLine 展示失败或空回复，使用主题的危险色。
func errorLine(a *app.App, c *ui.Context, message string) {
	if strings.TrimSpace(message) == "" {
		message = "请求失败"
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Start).Children(func() {
		kit.AppIcon(c, kit.IconCircleAlert, 14, t.Danger, false).MarginTop(2)
		ui.Text(c, message).FontSize(kit.TextSmall).TextColor(t.Danger).Grow(1)
	})
}

// ChatErrorBanner 提示数据库不可用；对话仍在内存中可用，但下次启动不会
// 恢复。
func ChatErrorBanner(a *app.App, c *ui.Context) {
	ui.Row(c).FillWidth().Justify(ui.Center).MarginBottom(8).Children(func() {
		ui.Box(c).MaxWidth(768).Children(func() {
			kit.Callout(c, kit.ToneDanger, kit.IconCircleAlert, "对话存储不可用："+a.ChatError)
		})
	})
}

// FaultBanner 提示一次被 recover 的后台崩溃：本轮已中止，但应用还能继续用。
// 它比 ChatErrorBanner 多一个关闭钮，因为故障可能只发生一次，看完即可收起。
func FaultBanner(a *app.App, c *ui.Context) {
	ui.Row(c).FillWidth().Justify(ui.Center).MarginBottom(8).Children(func() {
		ui.Box(c).MaxWidth(768).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
				kit.Callout(c, kit.ToneDanger, kit.IconCircleAlert, "后台出错："+a.Fault).Grow(1)
				close := kit.IconButtonKeyed(c, "fault-dismiss", kit.IconX, 20, 5, "关闭提示")
				if close.Clicked() {
					a.Fault = ""
				}
			})
		})
	})
}

// toolRow 是工作过程里的一个工具调用：收起时只有动作名称与状态，展开后
// 才显示具体命令、差异与结果。等待批准的调用强制展开并给出审批按钮。
func toolRow(a *app.App, c *ui.Context, m *app.ChatMessage, index int, part *app.ChatPart) {
	call := part.Tool
	if call == nil {
		return
	}
	if call.Name == "task" {
		subagentLine(a, c, call)
		return
	}
	t := c.Theme()
	expanded := call.Expanded || call.Status == app.ToolAwaiting
	row := ui.Column(c).FillWidth().Gap(4)
	if call.Status == app.ToolAwaiting {
		row.Padding(4, 6).Radius(kit.RadiusField).
			Background(t.Warning.Alpha(0.10))
	}
	// opened 记住这一帧是否点了路径按钮：嵌套按钮的点击会一路冒泡到行，
	// 这里据此跳过展开/折叠，避免「点开文件」顺带把工具行也翻开。
	opened := false
	row.Children(func() {
		// 工具卡头不给 Role 只给 Label：头行里套着「打开 xxx」按钮与状态
		// 文本，按钮与列表项等是叶子角色，给头行加 Button 会让内层按钮从
		// 无障碍树里消失（ARIA 的 leaf role 规则）。只给 Label 时头行按
		// 规则成为带名字的分组，内层按钮仍在树里，读屏也能读出这一行是
		// 哪个工具。Expanded 是纯状态，不改变角色，仍然可给。
		head := ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Cursor(ui.CursorPointer).
			Expanded(expanded)
		pq := a.PendingQuestionFor(m.Key, part.Round, call.StreamIndex)
		if call.Status == app.ToolAwaiting {
			if pq != nil {
				head.Label("工具调用，" + toolHeadline(call) + "，等待回答")
			} else {
				head.Label("工具调用，" + toolHeadline(call) + "，等待批准")
			}
		} else {
			head.Label(toggleAction(expanded, "工具详情") + "，" + toolHeadline(call))
		}
		head.Children(func() {
			kit.AppIcon(c, toolIcon(call), 13, toolTint(call, t), head.Hovered())
			if toolFilePath(call) != "" {
				// 有文件对象的调用：路径本身是可点按钮，点它到右栏看这次
				// 改动的差异或文件内容；行内其余区域仍是展开/折叠。
				opened = toolHeadlineRow(a, c, call, head.Hovered())
			} else {
				ui.Text(c, toolHeadline(call)).FontSize(kit.TextSmall).TextColor(t.Text).Grow(1).SingleLine()
			}
			toolStatusView(a, c, call)
			chevron := kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, head.Hovered())
			if !expanded {
				chevron.Rotate(-90)
			}
		})
		if head.Clicked() && !opened && call.Status != app.ToolAwaiting {
			call.Expanded = !call.Expanded
			a.ChatList.HoldPlace()
		}
		if call.Status == app.ToolAwaiting && pq != nil {
			toolQuestionCard(a, c, m, part, pq)
		} else {
			if call.Approval != "" && call.Status == app.ToolAwaiting {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					kit.AppIcon(c, kit.IconHand, 12, t.Warning, false)
					ui.Text(c, call.Approval).FontSize(kit.TextMeta).TextColor(t.Warning).Grow(1)
				})
			}
			if call.Status == app.ToolAwaiting {
				toolApprovalRow(a, c, m, part)
			}
			if expanded {
				toolDetails(a, c, m, index, part)
			}
		}
	})
}

// toolQuestionCard 按分步向导渲染 ask_user 的结构化提问卡：逐题作答，
// 全部问题完成后进入最后一页「额外补充」，再提交给模型。
func toolQuestionCard(a *app.App, c *ui.Context, m *app.ChatMessage, part *app.ChatPart, pq *app.PendingQuestion) {
	call := part.Tool
	t := c.Theme()
	cardKey := app.ToolApprovalKey(m.Key, part.Round, call.StreamIndex)
	total := pq.TotalSteps()
	ui.Column(c).FillWidth().Gap(10).Padding(4, 2).Children(func() {
		// 顶部步骤指示条：显示当前进度与最后一页「额外补充」。
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			stepLabel := fmt.Sprintf("第 %d / %d 步", pq.Step+1, total)
			if pq.IsExtraStep() {
				stepLabel += " · 额外补充"
			}
			ui.Text(c, stepLabel).FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Accent).SingleLine()
			ui.Spacer(c)
			ui.Text(c, fmt.Sprintf("共 %d 题 + 额外补充", len(pq.Questions))).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
		})

		if !pq.IsExtraStep() {
			qi := pq.Step
			q := pq.Questions[qi]
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					if q.Header != "" {
						ui.Box(c).Padding(1, 6).Radius(kit.RadiusMicro).Background(t.Accent.Alpha(0.14)).Children(func() {
							ui.Text(c, q.Header).FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Accent).SingleLine()
						})
					}
					title := q.Question
					if len(pq.Questions) > 1 {
						title = fmt.Sprintf("%d. %s", qi+1, q.Question)
					}
					ui.Text(c, title).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).Grow(1)
					if q.MultiSelect {
						ui.Text(c, "可多选").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
					}
				})
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for oi, opt := range q.Options {
						selected := pq.Selected[qi][oi]
						btn := ui.ButtonBase(c.Key(fmt.Sprintf("ask:%s:%d:%d", cardKey, qi, oi))).
							FillWidth().Padding(6, 10).Radius(kit.RadiusField).
							AlignItems(ui.Start).Cursor(ui.CursorPointer).Label(opt.Label)
						base, hover := t.Surface.Alpha(0.45), t.SurfaceHover.Alpha(hoverAction)
						if selected {
							base, hover = t.Accent.Alpha(0.16), t.Accent.Alpha(0.24)
							btn.Border(1, t.Accent.Alpha(0.75))
						} else {
							btn.Border(1, t.Border.Alpha(0.55))
						}
						btn.Background(kit.HoverTint(btn, base, hover))
						btn.Children(func() {
							ui.Column(c).FillWidth().Gap(2).Children(func() {
								ui.Text(c, opt.Label).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text)
								if opt.Description != "" {
									ui.Text(c, opt.Description).FontSize(kit.TextMeta).TextColor(t.TextMuted)
								}
							})
						})
						if kit.PressFeedback(btn).Clicked() {
							a.ToggleQuestionOption(m.Key, part.Round, call.StreamIndex, qi, oi)
						}
					}
				})
				kit.ConfigInputCompact(c, fmt.Sprintf("ask-custom:%s:%d", cardKey, qi), "自定义回答", "其他补充或直接输入本题想法…", &pq.Custom[qi])
			})
		} else {
			// 最后一步：回顾前序问题答案 + 填写「额外补充」后提交。
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Box(c).FillWidth().Padding(7, 9).Radius(kit.RadiusField).
					Background(t.Surface.Alpha(0.4)).Border(1, t.Border.Alpha(0.45)).Children(func() {
					ui.Column(c).FillWidth().Gap(4).Children(func() {
						ui.Text(c, "已选回答").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted)
						for qi, q := range pq.Questions {
							preview := app.QuestionAnswerPreview(pq, qi)
							ui.Text(c, fmt.Sprintf("%d. %s → %s", qi+1, q.Question, preview)).
								FontSize(kit.TextMeta).TextColor(t.Text)
						}
					})
				})
				ui.Text(c, "额外补充（可选）").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text)
				kit.ConfigInputCompact(c, fmt.Sprintf("ask-extra:%s", cardKey), "额外补充", "还有其他要求、约束或背景？留空可直接提交…", &pq.Extra)
			})
		}

		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			if pq.Step > 0 {
				prev := toolChoiceButton(c, "上一步", false, false)
				if prev.Clicked() {
					a.PrevQuestionStep(m.Key, part.Round, call.StreamIndex)
				}
			}
			if !pq.IsExtraStep() {
				canNext := app.CanAdvanceQuestion(pq)
				nextLabel := "下一步"
				if pq.Step == len(pq.Questions)-1 {
					nextLabel = "下一步：额外补充"
				}
				next := kit.ConfigButton(c, nextLabel, kit.ConfigPrimary, !canNext)
				if canNext && next.Clicked() {
					a.NextQuestionStep(m.Key, part.Round, call.StreamIndex)
				}
			} else {
				ready := app.CanSubmitQuestion(pq)
				submit := kit.ConfigButton(c, "提交回答", kit.ConfigPrimary, !ready)
				if ready && submit.Clicked() {
					a.SubmitQuestionAnswer(m.Key, part.Round, call.StreamIndex)
				}
			}
			skip := toolChoiceButton(c, "跳过", false, false)
			if skip.Clicked() {
				a.CancelQuestion(m.Key, part.Round, call.StreamIndex)
			}
			ui.Spacer(c)
			if !pq.IsExtraStep() && !app.CanAdvanceQuestion(pq) {
				ui.Text(c, "请先选择或输入本题回答").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
			}
		})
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
	b := ui.ButtonBase(c).Height(26).Padding(0, 11).Radius(kit.RadiusField).
		AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer)
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(hoverAction)
	switch {
	case primary:
		base, hover = t.Accent.Alpha(0.16), t.Accent.Alpha(0.26)
	case danger:
		base, hover = t.Danger.Alpha(0.12), t.Danger.Alpha(0.2)
	}
	b.Background(kit.HoverTint(b, base, hover))
	color := t.Text
	if danger {
		color = t.Danger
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
		statusText := "等待批准"
		if call.Name == "ask_user" {
			statusText = "等待回答"
		}
		ui.Text(c, statusText).FontSize(kit.TextMeta).TextColor(t.Warning).SingleLine()
	case app.ToolRunning:
		ui.Spinner(c).Size(12, 12).Label("运行中")
	case app.ToolDone:
		kit.AppIcon(c, kit.IconCheck, 11, t.Success, false)
	case app.ToolError:
		kit.AppIcon(c, kit.IconCircleAlert, 12, t.Danger, false)
	case app.ToolRejected:
		ui.Text(c, "已拒绝").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
	default:
		kit.AppIcon(c, kit.IconLoader, 12, t.TextMuted, false)
	}
}

// toolDetails 显示展开后的调用：文件类工具先给差异，其他工具给参数；
// 结果统一放在最后，错误结果改为红色文本块。
func toolDetails(a *app.App, c *ui.Context, m *app.ChatMessage, index int, part *app.ChatPart) {
	call := part.Tool
	t := c.Theme()
	if call.DiffOld != "" || call.DiffNew != "" {
		ui.Column(c).FillWidth().Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "差异").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted).Grow(1)
				// 差异区也能点：展开的卡片里不必先收起再点标题。
				if path := toolFilePath(call); path != "" {
					if open := kit.ChatAction(c, "在右栏打开", true); open.Clicked() {
						a.OpenRailFileAt(path, call.DiffOld, call.DiffNew)
					}
				}
			})
			ui.Scroll(c).FillWidth().MaxHeight(260).Children(func() {
				editor.DiffView(c, diffState(a, m, index, part)).FillWidth()
			})
		})
	} else if call.Name == "bash" {
		// 命令本身才是这一步的内容：展开后按 $ 提示符读，和终端一致。
		if command := strings.TrimSpace(app.ArgString(call.Arguments, "command")); command != "" {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				markdown.View(c, fencedCode("sh", "$ "+command), &a.MdTool)
			})
		}
	} else {
		ui.Column(c).FillWidth().Gap(3).Children(func() {
			ui.Text(c, "参数").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted)
			markdown.View(c, fencedCode("json", prettyToolJSON(call.Arguments)), &a.MdTool)
		})
	}
	if call.Result == "" {
		return
	}
	ui.Column(c).FillWidth().Gap(3).MarginTop(2).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "结果").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted).Grow(1)
			// 读取类调用没有差异可看，结果标题行给一个直接读正文的入口。
			if path := toolFilePath(call); path != "" && call.DiffOld == "" && call.DiffNew == "" {
				if open := kit.ChatAction(c, "在右栏打开", true); open.Clicked() {
					a.OpenRailFileAt(path, "", "")
				}
			}
		})
		ui.Scroll(c).FillWidth().MaxHeight(220).Children(func() {
			if call.IsError {
				// 失败调用的输出就是消息本身：保持卡片周围的警示红，
				// 而不是把它当作代码来读。
				ui.Box(c).FillWidth().Padding(7, 9).Radius(kit.RadiusField).
					Background(t.Surface.Alpha(0.5)).Children(func() {
					ui.Text(c, call.Result).Font("SF Mono, Menlo, monospace").FontSize(kit.TextMeta).LineHeight(1.45).
						TextColor(t.Danger).Selectable()
				})
				return
			}
			markdown.View(c, fencedCode(toolResultLanguage(call), call.Result), &a.MdTool)
		})
	})
}

// diffState 返回一张工具卡缓存的差异视图：首次展开时按写入前后的文本
// 建立缓冲区；构造与右栏共用 app.NewDiffState。key 用消息、轮次与片段
// 下标，避免流内索引在重新加载后归零造成串台。
func diffState(a *app.App, m *app.ChatMessage, index int, part *app.ChatPart) *editor.DiffState {
	key := [3]int{m.Key, part.Round, index}
	if st := a.Diffs[key]; st != nil {
		return st
	}
	call := part.Tool
	st := app.NewDiffState(app.ArgString(call.Arguments, "path"), call.DiffOld, call.DiffNew)
	if a.Diffs == nil {
		a.Diffs = make(map[[3]int]*editor.DiffState)
	}
	a.Diffs[key] = st
	return st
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
	case strings.HasPrefix(call.Name, app.PluginToolPrefix):
		return "插件"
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
	case call.Name == "task":
		return "委派子代理"
	case call.Name == "agent":
		return "子代理"
	case call.Name == "ask_user":
		return "提问"
	}
	return call.Name
}

// toolHeadline 返回一次调用的标题：动作加对象，收起时足以看懂这一步做了
// 什么；完整命令、参数与输出仍留在展开后。
func toolHeadline(call *app.ToolCall) string {
	action := toolTitle(call)
	switch call.Name {
	case "read_file", "write_file", "edit_file", "list_dir":
		if path := app.ArgString(call.Arguments, "path"); path != "" {
			return action + " " + textutil.TruncateRunes(path, 48)
		}
		if call.Name == "list_dir" {
			return action + " 工作区"
		}
	case "glob", "grep":
		if pattern := app.ArgString(call.Arguments, "pattern"); pattern != "" {
			return action + " " + textutil.TruncateRunes(pattern, 40)
		}
	case "bash":
		if title := strings.TrimSpace(app.ArgString(call.Arguments, "description")); title != "" {
			return textutil.TruncateRunes(title, 40)
		}
		if command := strings.TrimSpace(app.ArgString(call.Arguments, "command")); command != "" {
			return textutil.CommandTitle(command)
		}
	case "fetch":
		if url := app.ArgString(call.Arguments, "url"); url != "" {
			return action + " " + textutil.TruncateRunes(url, 48)
		}
	case "skill":
		if name := app.ArgString(call.Arguments, "name"); name != "" {
			return action + " " + name
		}
	case "ask_user":
		if qs, err := app.ParseQuestions(call.Arguments); err == nil && len(qs) > 0 {
			if len(qs) == 1 {
				return action + " " + textutil.TruncateRunes(qs[0].Question, 40)
			}
			return fmt.Sprintf("向用户提问（%d 个问题）", len(qs))
		}
	}
	if strings.HasPrefix(call.Name, app.McpToolPrefix) {
		if server, tool, ok := app.SplitMCPToolName(call.Name); ok {
			return "MCP " + server + " · " + tool
		}
	}
	if strings.HasPrefix(call.Name, app.PluginToolPrefix) {
		if plugin, tool, ok := app.SplitPluginToolName(call.Name); ok {
			return "插件 " + plugin + " · " + tool
		}
	}
	return action
}

// toolFilePath 返回这次调用操作的文件路径；不是文件类工具或没有路径时为
// 空。这些调用在对话里点路径就能在右栏打开。
func toolFilePath(call *app.ToolCall) string {
	switch call.Name {
	case "read_file", "write_file", "edit_file":
		return app.ArgString(call.Arguments, "path")
	}
	return ""
}

// toolHeadlineRow 画带文件路径的一行：动作词后面跟一个可点路径按钮，点击
// 在右栏打开它；写入与编辑带上这次的前后文本，打开时直接显示差异。
func toolHeadlineRow(a *app.App, c *ui.Context, call *app.ToolCall, hovered bool) bool {
	t := c.Theme()
	path := toolFilePath(call)
	action := toolTitle(call)
	ui.Text(c, action).FontSize(kit.TextSmall).TextColor(t.Text).SingleLine().Shrink(0)
	label := textutil.TruncateRunes(path, 48)
	// 18 高的行内微钮，取阶梯最小的 RadiusMicro。
	btn := ui.ButtonBase(c).Height(18).Padding(0, 4).Radius(kit.RadiusMicro).
		AlignItems(ui.Center).Justify(ui.Start).Label("打开 " + path).
		Tooltip("在右栏打开 " + path).Cursor(ui.CursorPointer).Shrink(1)
	base, hover := ui.Color{}, t.Accent.Alpha(0.10)
	btn.Background(kit.HoverTint(btn, base, hover))
	btn.Children(func() {
		color := t.Accent
		if !btn.Hovered() && !hovered {
			color = t.TextMuted
		}
		ui.Text(c, label).FontSize(kit.TextSmall).TextColor(color).
			SingleLine().Ellipsis("…")
	})
	clicked := btn.Clicked()
	if clicked {
		a.OpenRailFileAt(path, call.DiffOld, call.DiffNew)
	}
	ui.Spacer(c)
	return clicked
}

// toolIcon 选择表示这类工作的图标。
func toolIcon(call *app.ToolCall) kit.Icon {
	switch {
	case strings.HasPrefix(call.Name, app.McpToolPrefix):
		return kit.IconBlocks
	case strings.HasPrefix(call.Name, app.PluginToolPrefix):
		return kit.IconPuzzle
	case call.Name == "bash":
		return kit.IconTerminal
	case call.Name == "skill":
		return kit.IconSparkles
	case call.Name == "task", call.Name == "agent":
		return kit.IconSparkles
	case call.Name == "ask_user":
		return kit.IconMessageSquareDot
	case call.Name == "list_dir":
		return kit.IconFolder
	case call.Name == "write_file", call.Name == "edit_file":
		return kit.IconFileText
	}
	return kit.IconFile
}

// toolTint 按工具状态为其图标着色。
func toolTint(call *app.ToolCall, t *ui.Theme) ui.Color {
	switch call.Status {
	case app.ToolError, app.ToolRejected:
		return t.Danger
	case app.ToolAwaiting:
		return t.Warning
	case app.ToolDone:
		return t.Success
	}
	return t.TextMuted
}

// ensureMarkdownTheme 在每次外观切换时构建一次 Markdown 样式。不能每帧
// 新建主题：视图会比较主题来决定何时重新排版代码块。
func ensureMarkdownTheme(a *app.App, t *ui.Theme) {
	if a.MdReady && a.MdDark == t.Dark {
		return
	}
	theme := markdown.DefaultTheme(t)
	theme.FontSize = kit.TextBody
	a.Md.Theme = theme

	// 工具卡的代码采用卡片的密度，并且换行：命令或输出沿页面纵向阅读，
	// 而不是在卡片内横向滚动。
	tool := markdown.DefaultTheme(t)
	tool.FontSize = kit.TextSmall
	a.MdTool.Theme = tool
	a.MdTool.WrapCode = true

	a.MdReady, a.MdDark = true, t.Dark
}

// View 是输入卡上方的轮次列表。回复流式输出时它跟随末尾，直到用户
// 向上滚动。
func View(a *app.App, c *ui.Context) {
	ensureMarkdownTheme(a, c.Theme())
	a.ChatList.Key = func(i int) any { return a.Chat.Messages[i].Key }
	a.ChatList.FollowEnd = true
	a.ChatList.FollowAnimation = &ui.Smooth
	ui.List(c, &a.ChatList, len(a.Chat.Messages), func(i int) {
		ChatRow(a, c, a.Chat.Messages[i])
	}).Grow(1).Padding(12, 0).Gap(20).Justify(ui.End)
}

// ViewOf 渲染另一条会话的轮次列表，供子代理页展示它的完整过程。它不复用
// 主对话的滚动状态，因此来回切换不会把主对话的滚动位置弄乱。
func ViewOf(a *app.App, c *ui.Context, conv *app.Conversation) {
	ensureMarkdownTheme(a, c.Theme())
	if conv == nil {
		return
	}
	list := subagentListFor(conv.ID)
	list.Key = func(i int) any { return conv.Messages[i].Key }
	list.FollowEnd = true
	list.FollowAnimation = &ui.Smooth
	ui.List(c, list, len(conv.Messages), func(i int) {
		ChatRow(a, c, conv.Messages[i])
	}).Grow(1).Padding(12, 0).Gap(20).Justify(ui.End)
}

// subagentLists 按子代理会话标识各存一份滚动状态。右栏可以同时开着多个子代理
// 标签页，一个共享字段会让切标签时把滚动位置带过去；这里按会话分开。
//
// 锁是给测试与将来可能的后台读取兜底：视图都在 UI 线程构建，正常路径不会
// 争用。条目上限 subagentListLimit 防止长会话里切换过多次后无限累积；超出时
// 丢掉除当前会话之外最早登记的那些。
var (
	subagentListsMu sync.Mutex
	subagentLists   = map[string]*ui.ListState{}
	subagentListSeq []string
)

// subagentListLimit 是保留的滚动状态条数上限。
const subagentListLimit = 32

// subagentListFor 返回某个子代理会话自己的滚动状态，没有时新建一份。
func subagentListFor(id string) *ui.ListState {
	subagentListsMu.Lock()
	defer subagentListsMu.Unlock()
	if id == "" {
		id = "subagent"
	}
	if list := subagentLists[id]; list != nil {
		return list
	}
	list := &ui.ListState{}
	subagentLists[id] = list
	subagentListSeq = append(subagentListSeq, id)
	for len(subagentListSeq) > subagentListLimit {
		oldest := subagentListSeq[0]
		subagentListSeq = subagentListSeq[1:]
		if oldest != id {
			delete(subagentLists, oldest)
		}
	}
	return list
}
