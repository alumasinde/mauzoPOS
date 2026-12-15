package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// plan builds the service list. The API and worker are compiled to
// backend/bin first and run as binaries — never via `go run`, whose child
// process outlives a killed parent and keeps port 8080 busy.
func plan(p paths, o options) ([]spec, error) {
	var specs []spec
	bin := filepath.Join(p.backend, "bin")
	if o.wants("api") || o.wants("worker") {
		if err := os.MkdirAll(bin, 0o750); err != nil {
			return nil, err
		}
	}
	if o.wants("api") {
		exe, err := goBuild(p, "api")
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec{name: "api", dir: p.backend, cmd: exe, critical: true,
			note: "starting API on " + apiURL, ready: func() string { return apiURL + "/readyz" }})
	}
	if o.wants("worker") {
		exe, err := goBuild(p, "worker")
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec{name: "worker", dir: p.backend, cmd: exe, waitAPI: true})
	}
	for _, app := range []string{"web", "platform"} {
		if !o.wants(app) {
			continue
		}
		if !fileExists(filepath.Join(p.frontend, "apps", app, "package.json")) {
			warn("frontend/apps/%s not found — skipped", app)
			continue
		}
		if err := freePort(context.Background(), servicePorts[app], app); err != nil {
			return nil, err
		}
		url := fmt.Sprintf("http://localhost:%d", servicePorts[app])
		label := map[string]string{"web": "back office", "platform": "platform admin"}[app]
		specs = append(specs, spec{name: app, dir: p.frontend, cmd: pnpmCmd(),
			args: []string{"--filter", app, "dev"}, waitAPI: true,
			ready: func() string { return url + "  (" + label + ")" }})
	}
	if o.wants("pos") {
		s, err := posSpec(p, o)
		if err != nil {
			return nil, err
		}
		if s != nil {
			specs = append(specs, *s)
		}
	}
	return specs, nil
}

// goBuild compiles cmd/<name> into backend/bin.
func goBuild(p paths, name string) (string, error) {
	out := filepath.Join(p.backend, "bin", name+exeSuffix)
	say("building %s", name)
	c := exec.CommandContext(context.Background(), "go", "build", "-o", out, "./cmd/"+name) //nolint:gosec // fixed command
	c.Dir, c.Stdout, c.Stderr = p.backend, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("go build %s failed", name)
	}
	return out, nil
}

// posSpec picks how to run the POS desktop app: the Wails CLI with live
// reload, or the last built MauzoPOS.exe. Both run windowed (not kiosk).
func posSpec(p paths, o options) (*spec, error) {
	env := []string{"MAUZO_WINDOWED=1", "MAUZO_API_URL=" + apiURL}
	mode := o.pos
	wails, werr := exec.LookPath("wails")
	exe := filepath.Join(p.desktop, "build", "bin", "MauzoPOS"+exeSuffix)
	if mode == "" {
		switch {
		case werr == nil:
			mode = "wails"
		case fileExists(exe):
			mode = "exe"
		default:
			warn("POS skipped: the Wails CLI is not installed and no MauzoPOS%s is built yet.\n  Install it once: go install github.com/wailsapp/wails/v2/cmd/wails@latest", exeSuffix)
			return nil, nil
		}
	}
	switch mode {
	case "wails":
		if werr != nil {
			return nil, errors.New("-pos wails: the Wails CLI is not installed (go install github.com/wailsapp/wails/v2/cmd/wails@latest)")
		}
		if err := freePort(context.Background(), servicePorts["pos"], "pos"); err != nil {
			return nil, err
		}
		return &spec{name: "pos", dir: p.desktop, cmd: wails, args: []string{"dev"}, env: env, waitAPI: true,
			note:  "starting the POS with live reload (first build takes a minute)",
			ready: func() string { return "desktop window (wails dev, live reload)" }}, nil
	default: // exe
		if !fileExists(exe) {
			return nil, fmt.Errorf("-pos exe: %s not built yet — run: dev build", exe)
		}
		return &spec{name: "pos", dir: filepath.Dir(exe), cmd: exe, env: env, waitAPI: true,
			ready: func() string { return "desktop window (" + filepath.Base(exe) + ")" }}, nil
	}
}

// pnpmCmd is pnpm's executable name (a .cmd shim on Windows).
func pnpmCmd() string {
	if p, err := exec.LookPath("pnpm"); err == nil {
		return p
	}
	return "pnpm"
}

// portOwner finds the PID and image name listening on a TCP port.
func portOwner(port int) (int, string) {
	if exeSuffix == ".exe" {
		out, err := exec.CommandContext(context.Background(), "netstat", "-ano", "-p", "TCP").Output()
		if err != nil {
			return 0, ""
		}
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) >= 5 && strings.EqualFold(f[3], "LISTENING") && strings.HasSuffix(f[1], ":"+strconv.Itoa(port)) {
				pid, _ := strconv.Atoi(f[4])
				return pid, windowsImage(pid)
			}
		}
		return 0, ""
	}
	out, err := exec.CommandContext(context.Background(), "lsof", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fpc").Output() //nolint:gosec // fixed command, numeric port
	if err != nil {
		return 0, ""
	}
	pid, image := 0, ""
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "p") && pid == 0:
			pid, _ = strconv.Atoi(line[1:])
		case strings.HasPrefix(line, "c") && image == "":
			image = line[1:]
		}
	}
	return pid, image
}

func windowsImage(pid int) string {
	out, err := exec.CommandContext(context.Background(), "tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/FO", "CSV", "/NH").Output() //nolint:gosec // fixed command
	if err != nil {
		return ""
	}
	f := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(f) == 0 {
		return ""
	}
	return strings.Trim(f[0], `"`)
}

// killPID force-stops a process (and on Windows its children).
func killPID(pid int) error {
	if pid <= 0 {
		return errors.New("no process id")
	}
	if exeSuffix == ".exe" {
		return exec.CommandContext(context.Background(), "taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run() //nolint:gosec // fixed command
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Kill()
}
