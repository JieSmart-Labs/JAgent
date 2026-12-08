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

func (a *App) WriteFileTool(call *ToolCall) ToolResult {
	return tools.WriteFile(a.WorkspaceRoot, call)
}

func (a *App) EditFileTool(call *ToolCall) ToolResult {
	return tools.EditFile(a.WorkspaceRoot, call)
}

func (a *App) ListDirTool(call *ToolCall) ToolResult {
	return tools.ListDir(a.WorkspaceRoot, call)
}

func (a *App) GlobTool(call *ToolCall) ToolResult {
	return tools.Glob(a.WorkspaceRoot, call)
}

func (a *App) GrepTool(call *ToolCall) ToolResult {
	return tools.Grep(a.WorkspaceRoot, call)
}

func (a *App) ResolveToolPath(path string) (string, bool) {
	return tools.ResolvePath(a.WorkspaceRoot, path)
}

func (a *App) ToolDisplayPath(abs string) string {
	return tools.DisplayPath(a.WorkspaceRoot, abs)
}

func (a *App) walkToolFiles(root string, fn func(path, rel string, entry fs.DirEntry) error) error {
	return tools.WalkFiles(root, fn)
}

func GlobRegexp(pattern string) (*regexp.Regexp, error) { return tools.GlobRegexp(pattern) }

func writeFileAtomic(path string, data []byte) error { return tools.WriteFileAtomic(path, data) }
