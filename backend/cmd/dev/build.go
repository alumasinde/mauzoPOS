package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"mauzo/internal/core/db"
)

// runBuild builds every deliverable: backend binaries, the web apps and the
// POS .exe (when the Wails CLI is installed).
func runBuild(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("build takes no options (got %s)", strings.Join(args, " "))
	}
	p, err := locate()
	if err != nil {
		return err
	}
	began := time.Now()
	for _, name := range []string{"api", "worker", "migrate"} {
		if _, err := goBuild(p, name); err != nil {
			return err
		}
	}
	if err := ensureFrontendDeps(context.Background(), p); err != nil {
		return err
	}
	say("building the web apps")
	if err := runIn(p.frontend, pnpmCmd(), "--filter", "web", "--filter", "platform", "build"); err != nil {
		return errors.New("web build failed")
	}
	exe := filepath.Join(p.desktop, "build", "bin", "MauzoPOS"+exeSuffix)
	if _, err := exec.LookPath("wails"); err == nil {
		say("building the POS desktop app (wails build)")
		if err := runIn(p.desktop, "wails", "build"); err != nil {
			return errors.New("wails build failed")
		}
	} else {
		say("building the POS UI (install the Wails CLI to also produce MauzoPOS.exe)")
		if err := runIn(p.frontend, pnpmCmd(), "--filter", "pos", "build"); err != nil {
			return errors.New("POS UI build failed")
		}
		exe = ""
	}
	fmt.Println(paint("1;32", "\n✓ build complete") + fmt.Sprintf(" in %s", time.Since(began).Round(time.Second)))
	fmt.Printf("  backend   %s\n", filepath.Join(p.backend, "bin"))
	fmt.Printf("  web apps  %s, %s\n", filepath.Join(p.frontend, "apps", "web", "build"),
		filepath.Join(p.frontend, "apps", "platform", "build"))
	if exe != "" {
		fmt.Printf("  POS       %s\n", exe)
	}
	return nil
}

func runIn(dir, cmd string, args ...string) error {
	c := exec.CommandContext(context.Background(), cmd, args...) //nolint:gosec // developer tool: fixed commands
	c.Dir, c.Stdout, c.Stderr = dir, os.Stdout, os.Stderr
	return c.Run()
}

// runDoctor reports what is installed and whether the database answers.
func runDoctor() error {
	p, err := locate()
	if err != nil {
		return err
	}
	ok := true
	check := func(label string, good bool, detail string) {
		mark := paint("1;32", "✓")
		if !good {
			mark, ok = paint("1;31", "✗"), false
		}
		fmt.Printf("  %s %-22s %s\n", mark, label, detail)
	}
	tool := func(name, hint string, args ...string) {
		out, err := exec.CommandContext(context.Background(), name, args...).CombinedOutput() //nolint:gosec // fixed commands
		v := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
		if err != nil {
			v = hint
		}
		check(name, err == nil, v)
	}
	fmt.Printf("Mauzo POS doctor (%s/%s)\n", runtime.GOOS, runtime.GOARCH)
	tool("go", "install Go 1.26+", "version")
	tool("node", "install Node 20+", "--version")
	tool("pnpm", "npm i -g pnpm", "--version")
	_, werr := exec.LookPath("wails")
	check("wails (optional)", werr == nil, map[bool]string{true: "installed - POS live reload",
		false: "not installed - go install github.com/wailsapp/wails/v2/cmd/wails@latest"}[werr == nil])
	check("frontend deps", fileExists(filepath.Join(p.frontend, "node_modules")), "frontend/node_modules (dev installs it)")

	envOK := fileExists(filepath.Join(p.backend, ".env"))
	check("backend/.env", envOK, map[bool]string{true: "present", false: "missing - dev creates it from .env.example"}[envOK])
	if envOK {
		cfg, err := loadConfig(p)
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			conn, cerr := db.Open(ctx, cfg.DB, cfg.DB.Name)
			detail := fmt.Sprintf("%s@%s:%d/%s", cfg.DB.User, cfg.DB.Host, cfg.DB.Port, cfg.DB.Name)
			if cerr != nil {
				detail += " - " + cerr.Error()
			} else {
				_ = conn.Close()
			}
			check("database", cerr == nil, detail)
		} else {
			check("database", false, err.Error())
		}
	}
	for svc, port := range servicePorts {
		free := portFree(port)
		detail := "free"
		if !free {
			pid, image := portOwner(port)
			detail = fmt.Sprintf("in use by %s (PID %d) - dev stops it if it is a previous run", orDash(image), pid)
		}
		fmt.Printf("  %s %-22s %s\n", map[bool]string{true: paint("1;32", "✓"), false: paint("1;33", "!")}[free],
			fmt.Sprintf("port %d (%s)", port, svc), detail)
	}
	if !ok {
		return errors.New("some checks failed (see above)")
	}
	fmt.Println(paint("1;32", "All set.") + " Run: dev")
	return nil
}
