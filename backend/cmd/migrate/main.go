// Command migrate manages the database schema and reference data.
//
//	go run ./cmd/migrate up|down|status|seed|create <name> [-test]
//	go run ./cmd/migrate admin <email> <name>
//
// "admin" creates a platform super-admin — how a production install gets its
// first one (the development seed's demo admin is never created there). The
// password comes from ADMIN_PASSWORD or, when unset, the first line of stdin.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/pressly/goose/v3"

	"mauzo/internal/config"
	"mauzo/internal/core/authz"
	"mauzo/internal/core/db"
	"mauzo/internal/core/logger"
	"mauzo/internal/modules/users"
	"mauzo/seeds"
)

func main() {
	useTest := flag.Bool("test", false, "target TEST_DB_NAME instead of DB_NAME")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: migrate [-test] up|down|status|seed|create <name>|admin <email> <name>")
	}
	flag.Parse()
	if flag.NArg() < 1 {
		flag.Usage()
		os.Exit(2)
	}
	cmd := flag.Arg(0)

	if cmd == "create" {
		if flag.NArg() < 2 {
			log.Fatal("create needs a name, e.g. create tenants_create")
		}
		goose.SetSequential(true)
		if err := goose.Create(nil, "migrations", flag.Arg(1), "sql"); err != nil {
			log.Fatal(err)
		}
		return
	}

	switch cmd {
	case "up", "down", "status", "seed":
	case "admin":
		if flag.NArg() < 3 {
			log.Fatal(`admin needs an email and a name, e.g. admin you@shop.co.ke "Jane Wanjiru"`)
		}
		if err := createAdmin(flag.Arg(1), strings.Join(flag.Args()[2:], " ")); err != nil {
			log.Fatal(err)
		}
		return
	default:
		flag.Usage()
		os.Exit(2)
	}

	if err := run(cmd, *useTest); err != nil {
		log.Fatal(err)
	}
}

func run(cmd string, useTest bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	name := cfg.DB.Name
	if useTest {
		name = cfg.DB.TestName
	}
	ctx := context.Background()
	conn, err := db.Open(ctx, cfg.DB, name)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	switch cmd {
	case "up":
		return db.MigrateUp(ctx, conn.DB)
	case "down":
		return db.MigrateDown(ctx, conn.DB)
	case "status":
		return db.MigrateStatus(ctx, conn.DB)
	default: // "seed"
		return seeds.Run(ctx, conn, logger.New(cfg.Log.Level, true))
	}
}

// createAdmin adds a platform super-admin.
func createAdmin(email, name string) error {
	password := os.Getenv("ADMIN_PASSWORD")
	if password == "" {
		fmt.Fprint(os.Stderr, "Password for "+email+": ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return errors.New("no password: set ADMIN_PASSWORD or type it on stdin")
		}
		password = strings.TrimRight(line, "\r\n")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	conn, err := db.Open(ctx, cfg.DB, cfg.DB.Name)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	svc := users.NewPlatformUserService(users.NewPlatformUserRepo(conn), cfg.Auth.Argon2Params())
	u, err := svc.Create(ctx, users.CreatePlatformUserRequest{
		Name: name, Email: email, Password: password, Role: authz.RoleSuperAdmin,
	})
	if err != nil {
		return fmt.Errorf("create admin: %w", err)
	}
	fmt.Printf("platform admin %s created (%s)\n", email, u.PublicID)
	return nil
}
