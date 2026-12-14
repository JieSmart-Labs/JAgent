// Package subagent 是子代理会话的只读页面：顶部一条头行说明是哪个子代理、
// 什么任务、现在什么状态，下面复用对话视图展示它的完整过程。
//
// 用户不能给子代理发消息，因此这一页没有输入卡；要干预时由主模型通过 agent
// 工具转达。
package subagent

import (
	"jagent/internal/app"
	uichat "jagent/internal/ui/chat"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// Conversation 是右栏子代理标签画的过程视图：只有对话列表，没有头行。
// 标签栏与栏顶已经说明了这是哪个子代理，栏内不必再重复一次返回按钮与
// 标题。conversation 为空时画一行空态。
func Conversation(a *app.App, c *ui.Context, conv *app.Conversation) {
	if conv == nil {
		missingState(c, false)
		return
	}
	convView(a, c, conv)
}

// View 绘制子代理页：头行加只读的对话列表。
func View(a *app.App, c *ui.Context) {
	conv := a.SubagentConversation()
	ui.Column(c).FillWidth().FillHeight().Gap(10).Children(func() {
		header(a, c, conv)
		if conv == nil {
			missingState(c, true)
			return
		}
		convView(a, c, conv)
	})
}

// missingState 是子代理会话已经不在了时的空态。grow 为真时取满剩余高度
// （整页场景），否则按外层给的高度铺满（右栏标签内嵌场景）。
func missingState(c *ui.Context, grow bool) {
	row := ui.Row(c).FillWidth().Justify(ui.Center).AlignItems(ui.Center)
	if grow {
		row.Grow(1)
	} else {
		row.FillHeight()
	}
	row.Children(func() {
		ui.Text(c, "这条子代理会话已经不存在了。").
			FontSize(kit.TextSmall).TextColor(c.Theme().TextMuted)
	})
}

// convView 画只读的对话列表，两条入口共用。
func convView(a *app.App, c *ui.Context, conv *app.Conversation) {
	uichat.ViewOf(a, c, conv)
}

// header 是一条玻璃头行：返回、子代理名、任务、状态与停止按钮。
func header(a *app.App, c *ui.Context, conv *app.Conversation) {
	t := c.Theme()
	name, task := "子代理", ""
	if conv != nil {
		name, task = conv.AgentName, conv.AgentTask
		if task == "" {
			task = conv.Title
		}
	}
	sub := a.SubagentByID(a.SubagentView)

	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(2, 0).Children(func() {
		back := ui.ButtonBase(c).Key("subagent-back").Height(26).Padding(0, 9).
			Radius(8 /* TODO(kit): 换 kit.RadiusField(8) */).
			AlignItems(ui.Center).Label("返回").Cursor(ui.CursorPointer).Tooltip("回到主对话")
		back.Background(kit.HoverTint(back, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
		back.Children(func() {
			ui.Text(c, "返回").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.TextMuted)
		})
		if back.Clicked() {
			a.CloseSubagent()
		}

		kit.AppIcon(c, kit.IconSparkles, 14, t.Accent, false)
		ui.Column(c).Grow(1).Gap(1).Clip().Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, name).FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Accent).SingleLine()
				ui.Text(c, statusLabel(sub)).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
			})
			ui.Text(c, task).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
		})
		if sub != nil && sub.Active() {
			stop := ui.ButtonBase(c).Key("subagent-stop").Height(26).Padding(0, 11).
				Radius(8 /* TODO(kit): 换 kit.RadiusField(8) */).
				AlignItems(ui.Center).Label("停止").Cursor(ui.CursorPointer)
			stop.Background(kit.HoverTint(stop, t.Danger.Alpha(0.12), t.Danger.Alpha(0.2)))
			stop.Children(func() {
				ui.Text(c, "停止").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Danger)
			})
			if stop.Clicked() {
				a.StopSubagent(a.SubagentView)
			}
		}
	})
}

// statusLabel 把运行状态写成一行字。
func statusLabel(sub *app.Subagent) string {
	if sub == nil {
		return "已结束"
	}
	switch sub.Status {
	case app.SubagentStarting:
		return "准备中"
	case app.SubagentRunning:
		if sub.Step != "" {
			return sub.Step
		}
		return "运行中"
	case app.SubagentWaiting:
		return "等待批准"
	case app.SubagentDone:
		return "已完成"
	case app.SubagentFailed:
		return "失败"
	case app.SubagentStopped:
		return "已停止"
	}
	return string(sub.Status)
}
