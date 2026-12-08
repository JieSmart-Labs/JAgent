package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// composerView 构建磨砂输入卡片，以及各弹出层所锚定的按钮，全部在一帧内完成。
func (a *app) composerView(c *ui.Context) (card, plus, permission, model, context ui.Element) {
	t := c.Theme()
	// 磨砂卡片会模糊背景，卡片自身的阴影会渗进边缘附近的材质；阴影过强会
	// 读成深色描边。
	shadow := ui.RGBA(0, 0, 0, 0.12)
	if !t.Dark {
		// 在浅色页面上，阴影还要更淡。
		shadow = ui.RGBA(0, 0, 0, 0.07)
	}
	card = ui.Column(c).Key("composer-card").WidthPercent(100).MaxWidth(768).
		Padding(14, 14, 10, 14).Radius(24).
		Shadow(0, 10, 26, 0, shadow)
	frost(card, t, 30, func() {
		a.editBadge(c)
		a.planBadge(c)
		a.attachmentRow(c)
		// 编辑器在卡片阴影设置之前记录焦点。
		a.editor(c)
		ui.Row(c).FillWidth().Height(28).MarginTop(8).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				plus = a.plusButton(c)
				permission = a.permissionButton(c)
			})
			ui.Spacer(c)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				context = a.contextRing(c)
				model = a.modelButton(c)
				a.sendButton(c)
			})
		})
	})
	if a.composerFocused {
		focusShadow := ui.RGBA(0, 0, 0, 0.16)
		if !t.Dark {
			focusShadow = ui.RGBA(0, 0, 0, 0.10)
		}
		card.Shadow(0, 13, 30, 0, focusShadow)
	}
	return card, plus, permission, model, context
}

// editBadge 标记一份发送后会替换较早消息的草稿，并提供退出编辑的入口。
func (a *app) editBadge(c *ui.Context) {
	if a.editingKey == 0 {
		return
	}
	t := c.Theme()
	badge := ui.Row(c).Height(26).Padding(0, 6, 0, 10).Gap(6).Radius(13).
		AlignSelf(ui.Start).AlignItems(ui.Center).
		Background(t.Accent.Alpha(0.12)).MarginBottom(8)
	badge.Children(func() {
		appIcon(c, iconFeather, 12, t.Accent, badge.Hovered())
		ui.Text(c, "编辑消息").FontSize(textMeta).FontWeight(500).TextColor(t.Accent).SingleLine()
		close := ui.ButtonBase(c).Size(18, 18).Radius(9).Center().
			Label("取消编辑").Tooltip("取消编辑").Cursor(ui.CursorPointer)
		if close.Hovered() {
			close.Background(t.Accent.Alpha(0.15))
		}
		close.Children(func() {
			appIcon(c, iconX, 9, t.TextMuted, close.Hovered())
		})
		if close.Clicked() {
			a.cancelEdit()
		}
	})
}

// planBadge 标记一条要求先出计划而不是立即执行的请求。
func (a *app) planBadge(c *ui.Context) {
	if !a.planMode {
		return
	}
	t := c.Theme()
	amber := ui.Hex("#f59e0b")
	text := ui.Hex("#b45309")
	if t.Dark {
		text = ui.Hex("#fbbf24")
	}
	badge := ui.Row(c).Height(26).Padding(0, 12).Gap(6).Radius(13).
		AlignSelf(ui.Start).AlignItems(ui.Center).
		Background(amber.Alpha(0.12)).MarginBottom(8)
	badge.Children(func() {
		appIcon(c, iconListCheck, 12, text, badge.Hovered())
		ui.Text(c, "Plan Mode").FontSize(textMeta).FontWeight(500).TextColor(text).SingleLine()
	})
}

// sendPhase 表示发送按钮当前的动作。
type sendPhase int

const (
	sendIdle sendPhase = iota
	sendReady
	sendPlan
	sendStop
	sendStopping
)

func (a *app) phase() sendPhase {
	switch {
	case a.busy && a.stopping:
		return sendStopping
	case a.busy:
		return sendStop
	case a.canSend() && a.planMode:
		return sendPlan
	case a.canSend():
		return sendReady
	default:
		return sendIdle
	}
}

// canSend 报告草稿是否带有文字或文件。
func (a *app) canSend() bool {
	return strings.TrimSpace(a.doc.Text().PlainText()) != "" || len(a.attachments) > 0
}

// editor 构建富文本编辑器：高度约两行到十二行，随文字增长，且不超过窗口
// 可用的空间。
func (a *app) editor(c *ui.Context) {
	maxH := a.editorMaxHeight(c)
	h := float32(60)
	if ch, ok := a.doc.ContentHeight(); ok {
		h = ch
		if h < 60 {
			h = 60
		}
		if h > maxH {
			h = maxH
		}
	}
	ui.Box(c).FillWidth().Children(func() {
		in := richtext.EditorBase(c.Key("composer-editor"), a.doc, richtext.EditorOptions{
			Label:       "消息输入",
			Placeholder: "发消息，/ 命令，$ 技能，@ 文件",
			Font:        ui.Font{Size: textBody, LineHeight: 1.5},
			NoScrollbar: true,
			OnKey:       a.onEditorKey,
			TagStyle:    a.tagStyle,
		}).Bind(&a.composer).FillWidth().Height(h)
		if !a.autoFocused {
			in.AutoFocus()
			a.autoFocused = true
		}
		a.composerFocused = in.Focused()
	})
}

// editorMaxHeight 返回编辑器可增长到的最大高度：300 DIP，或在减去周边界面
// 后窗口较矮时更小。
func (a *app) editorMaxHeight(c *ui.Context) float32 {
	const limit = float32(300)
	_, winH := c.Size()
	if winH <= 0 {
		return limit
	}
	// 底部留白、卡片内边距、工具栏及其外边距，以及卡片上方的呼吸空间。
	room := winH - 20 - 24 - 36 - 16
	if len(a.attachments) > 0 {
		room -= 68 + 8
	}
	if a.planMode {
		room -= 26 + 8
	}
	if a.editingKey != 0 {
		room -= 26 + 8
	}
	if room < 60 {
		room = 60
	}
	if room < limit {
		return room
	}
	return limit
}

func (a *app) tagStyle(tag string, s *ui.Span) {
	switch tag {
	case "skill":
		s.Color = ui.Hex("#38bdf8")
	case "file":
		s.Color = ui.Hex("#2dd4bf")
	}
}

func (a *app) plusButton(c *ui.Context) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Size(28, 28).Radius(14).Center().
		Label("添加").Cursor(ui.CursorPointer).Tooltip("添加文件或插入引用")
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(0.45)
	if a.plusOpen {
		base, hover = t.Accent.Alpha(0.12), t.Accent.Alpha(0.12)
	}
	b.Background(hoverTint(b, base, hover))
	b.Children(func() {
		appIcon(c, iconPlus, 13, t.TextMuted, b.Hovered())
	})
	b = pressFeedback(b)
	if b.Clicked() {
		a.plusOpen = !a.plusOpen
		a.permissionOpen, a.modelOpen, a.contextOpen = false, false, false
		a.closeCompletionForMenu()
	}
	return b
}

func (a *app) permissionButton(c *ui.Context) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(24).Padding(0, 8).Gap(4).Radius(12).
		Label("权限设置").Cursor(ui.CursorPointer).Tooltip("权限设置")
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(0.45)
	if a.permissionOpen {
		base, hover = t.Accent.Alpha(0.12), t.Accent.Alpha(0.12)
	}
	b.Background(hoverTint(b, base, hover))
	b.Children(func() {
		appIcon(c, permissionIcon(a.permission), 13, permissionColor(a.permission, t), b.Hovered())
		ui.Text(c, a.permissionName()).FontSize(textSmall).FontWeight(500).TextColor(permissionColor(a.permission, t)).SingleLine()
		appIcon(c, iconChevronDown, 10, t.TextMuted, b.Hovered())
	})
	b = pressFeedback(b)
	if b.Clicked() {
		a.permissionOpen = !a.permissionOpen
		a.plusOpen, a.modelOpen, a.contextOpen = false, false, false
		a.closeCompletionForMenu()
	}
	return b
}

// permissionColor 把完全访问模式在胶囊按钮和菜单中染成琥珀色。
func permissionColor(mode int, t *ui.Theme) ui.Color {
	if mode == 2 {
		if t.Dark {
			return ui.Hex("#f59e0b")
		}
		return ui.Hex("#e25507")
	}
	return t.TextMuted
}

func (a *app) modelButton(c *ui.Context) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(24).Padding(0, 8).Gap(4).Radius(12).MaxWidth(210).
		Label("选择模型").Cursor(ui.CursorPointer).Tooltip("选择模型 / " + a.levelName())
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(0.45)
	if a.modelOpen {
		base, hover = t.Accent.Alpha(0.12), t.Accent.Alpha(0.12)
	}
	b.Background(hoverTint(b, base, hover))
	b.Children(func() {
		appIcon(c, iconBulb, 13, t.TextMuted, b.Hovered())
		ui.Text(c, a.modelName()).FontSize(textSmall).FontWeight(500).TextColor(t.Text).MaxWidth(140).SingleLine().Ellipsis("…")
		ui.Text(c, a.levelName()).FontSize(textMeta).TextColor(t.TextMuted).SingleLine()
		appIcon(c, iconChevronDown, 10, t.TextMuted, b.Hovered())
	})
	b = pressFeedback(b)
	if b.Clicked() {
		a.modelOpen = !a.modelOpen
		a.plusOpen, a.permissionOpen, a.contextOpen = false, false, false
		a.closeCompletionForMenu()
	}
	return b
}

func (a *app) sendButton(c *ui.Context) ui.Element {
	t := c.Theme()
	phase := a.phase()

	label, icon := "发送", iconSend
	bg, fg := t.Text, t.Background
	disabled := false
	switch phase {
	case sendStop:
		label, icon = "停止", iconStop
	case sendStopping:
		label, icon = "停止中", iconLoader
		disabled = true
	case sendPlan:
		label = "发送"
		bg, fg = ui.Hex("#d97706"), ui.RGBA(255, 255, 255, 1)
	case sendIdle:
		bg, fg, disabled = t.Text.Alpha(0.22), t.Background.Mix(t.Text, 0.1), true
	}

	b := ui.ButtonBase(c).Size(28, 28).Radius(14).Center().
		Label(label).Cursor(ui.CursorPointer).Tooltip(label).Disabled(disabled)
	hover := bg
	if !disabled {
		switch phase {
		case sendPlan:
			hover = ui.Hex("#b45309")
		case sendIdle:
		default:
			hover = t.Text.Mix(t.Background, 0.12)
		}
	}
	b.Background(hoverTint(b, bg, hover))
	b.Children(func() {
		// 线条加载器会依次点亮射线；停止过程中需要驱动它。
		iconSize := float32(12)
		if icon == iconSend {
			iconSize = 14
		}
		appIcon(c, icon, iconSize, fg, b.Hovered() || phase == sendStopping)
	})
	b = pressFeedback(b)
	if b.Clicked() {
		switch phase {
		case sendStop:
			a.stop()
		case sendReady, sendPlan:
			if a.send() {
				a.focusComposer = true
			}
		}
	}
	return b
}

// send 清空草稿和文件，在本地执行命令，或追加这一轮并启动可被停止按钮结束
// 的回复。
func (a *app) send() bool {
	if a.busy || !a.canSend() {
		return false
	}
	text := strings.TrimSpace(a.doc.Text().PlainText())
	named := a.namedSkillsFromDoc()
	if text == "" && len(a.attachments) > 0 {
		text = attachmentMessage(a.attachments)
	}
	a.doc.SetText(richtext.NewText(""))
	a.completion = completion{}
	if name, arg, ok := parseCommand(text); ok {
		a.section = 0
		a.focusComposer = true
		a.runCommand(name, arg)
		return true
	}
	a.attachments = nil
	a.section = 0
	a.startExchange(text, named)
	// 这一轮已经捕获 Plan 模式；徽标为下一份草稿清除。
	a.planMode = false
	return true
}

// onEditorKey 在编辑器处理按键之前接管输入框需要的按键。
func (a *app) onEditorKey(key ui.Key, mods ui.Modifiers) bool {
	a.scanCompletion()
	if a.completion.open {
		switch key {
		case ui.KeyUp:
			a.moveCompletion(-1)
			return true
		case ui.KeyDown:
			a.moveCompletion(1)
			return true
		case ui.KeyEnter, ui.KeyTab:
			return a.chooseCompletion()
		case ui.KeyEscape:
			a.dismissCompletion()
			return true
		}
	}
	if key == ui.KeyEnter && mods == 0 {
		// 参考设计在回复进行中会吞掉 Enter，因此它既不发送也不换行。
		if a.busy {
			return true
		}
		return a.send()
	}
	return false
}

// overlays 在输入框之后构建弹出层，使它们绘制在其上方。
func (a *app) overlays(c *ui.Context, card, plus, permission, model, context ui.Element) {
	a.permissionMenu(c, permission)
	a.modelMenu(c, model)
	a.plusMenu(c, plus)
	a.contextCard(c, context)
	a.completionPanel(c, card)
	a.settingsDialog(c)
	a.renameDialog(c)
	a.confirmDialog(c)
}

// permissionName 返回选中的审批模式，超出列表时取第一个。
func (a *app) permissionName() string {
	i := a.permission
	if i < 0 || i >= len(permissionList) {
		return permissionList[0].Label
	}
	return permissionList[i].Label
}
