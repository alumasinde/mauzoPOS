//go:build windows

package main

import (
	"os"
	"os/exec"
	"strconv"

	"golang.org/x/sys/windows"
)

// setProcAttrs keeps children on this console so Ctrl+C reaches them too.
func setProcAttrs(*exec.Cmd) {}

// interrupt is a no-op: Ctrl+C in the console already reached every child.
func interrupt(*exec.Cmd) {}

// killTree ends the process and everything it started (pnpm → node → vite,
// wails → go → MauzoPOS). Killing only the parent is what used to leave a
// stray api.exe holding port 8080.
func killTree(c *exec.Cmd) {
	if c.Process == nil {
		return
	}
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid)) //nolint:gosec // fixed command
	_ = kill.Run()
}

// enableColor turns on ANSI escape handling in the Windows console.
func enableColor() {
	if os.Getenv("NO_COLOR") != "" {
		return
	}
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return // not a console (redirected): plain text
	}
	if windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil {
		colorOn = true
	}
}

const exeSuffix = ".exe"
