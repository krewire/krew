package commands

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/krewire/krew/app/config"
	"github.com/krewire/krew/app/modules/scaffold"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/data/migrate"
)

const migrateUsage = `usage: krew migrate <command> [flags]

commands:
  up [n]          apply pending migrations (all, or the next n)
  down [n]        roll back the last n applied migrations (default 1)
  rollback [n]    alias for down
  reset           roll back all applied migrations
  refresh         roll back all applied migrations and re-run them
  fresh           drop all migrations and re-run from scratch
  redo            roll back the last migration and apply it again
  status          list migrations and their state
  create <name>   create data/migrations/<timestamp>_<name>.go (use .sql for raw SQL)

The database comes from --dsn/--driver, else APP_DATABASE_DSN/APP_DATABASE_DRIVER
(.env is loaded), else database.dsn/database.driver in krewire.yaml.`

// RegisterMigrate registers flags for the migrate command.
func RegisterMigrate(fs *flag.FlagSet) {
	fs.String("dsn", "", "database DSN (overrides APP_DATABASE_DSN and database.dsn)")
	fs.String("driver", "", "database/sql driver (overrides APP_DATABASE_DRIVER and database.driver; default sqlite)")
	fs.String("dir", "", "migrations directory (overrides APP_DATABASE_MIGRATIONS and database.migrations; default data/migrations)")
	fs.Duration("lock-timeout", migrate.DefaultLockTimeout, "how long to wait for another migration runner")
}

// RunMigrate applies, rolls back, lists, or creates migrations.
func RunMigrate(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()
	if len(args) == 0 {
		ui.err.Error("missing migrate subcommand")
		ui.err.Info(migrateUsage)
		return errs.ExitCodeUsage
	}
	sub, args := args[0], args[1:]

	root, err := findRoot()
	if err != nil {
		ui.err.Error("krew: " + err.Error())
		return errs.ExitCodeUsage
	}

	db, err := resolveMigrateDatabase(root, fs)
	if err != nil {
		ui.err.Error("krew migrate: " + err.Error())
		return errs.ExitCodeUsage
	}

	switch sub {
	case "create", "new":
		if len(args) != 1 {
			ui.err.Error("krew migrate: usage: krew migrate create <name>")
			return errs.ExitCodeUsage
		}
		if _, err := scaffold.MakeMigration(root, db.Migrations, args[0]); err != nil {
			ui.err.Error("krew migrate: " + err.Error())
			return errs.ExitCodeFailure
		}
		ui.out.Success("Created migration " + args[0])
		return errs.ExitCodeSuccess
	case "up", "down", "rollback", "reset", "refresh", "fresh", "redo", "status":
	default:
		ui.err.Error(fmt.Sprintf("krew migrate: unknown command %q", sub))
		ui.err.Info(migrateUsage)
		return errs.ExitCodeUsage
	}

	steps, err := migrateSteps(sub, args)
	if err != nil {
		ui.err.Error("krew migrate: " + err.Error())
		return errs.ExitCodeUsage
	}
	timeout, _ := time.ParseDuration(flagValue(fs, "lock-timeout"))

	dir := db.Migrations
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}

	goFiles, _ := filepath.Glob(filepath.Join(dir, "*_*.go"))
	if len(goFiles) > 0 {
		return runGoMigrations(root, dir, db, sub, steps, timeout)
	}

	m, closeDB, err := openMigrator(root, db, timeout)
	if err != nil {
		printMigrateError(os.Stderr, err)
		return errs.ExitCodeUsage
	}
	defer closeDB()
	return runMigrateCommand(context.Background(), os.Stdout, m, sub, steps)
}

// migrateSteps parses the optional step count of up, down, and rollback.
func migrateSteps(sub string, args []string) (int, error) {
	if len(args) == 0 {
		if sub == "down" || sub == "rollback" {
			return 1, nil
		}
		return 0, nil
	}
	if (sub != "up" && sub != "down" && sub != "rollback") || len(args) > 1 {
		return 0, fmt.Errorf("unexpected arguments %v for %q", args, sub)
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 {
		return 0, fmt.Errorf("step count must be a positive number, got %q", args[0])
	}
	return n, nil
}

// resolveMigrateDatabase merges flags, the environment (after .env), and
// krewire.yaml into the effective database settings.
func resolveMigrateDatabase(root string, fs *flag.FlagSet) (config.DatabaseConfig, error) {
	cfg, err := config.Load(root)
	if err != nil {
		return config.DatabaseConfig{}, err
	}
	if err := cfg.LoadDotEnv(root); err != nil {
		return config.DatabaseConfig{}, err
	}
	db, err := cfg.ResolveDatabase(os.LookupEnv, config.DatabaseConfig{
		Driver:     flagValue(fs, "driver"),
		DSN:        flagValue(fs, "dsn"),
		Migrations: flagValue(fs, "dir"),
	})
	if err != nil {
		return config.DatabaseConfig{}, err
	}
	if flagValue(fs, "dir") == "" && (cfg == nil || cfg.Database.Migrations == "") && os.Getenv("APP_DATABASE_MIGRATIONS") == "" {
		if !hasDir(root, "data/migrations") && hasDir(root, "migrations") {
			db.Migrations = "migrations"
		}
	}
	return db, nil
}
