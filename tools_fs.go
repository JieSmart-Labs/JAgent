package main

import (
	"io/fs"
	"regexp"

	"jagent/internal/tools"
)

// 文件工具的实现与路径解析在 internal/tools；这里保留 app 包装给 agent
// 与测试。
func (a *app) readFileTool(call *toolCall) toolResult {
	return tools.ReadFile(a.workspaceRoot, call)
}

func (a *app) writeFileTool(call *toolCall) toolResult {
	return tools.WriteFile(a.workspaceRoot, call)
}

func (a *app) editFileTool(call *toolCall) toolResult {
	return tools.EditFile(a.workspaceRoot, call)
}

func (a *app) listDirTool(call *toolCall) toolResult {
	return tools.ListDir(a.workspaceRoot, call)
}

func (a *app) globTool(call *toolCall) toolResult {
	return tools.Glob(a.workspaceRoot, call)
}

func (a *app) grepTool(call *toolCall) toolResult {
	return tools.Grep(a.workspaceRoot, call)
}

func (a *app) resolveToolPath(path string) (string, bool) {
	return tools.ResolvePath(a.workspaceRoot, path)
}

func (a *app) toolDisplayPath(abs string) string {
	return tools.DisplayPath(a.workspaceRoot, abs)
}

func (a *app) walkToolFiles(root string, fn func(path, rel string, entry fs.DirEntry) error) error {
	return tools.WalkFiles(root, fn)
}

func globRegexp(pattern string) (*regexp.Regexp, error) { return tools.GlobRegexp(pattern) }

func writeFileAtomic(path string, data []byte) error { return tools.WriteFileAtomic(path, data) }
