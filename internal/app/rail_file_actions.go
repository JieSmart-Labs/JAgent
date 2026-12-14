package app

import (
	"os/exec"
	"path/filepath"

	"jagent/internal/execenv"
	"jagent/internal/logx"
	"jagent/internal/tools"
)

// RailTreeWidth 是文件标签左树列的宽度。用户拖动分隔带后由它接管，窄栏
// 时布局仍会按内容区下限收紧。
func (a *App) RailTreeWidth() float32 {
	if a.RailTree <= 0 {
		return DefaultRailTreeWidth
	}
	return a.RailTree
}

// SetRailTreeWidth 记下用户拖动后的左树宽度，并夹在允许范围内。
func (a *App) SetRailTreeWidth(w float32) {
	a.RailTree = min(max(w, RailTreeMinWidth), RailTreeMaxWidth)
}

// AddRailFileToChat 把文件作为下一条消息的附件加入对话；已存在时不动。
func (a *App) AddRailFileToChat(path string) {
	a.AddAttachmentPaths([]string{path})
	logx.Noticef("rail", "add attachment=%s", logx.SafePath(path))
}

// RevealRailFile 在系统的文件管理器里定位这个文件：macOS 用 Finder 选中，
// Windows 用资源管理器选中，Linux 打开所在目录。失败只记日志，不打断界面。
func (a *App) RevealRailFile(path string) {
	// 空路径不能交给系统工具：open -R "" 会把它当成当前目录，在 Finder 里
	// 弹出应用的工作目录。
	if path == "" {
		logx.Warnf("rail", "reveal: empty path")
		return
	}
	var cmd *exec.Cmd
	switch {
	case execenv.IsWindows():
		cmd = exec.Command("explorer", "/select,", path)
	default:
		// macOS 的 open 与 Linux 的 xdg-open 位置不同，按存在与否挑一个；
		// 找不到时仍用 xdg-open，让 PATH 决定。
		switch {
		case pathExists("/usr/bin/open"):
			cmd = exec.Command("/usr/bin/open", "-R", path)
		case pathExists("/usr/bin/xdg-open"):
			cmd = exec.Command("/usr/bin/xdg-open", filepath.Dir(path))
		default:
			cmd = exec.Command("xdg-open", filepath.Dir(path))
		}
	}
	// 启动失败时留下原因：系统没有文件管理器是真实可能的。
	if err := cmd.Start(); err != nil {
		logx.Warnf("rail", "reveal %s: %v", logx.SafePath(path), logx.SafeError(err))
		return
	}
	logx.Verbosef("rail", "reveal %s", logx.SafePath(path))
	// 子进程独立运行，不等它结束，但要回收，免得留下僵尸进程。
	go func() { _ = cmd.Wait() }()
}

// RailFileRelPath 返回文件相对工作区的斜杠路径；工作区外返回绝对路径。
func (a *App) RailFileRelPath(path string) string {
	rel := tools.DisplayPath(a.WorkspaceRoot, path)
	return filepath.ToSlash(rel)
}

// CopyRailFilePath 把相对或绝对路径写入剪贴板。
func (a *App) CopyRailFilePath(path string, absolute bool) {
	text := a.RailFileRelPath(path)
	if absolute {
		text = path
	}
	a.CopyText(text)
	logx.Verbosef("rail", "copy path absolute=%v", absolute)
}

// pathExists 报告路径是否存在，用于挑平台的打开程序。
func pathExists(path string) bool {
	_, err := exec.LookPath(path)
	return err == nil
}
