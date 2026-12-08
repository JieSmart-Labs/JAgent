package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// The shell tool runs one command in the workspace. It exists for the jobs
// file tools cannot do — builds, tests, git — and is the tool the approval
// policy watches closest.

const (
	bashDefaultTimeout = 120 * time.Second
	bashMaxTimeout     = 10 * time.Minute
)

// limitedWriter keeps the first limit bytes of a command's output and drops
// the rest, so a runaway process cannot eat memory.
type limitedWriter struct {
	mu        sync.Mutex
	buf       strings.Builder
	limit     int
	truncated bool
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	room := w.limit - w.buf.Len()
	if room <= 0 {
		w.truncated = true
		return n, nil
	}
	if len(p) > room {
		p = p[:room]
		w.truncated = true
	}
	w.buf.Write(p)
	return n, nil
}

func (w *limitedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.buf.String()
	if w.truncated {
		s += "\n…（输出过长，已截断）"
	}
	return s
}

// bashTool runs a command and returns its exit code with the combined
// output. A non-zero exit is a result, not a tool failure.
func (a *app) bashTool(ctx context.Context, call *toolCall) toolResult {
	var args struct {
		Command   string `json:"command"`
		TimeoutMS int    `json:"timeout_ms"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return toolResult{Text: err.Error(), IsError: true}
	}
	command := strings.TrimSpace(args.Command)
	if command == "" {
		return toolResult{Text: "缺少 command 参数。", IsError: true}
	}
	timeout := bashDefaultTimeout
	if args.TimeoutMS > 0 {
		timeout = time.Duration(args.TimeoutMS) * time.Millisecond
		if timeout > bashMaxTimeout {
			timeout = bashMaxTimeout
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	shell, shellArgs := shellCommand(command)
	cmd := exec.CommandContext(runCtx, shell, shellArgs...)
	cmd.Dir = a.workspaceRoot
	cmd.Env = environWithPath()
	configureProcess(cmd)
	cmd.Cancel = func() error { return killProcessGroup(cmd) }
	out := &limitedWriter{limit: toolResultLimit}
	cmd.Stdout = out
	cmd.Stderr = out

	err := cmd.Run()
	if runCtx.Err() == context.DeadlineExceeded {
		return toolResult{Text: fmt.Sprintf("命令超时（%s）。\n%s", timeout, out.String())}
	}
	if ctx.Err() != nil {
		return toolResult{Text: "命令已取消。", IsError: true}
	}
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else {
			return toolResult{Text: fmt.Sprintf("命令启动失败：%v", err), IsError: true}
		}
	}
	text := out.String()
	if strings.TrimSpace(text) == "" {
		text = "（无输出）"
	}
	return toolResult{Text: fmt.Sprintf("(exit %d)\n%s", code, text)}
}

// shellCommand picks the platform's shell.
func shellCommand(command string) (string, []string) {
	if isWindows() {
		return "cmd", []string{"/c", command}
	}
	return "/bin/sh", []string{"-c", command}
}

// environWithPath is the app's environment, with the usual install folders
// added when a GUI launch left PATH thin.
func environWithPath() []string {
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
