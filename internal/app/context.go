package app

// ContextPercent 返回下一次请求预计占用模型窗口的比例：上一次请求实际
// 发出的输入（含缓存读写）除以当前模型的上下文长度。没有用量记录或模型
// 没配上下文长度时返回 0，界面上就以空环呈现，不编一个数出来。
func (a *App) ContextPercent() int {
	_, model, ok := a.selectedModel()
	if !ok || model.Context <= 0 {
		return 0
	}
	if a.LastRequestInput <= 0 {
		return 0
	}
	pct := a.LastRequestInput * 100 / model.Context
	if pct > 100 {
		pct = 100
	}
	return pct
}
