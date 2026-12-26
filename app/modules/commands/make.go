package commands

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/krewire/krew/app/config"
	"github.com/krewire/krew/app/modules/scaffold"
	"pkg.krewire.com/go/core/errors"
)

// RegisterMake registers flags for the make command.
func RegisterMake(fs *flag.FlagSet) {
	fs.String("kind", "", "generator kind: component, page, handler, migration, model, entity, dto, data, resource, seeder, factory, repository, middleware, service, job, chapter, doc, module")
	fs.String("name", "", "name for the generated artifact")
	fs.Bool("m", false, "also generate a migration (e.g. krew make model -m Task)")
}

// RunMake scaffolds new components, pages, handlers, migrations, models, middleware, services, jobs, or chapters.
func RunMake(fs *flag.FlagSet) errs.ExitCode {
	kind := flagValue(fs, "kind")
	name := flagValue(fs, "name")

	// Support positional arguments: krew make <kind> [-m] <name>
	withMigration := fs.Lookup("m") != nil && fs.Lookup("m").Value.String() == "true"
	rawArgs := fs.Args()
	args := make([]string, 0, len(rawArgs))
	for _, a := range rawArgs {
		if a == "-m" || a == "--m" {
			withMigration = true
			continue
		}
		args = append(args, a)
	}
	if kind == "" && len(args) > 0 {
		kind = args[0]
		args = args[1:]
	}
	// Support colon syntax e.g. "make:component" or "component:Card"
	if strings.Contains(kind, ":") {
		parts := strings.SplitN(kind, ":", 2)
		if strings.ToLower(parts[0]) == "make" {
			kind = parts[1]
		} else if name == "" && parts[1] != "" {
			kind = parts[0]
			name = parts[1]
		}
	}
	if name == "" && len(args) > 0 {
		name = args[0]
	}

	ui := newCmdTUI()
	if kind == "" || name == "" {
		ui.err.Error("krew make: usage: krew make <kind> [-m] <name>")
		ui.err.Info("supported kinds: component, page, handler, migration, model, entity, dto, data, resource, seeder, factory, repository, middleware, service, job, chapter, doc, module")
		ui.err.Info("example: krew make model -m Task  |  krew make resource Task")
		ui.err.Info("hint: to start from a ready-made kui component instead, run 'krew ui list' and 'krew add ui/<name>'")
		return errs.ExitCodeUsage
	}

	root, err := findRoot()
	if err != nil {
		ui.err.Error("krew: " + err.Error())
		return errs.ExitCodeUsage
	}

	if err := Make(root, kind, name); err != nil {
		ui.err.Error("krew make: " + err.Error())
		if errors.Is(err, scaffold.ErrUnknownKind) {
			return errs.ExitCodeUsage
		}
		return errs.ExitCodeFailure
	}
	if withMigration && strings.EqualFold(kind, "model") {
		migName := "create_" + strings.ToLower(strings.TrimSuffix(name, ".go")) + "s"
		if err := Make(root, "migration", migName); err != nil {
			ui.err.Error("krew make: " + err.Error())
			return errs.ExitCodeFailure
		}
	}
	ui.out.Success(fmt.Sprintf("Generated %s %q", kind, name))
	return errs.ExitCodeSuccess
}

// Make executes the scaffolding generator for a given kind and artifact name.
// Migrations go to the directory `krew migrate` reads (database.migrations).
func Make(root, kind, name string) error {
	if strings.EqualFold(kind, "migration") {
		dir := config.DefaultMigrationsDir
		if cfg, err := config.Load(root); err == nil {
			if db, err := cfg.ResolveDatabase(os.LookupEnv, config.DatabaseConfig{}); err == nil {
				dir = db.Migrations
			}
		}
		if dir == config.DefaultMigrationsDir && !hasDir(root, "database/migrations") && hasDir(root, "migrations") {
			dir = "migrations"
		}
		_, err := scaffold.MakeMigration(root, dir, name)
		return err
	}
	return scaffold.MakeArtifact(root, kind, name)
}
