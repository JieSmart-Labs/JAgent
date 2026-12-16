package app

import (
	"context"
	"strings"

	"jagent/internal/logx"
	"jagent/internal/plugins"
	"jagent/internal/textutil"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// SendPhase 表示发送按钮当前的动作。
type SendPhase int

const (
	SendIdle SendPhase = iota
	SendReady
	SendPlan
	SendStop
	SendStopping
)

// Phase 返回当前发送阶段。
func (a *App) Phase() SendPhase {
	switch {
	case a.Busy && a.Stopping:
		return SendStopping
	case a.Busy:
		return SendStop
	case a.CanSend() && a.PlanMode:
		return SendPlan
	case a.CanSend():
		return SendReady
	default:
		return SendIdle
	}
}

// canSend 报告草稿是否带有文字或文件。
func (a *App) CanSend() bool {
	return strings.TrimSpace(a.Doc.Text().PlainText()) != "" || len(a.Attachments) > 0
}

// send 清空草稿和文件，在本地执行命令，或追加这一轮并启动可被停止按钮结束
// 的回复。
func (a *App) Send() bool {
	if a.Busy || !a.CanSend() {
		return false
	}
	text := strings.TrimSpace(a.Doc.Text().PlainText())
	named := a.NamedSkillsFromDoc()
	// 被 # 引用的会话要在清空草稿之前取出：系统提示需要它们的标题与 ID，
	// 而模型随后用 session 工具去读内容。
	refs := a.ReferencedSessions()
	// 图片在清空附件之前取出：粘贴的图只存在内存里，清空后就没了。
	images := attachmentImages(a.Attachments)
	// 从代码视图挑的片段总要带上正文：用户挑它就是为了让模型看到这段代码，
	// 而不是给个文件名让它自己去读。整份文件附件仍只列文件名；图片另走
	// 视觉内容块，不再混进这句文件名清单。
	text = appendAttachedSnippets(text, a.Attachments)
	if text == "" {
		text = attachmentMessage(a.Attachments)
	}
	if name, arg, ok := ParseCommand(text); ok {
		a.Doc.SetText(richtext.NewText(""))
		a.Completion = Completion{}
		a.syncSidebarTab()
		a.FocusComposer = true
		a.RunCommand(name, arg)
		return true
	}
	// UserPromptSubmit 在消息进入回合或 @子代理委派之前跑；deny 时消息不发出，
	// 草稿与附件都留着，用户可以改完再发。
	if outcome := a.runHooks(context.Background(), plugins.HookUserPromptSubmit, plugins.HookDecisionAllow, a.promptHookPayload(text)); outcome.Decision == plugins.HookDecisionDeny {
		reason := strings.TrimSpace(outcome.Text)
		if reason == "" {
			reason = "插件拒绝了这次提交。"
		}
		logx.Noticef("chat", "send blocked by UserPromptSubmit hook")
		a.addLocalMessage("消息没有发出：" + reason)
		return true
	}
	// 开头的 @子代理名 是一次手动委派：不进入主回合，直接交给子代理跑。
	// 若行首是用户通过补全选中的 @插件胶囊（PluginTag），则留给主回合处理，避免被同名子代理劫持。
	if !a.docStartsWithPluginTag() {
		if def, task, ok := a.parseAgentMention(text); ok {
			a.Doc.SetText(richtext.NewText(""))
			a.Completion = Completion{}
			a.Attachments = nil
			a.syncSidebarTab()
			a.FocusComposer = true
			return a.StartAgentFromComposer(def, task)
		}
	}
	a.Doc.SetText(richtext.NewText(""))
	a.Completion = Completion{}
	a.Attachments = nil
	a.syncSidebarTab()
	a.startExchange(text, named, refs, images)
	// 这一轮已经捕获 Plan 模式；徽标为下一份草稿清除。
	a.PlanMode = false
	return true
}

// OnEditorCommand 在编辑器执行菜单命令之前接管输入框需要的命令。粘贴图片
// 走这里：macOS 的菜单栏在窗口之前拿到 ⌘V 并发来 "paste"，编辑器的 OnKey
// 看不到它。
func (a *App) OnEditorCommand(name string) bool {
	if name != "paste" && name != "pasteAndMatchStyle" {
		return false
	}
	return a.PasteAttachment()
}

// onEditorKey 在编辑器处理按键之前接管输入框需要的按键。
func (a *App) OnEditorKey(key ui.Key, mods ui.Modifiers) bool {
	// 快捷键路径的粘贴：剪贴板里是图片时变成附件，返回已处理。
	if key == ui.KeyV && mods == ui.Cmd && a.PasteAttachment() {
		return true
	}
	a.ScanCompletion()
	if a.Completion.Open {
		switch key {
		case ui.KeyUp:
			a.moveCompletion(-1)
			return true
		case ui.KeyDown:
			a.moveCompletion(1)
			return true
		case ui.KeyEnter, ui.KeyTab:
			return a.ChooseCompletion()
		case ui.KeyEscape:
			a.DismissCompletion()
			return true
		}
	}
	// 输入框为空时，右方向键采纳上方展示的下一条消息预测；有草稿后
	// 预测隐藏，方向键恢复编辑器的光标移动。
	if key == ui.KeyRight && mods == 0 && a.SuggestionText() != "" {
		return a.AcceptSuggestion()
	}
	// 引用与命令是一整块：退格或删除只要碰到它，就整块删掉，不必逐字删。
	if mods == 0 && (key == ui.KeyBackspace || key == ui.KeyDelete) {
		if a.deleteChipAtCaret(key == ui.KeyBackspace) {
			return true
		}
		// 没命中整块（例如删的是引用后面的空格），也不能让光标继承引用
		// 留下的标记：把打字属性清空，之后输入的是正常正文。
		a.clearChipTyping()
	}
	if key == ui.KeyEnter && mods == 0 {
		// 参考设计在回复进行中会吞掉 Enter，因此它既不发送也不换行。
		if a.Busy {
			return true
		}
		return a.Send()
	}
	return false
}

// deleteChipAtCaret 在光标紧邻一个引用或命令时整块删掉它，返回是否已处理。
// backspace 为真看光标左侧，否则看右侧。整块删除只对光标贴着引用边界、
// 且没有选区时生效；有选区时交给编辑器自己删，符合普通编辑习惯。
func (a *App) deleteChipAtCaret(backspace bool) bool {
	if a.Doc == nil {
		return false
	}
	anchor, caret := a.Doc.Selection()
	if anchor != caret {
		return false
	}
	plain := a.Doc.Text().PlainText()
	titles := a.SessionTitles()
	at := caret
	if backspace {
		at--
	}
	tok, ok := textutil.TokenAt(plain, at, titles)
	if !ok {
		return false
	}
	// 只在光标正好贴着引用的一端时才整块删：光标在引用中间时按普通字符走，
	// 用户可以逐字改标题。
	if backspace && caret != tok.End {
		return false
	}
	if !backspace && caret != tok.Start {
		return false
	}
	a.Doc.Edit(func(e *richtext.Edit) {
		e.ReplaceString(tok.Start, tok.End, "", richtext.Attributes{})
		e.Select(tok.Start, tok.Start)
	})
	// 删完要显式清掉打字属性：光标此时紧挨着前一个字符，编辑器会沿用它的
	// 属性，而引用前后的字符可能还带着标记，下一个字会跟着被染色。
	a.Doc.SetTypingAttributes(richtext.Attributes{})
	logx.Verbosef("chat", "chip removed kind=%s chars=%d", textutil.TokenKindName(tok.Kind), tok.End-tok.Start)
	return true
}

// clearChipTyping 清掉光标处继承来的标记与颜色。引用是带标记的文本段，光标
// 贴着它时编辑器会把它的 Tag 当作打字属性，下一个字就会跟着染色；后退一步
// 显式清空，保证引用之后输入的都是普通正文。
func (a *App) clearChipTyping() {
	if a.Doc == nil {
		return
	}
	if attrs := a.Doc.TypingAttributes(); attrs.Tag != "" || attrs.Color.A != 0 || attrs.Background.A != 0 {
		a.Doc.SetTypingAttributes(richtext.Attributes{})
	}
}

// PermissionName 返回选中的审批模式，超出列表时取第一个。
func (a *App) PermissionName() string {
	i := a.Permission
	if i < 0 || i >= len(PermissionList) {
		return PermissionList[0].Label
	}
	return PermissionList[i].Label
}

// SetPermission 选择审批模式并记到当前会话。切换回会话或重启后恢复这个
// 选择；会话还没写入数据库时，值在第一次发送创建会话行时一并写入。
func (a *App) SetPermission(i int) {
	if i < 0 || i >= len(PermissionList) {
		return
	}
	a.Permission = i
	if a.Chat == nil {
		logx.Noticef("chat", "permission=%d", i)
		return
	}
	a.Chat.Permission = i
	logx.Noticef("chat", "permission=%d conversation=%s", i, a.Chat.ID)
	if a.ChatStore == nil {
		return
	}
	if err := a.ChatStore.UpdatePermission(a.Chat.ID, i); err != nil {
		a.setChatError(err)
	}
}

// docStartsWithPluginTag 报告输入框开头非空白片段是否带有 PluginTag（用户点选的 @插件胶囊）。
func (a *App) docStartsWithPluginTag() bool {
	if a.Doc == nil {
		return false
	}
	doc := a.Doc.Text()
	for _, run := range doc.Runs(0, doc.Len()) {
		if strings.TrimSpace(run.Text) == "" {
			continue
		}
		return run.Attributes.Tag == PluginTag
	}
	return false
}
