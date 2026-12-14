// Command dev runs the whole Mauzo POS stack for local development with one
// command, and builds every deliverable with another.
//
//	dev            start everything: checks the database, applies migrations
//	               (seeds on first run), frees ports held by a stale run, then
//	               runs the API, worker, back office, platform admin and the
//	               POS desktop app with labelled logs. Ctrl+C stops it all.
//	dev build      build api/worker/migrate binaries, both web apps and the
//	               POS .exe
//	dev doctor     check the tools and the database, change nothing
//
// From the repository root use the wrappers: .\dev  (Windows) or ./dev.sh.
//
// Flags for "dev":
//
//	-only api,web     start only these (api, worker, web, platform, pos)
//	-skip pos         start everything except these
//	-seed             run the seeders even when the database is not new
//	-no-migrate       skip migrations
//	-pos wails|exe|off  POS: live-reload via the Wails CLI (default when it
//	                  is installed), the last built MauzoPOS.exe, or none
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

// services in start order. api must be ready before the others start.
var allServices = []string{"api", "worker", "web", "platform", "pos"}

type options struct {
	only      map[string]bool
	skip      map[string]bool
	seed      bool
	noMigrate bool
	pos       string
}

func (o options) wants(name string) bool {
	if len(o.only) > 0 && !o.only[name] {
		return false
	}
	return !o.skip[name]
}

func main() {
	enableColor()
	cmd := "up"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "up", "start", "run":
		err = runUp(args)
	case "build":
		err = runBuild(args)
	case "doctor", "check":
		err = runDoctor()
	case "help", "-h", "--help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fail("%v", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`Mauzo POS developer launcher

  dev              start API, worker, back office, platform admin and POS
  dev build        build every deliverable (binaries, web apps, POS .exe)
  dev doctor       check tools and database without changing anything

Options for "dev":
  -only api,web    start only these services (api, worker, web, platform, pos)
  -skip pos        start everything except these
  -seed            run the seeders even if the database already has data
  -no-migrate      do not apply migrations
  -pos MODE        wails (live reload, default if installed) | exe | off
`)
}

func parseUp(args []string) (options, error) {
	fs := flag.NewFlagSet("dev", flag.ContinueOnError)
	only := fs.String("only", "", "comma-separated services to start")
	skip := fs.String("skip", "", "comma-separated services to skip")
	o := options{}
	fs.BoolVar(&o.seed, "seed", false, "run seeders")
	fs.BoolVar(&o.noMigrate, "no-migrate", false, "skip migrations")
	fs.StringVar(&o.pos, "pos", "", "wails | exe | off")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	var err error
	if o.only, err = serviceSet(*only); err != nil {
		return o, err
	}
	if o.skip, err = serviceSet(*skip); err != nil {
		return o, err
	}
	switch o.pos {
	case "", "wails", "exe", "off":
	default:
		return o, fmt.Errorf("-pos must be wails, exe or off (got %q)", o.pos)
	}
	if o.pos == "off" {
		o.skip["pos"] = true
	}
	return o, nil
}

func serviceSet(csv string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, s := range strings.Split(csv, ",") {
		s = strings.TrimSpace(strings.ToLower(s))
		if s == "" {
			continue
		}
		known := false
		for _, k := range allServices {
			known = known || k == s
		}
		if !known {
			return nil, fmt.Errorf("unknown service %q (use %s)", s, strings.Join(allServices, ", "))
		}
		out[s] = true
	}
	return out, nil
}

// runUp prepares the environment and runs the stack until Ctrl+C or the API
// stops.
func runUp(args []string) error {
	o, err := parseUp(args)
	if err != nil {
		return err
	}
	p, err := locate()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if o.wants("api") || o.wants("worker") {
		if err := prepareBackend(ctx, p, o); err != nil {
			return err
		}
	}
	if o.wants("web") || o.wants("platform") || o.wants("pos") {
		if err := ensureFrontendDeps(ctx, p); err != nil {
			return err
		}
	}
	specs, err := plan(p, o)
	if err != nil {
		return err
	}
	if len(specs) == 0 {
		return errors.New("nothing to start")
	}
	return supervise(ctx, specs)
}
