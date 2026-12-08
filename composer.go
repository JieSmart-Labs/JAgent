package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// composerView builds the frosted input card and the buttons its popovers
// anchor to, all in one frame.
func (a *app) composerView(c *ui.Context) (card, plus, permission, model, context ui.Element) {
	t := c.Theme()
	// The frosted card blurs the backdrop, so its own shadow bleeds into the
	// material near the rim; a strong shadow reads as a dark outline.
	shadow := ui.RGBA(0, 0, 0, 0.12)
	if !t.Dark {
		// On the pale page the shadow stays even fainter.
		shadow = ui.RGBA(0, 0, 0, 0.07)
	}
	card = ui.Column(c).Key("composer-card").WidthPercent(100).MaxWidth(768).
		Padding(14, 14, 10, 14).Radius(24).
		Shadow(0, 10, 26, 0, shadow)
	frost(card, t, 30, func() {
		a.editBadge(c)
		a.planBadge(c)
		a.attachmentRow(c)
		// The editor records its focus before the card's shadow is set.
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

// editBadge marks a draft that will replace an earlier message when it
// is sent, and offers a way out of the edit.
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

// planBadge marks a message that asks for a plan rather than immediate work.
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

// sendPhase is what the send button does now.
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

// canSend reports whether the draft carries text or files.
func (a *app) canSend() bool {
	return strings.TrimSpace(a.doc.Text().PlainText()) != "" || len(a.attachments) > 0
}

// editor builds the rich text editor, two lines to twelve lines tall,
// growing with its text and never past what the window has room for.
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

// editorMaxHeight is the tallest the editor may grow: 300 DIPs, or less
// when the window is short after the chrome around it.
func (a *app) editorMaxHeight(c *ui.Context) float32 {
	const limit = float32(300)
	_, winH := c.Size()
	if winH <= 0 {
		return limit
	}
	// Bottom margin, card padding, toolbar with its margin, and breathing
	// room above the card.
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
	switch {
	case a.plusOpen:
		b.Background(t.Accent.Alpha(0.12))
	case b.Hovered():
		b.Background(t.SurfaceHover.Alpha(0.45))
	}
	b.Children(func() {
		appIcon(c, iconPlus, 13, t.TextMuted, b.Hovered())
	})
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
	switch {
	case a.permissionOpen:
		b.Background(t.Accent.Alpha(0.12))
	case b.Hovered():
		b.Background(t.SurfaceHover.Alpha(0.45))
	}
	b.Children(func() {
		appIcon(c, permissionIcon(a.permission), 13, permissionColor(a.permission, t), b.Hovered())
		ui.Text(c, a.permissionName()).FontSize(textSmall).FontWeight(500).TextColor(permissionColor(a.permission, t)).SingleLine()
		appIcon(c, iconChevronDown, 10, t.TextMuted, b.Hovered())
	})
	if b.Clicked() {
		a.permissionOpen = !a.permissionOpen
		a.plusOpen, a.modelOpen, a.contextOpen = false, false, false
		a.closeCompletionForMenu()
	}
	return b
}

// permissionColor tints the full access mode amber in the pill and its menu.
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
	switch {
	case a.modelOpen:
		b.Background(t.Accent.Alpha(0.12))
	case b.Hovered():
		b.Background(t.SurfaceHover.Alpha(0.45))
	}
	b.Children(func() {
		appIcon(c, iconBulb, 13, t.TextMuted, b.Hovered())
		ui.Text(c, a.modelName()).FontSize(textSmall).FontWeight(500).TextColor(t.Text).MaxWidth(140).SingleLine().Ellipsis("…")
		ui.Text(c, a.levelName()).FontSize(textMeta).TextColor(t.TextMuted).SingleLine()
		appIcon(c, iconChevronDown, 10, t.TextMuted, b.Hovered())
	})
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
	b.Background(bg)
	if !disabled && b.Hovered() {
		switch phase {
		case sendPlan:
			b.Background(ui.Hex("#b45309"))
		case sendIdle:
		default:
			b.Background(t.Text.Mix(t.Background, 0.12))
		}
	}
	b.Children(func() {
		// The line loader lights its rays in turn; drive it while stopping.
		iconSize := float32(12)
		if icon == iconSend {
			iconSize = 14
		}
		appIcon(c, icon, iconSize, fg, b.Hovered() || phase == sendStopping)
	})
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

// send clears the draft and files, runs a command locally, or appends the
// turn and starts the reply the stop button ends.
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
	// The turn captured the plan mode; the badge clears for the next draft.
	a.planMode = false
	return true
}

// onEditorKey takes the keys a composing editor needs before the editor
// acts on them.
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
		// The reference consumes Enter while a reply runs, so it neither
		// sends nor adds a line.
		if a.busy {
			return true
		}
		return a.send()
	}
	return false
}

// overlays builds the popovers after the composer, so they paint above it.
func (a *app) overlays(c *ui.Context, card, plus, permission, model, context ui.Element) {
	a.permissionMenu(c, permission)
	a.modelMenu(c, model)
	a.plusMenu(c, plus)
	a.contextCard(c, context)
	a.completionPanel(c, card)
	a.settingsDialog(c)
}

// permissionName returns the selected mode, clamped to the list.
func (a *app) permissionName() string {
	i := a.permission
	if i < 0 || i >= len(permissionList) {
		return permissionList[0].Label
	}
	return permissionList[i].Label
}
