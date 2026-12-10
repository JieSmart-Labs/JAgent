package app

import (
	"io/fs"
	"regexp"

	"jagent/internal/tools"
)

// 文件工具的实现与路径解析在 internal/tools；这里保留 app 包装给 agent
// 与测试。
func (a *App) ReadFileTool(call *ToolCall) ToolResult {
	return tools.ReadFile(a.WorkspaceRoot, call)
}

// WriteFileTool 执行写文件工具。
func (a *App) WriteFileTool(call *ToolCall) ToolResult {
	return tools.WriteFile(a.WorkspaceRoot, call)
}

// EditFileTool 执行编辑文件工具。
func (a *App) EditFileTool(call *ToolCall) ToolResult {
	return tools.EditFile(a.WorkspaceRoot, call)
}

// ListDirTool 执行列目录工具。
func (a *App) ListDirTool(call *ToolCall) ToolResult {
	return tools.ListDir(a.WorkspaceRoot, call)
}

// GlobTool 执行文件匹配工具。
func (a *App) GlobTool(call *ToolCall) ToolResult {
	return tools.Glob(a.WorkspaceRoot, call)
}

// GrepTool 执行内容搜索工具。
func (a *App) GrepTool(call *ToolCall) ToolResult {
	return tools.Grep(a.WorkspaceRoot, call)
}

// TodoWriteTool 记录模型提交的待办清单。清单不落盘：它跟着这次工具调用留
// 在消息里，界面按参数重建进度。
func (a *App) TodoWriteTool(call *ToolCall) ToolResult {
	return tools.TodoWrite(call)
}

// ResolveToolPath 把工具路径解析为工作区内的绝对路径。
func (a *App) ResolveToolPath(path string) (string, bool) {
	return tools.ResolvePath(a.WorkspaceRoot, path)
}

// ToolDisplayPath 把绝对路径转成工具卡显示用的相对路径。
func (a *App) ToolDisplayPath(abs string) string {
	return tools.DisplayPath(a.WorkspaceRoot, abs)
}

func (a *App) walkToolFiles(root string, fn func(path, rel string, entry fs.DirEntry) error) error {
	return tools.WalkFiles(root, fn)
}

// GlobRegexp 把 glob 模式编译成正则。
func GlobRegexp(pattern string) (*regexp.Regexp, error) { return tools.GlobRegexp(pattern) }

func writeFileAtomic(path string, data []byte) error { return tools.WriteFileAtomic(path, data) }
