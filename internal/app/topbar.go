package app

// explorerLabel 返回右侧栏开关当前动作的名称。
func (a *App) ExplorerLabel() string {
	if a.ExplorerOpen {
		return "收起右侧栏"
	}
	return "展开右侧栏"
}
