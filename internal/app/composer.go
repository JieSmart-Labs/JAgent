package app

import (
	"strings"

	"jagent/internal/logx"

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
	// 从代码视图挑的片段总要带上正文：用户挑它就是为了让模型看到这段代码，
	// 而不是给个文件名让它自己去读。整份文件附件仍只列文件名。
	text = appendAttachedSnippets(text, a.Attachments)
	if text == "" && len(a.Attachments) > 0 {
		text = attachmentMessage(a.Attachments)
	}
	a.Doc.SetText(richtext.NewText(""))
	a.Completion = Completion{}
	if name, arg, ok := ParseCommand(text); ok {
		a.syncSidebarTab()
		a.FocusComposer = true
		a.RunCommand(name, arg)
		return true
	}
	// 开头的 @子代理名 是一次手动委派：不进入主回合，直接交给子代理跑。
	if def, task, ok := a.parseAgentMention(text); ok {
		a.Attachments = nil
		a.syncSidebarTab()
		a.FocusComposer = true
		return a.StartAgentFromComposer(def, task)
	}
	a.Attachments = nil
	a.syncSidebarTab()
	a.startExchange(text, named)
	// 这一轮已经捕获 Plan 模式；徽标为下一份草稿清除。
	a.PlanMode = false
	return true
}

// onEditorKey 在编辑器处理按键之前接管输入框需要的按键。
func (a *App) OnEditorKey(key ui.Key, mods ui.Modifiers) bool {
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
	if key == ui.KeyEnter && mods == 0 {
		// 参考设计在回复进行中会吞掉 Enter，因此它既不发送也不换行。
		if a.Busy {
			return true
		}
		return a.Send()
	}
	return false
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
	logx.Noticef("chat", "permission=%d Conversation=%s", i, a.Chat.ID)
	if a.ChatStore == nil {
		return
	}
	if err := a.ChatStore.UpdatePermission(a.Chat.ID, i); err != nil {
		a.setChatError(err)
	}
}
