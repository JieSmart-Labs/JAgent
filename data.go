package main

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// modelInfo is a model the composer can send to, with the reasoning
// efforts it offers from lowest to highest. Provider names where the
// model came from, for the menus that mix providers.
type modelInfo struct {
	Name     string
	ID       string
	Provider string
	Context  int
	Output   int
	Levels   []string
}

// modelList is the demo data the app shows before a provider config
// exists. Three level models name their levels as the reference composer
// does.
var modelList = []modelInfo{
	{Name: "Claude Opus 4.5", Levels: []string{"简单", "中度", "深度"}},
	{Name: "GPT-5.2", Levels: []string{"低", "中", "高", "极高"}},
	{Name: "Gemini 3 Pro", Levels: []string{"简单", "中度", "深度"}},
}

// permissionInfo is an approval mode and the line that explains it.
type permissionInfo struct {
	Label  string
	Detail string
}

// permissionList is the order of the approval modes the composer shows.
var permissionList = []permissionInfo{
	{Label: "请求批准", Detail: "编辑外部文件和使用互联网时始终询问"},
	{Label: "替我审批", Detail: "仅对检测到的风险操作请求批准"},
	{Label: "完全访问权限", Detail: "可不受限制地访问互联网和您电脑上的任何文件"},
}

// commandInfo is a built-in command offered after a slash.
type commandInfo struct {
	Name        string
	Description string
}

var commandList = []commandInfo{
	{Name: "/clear", Description: "开始新对话"},
	{Name: "/compact", Description: "压缩上下文，保留摘要与最近消息"},
	{Name: "/model", Description: "切换模型"},
	{Name: "/thinking", Description: "切换推理强度"},
	{Name: "/plan", Description: "切换计划模式"},
	{Name: "/tools", Description: "查看可用工具"},
	{Name: "/mcp", Description: "查看 MCP 服务器与工具"},
	{Name: "/skills", Description: "查看技能与 AGENTS.md"},
	{Name: "/reload", Description: "重新扫描技能、AGENTS.md 与 MCP"},
	{Name: "/help", Description: "查看帮助"},
}

// skipDirs are folders whose files no one wants to reference from a message.
var skipDirs = map[string]bool{
	"build":        true,
	"node_modules": true,
	"vendor":       true,
}

// loadWorkspaceFiles lists the files of the workspace at root, relative to
// it, skipping hidden and generated folders. It returns nil when root does
// not look like the project, as when the app was opened from Finder.
func loadWorkspaceFiles(root string) []string {
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		return nil
	}
	var files []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || skipDirs[name]) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		if len(files) >= 4000 {
			return fs.SkipAll
		}
		return nil
	})
	sort.Strings(files)
	return files
}

// currentLevels returns the selected model's reasoning efforts, clamped to
// the model list.
func (a *app) currentLevels() []string {
	models := a.models()
	if len(models) == 0 {
		return nil
	}
	i := a.model
	if i < 0 {
		i = 0
	}
	if i >= len(models) {
		i = len(models) - 1
	}
	return models[i].Levels
}

func (a *app) levelCount() int {
	return len(a.currentLevels())
}

// syncLevel reads the slider's value: the thumb follows the pointer while
// dragging, and the nearest node names the level.
func (a *app) syncLevel() {
	n := a.levelCount()
	if n == 0 {
		a.level, a.levelValue = 0, 0
		return
	}
	v := a.levelValue
	if v < 0 {
		v = 0
	}
	if v > float64(n-1) {
		v = float64(n - 1)
	}
	a.levelValue = v
	a.level = int(math.Round(v))
}

// modelName returns the selected model's name, clamped to the list.
func (a *app) modelName() string {
	models := a.models()
	if len(models) == 0 {
		return "未配置模型"
	}
	i := a.model
	if i < 0 {
		i = 0
	}
	if i >= len(models) {
		i = len(models) - 1
	}
	return models[i].Name
}

// levelName returns the selected reasoning effort, clamped to the model's
// levels.
func (a *app) levelName() string {
	models := a.models()
	if len(models) == 0 {
		return ""
	}
	i := a.model
	if i < 0 {
		i = 0
	}
	if i >= len(models) {
		i = len(models) - 1
	}
	levels := models[i].Levels
	if len(levels) == 0 {
		return ""
	}
	l := a.level
	if l < 0 {
		l = 0
	}
	if l >= len(levels) {
		l = len(levels) - 1
	}
	return levels[l]
}
