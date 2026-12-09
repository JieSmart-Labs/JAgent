// Package execenv 统一命令与 MCP 子进程的环境、进程组与收尾方式。
package execenv

import (
	"os"
	"os/exec"
	"strings"
)

// EnvironWithPath 返回应用环境，并在 PATH 过薄时补上常见的安装目录。
func EnvironWithPath() []string {
	env := os.Environ()
	if isWindows() {
		return env
	}
	path := ""
	for _, entry := range env {
		if strings.HasPrefix(entry, "PATH=") {
			path = strings.TrimPrefix(entry, "PATH=")
			break
		}
	}
	var add []string
	for _, dir := range []string{"/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin", "/usr/local/sbin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"} {
		if !strings.Contains(":"+path+":", ":"+dir+":") {
			add = append(add, dir)
		}
	}
	if len(add) == 0 {
		return env
	}
	path = strings.Join(add, ":") + ":" + path
	kept := env[:0]
	for _, entry := range env {
		if !strings.HasPrefix(entry, "PATH=") {
			kept = append(kept, entry)
		}
	}
	return append(kept, "PATH="+path)
}

// IsWindows 报告当前平台是否 Windows。
func IsWindows() bool { return isWindows() }

// ConfigureProcess 让命令在自己的进程组里运行，停止时可以结束整个进程
// 树。Windows 上为空操作。
func ConfigureProcess(cmd *exec.Cmd) {
	configureProcess(cmd)
}

// KillProcessGroup 结束命令及其启动的全部进程。进程未启动时返回 nil。
func KillProcessGroup(cmd *exec.Cmd) error {
	return killProcessGroup(cmd)
}

// LookFFmpeg 在 PATH 与常见安装目录里找 ffmpeg，找不到时返回空串。GUI 启动
// 的应用 PATH 往往只有系统目录，因此不能只靠 exec.LookPath。
func LookFFmpeg() string {
	name := "ffmpeg"
	if isWindows() {
		name = "ffmpeg.exe"
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"}
	if isWindows() {
		dirs = nil
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			dirs = append(dirs, local+`\Microsoft\WinGet\Links`)
		}
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			dirs = append(dirs, pf+`\ffmpeg\bin`)
		}
	}
	for _, dir := range dirs {
		p := dir + string(os.PathSeparator) + name
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}
