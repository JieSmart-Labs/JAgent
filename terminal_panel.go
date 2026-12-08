package main

import (
	"log"
	"strings"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// ensureTerminal starts the shell in the conversation's folder the first
// time the panel shows. A failure stays visible until the user retries or
// the folder changes.
func (a *app) ensureTerminal() {
	if a.term != nil || a.termErr != "" {
		return
	}
	dir := a.workspaceRoot
	term, err := terminal.New(terminal.Options{
		Dir: dir,
		// The panel is glass; the terminal's own background stays out of
		// the way and the scene shows through.
		Transparent: true,
		Font:        terminal.Font{Size: 13},
		Env:         terminalPathEnv(),
		OnExit: func(code int) {
			log.Printf("terminal: exited code=%d", code)
		},
	})
	if err != nil {
		log.Printf("terminal: start in %s: %v", dir, err)
		a.termErr = err.Error()
		return
	}
	a.term = term
	a.termExited = false
	log.Printf("terminal: started dir=%s", dir)
}

// terminalPathEnv gives the shell the PATH the bash tool uses, so a GUI
// launch finds Homebrew and the other usual install folders.
func terminalPathEnv() []string {
	for _, entry := range environWithPath() {
		if strings.HasPrefix(entry, "PATH=") {
			return []string{entry}
		}
	}
	return nil
}

// closeTerminal hangs up the shell and frees the terminal.
func (a *app) closeTerminal() {
	if a.term == nil {
		return
	}
	if err := a.term.Close(); err != nil {
		log.Printf("terminal: close: %v", err)
	}
	a.term = nil
	a.termExited = false
}

// resetTerminal ends the session so the next frame starts one in the new
// folder.
func (a *app) resetTerminal() {
	if a.term != nil {
		log.Printf("terminal: restarting for workspace %s", a.workspaceRoot)
	}
	a.closeTerminal()
	a.termErr = ""
}

// restartTerminal starts a fresh shell after the old one exited.
func (a *app) restartTerminal() {
	a.closeTerminal()
	a.termErr = ""
	a.termFocus = true
}

// terminalPanel is the bottom pane: the running shell with a small header
// for the folder and the close action.
func (a *app) terminalPanel(c *ui.Context) {
	t := c.Theme()
	a.ensureTerminal()
	if a.term != nil {
		select {
		case <-a.term.Done():
			a.termExited = true
		default:
		}
	}
	panel := ui.Column(c).FillWidth().FillHeight().Radius(16).ClipInset(0, 0, 0, 0, 16)
	frost(panel, t, 30, func() {
		ui.Row(c).FillWidth().Height(32).Gap(7).AlignItems(ui.Center).
			PaddingY(0).PaddingLeft(12).PaddingRight(6).Children(func() {
			appIcon(c, iconTerminal, 13, t.TextMuted, false)
			ui.Text(c, "终端").FontSize(textSmall).FontWeight(500).TextColor(t.TextMuted)
			ui.Text(c, a.workspaceRoot).FontSize(textMeta).TextColor(t.TextMuted.Alpha(0.85)).
				SingleLine().Ellipsis("…").Grow(1).Tooltip(a.workspaceRoot)
			if a.termExited {
				if b := chatAction(c, "重新启动", true); b.Clicked() {
					a.restartTerminal()
				}
			}
			a.terminalCloseButton(c)
		})
		ui.Box(c).FillWidth().Grow(1).
			PaddingLeft(4).PaddingRight(4).PaddingBottom(4).Children(func() {
			if a.termErr != "" {
				a.terminalError(c)
				return
			}
			if a.term == nil {
				return
			}
			terminal.View(c, a.term).Fill().Bind(&a.termHandle)
		})
	})
}

// terminalCloseButton hides the panel; the shell keeps running.
func (a *app) terminalCloseButton(c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c).Size(22, 22).Radius(6).Center().
		Label("关闭终端").Cursor(ui.CursorPointer).Tooltip("关闭终端")
	if b.Hovered() {
		b.Background(t.SurfaceHover.Alpha(0.6))
	}
	b.Children(func() {
		appIcon(c, iconX, 12, t.TextMuted, b.Hovered())
	})
	if b.Clicked() {
		a.termOpen = false
		a.focusComposer = true
	}
}

// terminalError says why the shell could not start and offers a retry.
func (a *app) terminalError(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).Fill().Center().Children(func() {
		ui.Column(c).MaxWidth(420).Gap(8).AlignItems(ui.Center).Children(func() {
			appIcon(c, iconCircleAlert, 18, t.Danger, false)
			ui.Text(c, "终端不可用").FontSize(textSmall).FontWeight(500).TextColor(t.Text)
			ui.Text(c, a.termErr).FontSize(textMeta).TextColor(t.TextMuted)
			if b := chatAction(c, "重试", true); b.Clicked() {
				a.termErr = ""
				a.termFocus = true
			}
		})
	})
}
