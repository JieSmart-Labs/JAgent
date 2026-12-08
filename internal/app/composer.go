package app

import (
	"strings"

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

func (a *App) TagStyle(tag string, s *ui.Span) {
	switch tag {
	case "Skill":
		s.Color = ui.Hex("#38bdf8")
	case "file":
		s.Color = ui.Hex("#2dd4bf")
	}
}

// send 清空草稿和文件，在本地执行命令，或追加这一轮并启动可被停止按钮结束
// 的回复。
func (a *App) Send() bool {
	if a.Busy || !a.CanSend() {
		return false
	}
	text := strings.TrimSpace(a.Doc.Text().PlainText())
	named := a.NamedSkillsFromDoc()
	if text == "" && len(a.Attachments) > 0 {
		text = attachmentMessage(a.Attachments)
	}
	a.Doc.SetText(richtext.NewText(""))
	a.Completion = Completion{}
	if name, arg, ok := ParseCommand(text); ok {
		a.Section = 0
		a.FocusComposer = true
		a.RunCommand(name, arg)
		return true
	}
	a.Attachments = nil
	a.Section = 0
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
	if key == ui.KeyEnter && mods == 0 {
		// 参考设计在回复进行中会吞掉 Enter，因此它既不发送也不换行。
		if a.Busy {
			return true
		}
		return a.Send()
	}
	return false
}

// permissionName 返回选中的审批模式，超出列表时取第一个。
func (a *App) PermissionName() string {
	i := a.Permission
	if i < 0 || i >= len(PermissionList) {
		return PermissionList[0].Label
	}
	return PermissionList[i].Label
}
