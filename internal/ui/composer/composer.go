package composer

import (
	"fmt"
	"math"
	"strings"
	"time"

	"jagent/internal/app"
	"jagent/internal/textutil"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// 输入卡与弹出层的悬停薄膜分三档。同一个包里同一类元素必须取同一档，否则
// 相邻两行的悬停深浅不一；跨包不强行统一，chat 与 call 各自有同名常量。
//
// 档位的基准取自 kit：整行菜单项的 0.7 与 kit.MenuRow 一致，小控件与图标按钮
// 的 0.45 与 kit.ChatAction 一致。
const (
	hoverRow     float32 = 0.7  // 列表行、菜单行：整行可点，要看清整块底
	hoverControl float32 = 0.45 // 图标按钮、胶囊、键位标签等小控件
	hoverQuiet   float32 = 0.35 // 安静的一行：预测行这类提示，不抢注意力
)

// View 构建磨砂输入卡片，以及各弹出层所锚定的按钮，全部在一帧内完成。
func View(a *app.App, c *ui.Context) (card, plus, permission, model, context ui.Element) {
	t := c.Theme()
	// 磨砂卡片会模糊背景，卡片自身的阴影会渗进边缘附近的材质；阴影过强会
	// 读成深色描边。投影取全局预设，全应用浮层与它是同一档。
	card = kit.FloatShadow(ui.Column(c).Key("composer-card").WidthPercent(100).MaxWidth(768).
		// 输入卡是窗口里最大的一块浮起容器，取圆角阶梯最高一档 RadiusOverlay。
		Padding(14, 14, 10, 14).Radius(kit.RadiusOverlay), t)
	kit.Frost(card, t, 30, func() {
		editBadge(a, c)
		planBadge(a, c)
		voiceNote(a, c)
		suggestionRow(a, c)
		attachmentRow(a, c)
		// 编辑器在卡片阴影设置之前记录焦点。
		composerEditor(a, c)
		ui.Row(c).FillWidth().Height(28).MarginTop(8).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				plus = plusButton(a, c)
				permission = permissionButton(a, c)
			})
			ui.Spacer(c)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				context = contextRing(a, c)
				model = modelButton(a, c)
				micButton(a, c)
				sendButton(a, c)
			})
		})
	})
	if a.ComposerFocused {
		card = kit.FocusShadow(card, t)
	}
	return card, plus, permission, model, context
}

// editBadge 标记一份发送后会替换较早消息的草稿，并提供退出编辑的入口。
func editBadge(a *app.App, c *ui.Context) {
	if a.EditingKey == 0 {
		return
	}
	t := c.Theme()
	badge := ui.Row(c).Height(26).Padding(0, 6, 0, 10).Gap(6).Radius(kit.RadiusPill(26)).
		AlignSelf(ui.Start).AlignItems(ui.Center).
		Background(t.Accent.Alpha(0.12)).MarginBottom(8)
	badge.Children(func() {
		kit.AppIcon(c, kit.IconFeather, 12, t.Accent, badge.Hovered())
		ui.Text(c, "编辑消息").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Accent).SingleLine()
		close := kit.IconButton(c, kit.IconX, 18, kit.RadiusPill(18), "取消编辑")
		if close.Clicked() {
			a.CancelEdit()
		}
	})
}

// planBadge 标记一条要求先出计划而不是立即执行的请求。
func planBadge(a *app.App, c *ui.Context) {
	if !a.PlanMode {
		return
	}
	t := c.Theme()
	// 计划徽章只有一档提示语义：底色与文字都取 t.Warning，暗色下同一强调
	// 色本身就够亮，不再单独换色号。
	text := t.Warning
	badge := ui.Row(c).Height(26).Padding(0, 12).Gap(6).Radius(kit.RadiusPill(26)).
		AlignSelf(ui.Start).AlignItems(ui.Center).
		Background(text.Alpha(0.12)).MarginBottom(8)
	badge.Children(func() {
		kit.AppIcon(c, kit.IconListCheck, 12, text, badge.Hovered())
		ui.Text(c, "计划模式").FontSize(kit.TextMeta).FontWeight(500).TextColor(text).SingleLine()
	})
}

// voiceNote 显示语音输入最近一次失败或空结果、以及语音通话无法开启的原因，
// 带关闭钮。没有提示时不占位。
func voiceNote(a *app.App, c *ui.Context) {
	note := a.VoiceNote()
	if note == "" {
		return
	}
	t := c.Theme()
	row := ui.Row(c).Height(26).Padding(0, 6, 0, 10).Gap(6).Radius(kit.RadiusPill(26)).
		AlignSelf(ui.Start).AlignItems(ui.Center).
		Background(t.Danger.Alpha(0.12)).MarginBottom(8)
	row.Children(func() {
		kit.AppIcon(c, kit.IconCircleAlert, 12, t.Danger, row.Hovered())
		ui.Text(c, note).FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Danger).
			MaxWidth(520).SingleLine().Ellipsis("…").Tooltip(note)
		if close := kit.IconButton(c, kit.IconX, 18, kit.RadiusPill(18), "关闭提示"); close.Clicked() {
			a.DismissVoiceNote()
		}
	})
}

// suggestionRow 是输入框上方的下一条消息预测：助手回复完成后显示一条
// 弱化的建议，末尾的键帽提示按右方向键采纳。生成中只显示状态，不占键帽。
func suggestionRow(a *app.App, c *ui.Context) {
	if !a.SuggestionVisible() {
		return
	}
	t := c.Theme()
	row := ui.Row(c).FillWidth().Height(26).Padding(0, 4).Gap(7).
		// 提示行是个小盒子，与输入框同属表单/小控件一档。
		Radius(kit.RadiusField).MarginBottom(8).AlignItems(ui.Center)
	row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(hoverQuiet)))
	if a.SuggestionText() != "" {
		row.Cursor(ui.CursorPointer)
		// 这一行可点即采纳；文字本身已说明是预测，名字只补「采纳」与键。
		row.Role(ui.RoleButton).Label("采纳下一条消息预测："+a.SuggestionText()).
			KeyShortcuts(0, ui.KeyRight)
	}
	row.Children(func() {
		kit.AppIcon(c, kit.IconSparkles, 13, t.Accent.Alpha(0.85), row.Hovered())
		if a.SuggestionPending() {
			ui.Text(c, "正在预测下一条消息…").FontSize(kit.TextSmall).
				TextColor(t.TextMuted).Grow(1).SingleLine()
			return
		}
		text := a.SuggestionText()
		ui.Text(c, text).FontSize(kit.TextSmall).TextColor(t.TextMuted).
			Grow(1).SingleLine().Ellipsis("…").Tooltip(text)
		suggestionKeycap(c, t)
	})
	if row.Clicked() && !a.SuggestionPending() {
		a.AcceptSuggestion()
	}
}

// suggestionKeycap 画右方向键的小键帽，让「按什么采纳」不必另写一句说明。
func suggestionKeycap(c *ui.Context, t *ui.Theme) {
	key := ui.Row(c).Height(20).Padding(0, 6).
		// 键帽是最小的行内徽标，取阶梯最小一档 RadiusMicro。
		Radius(kit.RadiusMicro).Shrink(0).
		Border(1, t.Border.Alpha(0.55)).Background(t.Surface.Alpha(0.30)).
		AlignItems(ui.Center).Tooltip("填入这条预测")
	key.Children(func() {
		ui.Text(c, "→").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted).SingleLine()
	})
}

// editor 构建富文本编辑器：高度约两行到十二行，随文字增长，且不超过窗口
// 可用的空间。
func composerEditor(a *app.App, c *ui.Context) {
	maxH := editorMaxHeight(a, c)
	h := float32(60)
	if ch, ok := a.Doc.ContentHeight(); ok {
		h = ch
		if h < 60 {
			h = 60
		}
		if h > maxH {
			h = maxH
		}
	}
	ui.Box(c).FillWidth().Children(func() {
		// 会话标题变了要重排段落，胶囊边界才跟得上。
		titles := chipTitleList(a)
		// 主题在构建时捕获：编辑器的样式钩子也会在帧外被调用（辅助功能的
		// 几何查询），那里 c.Theme() 为 nil。
		theme := c.Theme()
		in := richtext.EditorBase(c.Key("composer-editor"), a.Doc, richtext.EditorOptions{
			Label:       "消息输入",
			Placeholder: "发消息，/ 命令，$ 技能，@ 文件，# 会话",
			Font:        ui.Font{Size: kit.TextBody, LineHeight: 1.5},
			NoScrollbar: true,
			OnKey:       a.OnEditorKey,
			// 剪贴板里是图片时接管粘贴：编辑器只认文字，图要变成附件。
			// 菜单栏的 ⌘V 走 OnCommand，快捷键走 OnKey，两条路都要拦。
			OnCommand: a.OnEditorCommand,
			// 引用与命令由 Spans 画成胶囊；TagStyle 只负责补上补全插入时
			// 留下的标记，保证两条路径颜色一致。
			Spans:        chipSpans(theme, titles),
			SpansVersion: sessionTitlesVersion(titles),
			TagStyle:     func(tag string, s *ui.Span) { tagStyle(theme, tag, s) },
		}).Bind(&a.Composer).FillWidth().Height(h)
		// 会话引用的气泡图标：编辑器不画内联对象，按其报告的段落位置补画。
		// 图标位置要等编辑器排完版，所以用 DrawOver，并且只在有引用时挂。
		if kit.HasMention(a.Doc.Text().PlainText(), titles) {
			width := in.Bounds().W
			runs := chipIconRuns(a, width)
			in.DrawOver(drawChipIcons(runs, kit.MentionColor(theme, textutil.TokenSession)))
		}
		if !a.AutoFocused {
			in.AutoFocus()
			a.AutoFocused = true
		}
		a.ComposerFocused = in.Focused()
	})
}

// editorMaxHeight 返回编辑器可增长到的最大高度：300 DIP，或在减去周边界面
// 后窗口较矮时更小。
func editorMaxHeight(a *app.App, c *ui.Context) float32 {
	const limit = float32(300)
	_, winH := c.Size()
	if winH <= 0 {
		return limit
	}
	// 底部留白、卡片内边距、工具栏及其外边距，以及卡片上方的呼吸空间。
	room := winH - 20 - 24 - 36 - 16
	// 状态胶囊贴着卡片上方，出现时一并让出它的高度与间距。三颗胶囊在宽窗
	// 同排、窄窗折成两行，这里按最多两行留位，宁可保守也别让卡片顶出窗口。
	if act := a.CurrentActivity(); !act.Empty() {
		if pillCount(act) > 1 {
			room -= 26*2 + 6*2
		} else {
			room -= 26 + 6
		}
	}
	if len(a.Attachments) > 0 {
		room -= 68 + 8
	}
	if a.PlanMode {
		room -= 26 + 6
	}
	if a.VoiceNote() != "" {
		room -= 26 + 8
	}
	if a.SuggestionVisible() {
		room -= 26 + 8
	}
	if a.EditingKey != 0 {
		room -= 26 + 6
	}
	if room < 60 {
		room = 60
	}
	if room < limit {
		return room
	}
	return limit
}

// pillCount 数出这一刻会画出几颗状态胶囊：待办、文件、活跃各算一颗。
func pillCount(act app.Activity) int {
	n := 0
	for _, has := range []bool{act.HasTodo(), act.HasFiles(), act.HasLive()} {
		if has {
			n++
		}
	}
	return n
}

func plusButton(a *app.App, c *ui.Context) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Size(28, 28).Radius(kit.RadiusPill(28)).Center().
		Label("添加").Cursor(ui.CursorPointer).Tooltip("添加文件或插入引用")
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(hoverControl)
	if a.PlusOpen {
		base, hover = t.Accent.Alpha(0.12), t.Accent.Alpha(0.12)
	}
	b.Background(kit.HoverTint(b, base, hover))
	b.Children(func() {
		kit.AppIcon(c, kit.IconPlus, 13, t.TextMuted, b.Hovered())
	})
	b = kit.PressFeedback(b)
	if b.Clicked() {
		a.PlusOpen = !a.PlusOpen
		a.PermissionOpen, a.ModelOpen, a.ContextOpen = false, false, false
		a.ProjectMenuOpen = false
		a.CloseCompletionForMenu()
	}
	return b
}
func permissionButton(a *app.App, c *ui.Context) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(24).Padding(0, 8).Gap(4).Radius(kit.RadiusPill(24)).
		Label("权限设置").Cursor(ui.CursorPointer).Tooltip("权限设置")
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(hoverControl)
	if a.PermissionOpen {
		base, hover = t.Accent.Alpha(0.12), t.Accent.Alpha(0.12)
	}
	b.Background(kit.HoverTint(b, base, hover))
	b.Children(func() {
		kit.AppIcon(c, kit.PermissionIcon(a.Permission), 13, permissionColor(a.Permission, t), b.Hovered())
		ui.Text(c, a.PermissionName()).FontSize(kit.TextSmall).FontWeight(500).TextColor(permissionColor(a.Permission, t)).SingleLine()
		kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, b.Hovered())
	})
	b = kit.PressFeedback(b)
	if b.Clicked() {
		a.PermissionOpen = !a.PermissionOpen
		a.PlusOpen, a.ModelOpen, a.ContextOpen = false, false, false
		a.CloseCompletionForMenu()
	}
	return b
}

// permissionColor 把完全访问模式在胶囊按钮和菜单中染成琥珀色。三处琥珀色
// 都从 t.Warning 派生：浅色底上文字要多一点对比，向正文墨色压深一档；深色
// 底上直接用主题的琥珀，不再换第三个色号。
func permissionColor(mode int, t *ui.Theme) ui.Color {
	if mode != 2 {
		return t.TextMuted
	}
	if t.Dark {
		return t.Warning
	}
	return t.Warning.Mix(t.Text, 0.18)
}
func modelButton(a *app.App, c *ui.Context) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(24).Padding(0, 8).Gap(4).Radius(kit.RadiusPill(24)).MaxWidth(210).
		Label("选择模型").Cursor(ui.CursorPointer).Tooltip("选择模型 / " + a.LevelName())
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(hoverControl)
	if a.ModelOpen {
		base, hover = t.Accent.Alpha(0.12), t.Accent.Alpha(0.12)
	}
	b.Background(kit.HoverTint(b, base, hover))
	b.Children(func() {
		kit.AppIcon(c, kit.IconLightbulb, 13, t.TextMuted, b.Hovered())
		ui.Text(c, a.ModelName()).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).MaxWidth(140).SingleLine().Ellipsis("…")
		ui.Text(c, a.LevelName()).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
		kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, b.Hovered())
	})
	b = kit.PressFeedback(b)
	if b.Clicked() {
		a.ModelOpen = !a.ModelOpen
		a.PlusOpen, a.PermissionOpen, a.ContextOpen = false, false, false
		a.CloseCompletionForMenu()
	}
	return b
}

// 语音按钮的极光两端色标：柔粉到冰青。只在这里用，集中定义便于微调。
var (
	auroraPink = ui.Hex("#f0a0c2")
	auroraCyan = ui.Hex("#7bdbe4")
)

// micButton 是语音输入按钮：点一下开始录音、再点一下停止；按住说话则在
// 松开时结束。空闲时是柔粉到冰青的极光圆钮，白色麦克风与两条迷你声波线
// 居中；录音时描边与柔光随呼吸变亮，准备与识别期间换白色转圈图标，平台
// 不支持时退回灰底禁用样式。
func micButton(a *app.App, c *ui.Context) ui.Element {
	t := c.Theme()
	phase := a.VoicePhase()

	label, icon := "语音输入", kit.IconMic
	disabled := false
	recording := phase == app.VoiceRecording
	switch phase {
	case app.VoiceUnavailable:
		label = "当前平台不支持语音输入"
		disabled = true
	case app.VoiceStarting:
		label, icon = "正在准备录音", kit.IconLoader
		disabled = true
	case app.VoiceRecording:
		label = "停止录音 " + voiceClock(a.VoiceElapsed())
	case app.VoiceTranscribing:
		label, icon = "正在识别", kit.IconLoader
		disabled = true
	}

	b := ui.ButtonBase(c).Size(28, 28).Radius(kit.RadiusPill(28)).Center().
		Label(label).Cursor(ui.CursorPointer).Tooltip(label).Disabled(disabled)

	// 平台不支持时保持原来的灰底禁用样式，不把不可用的按钮画得像可点。
	if phase == app.VoiceUnavailable {
		b.Background(kit.HoverTint(b, ui.Color{}, ui.Color{}))
		b.Children(func() {
			kit.AppIcon(c, kit.IconMic, 14, t.TextMuted.Alpha(0.4), false)
		})
		return b
	}

	// 悬停时两端色标一起向白提亮；录音时描边按正弦呼吸，并每 16ms 请求
	// 下一帧。
	pink := kit.HoverTintKey(b, "aurora-pink", auroraPink, auroraPink.Mix(ui.RGBA(255, 255, 255, 1), 0.18))
	cyan := kit.HoverTintKey(b, "aurora-cyan", auroraCyan, auroraCyan.Mix(ui.RGBA(255, 255, 255, 1), 0.18))
	pulse := float32(0)
	if recording {
		c.After(16 * time.Millisecond)
		seconds := float64(a.Now.UnixNano()) / float64(time.Second)
		pulse = float32(math.Sin(seconds * 4))
	}
	b.Shadow(0, 2, 10, 0, auroraPink.Alpha(0.32))
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillGradient(r, ui.LinearGradient{
			Angle: 135,
			Oklab: true,
			Stops: []ui.GradientStop{
				{Color: pink, At: 0},
				{Color: pink.Mix(cyan, 0.55), At: 0.55},
				{Color: cyan, At: 1},
			},
		}, r.W/2)
		// 图标后面垫一层很淡的暗影：极光是浅色，纯白线条需要一点对比。
		p.FillRadialGradient(ui.Rect{X: r.X + r.W/2 - 10, Y: r.Y + r.H/2 - 10, W: 20, H: 20},
			ui.RadialGradient{
				Radius: 10,
				Stops: []ui.GradientStop{
					{Color: ui.RGBA(0, 0, 0, 0.20), At: 0},
					{Color: ui.RGBA(0, 0, 0, 0), At: 1},
				},
			}, 0)
		// 白色玻璃高光描边；录音时随呼吸变亮。
		edge := ui.RGBA(255, 255, 255, 0.55)
		if recording {
			edge = ui.RGBA(255, 255, 255, 0.55+0.20*pulse)
		}
		p.Stroke(ui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1}, edge, (r.W-1)/2, 1)

		// 麦克风两侧各一条迷你声波弧线。
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		for _, side := range []float32{-1, 1} {
			path := &ui.Path{}
			path.MoveTo(cx+side*8.5, cy-2.6)
			path.QuadTo(cx+side*6.1, cy, cx+side*8.5, cy+2.6)
			p.StrokePath(path, 1, ui.RGBA(255, 255, 255, 0.85))
		}
	})
	b.Children(func() {
		size := float32(14)
		if icon == kit.IconLoader {
			size = 12
		}
		kit.AppIcon(c, icon, size, ui.RGBA(255, 255, 255, 1), b.Hovered() || phase == app.VoiceTranscribing)
	})
	b = kit.PressFeedback(b)
	// 每帧上报按住状态，让「按住说话」在松开的那一刻生效。
	a.VoicePress(b.Pressed())
	if b.Clicked() {
		a.ToggleVoice()
	}
	return b
}

// voiceClock 把录音时长写成 0:07 这样的秒数，过一分钟补上分钟。
func voiceClock(d time.Duration) string {
	secs := int(d / time.Second)
	if secs < 60 {
		return fmt.Sprintf("0:%02d", secs)
	}
	return fmt.Sprintf("%d:%02d", secs/60, secs%60)
}

func sendButton(a *app.App, c *ui.Context) ui.Element {
	t := c.Theme()
	phase := a.Phase()

	label, icon := "发送", kit.IconSend
	bg, fg := t.Text, t.Background
	disabled := false
	switch phase {
	case app.SendStop:
		label, icon = "停止", kit.IconStop
	case app.SendStopping:
		label, icon = "停止中", kit.IconLoader
		disabled = true
	case app.SendPlan:
		// 计划模式下的发送是一颗琥珀实心钮：底色取主题警示色，白字与白图标；
		// 悬停向白提亮一档，两种外观下的反馈方向一致。
		label = "发送"
		bg, fg = t.Warning, ui.RGBA(255, 255, 255, 1)
	case app.SendIdle:
		bg, fg, disabled = t.Text.Alpha(0.22), t.Background.Mix(t.Text, 0.1), true
	}

	b := ui.ButtonBase(c).Size(28, 28).Radius(kit.RadiusPill(28)).Center().
		Label(label).Cursor(ui.CursorPointer).Tooltip(label).Disabled(disabled)
	hover := bg
	if !disabled {
		switch phase {
		case app.SendPlan:
			hover = t.Warning.Mix(ui.RGBA(255, 255, 255, 1), 0.18)
		case app.SendIdle:
		default:
			hover = t.Text.Mix(t.Background, 0.12)
		}
	}
	b.Background(kit.HoverTint(b, bg, hover))
	b.Children(func() {
		// 线条加载器会依次点亮射线；停止过程中需要驱动它。
		iconSize := float32(12)
		if icon == kit.IconSend {
			iconSize = 14
		}
		kit.AppIcon(c, icon, iconSize, fg, b.Hovered() || phase == app.SendStopping)
	})
	b = kit.PressFeedback(b)
	if b.Clicked() {
		switch phase {
		case app.SendStop:
			a.Stop()
		case app.SendReady, app.SendPlan:
			if a.Send() {
				a.FocusComposer = true
			}
		}
	}
	return b
}

// startCompletionAtCaret 从加号菜单插入一个触发词。
func startCompletionAtCaret(a *app.App, c *ui.Context, kind app.TriggerKind) {
	anchor, caret := a.Doc.Selection()
	start, end := anchor, caret
	if start > end {
		start, end = end, start
	}
	token := "$"
	if kind == app.TriggerFile {
		token = "@"
	}
	a.Doc.Edit(func(e *richtext.Edit) {
		e.ReplaceString(start, end, token, richtext.Attributes{})
		e.Select(start+1, start+1)
	})
	a.Completion = app.Completion{}
	a.ScanCompletion()
	a.Composer.Focus(c)
}

// completionPanel 在输入框上方显示过滤后的列表，宽度跟随所属卡片，过窄时
// 使用 640。
func CompletionPanel(a *app.App, c *ui.Context, card ui.Element) {
	if !a.Completion.Open {
		return
	}
	t := c.Theme()
	wasOpen := a.Completion.Open
	width := card.Bounds().W
	if width < 300 {
		width = 640
	}
	panel := ui.PopoverBase(c, card, &a.Completion.Open, func(p ui.Element) {
		// 补全列表面板原先写 18，归并到对话框一档 RadiusDialog（20）。这是有意的
		// 对齐：18 是孤例，kit 的圆角阶梯不为它单立常量；2px 的变化在一张最宽
		// 640 的宽面板上读不出来，反而让它与同组的浮层同档。
		p = p.Width(width).MaxHeight(320).Padding(6).Radius(kit.RadiusDialog).
			AttachTo(card, ui.AnchorTopStart, ui.AnchorBottomStart)
		kit.PopoverPanel(p, t, kit.PopoverStyle{Blur: 24, EdgeMargin: 12})
		p.Children(func() {
			items := a.CompletionItems()
			if len(items) == 0 {
				ui.Text(c, "没有匹配项").FontSize(kit.TextSmall).TextColor(t.TextMuted).Padding(10, 8)
				return
			}
			ui.Row(c).FillWidth().Padding(2, 6).Children(func() {
				ui.Text(c, completionSection(a.Completion.Kind)).FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted)
			})
			// 列表是 listbox，行是 option；名字取分组标题，读屏据此说明
			// 「技能」「文件」等。焦点仍在编辑器上，编辑器用它指向高亮行
			// （ActiveDescendant），方向键移动高亮时读屏跟着读。
			list := ui.Scroll(c).Shrink(1).Role(ui.RoleListBox).Label(completionSection(a.Completion.Kind))
			var active ui.Element
			list.Children(func() {
				for i, item := range items {
					if row := completionRow(a, c, i, item); i == a.Completion.Index {
						active = row
					}
				}
			})
			if editor := c.Resolve(a.Composer); active.Valid() {
				editor.ActiveDescendant(active)
			}
		})
	})
	if wasOpen && panel.Dismissed() {
		a.DismissCompletion()
	}
}

// completionSection 返回列表上方分组标题的名称。
func completionSection(kind app.TriggerKind) string {
	switch kind {
	case app.TriggerCommand:
		return "系统命令"
	case app.TriggerSkill:
		return "技能"
	case app.TriggerFile:
		return "文件"
	case app.TriggerSession:
		return "会话"
	case app.TriggerModelArg:
		return "模型"
	case app.TriggerThinkingArg:
		return "推理强度"
	case app.TriggerAgentArg:
		return "子代理"
	default:
		return "建议"
	}
}

// completionRow 画补全列表的一行，返回它供调用方设为编辑器的 ActiveDescendant。
// 行是 listbox 的一项（option），选中态用 Checked 告诉读屏，不额外画别的东西。
func completionRow(a *app.App, c *ui.Context, i int, item app.CompletionItem) ui.Element {
	t := c.Theme()
	row := ui.Row(c).Height(36).Padding(0, 8).Gap(10).Radius(kit.RadiusControl).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Role(ui.RoleOption)
	selected := i == a.Completion.Index
	row.Checked(selected)
	if selected {
		// 选中态用静态胶囊 SelectedCapsule：它与行插值出来的 RadiusControl 同形，
		// 质感（投影、顶部光泽、内外亮边）与侧栏当前项一致，但不会因行高不同
		// 换轮廓，也没有滑动形变去和编辑器的方向键抢焦点。
		kit.SelectedCapsule(row, t)
	} else {
		row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(hoverRow)))
	}
	row.Children(func() {
		commandRow := a.Completion.Kind == app.TriggerCommand ||
			a.Completion.Kind == app.TriggerModelArg ||
			a.Completion.Kind == app.TriggerThinkingArg ||
			a.Completion.Kind == app.TriggerAgentArg
		if commandRow {
			ui.Text(c, item.Title).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).
				Width(130).SingleLine().Ellipsis("…")
			ui.Text(c, item.Detail).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				Grow(1).SingleLine().Ellipsis("…")
			ui.Text(c, item.Category).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				Width(64).TextAlign(ui.End).SingleLine()
			return
		}
		icon, tone := completionIcon(item, t)
		if tone.A == 0 {
			tone = t.TextMuted
		}
		ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() {
			kit.AppIcon(c, icon, 14, tone, row.Hovered())
		})
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, item.Title).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…")
			if item.Detail != "" {
				ui.Text(c, item.Detail).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			}
		})
		if (item.Tag == app.PluginTag || item.Tag == "Agent") && item.Category != "" {
			ui.Text(c, item.Category).FontSize(kit.TextMeta).TextColor(t.TextMuted).
				Padding(1, 6).Radius(kit.RadiusMicro).Background(t.SurfaceHover.Alpha(0.45)).Shrink(0)
		}
	})
	if i == a.Completion.Index {
		row.ScrollIntoView()
	}
	if row.Clicked() {
		a.Completion.Index = i
		a.ChooseCompletion()
	}
	return row
}

// completionIcon 返回非命令行补全项的图标与颜色：文件用文件图标，子代理用
// 羽毛，会话用消息图标，后两者染品牌强调色，与引用胶囊的配色同源。颜色给零
// 值时调用方用次要文字色。
//
// 强调色取自主题（kit.BrandAccent），不写死品牌玫瑰：暗色外观下同一颗玫瑰
// 要浅一档才看得清，写死色号会让图标在夜色面板上糊成一块。
func completionIcon(item app.CompletionItem, t *ui.Theme) (kit.Icon, ui.Color) {
	switch item.Tag {
	case app.SessionTag:
		return kit.IconMessageSquareDot, kit.BrandAccent(t)
	case app.PluginTag:
		return kit.PluginIcon(item.Icon), kit.BrandAccent(t)
	case "Agent":
		return kit.IconFeather, kit.BrandAccent(t)
	}
	return kit.IconFile, ui.Color{}
}

// contextRing 是模型胶囊旁的小进度环：点击显示请求估算卡片，悬停显示缓存
// 用量。悬停底色与打开态同走一条颜色补间，指针进出不会硬切；按钮本身带
// 按压回缩，与同一行的模型、麦克风、发送按钮一致。
func contextRing(a *app.App, c *ui.Context) ui.Element {
	t := c.Theme()
	pct := a.ContextPercent()
	label := fmt.Sprintf("上下文 %d%%", pct)
	b := ui.ButtonBase(c).Size(28, 28).Radius(kit.RadiusPill(28)).Center().
		Label(label).Cursor(ui.CursorPointer)
	base, hover := ui.Color{}, t.SurfaceHover.Alpha(hoverControl)
	if a.ContextOpen {
		base, hover = t.Accent.Alpha(0.12), t.Accent.Alpha(0.12)
	}
	b.Background(kit.HoverTint(b, base, hover))
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		drawContextRing(p, r, float32(pct)/100, contextRingColor(pct, t), t.TextMuted.Alpha(0.3))
	})
	b = kit.PressFeedback(b)
	if b.Clicked() {
		a.ContextOpen = !a.ContextOpen
		a.PlusOpen, a.PermissionOpen, a.ModelOpen = false, false, false
		a.ProjectMenuOpen = false
		a.CloseCompletionForMenu()
	}
	contextUsageTip(a, c, b)
	return b
}

// contextUsageTip 在指针停在圆环上时显示会话的提示缓存总量。
func contextUsageTip(a *app.App, c *ui.Context, anchor ui.Element) {
	t := c.Theme()
	total := app.ConversationUsage(a.Chat)
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.Width(216).Padding(10, 12).Radius(kit.RadiusBubble).
			MarginBottom(8)
		kit.FrostPanel(tip, t, 20)
		tip.Children(func() {
			usageRows(c, total, a.CacheSilent)
		})
	})
}

// contextRingColor 沿用参考设计：常态为安静的灰色，接近占满时变琥珀色，
// 下一次请求几乎填满窗口时变红。
func contextRingColor(pct int, t *ui.Theme) ui.Color {
	switch {
	case pct >= 92:
		return t.Danger
	case pct >= 80:
		return t.Warning
	default:
		return t.TextMuted
	}
}
func drawContextRing(p *ui.Painter, r ui.Rect, ratio float32, color, track ui.Color) {
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	const radius, width = float32(6), float32(2)
	p.StrokePath((&ui.Path{}).Circle(cx, cy, radius), width, track)
	if ratio > 0 {
		p.StrokePath((&ui.Path{}).Circle(cx, cy, radius).Trim(0, ratio), width, color)
	}
}

// contextCard 打开圆环的说明卡：展示下一次请求的估算值（ContextPercent，取
// 上一次真实请求的输入占比），以及本会话的缓存命中与 token 总量。
func ContextCard(a *app.App, c *ui.Context, anchor ui.Element) {
	t := c.Theme()
	pct := a.ContextPercent()
	ui.PopoverBase(c, anchor, &a.ContextOpen, func(p ui.Element) {
		p = p.Width(240).Padding(12, 14).Radius(kit.RadiusCard).
			AttachTo(anchor, ui.AnchorTopEnd, ui.AnchorBottomEnd).
			AttachEdgeMargin(8).
			MarginBottom(8)
		kit.FrostPanel(p, t, 24)
		p.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, "预计下一次请求").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Text)
				ui.Spacer(c)
				ui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
			})
			ui.Box(c).FillWidth().MarginTop(10).Children(func() {
				usageRows(c, app.ConversationUsage(a.Chat), a.CacheSilent)
			})
			if a.Chat != nil && len(a.Chat.Messages) >= 2 {
				ui.Column(c).FillWidth().MarginTop(10).Gap(6).Children(func() {
					if strings.TrimSpace(a.Chat.Summary) != "" && a.Chat.SummaryAt > 0 {
						ui.Text(c, "已启用对话摘要（/compact clear 可清除）").
							FontSize(kit.TextSmall).TextColor(t.TextMuted)
					}
					btn := kit.ConfigButton(c, "压缩对话", kit.ConfigButtonStyle(0), a.Busy)
					if btn.Clicked() && !a.Busy {
						a.ContextOpen = false
						a.RunCommand("/compact", "")
					}
				})
			}
		})
	})
}

// usageRows 写出会话的缓存与 token 总量；第一次回复上报用量之前显示空状态。
// silent 为真时说明当前端点不回报缓存用量，避免把“命中 0%”读成缓存失效。
func usageRows(c *ui.Context, total app.UsageInfo, silent bool) {
	t := c.Theme()
	if total.IsZero() {
		ui.Text(c, "还没有用量记录").FontSize(kit.TextSmall).TextColor(t.TextMuted)
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, "缓存命中").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Text)
		ui.Spacer(c)
		ui.Text(c, fmt.Sprintf("%d%%", total.HitPercent())).FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
	})
	ui.Text(c, "命中 "+usageTokens(total.CacheReadTokens)+" · 输入 "+usageTokens(total.TotalInput())).
		FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(6)
	detail := "输出 " + usageTokens(total.OutputTokens)
	if total.CacheWriteTokens > 0 {
		detail += " · 写入 " + usageTokens(total.CacheWriteTokens)
	}
	ui.Text(c, detail).FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(2)
	if silent {
		ui.Text(c, "当前端点未返回缓存用量，命中率不可用").
			FontSize(kit.TextSmall).TextColor(t.TextMuted).MarginTop(6).LineHeight(1.4)
	}
}

// usageTokens 写出统计项的 token 数；零写作 0，而不是模型列表里的破折号。
func usageTokens(n int) string {
	if n <= 0 {
		return "0"
	}
	return app.FormatTokens(n)
}

// attachmentKindLabel 是附件卡片第二行：带行号的代码片段显示范围，其余
// 按种类给一句话。
func attachmentKindLabel(att app.Attachment) string {
	if att.Snippet != "" {
		if att.LineFrom == att.LineTo {
			return fmt.Sprintf("第 %d 行", att.LineFrom)
		}
		return fmt.Sprintf("第 %d–%d 行", att.LineFrom, att.LineTo)
	}
	switch att.Kind {
	case app.AttachText:
		return "文本"
	case app.AttachImage:
		return "图片"
	default:
		return "文件"
	}
}

// attachmentRow 是编辑器上方的附件条。
func attachmentRow(a *app.App, c *ui.Context) {
	if len(a.Attachments) == 0 {
		return
	}
	t := c.Theme()
	ui.ScrollHorizontal(c).FillWidth().MarginBottom(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
			for _, att := range a.Attachments {
				if att.Kind == app.AttachImage {
					imageChip(a, c, att, t)
				} else {
					fileChip(a, c, att, t)
				}
			}
		})
	})
}

// imageChip 是 68 DIP 的缩略图，角落带移除按钮。
func imageChip(a *app.App, c *ui.Context, att app.Attachment, t *ui.Theme) {
	chip := ui.Box(c).Size(68, 68).Radius(kit.RadiusControl).Clip()
	chip.Children(func() {
		if att.Thumb != nil {
			ui.Image(c, att.Thumb).Fill().Fit(ui.Cover)
		} else {
			ui.Box(c).Fill().Background(t.SurfaceHover.Alpha(0.6)).Center().Children(func() {
				kit.AppIcon(c, kit.IconFileImage, 20, t.TextMuted, chip.Hovered())
			})
		}
		remove := ui.ButtonBase(c).Size(20, 20).Radius(kit.RadiusPill(20)).Center().
			Label("移除附件：" + att.Name).Tooltip("移除").
			Cursor(ui.CursorPointer)
		remove.Absolute().Right(2).Top(2)
		remove.Background(kit.HoverTint(remove, ui.RGBA(0, 0, 0, 0.62), ui.RGBA(0, 0, 0, 0.8)))
		remove.Children(func() {
			kit.AppIcon(c, kit.IconX, 10, ui.RGBA(255, 255, 255, 0.94), remove.Hovered())
		})
		if remove.Clicked() {
			a.RemoveAttachment(att.ID)
		}
	})
}

// fileChip 是文本或普通文件获得的 56 DIP 卡片。
func fileChip(a *app.App, c *ui.Context, att app.Attachment, t *ui.Theme) {
	chip := ui.Row(c).Height(56).MaxWidth(220).Padding(0, 8).Gap(8).Radius(kit.RadiusCard).
		AlignItems(ui.Center).Background(t.SurfaceHover.Alpha(0.55))
	chip.Children(func() {
		// 40×40 的图标格是行与中等容器，取 RadiusRow。
		ui.Box(c).Size(40, 40).Radius(kit.RadiusRow).Background(t.Surface).Center().Children(func() {
			icon := kit.IconFile
			if att.Kind == app.AttachText {
				icon = kit.IconFileText
			}
			kit.AppIcon(c, icon, 18, t.TextMuted, chip.Hovered())
		})
		ui.Column(c).Gap(1).Shrink(1).Children(func() {
			ui.Text(c, att.Name).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…")
			ui.Text(c, attachmentKindLabel(att)).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
		})
		remove := kit.IconButton(c, kit.IconX, 24, kit.RadiusPill(24), "移除附件："+att.Name)
		if remove.Clicked() {
			a.RemoveAttachment(att.ID)
		}
	})
}

// menuPanel 给弹出层面板套上输入框各菜单共用的磨砂外观。
func menuPanel(a *app.App, c *ui.Context, p ui.Element, width float32, t *ui.Theme) ui.Element {
	// 菜单面板与输入卡同属一级浮层，取 RadiusOverlay。
	p = p.Width(width).Padding(6).Radius(kit.RadiusOverlay).
		AttachEdgeMargin(8).
		Key("menu-panel").
		Transition(ui.ElementTransition{
			Duration: kit.MotionDuration(a.Win != nil, kit.MotionEnter),
			Enter:    &ui.Motion{Opacity: 0, Scale: 0.96, Y: -4},
		})
	kit.FrostPanel(p, t, 26)
	return p
}

// menuTitle 是菜单分区上方的小标题。
func menuTitle(c *ui.Context, title string, t *ui.Theme) {
	ui.Row(c).FillWidth().Padding(2, 6).Children(func() {
		ui.Text(c, title).FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Text)
	})
}

// permissionMenu 列出三种审批模式及其图标和说明。完全访问模式使用琥珀色，
// 与参考设计的标注一致。
func PermissionMenu(a *app.App, c *ui.Context, anchor ui.Element) {
	t := c.Theme()
	ui.PopoverBase(c, anchor, &a.PermissionOpen, func(p ui.Element) {
		p = menuPanel(a, c, p, 288, t)
		p.Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				for i, mode := range app.PermissionList {
					selected := i == a.Permission
					full := i == 2
					// 50 高的两行选项，取 RadiusRow。
					row := ui.Row(c).Height(50).Padding(8).Gap(7).Radius(kit.RadiusRow).
						AlignItems(ui.Start).Cursor(ui.CursorPointer)
					hover := t.SurfaceHover.Alpha(hoverRow)
					if full {
						hover = permissionColor(2, t).Alpha(0.12)
					}
					row.Background(kit.HoverTint(row, ui.Color{}, hover))
					row.Children(func() {
						iconColor := t.TextMuted
						titleColor := t.Text
						detailColor := t.TextMuted
						if full {
							iconColor = permissionColor(2, t)
							titleColor = permissionColor(2, t)
							detailColor = permissionColor(2, t).Alpha(0.8)
						}
						ui.Box(c).Width(14).MarginTop(2).Children(func() {
							kit.AppIcon(c, kit.PermissionIcon(i), 14, iconColor, row.Hovered())
						})
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, mode.Label).FontSize(kit.TextSmall).FontWeight(500).TextColor(titleColor).SingleLine()
							ui.Text(c, mode.Detail).FontSize(kit.TextMeta).TextColor(detailColor).SingleLine().Ellipsis("…")
						})
						if selected {
							kit.AppIcon(c, kit.IconCheck, 11, iconColor, row.Hovered()).MarginTop(2)
						}
					})
					if row.Clicked() {
						a.SetPermission(i)
						a.PermissionOpen = false
						a.Composer.Focus(c)
					}
				}
			})
		})
	})
}

// ModelMenu 先列出模型，再在分隔线下列出强度滑杆和它的档位。
func ModelMenu(a *app.App, c *ui.Context, anchor ui.Element) {
	t := c.Theme()
	if a.ModelOpen {
		// 菜单显示期间星云持续动画。
		c.After(16 * time.Millisecond)
	}
	ui.PopoverBase(c, anchor, &a.ModelOpen, func(p ui.Element) {
		p = menuPanel(a, c, p, 264, t)
		p.Children(func() {
			menuTitle(c, "模型", t)
			models := a.Models()
			ui.Scroll(c).FillWidth().MaxHeight(140).Children(func() {
				ui.Column(c).FillWidth().Gap(1).Children(func() {
					for i, m := range models {
						selected := i == a.Model
						// 34 高的菜单选项行，取 RadiusRow。
						row := ui.Row(c).Height(34).Padding(8, 10).Gap(4).Radius(kit.RadiusRow).
							AlignItems(ui.Center).Cursor(ui.CursorPointer)
						if selected {
							// 与补全行同理：静态胶囊取行自身的 RadiusRow，与侧栏
							// 当前项同一套质感，但不做全圆、不滑动。
							kit.SelectedCapsule(row, t)
						} else {
							row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(hoverRow)))
						}
						row.Children(func() {
							weight := 400
							color := t.TextMuted
							if selected {
								weight, color = 500, t.Text
							}
							ui.Text(c, m.Name).FontSize(kit.TextSmall).FontWeight(weight).TextColor(color).
								Grow(1).SingleLine().Ellipsis("…")
							if m.Provider != "" {
								ui.Text(c, m.Provider).FontSize(kit.TextMeta).TextColor(t.TextMuted).
									MaxWidth(70).SingleLine().Ellipsis("…")
							}
						})
						if row.Clicked() {
							a.SetModel(i)
						}
					}
					if len(models) == 0 {
						ui.Text(c, "还没有模型").FontSize(kit.TextMeta).TextColor(t.TextMuted).
							Padding(6, 10)
					}
				})
			})
			a.SyncLevel()
			ui.Divider(c).Margin(6, 6)

			menuTitle(c, "推理强度", t)
			levels := a.CurrentLevels()
			ui.Column(c).FillWidth().Padding(0, 6).Children(func() {
				levelSlider(a, c, levels)
				levelLabels(a, c, levels)
			})
		})
	})
}

// levelLabels 是强度滑杆下方可点击的档位标签。
func levelLabels(a *app.App, c *ui.Context, levels []string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Justify(ui.SpaceBetween).Padding(3, 0, 4, 0).Children(func() {
		for i, level := range levels {
			selected := i == a.Level
			color, weight := t.TextMuted, 400
			if selected {
				color, weight = effortTextColor(i, len(levels), t), 600
			}
			b := ui.ButtonBase(c).Height(23).Padding(3, 2).Radius(kit.RadiusChip).
				Label("推理强度：" + level).Cursor(ui.CursorPointer)
			if b.Hovered() && !selected {
				color = t.Text
			}
			b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(hoverControl)))
			b = kit.PressFeedback(b)
			b.Children(func() {
				ui.Text(c, level).FontSize(kit.TextMeta).FontWeight(weight).TextColor(color).SingleLine()
			})
			if b.Clicked() {
				a.LevelValue = float64(i)
				a.Level = i
			}
		}
	})
}

// PlusMenu 提供添加文件、插入技能或文件引用，以及 MCP 服务器入口。
func PlusMenu(a *app.App, c *ui.Context, anchor ui.Element) {
	t := c.Theme()
	ui.PopoverBase(c, anchor, &a.PlusOpen, func(p ui.Element) {
		p = menuPanel(a, c, p, 200, t)
		p.Children(func() {
			attach := ui.Row(c).Height(32).Padding(0, 10).Gap(8).Radius(kit.RadiusControl).
				AlignItems(ui.Center).Cursor(ui.CursorPointer)
			attach.Background(kit.HoverTint(attach, ui.Color{}, t.SurfaceHover.Alpha(hoverRow)))
			attach.Children(func() {
				kit.AppIcon(c, kit.IconPaperclip, 16, t.TextMuted, attach.Hovered())
				ui.Text(c, "添加文件").FontSize(kit.TextSmall).TextColor(t.Text)
			})
			if attach.Clicked() {
				a.PlusOpen = false
				a.PickFiles()
			}
			ui.Divider(c).Margin(4, 2)

			rows := []struct {
				label string
				icon  kit.Icon
				kind  app.TriggerKind
			}{
				{label: "插入技能", icon: kit.IconSparkles, kind: app.TriggerSkill},
				{label: "引用文件", icon: kit.IconFile, kind: app.TriggerFile},
			}
			for _, entry := range rows {
				row := ui.Row(c).Height(32).Padding(0, 10).Gap(8).Radius(kit.RadiusControl).
					AlignItems(ui.Center).Cursor(ui.CursorPointer)
				row.Background(kit.HoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(hoverRow)))
				row.Children(func() {
					kit.AppIcon(c, entry.icon, 16, t.TextMuted, row.Hovered())
					ui.Text(c, entry.label).FontSize(kit.TextSmall)
				})
				if row.Clicked() {
					a.PlusOpen = false
					startCompletionAtCaret(a, c, entry.kind)
				}
			}
			mcpRow := ui.Row(c).Height(32).Padding(0, 10).Gap(8).Radius(kit.RadiusControl).
				AlignItems(ui.Center).Cursor(ui.CursorPointer)
			mcpRow.Background(kit.HoverTint(mcpRow, ui.Color{}, t.SurfaceHover.Alpha(hoverRow)))
			mcpRow.Children(func() {
				kit.AppIcon(c, kit.IconBlocks, 16, t.TextMuted, mcpRow.Hovered())
				ui.Text(c, "MCP 服务器").FontSize(kit.TextSmall)
			})
			if mcpRow.Clicked() {
				a.PlusOpen = false
				a.OpenSettingsTab(app.SettingsMCP)
			}
			ui.Divider(c).Margin(4, 2)
			// 语音通话单独一行放在最下面：它换的是整个交互方式，不与
			// 上面三条「给这条消息加点东西」的条目混在一起。
			callRow := ui.Row(c).Height(32).Padding(0, 10).Gap(8).Radius(kit.RadiusControl).
				AlignItems(ui.Center).Cursor(ui.CursorPointer)
			callRow.Background(kit.HoverTint(callRow, ui.Color{}, t.SurfaceHover.Alpha(hoverRow)))
			callRow.Children(func() {
				kit.AppIcon(c, kit.IconPhone, 16, t.TextMuted, callRow.Hovered())
				ui.Text(c, "语音通话").FontSize(kit.TextSmall)
			})
			if callRow.Clicked() {
				a.PlusOpen = false
				a.StartVoiceCall()
			}
		})
	})
}

// effortHue 返回参考设计滑杆经过的色相：低端 210，顶端 273，由比例的平方
// 驱动。
func effortHue(ratio float64) float64 {
	return 210 + ratio*ratio*63
}

// effortTone 把 HSL 转换为颜色，与参考设计的 hsla() 颜色一致。
func effortTone(h, s, l float64) ui.Color {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	s /= 100
	l /= 100
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	toByte := func(v float64) uint8 {
		v = (v + m) * 255
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v + 0.5)
	}
	return ui.RGBA(toByte(r), toByte(g), toByte(b), 1)
}

// effortTextColor 返回第 i 个档位的标签颜色：与填充在该档位的色相相同，
// 浅色主题下更深，深色主题下更浅。
func effortTextColor(i, count int, t *ui.Theme) ui.Color {
	ratio := 0.0
	if count > 1 {
		ratio = float64(i) / float64(count-1)
	}
	lightness := 43.0
	if t.Dark {
		lightness = 70
	}
	return effortTone(effortHue(ratio), 75, lightness)
}

// levelSlider 是强度控件：参考设计的胶囊滑轨、裁剪到已填充一侧的渐变画布、
// 档位圆点，以及白色的果冻拇指。
func levelSlider(a *app.App, c *ui.Context, levels []string) ui.Element {
	t := c.Theme()
	hi := float64(0)
	if len(levels) > 1 {
		hi = float64(len(levels) - 1)
	}
	s := ui.SliderBase(c.Key("level-slider"), &a.LevelValue, 0, hi).
		Height(30).FillWidth().
		Label("推理强度滑块").Cursor(ui.CursorPointer)
	pressed := s.Pressed()
	if pressed {
		s.Cursor(ui.CursorGrabbing)
	}
	if !pressed {
		a.SyncLevel()
		a.LevelValue = float64(a.Level)
	}
	a.UpdateEffort(pressed, a.Now)
	ratio := float32(a.EffortRatio())
	s.Draw(func(p *ui.Painter, r ui.Rect) {
		drawLevelSlider(p, r, ratio, a.CloudPhase, a.EffortPress, a.EffortBody, a.EffortLean, len(levels), t)
	})
	return s
}

// drawLevelSlider 在元素的盒子里绘制参考设计的滑杆。
func drawLevelSlider(p *ui.Painter, r ui.Rect, ratio float32, phase float64, press, body, lean float32, count int, t *ui.Theme) {
	if count <= 0 {
		return
	}
	const (
		trackH = float32(30)
		inset  = float32(16)
		size   = float32(26)
	)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	track := ui.Rect{X: r.X, Y: r.Y + (r.H-trackH)/2, W: r.W, H: trackH}
	if track.W <= 0 {
		return
	}
	radius := trackH / 2
	cy := track.Y + track.H/2

	// 未填充的滑轨：主题背景向文字色混合 10%。
	p.Fill(track, t.Background.Mix(t.Text, 0.10), radius)

	hue := effortHue(float64(ratio))
	fillW := 2*inset + (track.W-2*inset)*ratio
	fill := ui.Rect{X: track.X, Y: track.Y, W: fillW, H: track.H}
	p.Clip(fill, radius, func() {
		// 参考画布：从近黑渐变到当前档位的色相。
		p.FillGradient(fill, ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{
				{Color: ui.Hex("#30343a"), At: 0},
				{Color: effortTone(hue-12, 38, 47), At: 0.28},
				{Color: effortTone(hue, 79, 70), At: 0.65},
				{Color: effortTone(hue+5, 88, 70), At: 1},
			},
		}, radius)

		// 七条漂移的波纹线，填充越宽越亮。
		for layer := 0; layer < 7; layer++ {
			path := &ui.Path{}
			first := true
			for x := float32(0); x <= track.W+4; x += 4 {
				y := float64(track.H)*(0.12+float64(layer)*0.15) +
					math.Sin(float64(x)*0.034+phase+float64(layer)*1.8)*5 +
					math.Sin(float64(x)*0.079-phase*0.6+float64(layer))*2 -
					float64(x)*0.035
				if first {
					path.MoveTo(track.X+x, track.Y+float32(y))
					first = false
				} else {
					path.LineTo(track.X+x, track.Y+float32(y))
				}
			}
			alpha := float32(0.06 + float64(ratio)*0.025)
			p.StrokePath(path, 2+float32(layer%3)*2, effortTone(hue+float64(layer)*2, 90, 87).Alpha(alpha))
		}

		// 填充与拇指相接处的一团柔光。
		gx := track.X + fillW*(0.6+float32(math.Sin(phase*0.7))*0.12)
		gy := track.Y + track.H*0.7
		glow := ui.Rect{X: gx - 46, Y: gy - 46, W: 92, H: 92}
		p.FillRadialGradient(glow, ui.RadialGradient{
			Radius: 46,
			Stops: []ui.GradientStop{
				{Color: effortTone(hue-12, 100, 88).Alpha(0.35), At: 0},
				{Color: effortTone(hue, 100, 80).Alpha(0), At: 1},
			},
		}, 0)

		// 漂移的微粒，越靠近填充前沿越密。
		for i, q := range app.EffortParticles {
			x := track.X + float32(math.Mod(float64(q.X)+phase*float64(q.Speed)*0.08, 1))*track.W
			y := track.Y + float32(math.Mod(float64(q.Y)-phase*float64(q.Speed)*0.04+1, 1))*track.H
			fade := float32(math.Min(1, float64(x-track.X)/55))
			twinkle := 0.45 + 0.25*math.Sin(phase*2+float64(i)*1.9)
			alpha := fade * float32(twinkle) * (0.4 + ratio*0.6)
			if alpha <= 0 {
				continue
			}
			if alpha > 1 {
				alpha = 1
			}
			rad := q.Size * (0.65 + ratio*0.35)
			p.Fill(circleRect(x, y, rad), ui.RGBA(255, 255, 255, 1).Alpha(alpha), rad)
		}

		// 渐变的宽大区域上覆一层暗色。
		p.FillGradient(fill, ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{
				{Color: ui.RGBA(36, 39, 44, 0.8), At: 0},
				{Color: ui.RGBA(36, 39, 44, 0), At: 0.45},
			},
		}, radius)
	})

	// 档位处的圆点，填充到达末端后消失。
	if ratio < 0.999 {
		for i := 0; i < count; i++ {
			x := track.X + inset
			if count > 1 {
				x += (track.W - 2*inset) * float32(i) / float32(count-1)
			}
			p.Fill(circleRect(x, cy, 2), t.Text.Alpha(0.3), 2)
		}
	}

	// 白色拇指：按下时压扁，朝拖动方向拉伸。
	sx := (1 + body) * press
	sy := (1 - body*0.3) * press
	w, h := size*sx, size*sy
	cx := track.X + inset + (track.W-2*inset)*ratio - lean*9
	left := (0.5 + lean*0.32) * w
	right := (0.5 - lean*0.24) * w
	radii := [4]float32{left, right, right, left}
	thumb := ui.Rect{X: cx - w/2, Y: cy - h/2, W: w, H: h}
	p.FillRadii(ui.Rect{X: thumb.X, Y: thumb.Y + 1.5, W: w + 2, H: h + 2}, radii, ui.RGBA(0, 0, 0, 0.16))
	p.FillRadii(ui.Rect{X: thumb.X - 1, Y: thumb.Y - 1, W: w + 2, H: h + 2}, radii, t.Text.Alpha(0.10))
	p.FillRadii(thumb, radii, ui.Hex("#fafafa"))
}
func circleRect(x, y, r float32) ui.Rect {
	return ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}
}
