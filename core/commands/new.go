package commands

import (
	"bufio"
	"flag"
	"fmt"
	"log/slog"
	"path/filepath"

	"pkg.krewire.com/go/app/scaffold"
	"pkg.krewire.com/go/core/errors"
)

func RegisterNew(fs *flag.FlagSet) {
	fs.String("module", "", "module path for the new project (defaults to the project name)")
	fs.String("dir", "", "directory to create the project in (defaults to the current directory)")
	fs.Bool("site", false, "equip a static site (pages/, layouts/, components/)")
	fs.Bool("book", false, "equip a content book (pkg/book)")
	fs.Bool("cli", false, "equip a command-line application (pkg/tui)")
	fs.Bool("app", false, "equip a fullstack monolith application")
	fs.Bool("worker", false, "equip a background job queue worker (cloud/worker)")
	fs.Bool("service", false, "equip a standalone microservice (cloud/service)")
	fs.Bool("gateway", false, "equip an API gateway (pkg/web/gateway)")
	fs.Bool("infra", false, "equip a cloud infrastructure blueprint (cloud/infra)")
	fs.String("template", "", "bootstrap from a remote git template (git URL)")
	fs.String("title", "", "site title for the site and book variants")
	fs.Bool("no-input", false, "never prompt; fail with usage when the project name is missing")
}

// RunNew creates a new Krewire project: initializing minimal ecosystem files and scaffolding.
func RunNew(fs *flag.FlagSet) errs.ExitCode {
	name := fs.Arg(0)
	if name == "" && shouldPrompt(fs) {
		r := bufio.NewReader(promptIn)
		name = ask(r, "Project name", "")
	}
	ui := newCmdTUI()
	if name == "" {
		ui.err.Error("usage: krew new <project> [--template <git-url>]")
		ui.err.Info("krew new creates a new directory; to set up the current directory use 'krew init'")
		ui.err.Info("run it in a terminal without arguments to be asked for the name")
		return errs.ExitCodeUsage
	}

	templateURL := flagValue(fs, "template")

	parentDir := flagValue(fs, "dir")
	cleanedPath := filepath.Clean(name)
	projectName := filepath.Base(cleanedPath)
	if projectName == "." || projectName == "/" || projectName == "" {
		projectName = "krewire-project"
	}

	modulePath := flagValue(fs, "module")
	if modulePath == "" {
		modulePath = projectName
	}

	var targetDir string
	if filepath.IsAbs(cleanedPath) {
		targetDir = cleanedPath
	} else if parentDir != "" {
		targetDir = filepath.Join(parentDir, cleanedPath)
	} else {
		targetDir = cleanedPath
	}

	// 1. Run minimal Init (git init, .gitignore, krewire.yaml) in the target directory
	if _, err := scaffold.New(scaffold.Options{
		Name:   name,
		Dir:    parentDir,
		Module: modulePath,
	}); err != nil {
		return commandError(err)
	}

	// 2. Equip requested capabilities (default is fullstack monolith VariantApp).
	eqCreated, err := equipSelectedCapabilities(fs, targetDir, name, modulePath, templateURL, true)
	if err != nil {
		if isScaffoldUsage(err) {
			return commandError(err)
		}
		return fail(err)
	}

	slog.Info("scaffolded Krewire project", "name", name, "files", len(eqCreated))
	ui.out.Intro(fmt.Sprintf("krew new — Created %s", name))
	for _, path := range eqCreated {
		ui.out.Info("created " + filepath.Join(name, path))
	}
	ui.out.Note(fmt.Sprintf("cd %s\nkrew dev", name), "Next steps")
	ui.out.Success("Project ready.")
	return errs.ExitCodeSuccess
}
