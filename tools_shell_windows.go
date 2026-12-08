//go:build windows

package main

import (
	"os/exec"
)

// isWindows reports the shell flavor.
func isWindows() bool { return true }

// configureProcess has nothing to do on Windows: the child is killed
// directly when the command is stopped.
func configureProcess(cmd *exec.Cmd) {}

// killProcessGroup kills the command's process.
func killProcessGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}
