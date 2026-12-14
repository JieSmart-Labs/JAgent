package tools

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"jagent/internal/chat"
	"jagent/internal/execenv"
	"jagent/internal/logx"
	"jagent/internal/tool"
)

// 命令工具在工作区里运行一条命令。它负责文件工具做不了的事——构建、测试、
// git——也是审批策略盯得最紧的工具。

const (
	bashDefaultTimeout = 120 * time.Second
	bashMaxTimeout     = 10 * time.Minute
)

// limitedWriter 只保留命令输出的前 limit 个字节，其余丢弃，失控的进程因此
// 不会吃光内存。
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

// Bash 运行一条命令，返回退出码与合并后的输出。非零退出是结果，不是工具
// 失败。
func Bash(ctx context.Context, root string, call *chat.ToolCall) tool.Result {
	var args struct {
		Command   string `json:"command"`
		TimeoutMS int    `json:"timeout_ms"`
	}
	if err := tool.DecodeArgs(call.Arguments, &args); err != nil {
		return tool.Result{Text: err.Error(), IsError: true}
	}
	command := strings.TrimSpace(args.Command)
	if command == "" {
		return tool.Result{Text: "缺少 command 参数。", IsError: true}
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
	cmd.Dir = root
	cmd.Env = execenv.EnvironWithPath()
	execenv.ConfigureProcess(cmd)
	cmd.Cancel = func() error { return execenv.KillProcessGroup(cmd) }
	out := &limitedWriter{limit: ResultLimit}
	cmd.Stdout = out
	cmd.Stderr = out

	err := cmd.Run()
	if runCtx.Err() == context.DeadlineExceeded {
		logx.Warnf("tool", "bash timeout after %v", timeout)
		return tool.Result{
			Text:     fmt.Sprintf("命令超时（%s）。\n%s", timeout, out.String()),
			TimedOut: true,
		}
	}
	if ctx.Err() != nil {
		logx.Warnf("tool", "bash canceled")
		return tool.Result{Text: "命令已取消。", IsError: true}
	}
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else {
			logx.Errorf("tool", "bash start failed: %s", logx.SafeError(err))
			return tool.Result{Text: fmt.Sprintf("命令启动失败：%v", err), IsError: true}
		}
	}
	text := out.String()
	if strings.TrimSpace(text) == "" {
		text = "（无输出）"
	}
	return tool.Result{Text: fmt.Sprintf("(exit %d)\n%s", code, text)}
}

// shellCommand 选择平台对应的 shell。
func shellCommand(command string) (string, []string) {
	if execenv.IsWindows() {
		return "cmd", []string{"/c", command}
	}
	return "/bin/sh", []string{"-c", command}
}
