package app

import (
	"strings"

	"jagent/internal/execenv"
	"jagent/internal/logx"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// TerminalSession 是一个 shell 会话及其终端视图的状态。底部面板与右侧栏
// 终端各持有一个，互不影响：两个终端可以同时运行，工作区切换时一起重启。
// 字段只在 UI 线程读写；shell 本身的退出通过 Done 通道查询。
type TerminalSession struct {
	// name 只用于日志，区分是哪个面板的会话。
	name   string
	Term   *terminal.Terminal
	Err    string
	Exited bool
	Handle ui.Handle
	Focus  bool
}

// ensure 在 dir 中启动 shell。已有会话或上次启动失败时保持现状，启动失败
// 的原因留在 err 中，直到用户重试或切换文件夹。
func (s *TerminalSession) Ensure(dir string) {
	if s.Term != nil || s.Err != "" {
		return
	}
	term, err := terminal.New(terminal.Options{
		Dir: dir,
		// 面板是玻璃材质；终端自身的背景让开，场景可以透出来。
		Transparent: true,
		Font:        terminal.Font{Size: 13},
		Env:         terminalPathEnv(),
		OnExit: func(code int) {
			logx.Noticef("terminal", "%s exited code=%d", s.name, code)
		},
	})
	if err != nil {
		logx.Warnf("terminal", "%s start in %s: %v", s.name, logx.SafePath(dir), logx.SafeError(err))
		s.Err = err.Error()
		return
	}
	s.Term = term
	s.Exited = false
	logx.Noticef("terminal", "%s started dir=%s", s.name, logx.SafePath(dir))
}

// checkExit 把已经结束的 shell 标记为退出，供面板显示重新启动。
func (s *TerminalSession) CheckExit() {
	if s.Term == nil {
		return
	}
	select {
	case <-s.Term.Done():
		s.Exited = true
	default:
	}
}

// close 结束 shell 并释放终端；没有会话时什么也不做。
func (s *TerminalSession) Close() {
	if s.Term == nil {
		return
	}
	if err := s.Term.Close(); err != nil {
		logx.Warnf("terminal", "%s close: %v", s.name, logx.SafeError(err))
	} else {
		logx.Verbosef("terminal", "%s closed", s.name)
	}
	s.Term = nil
	s.Exited = false
}

// reset 结束当前会话并清掉启动错误，让下一帧在新文件夹中重新开始。
func (s *TerminalSession) reset() {
	if s.Term != nil {
		logx.Noticef("terminal", "%s restarting for workspace", s.name)
	}
	s.Close()
	s.Err = ""
}

// restart 在 shell 退出后启动一个新的，并在下一帧把焦点交给它。
func (s *TerminalSession) Restart() {
	logx.Noticef("terminal", "%s restart", s.name)
	s.Close()
	s.Err = ""
	s.Focus = true
}

// ResetTerminal 让底部终端与右栏所有终端标签的 shell 都在当前文件夹重新
// 启动。
func (a *App) ResetTerminal() {
	a.Term.reset()
	a.ResetRailTabs()
}

// terminalPathEnv 给 shell 提供 bash 工具所用的 PATH，使从图形界面启动时
// 也能找到 Homebrew 等常见安装目录。
func terminalPathEnv() []string {
	for _, entry := range execenv.EnvironWithPath() {
		if strings.HasPrefix(entry, "PATH=") {
			return []string{entry}
		}
	}
	return nil
}
