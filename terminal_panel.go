package main

import (
	"strings"

	"jagent/internal/logx"

	"jagent/internal/execenv"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// terminalSession 是一个 shell 会话及其终端视图的状态。底部面板与右侧栏
// 终端各持有一个，互不影响：两个终端可以同时运行，工作区切换时一起重启。
// 字段只在 UI 线程读写；shell 本身的退出通过 Done 通道查询。
type terminalSession struct {
	// name 只用于日志，区分是哪个面板的会话。
	name   string
	term   *terminal.Terminal
	err    string
	exited bool
	handle ui.Handle
	focus  bool
}

// ensure 在 dir 中启动 shell。已有会话或上次启动失败时保持现状，启动失败
// 的原因留在 err 中，直到用户重试或切换文件夹。
func (s *terminalSession) ensure(dir string) {
	if s.term != nil || s.err != "" {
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
		logx.Warnf("terminal", "%s start in %s: %v", s.name, logx.SafePath(dir), err)
		s.err = err.Error()
		return
	}
	s.term = term
	s.exited = false
	logx.Noticef("terminal", "%s started dir=%s", s.name, logx.SafePath(dir))
}

// checkExit 把已经结束的 shell 标记为退出，供面板显示重新启动。
func (s *terminalSession) checkExit() {
	if s.term == nil {
		return
	}
	select {
	case <-s.term.Done():
		s.exited = true
	default:
	}
}

// close 结束 shell 并释放终端；没有会话时什么也不做。
func (s *terminalSession) close() {
	if s.term == nil {
		return
	}
	if err := s.term.Close(); err != nil {
		logx.Warnf("terminal", "%s close: %v", s.name, err)
	} else {
		logx.Verbosef("terminal", "%s closed", s.name)
	}
	s.term = nil
	s.exited = false
}

// reset 结束当前会话并清掉启动错误，让下一帧在新文件夹中重新开始。
func (s *terminalSession) reset() {
	if s.term != nil {
		logx.Noticef("terminal", "%s restarting for workspace", s.name)
	}
	s.close()
	s.err = ""
}

// restart 在 shell 退出后启动一个新的，并在下一帧把焦点交给它。
func (s *terminalSession) restart() {
	logx.Noticef("terminal", "%s restart", s.name)
	s.close()
	s.err = ""
	s.focus = true
}

// resetTerminal 让底部与右侧栏的 shell 都在当前文件夹重新启动。
func (a *app) resetTerminal() {
	a.term.reset()
	a.railTerm.reset()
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

// terminalPanel 是底部窗格：运行中的 shell，带一个显示文件夹和关闭动作的
// 小标题栏。
func (a *app) terminalPanel(c *ui.Context) {
	t := c.Theme()
	a.term.ensure(a.workspaceRoot)
	a.term.checkExit()
	panel := ui.Column(c).FillWidth().FillHeight().ClipInset(0, 0, 0, 0, holeRadius)
	panel.Children(func() {
		ui.Row(c).FillWidth().Height(32).Gap(7).AlignItems(ui.Center).
			PaddingY(0).PaddingLeft(12).PaddingRight(6).Children(func() {
			appIcon(c, iconTerminal, 13, t.TextMuted, false)
			ui.Text(c, "终端").FontSize(textSmall).FontWeight(500).TextColor(t.TextMuted)
			ui.Text(c, a.workspaceRoot).FontSize(textMeta).TextColor(t.TextMuted.Alpha(0.85)).
				SingleLine().Ellipsis("…").Grow(1).Tooltip(a.workspaceRoot)
			if a.term.exited {
				if b := chatAction(c, "重新启动", true); b.Clicked() {
					a.term.restart()
				}
			}
			a.terminalCloseButton(c)
		})
		ui.Box(c).FillWidth().Grow(1).
			PaddingLeft(4).PaddingRight(4).PaddingBottom(4).Children(func() {
			if a.term.err != "" {
				terminalErrorView(c, a.term.err, func() {
					logx.Noticef("terminal", "bottom retry")
					a.term.err = ""
					a.term.focus = true
				})
				return
			}
			if a.term.term == nil {
				return
			}
			terminal.View(c, a.term.term).Fill().Bind(&a.term.handle)
		})
	})
}

// terminalCloseButton 隐藏底部面板；shell 继续运行。
func (a *app) terminalCloseButton(c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c).Size(22, 22).Radius(6).Center().
		Label("关闭终端").Cursor(ui.CursorPointer).Tooltip("关闭终端")
	b.Background(hoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
	b.Children(func() {
		appIcon(c, iconX, 12, t.TextMuted, b.Hovered())
	})
	if b.Clicked() {
		a.termOpen = false
		a.focusComposer = true
	}
}

// terminalErrorView 说明 shell 为何无法启动，并提供重试。底部面板与右侧栏
// 终端共用，retry 由调用方决定清掉哪个会话的错误。
func terminalErrorView(c *ui.Context, message string, retry func()) {
	t := c.Theme()
	ui.Box(c).Fill().Center().Children(func() {
		ui.Column(c).MaxWidth(420).Gap(8).AlignItems(ui.Center).Children(func() {
			appIcon(c, iconCircleAlert, 18, t.Danger, false)
			ui.Text(c, "终端不可用").FontSize(textSmall).FontWeight(500).TextColor(t.Text)
			ui.Text(c, message).FontSize(textMeta).TextColor(t.TextMuted)
			if b := chatAction(c, "重试", true); b.Clicked() {
				retry()
			}
		})
	})
}
