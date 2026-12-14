//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// setProcAttrs puts the child in its own process group so its whole tree
// (pnpm → node → vite, wails → go → app) can be signalled together.
func setProcAttrs(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func interrupt(c *exec.Cmd) {
	if c.Process != nil {
		_ = syscall.Kill(-c.Process.Pid, syscall.SIGINT)
	}
}

func killTree(c *exec.Cmd) {
	if c.Process != nil {
		_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
	}
}

func enableColor() {
	fi, err := os.Stdout.Stat()
	colorOn = err == nil && fi.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == ""
}

const exeSuffix = ""
