package app

import (
	"jagent/internal/logx"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// NavItem 是侧栏导航中的一项。
type NavItem struct {
	Label string
	Icon  *ui.SVG
}

// newChat 结束正在进行的回复并开始一条新会话。被留下的会话已经保存。
// 新会话沿用当前工作区；若该目录是一个项目，则归入该项目。
func (a *App) NewChat() {
	previous, previousCount := "", 0
	if a.Chat != nil {
		previous, previousCount = a.Chat.ID, len(a.Chat.Messages)
	}
	a.settleStreamForReset()
	a.clearSuggestion()
	// 识别结果属于发起它的草稿：新会话不接收上一段录音的文字。
	a.discardVoice()
	a.ChatEpoch++
	a.Busy, a.Stopping = false, false
	a.Doc.SetText(richtext.NewText(""))
	a.Completion = Completion{}
	a.Attachments = nil
	a.PlanMode = false
	a.Section = 0
	a.Chat = NewConversation()
	a.Chat.Workspace = a.WorkspaceRoot
	a.Chat.ProjectID = a.projectIDForRoot(a.WorkspaceRoot)
	// 新会话沿用当前选中的审批模式，也就是用户最后一次的选择。
	a.Permission = clampPermission(a.Permission)
	a.Chat.Permission = a.Permission
	a.Diffs = nil
	a.ChatList = ui.ListState{}
	a.EditingKey = 0
	a.CopiedKey = 0
	a.ActivityOpen = false
	a.ProjectMenuOpen = false
	logx.Noticef("chat", "new Conversation=%s previous=%s messages=%d project=%s", a.Chat.ID, previous, previousCount, a.Chat.ProjectID)
}
