package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"mauzo/internal/config"
	"mauzo/internal/core/db"
	"mauzo/internal/core/logger"
	_ "mauzo/internal/modules/registerall" // the full permission registry for seeding
	"mauzo/seeds"
)

const apiURL = "http://localhost:8080"

// Ports the stack uses (vite runs with strictPort).
var servicePorts = map[string]int{"api": 8080, "web": 5173, "platform": 5174, "pos": 5175}

type paths struct {
	root, backend, frontend, desktop string
}

// locate finds the repository from the working directory (backend/ or the
// root, or anywhere below them).
func locate() (paths, error) {
	dir, err := os.Getwd()
	if err != nil {
		return paths{}, err
	}
	for {
		if fileExists(filepath.Join(dir, "backend", "go.mod")) && dir != "" {
			return paths{root: dir, backend: filepath.Join(dir, "backend"),
				frontend: filepath.Join(dir, "frontend"), desktop: filepath.Join(dir, "backend", "desktop")}, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return paths{}, errors.New("run this inside the mauzoPOS repository (backend/go.mod not found)")
		}
		dir = parent
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// loadConfig reads backend/.env, creating it from .env.example on first run.
func loadConfig(p paths) (config.Config, error) {
	envPath := filepath.Join(p.backend, ".env")
	if !fileExists(envPath) {
		src := filepath.Join(p.backend, ".env.example")
		raw, err := os.ReadFile(src) //nolint:gosec // repository file
		if err != nil {
			return config.Config{}, fmt.Errorf("no backend/.env and no .env.example to copy: %w", err)
		}
		if err := os.WriteFile(envPath, raw, 0o600); err != nil {
			return config.Config{}, err
		}
		warn("created backend/.env from .env.example - set DB_USER / DB_PASSWORD there if the database refuses")
	}
	if err := os.Chdir(p.backend); err != nil { // config and uploads resolve relative to backend/
		return config.Config{}, err
	}
	return config.Load(envPath)
}

// prepareBackend makes sure the database exists, is migrated and (on a new
// database) seeded, and that the API port is free.
func prepareBackend(ctx context.Context, p paths, o options) error {
	cfg, err := loadConfig(p)
	if err != nil {
		return err
	}
	say("database %s@%s:%d/%s", cfg.DB.User, cfg.DB.Host, cfg.DB.Port, cfg.DB.Name)
	if err := ensureDatabase(ctx, cfg); err != nil {
		return err
	}
	conn, err := db.Open(ctx, cfg.DB, cfg.DB.Name)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if !o.noMigrate {
		say("applying migrations")
		if err := db.MigrateUp(ctx, conn.DB); err != nil {
			return err
		}
	}
	fresh, err := isFresh(ctx, conn.DB)
	if err != nil {
		return err
	}
	if fresh || o.seed {
		say("seeding reference data and the demo business")
		if err := seeds.Run(ctx, conn, logger.New("warn", true)); err != nil {
			return err
		}
	}
	if o.wants("api") {
		return freePort(ctx, servicePorts["api"], "api")
	}
	return nil
}

// ensureDatabase connects to the server and creates the database when it
// does not exist yet, with a clear message when the server is not running.
func ensureDatabase(ctx context.Context, cfg config.Config) error {
	server, err := sql.Open("mysql", cfg.DB.DSN(""))
	if err != nil {
		return err
	}
	defer func() { _ = server.Close() }()
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := server.PingContext(pctx); err != nil {
		return fmt.Errorf("cannot reach MariaDB/MySQL at %s:%d (%w)\n  Start it (Windows: services.msc → MariaDB → Start, or `net start MariaDB` as admin) and check DB_* in backend/.env",
			cfg.DB.Host, cfg.DB.Port, err)
	}
	name := strings.ReplaceAll(cfg.DB.Name, "`", "")
	_, err = server.ExecContext(ctx,
		"CREATE DATABASE IF NOT EXISTS `"+name+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	if err != nil {
		return fmt.Errorf("database %q is missing and could not be created (%w) - create it or grant CREATE to %s", name, err, cfg.DB.User)
	}
	return nil
}

// isFresh reports a database without a tenant yet (first run).
func isFresh(ctx context.Context, conn *sql.DB) (bool, error) {
	var n int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM tenants`).Scan(&n); err != nil {
		return false, err
	}
	return n == 0, nil
}

// freePort makes sure port is free. A previous run of this stack still
// holding it (the classic stray api.exe) is stopped; anything else is
// reported instead of killed.
func freePort(ctx context.Context, port int, service string) error {
	if portFree(port) {
		return nil
	}
	pid, image := portOwner(port)
	if (service == "api" && looksLikeOurAPI(ctx)) || ownProcess(image) {
		warn("port %d is held by a previous run (%s, PID %d) - stopping it", port, orDash(image), pid)
		if err := killPID(pid); err != nil {
			return fmt.Errorf("could not stop PID %d on port %d: %w", pid, port, err)
		}
		for i := 0; i < 20 && !portFree(port); i++ {
			time.Sleep(250 * time.Millisecond)
		}
		if portFree(port) {
			return nil
		}
	}
	return fmt.Errorf("port %d (%s) is in use by %s (PID %d) - stop it and run again", port, service, orDash(image), pid)
}

func orDash(s string) string {
	if s == "" {
		return "another program"
	}
	return s
}

func portFree(port int) bool {
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}

// looksLikeOurAPI asks whatever listens on 8080 for the API's /healthz shape.
func looksLikeOurAPI(ctx context.Context) bool {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiURL+"/healthz", nil)
	res, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = res.Body.Close() }()
	var body struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	return json.Unmarshal(raw, &body) == nil && body.Status != "" && body.Version != ""
}

// ownProcess recognises processes this launcher starts.
func ownProcess(image string) bool {
	switch strings.ToLower(image) {
	case "api.exe", "api", "worker.exe", "worker", "mauzo-api.exe", "node.exe", "node", "wails.exe", "mauzopos.exe":
		return true
	}
	return false
}

// ensureFrontendDeps runs pnpm install when node_modules is missing or older
// than the lockfile.
func ensureFrontendDeps(ctx context.Context, p paths) error {
	if _, err := exec.LookPath("pnpm"); err != nil {
		return errors.New("pnpm not found - install Node 20+ then: npm i -g pnpm")
	}
	mods := filepath.Join(p.frontend, "node_modules", ".modules.yaml")
	lock := filepath.Join(p.frontend, "pnpm-lock.yaml")
	mi, merr := os.Stat(mods)
	li, lerr := os.Stat(lock)
	if merr == nil && (lerr != nil || !li.ModTime().After(mi.ModTime())) {
		return nil
	}
	say("installing frontend dependencies (pnpm install)")
	c := exec.CommandContext(ctx, "pnpm", "install")
	c.Dir, c.Stdout, c.Stderr = p.frontend, os.Stdout, os.Stderr
	return c.Run()
}
