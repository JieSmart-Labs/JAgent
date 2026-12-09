package app

import (
	"errors"
	"fmt"
	"time"

	"jagent/internal/logx"
)

// Guard 返回一个供 defer 调用的函数，把 what 所述的这段后台工作里的 panic
// 记进日志并留成一条对话区提示，而不是让整个进程退出。
//
// 它只处理 panic 本身：调用方仍需保证自己那条后台通道（回合、子代理、MCP
// 连接）走完正常的收尾，否则界面会停在“进行中”。回合类的收尾见 guardTurn。
// 返回的函数不持有 a 以外的状态，可重复调用。
func (a *App) Guard(domain, what string) func() {
	return func() {
		if r := recover(); r != nil {
			a.reportFault(domain, what, r)
		}
	}
}

// reportFault 记下一次恢复的 panic：完整堆栈进日志，摘要进提示条。
func (a *App) reportFault(domain, what string, r any) {
	logx.Panicf(domain, what, r)
	a.Fault = fmt.Sprintf("%s：%v", what, r)
	a.FaultAt = time.Now()
}

// guardTurn 是回合循环的收尾守卫：panic 时先记录，再把这条回复按失败收尾，
// 清掉 busy/stopping 与流句柄，使输入卡从“停止”回到“发送”。
func (a *App) guardTurn(epoch int, msg *ChatMessage) func() {
	return func() {
		r := recover()
		if r == nil {
			return
		}
		a.reportFault("agent", "对话回合", r)
		a.finishOnMain(epoch, msg, errors.New("内部错误，本轮已中止"))
	}
}

// guardSubagent 是子代理循环的收尾守卫：panic 时记录并把子代理标成失败，
// 使卡片不再停在“运行中”，父会话也不会被挂住。占位消息由子代理循环自己
// 创建，panic 可能发生在它之前，所以这里只按会话 ID 收尾。
func (a *App) guardSubagent(convID string) func() {
	return func() {
		r := recover()
		if r == nil {
			return
		}
		a.reportFault("agent", "子代理回合", r)
		a.failSubagent(convID, "内部错误，子代理已中止")
	}
}
