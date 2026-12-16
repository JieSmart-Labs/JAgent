package app

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"jagent/internal/logx"
)

// modelInfo 是输入卡可以发送到的模型，附带从低到高排列的推理强度。
// Provider 记录模型来源，供混合多个提供商的菜单使用。
type modelInfo struct {
	Name     string
	ID       string
	Provider string
	Context  int
	Output   int
	Levels   []string
}

// ModelList 是尚未配置提供商时展示的示例数据。三个模型的档位名称与
// 参考输入卡一致。
var ModelList = []modelInfo{
	{Name: "Claude Opus 4.5", Levels: []string{"简单", "中度", "深度"}},
	{Name: "GPT-5.2", Levels: []string{"低", "中", "高", "极高"}},
	{Name: "Gemini 3 Pro", Levels: []string{"简单", "中度", "深度"}},
}

// permissionInfo 是一种审批模式及其说明文字。
type permissionInfo struct {
	Label  string
	Detail string
}

// PermissionList 是输入卡展示审批模式的顺序。
var PermissionList = []permissionInfo{
	{Label: "请求批准", Detail: "编辑外部文件和使用互联网时始终询问"},
	{Label: "替我审批", Detail: "仅对检测到的风险操作请求批准"},
	{Label: "完全访问权限", Detail: "可不受限制地访问互联网和您电脑上的任何文件"},
}

// clampPermission 把存储的审批模式下标限制在列表范围内，越界的旧值
// 回落到「请求批准」。
func clampPermission(i int) int {
	if i < 0 || i >= len(PermissionList) {
		return PermissionAsk
	}
	return i
}

// commandInfo 是斜杠后提供的内置命令。
type commandInfo struct {
	Name        string
	Description string
}

var commandList = []commandInfo{
	{Name: "/clear", Description: "开始新对话"},
	{Name: "/compact", Description: "压缩上下文，可附关注点（/compact <重点>）或 /compact clear 清除摘要"},
	{Name: "/model", Description: "切换模型"},
	{Name: "/thinking", Description: "切换推理强度"},
	{Name: "/plan", Description: "切换计划模式"},
	{Name: "/tools", Description: "查看可用工具"},
	{Name: "/mcp", Description: "查看 MCP 服务器与工具"},
	{Name: "/skills", Description: "查看技能与 AGENTS.md"},
	{Name: "/plugins", Description: "查看插件与它们带来的组件，/plugins reload 重新扫描"},
	{Name: "/agent", Description: "把任务交给子代理，如 /agent explore 查一下"},
	{Name: "/reload", Description: "重新扫描插件、技能、AGENTS.md 与 MCP"},
	{Name: "/help", Description: "查看帮助"},
}

// skipDirs 是不会有人想在消息中引用的文件夹。
var skipDirs = map[string]bool{
	"build":        true,
	"node_modules": true,
	"vendor":       true,
}

// loadWorkspaceFiles 列出 root 工作区的文件（相对路径），跳过隐藏目录
// 与生成目录。root 不像项目（例如从 Finder 打开应用）时返回 nil。
func LoadWorkspaceFiles(root string) []string {
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		logx.Verbosef("explorer", "no go.mod under %s", logx.SafePath(root))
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
			logx.Verbosef("explorer", "file index capped at 4000")
			return fs.SkipAll
		}
		return nil
	})
	sort.Strings(files)
	return files
}

// CurrentLevels 返回所选模型的推理强度，并把索引限制在模型列表范围内。
func (a *App) CurrentLevels() []string {
	models := a.Models()
	if len(models) == 0 {
		return nil
	}
	i := a.Model
	if i < 0 {
		i = 0
	}
	if i >= len(models) {
		i = len(models) - 1
	}
	return models[i].Levels
}

func (a *App) levelCount() int {
	return len(a.CurrentLevels())
}

// syncLevel 读取滑杆的值：拖动时滑块跟随指针，最近的节点决定档位。
func (a *App) SyncLevel() {
	n := a.levelCount()
	if n == 0 {
		a.Level, a.LevelValue = 0, 0
		return
	}
	v := a.LevelValue
	if v < 0 {
		v = 0
	}
	if v > float64(n-1) {
		v = float64(n - 1)
	}
	a.LevelValue = v
	a.Level = int(math.Round(v))
}

// ModelName 返回所选模型的名称，索引限制在列表范围内。
func (a *App) ModelName() string {
	models := a.Models()
	if len(models) == 0 {
		return "未配置模型"
	}
	i := a.Model
	if i < 0 {
		i = 0
	}
	if i >= len(models) {
		i = len(models) - 1
	}
	return models[i].Name
}

// levelName 返回所选的推理强度，索引限制在模型的档位范围内。
func (a *App) LevelName() string {
	models := a.Models()
	if len(models) == 0 {
		return ""
	}
	i := a.Model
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
	l := a.Level
	if l < 0 {
		l = 0
	}
	if l >= len(levels) {
		l = len(levels) - 1
	}
	return levels[l]
}
