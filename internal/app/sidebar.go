package app

import (
	"jagent/internal/logx"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// 侧栏选项卡：只有一个动作入口，下面的列表与空会话的项目归属都跟着它走。
const (
	SidebarChat    = 0
	SidebarProject = 1
)

// newChat 结束正在进行的回复并开始一条新会话。被留下的会话已经保存。
// 项目选项卡下新会话落在当前项目里；聊天选项卡下不属于任何项目，并换到它
// 自己的沙箱目录，不再借用上一个项目的文件夹。
func (a *App) NewChat() {
	previous, previousCount := "", 0
	if a.Chat != nil {
		previous, previousCount = a.Chat.ID, len(a.Chat.Messages)
	}
	// 目标项目要在换掉 a.Chat 之前定下来：它看的是即将离开的那条会话。
	project, inProject := ProjectGroup{}, false
	if a.Section == SidebarProject {
		project, inProject = a.currentProject()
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
	a.Chat = NewConversation()
	a.Chat.Workspace = a.WorkspaceRoot
	if a.Section == SidebarProject {
		// 项目选项卡下把新会话放进项目文件夹；工程目录不可用时留在当前
		// 工作区，只丢项目归属，会话本身照常开始。
		if inProject && a.SetWorkspace(project.Root, true) {
			a.Chat.Workspace = project.Root
			a.Chat.ProjectID = project.ID
		} else if id := a.projectIDForRoot(a.WorkspaceRoot); id != "" {
			// 项目列表还没载入（例如首次启动）时退回当前目录的归属：
			// 当前文件夹本身就是一个项目，新会话就落在它下面。
			a.Chat.ProjectID = id
		}
	} else {
		// 聊天选项卡：换到这条会话自己的沙箱，工具、文件树与终端都落在
		// 那里，不会读写上一个项目的文件。建不出来时退回启动目录。
		root := a.ensureChatWorkspace(a.Chat.ID)
		if root == "" {
			root = a.LaunchRoot
		}
		a.SetWorkspace(root, true)
		a.Chat.ProjectID = ""
	}
	// 新会话沿用当前选中的审批模式，也就是用户最后一次的选择。
	a.Permission = clampPermission(a.Permission)
	a.Chat.Permission = a.Permission
	a.Diffs = nil
	a.clearMessageImages()
	a.ChatList = ui.ListState{}
	a.EditingKey = 0
	a.CopiedKey = 0
	a.ActivityOpen = ActivityPaneNone
	a.ProjectMenuOpen = false
	logx.Noticef("chat", "new Conversation=%s previous=%s messages=%d project=%s", a.Chat.ID, previous, previousCount, a.Chat.ProjectID)
}
