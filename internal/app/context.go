package app

import ()

// contextPercent 返回下一次请求预计占用模型窗口的比例。
// 目前是占位值：始终返回 0，尚未按真实用量估算。
func (a *App) ContextPercent() int {
	return 0
}
