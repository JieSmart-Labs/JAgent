//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// isWindows reports the shell flavor.
func isWindows() bool { return false }

// configureProcess puts a command in its own process group, so a stop can
// end the shell and everything it started.
func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup kills the command's whole group.
func killProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
