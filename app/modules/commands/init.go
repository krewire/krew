package commands

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/krewire/krew/app/modules/gomod"
	"github.com/krewire/krew/app/modules/scaffold"
	"pkg.krewire.com/go/core/errors"
)

// RegisterInit registers flags for the init command.
func RegisterInit(fs *flag.FlagSet) {
	fs.Bool("force", false, "force reset krewire.yaml without interactive confirmation")
	fs.Bool("f", false, "short alias for --force")
	fs.Bool("site", false, "equip a declarative static site (ssg: key in krewire.yaml)")
	fs.Bool("book", false, "equip a content book (pkg/book)")
	fs.Bool("cli", false, "equip a command-line application (pkg/tui)")
	fs.Bool("app", false, "equip a fullstack monolith application")
	fs.Bool("worker", false, "equip a background job queue worker (cloud/worker)")
	fs.Bool("service", false, "equip a standalone microservice (cloud/service)")
	fs.Bool("gateway", false, "equip an API gateway (pkg/web/gateway)")
	fs.Bool("infra", false, "equip a cloud infrastructure blueprint (cloud/infra)")
	fs.Bool("orm", false, "equip Krewire ORM (SQLite local, PostgreSQL prod, migrations, seeder)")
	fs.Bool("auth", false, "equip Krewire Auth SSO and API key middleware")
	fs.Bool("mcp", false, "equip authenticated MCP server")
	fs.Bool("docker", false, "equip 3-container split Docker setup (app, api, db) and .env.example")
	fs.Bool("monorepo", false, "equip a multi-app monorepo workspace under apps/ and packages/ with root go.work")
	fs.String("apps", "web,api", "comma-separated app names for --monorepo (e.g. web,api,admin)")
	fs.String("preset", "", "curated stack preset: fullstack, api, platform, static")
	fs.Bool("dry-run", false, "preview planned capabilities without writing to disk")
	fs.String("template", "", "bootstrap from a remote git template (git URL)")
	fs.String("title", "", "site title for the site and book variants")
	fs.Bool("no-input", false, "never prompt; without a variant flag only write krewire.yaml, .gitignore and git")
	fs.Bool("adopt", false, "detect existing language/framework manifests and wire Krewire polyglot bridges")
}

// RunInit initializes a minimal Krewire Ecosystem project in the target directory
// (default: current directory), creating krewire.yaml, .gitignore, and running git init.
// If krewire.yaml already exists, it prompts the user to reset it to default (or resets with --force).
// If a variant flag is given, it equips that variant into the project.
func RunInit(fs *flag.FlagSet) errs.ExitCode {
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return fail(err)
	}

	name := filepath.Base(dir)
	if name == "/" || name == "." || name == "" {
		name = "krewire-project"
	}

	force := flagBool(fs, "force") || flagBool(fs, "f")

	ui := newCmdTUI()
	if err := applyPresetFlags(fs, flagValue(fs, "preset")); err != nil {
		ui.err.Error("krew init: " + err.Error())
		return errs.ExitCodeUsage
	}
	if flagBool(fs, "dry-run") {
		ui.out.Intro("krew init --dry-run")
		ui.out.Info("target: " + dir)
		caps := selectedCapabilityNames(fs, false)
		if len(caps) == 0 {
			caps = []string{"minimal (krewire.yaml, .gitignore, git)"}
		}
		ui.out.Info("capabilities: " + strings.Join(caps, ", "))
		return errs.ExitCodeSuccess
	}
	// 1. Run minimal Krewire Ecosystem initialization (git init, .gitignore, krewire.yaml)
	initCreated, err := scaffold.Init(scaffold.InitOptions{
		Dir:   dir,
		Name:  name,
		Force: force,
		ConfirmReset: func() bool {
			ok, cerr := ui.out.Confirm(fmt.Sprintf("krewire.yaml already exists in %s. Reset to default configuration?", dir), false)
			if cerr != nil {
				return false
			}
			return ok
		},
	})
	if err != nil {
		return fail(err)
	}

	templateURL := flagValue(fs, "template")
	hasCap := hasAnyCapabilityFlag(fs) || templateURL != ""
	if !hasCap {
		slog.Info("initialized minimal Krewire project", "dir", dir, "files", len(initCreated))
		ui.out.Intro("krew init — Project Initialization")
		for _, path := range initCreated {
			ui.out.Info("created " + path)
		}
		if bridges := DetectPolyglotEcosystems(dir); len(bridges) > 0 || flagBool(fs, "adopt") {
			for _, b := range bridges {
				ui.out.Info(fmt.Sprintf("detected %s (%s) -> bridge: %s", b.Language, b.Manifest, b.Bridge))
			}
		}
		ui.out.Success(fmt.Sprintf("Initialized empty Krewire project in %s", dir))
		return errs.ExitCodeSuccess
	}

	created, err := equipSelectedCapabilities(fs, dir, name, resolveModulePath(dir, name), templateURL, false)
	if err != nil {
		if isScaffoldUsage(err) {
			return commandError(err)
		}
		return fail(err)
	}
	slog.Info("equipped Krewire project", "dir", dir, "files", len(created))
	ui.out.Intro("krew init — Project Initialization")
	for _, path := range created {
		ui.out.Info("created " + path)
	}
	ui.out.Success(fmt.Sprintf("Initialized Krewire project in %s", dir))
	return errs.ExitCodeSuccess
}

func resolveModulePath(dir, name string) string {
	if mod, _ := gomod.Find(dir); mod != nil {
		return mod.Path
	}
	return name
}

var capabilityFlags = []struct {
	flag    string
	variant scaffold.Variant
}{
	{"app", scaffold.VariantApp},
	{"cli", scaffold.VariantCLI},
	{"service", scaffold.VariantService},
	{"worker", scaffold.VariantWorker},
	{"gateway", scaffold.VariantGateway},
	{"site", scaffold.VariantStatic},
	{"book", scaffold.VariantBook},
	{"infra", scaffold.VariantInfra},
	{"orm", scaffold.VariantORM},
	{"auth", scaffold.VariantAuth},
	{"mcp", scaffold.VariantMCP},
	{"docker", scaffold.VariantDocker},
	{"monorepo", scaffold.VariantMonorepo},
}

var presetCapabilities = map[string][]string{
	"fullstack": {"app", "orm", "auth", "docker"},
	"api":       {"service", "orm", "docker"},
	"platform":  {"app", "orm", "auth", "mcp", "docker"},
	"static":    {"site"},
}

func applyPresetFlags(fs *flag.FlagSet, preset string) error {
	p := strings.ToLower(strings.TrimSpace(preset))
	if p == "" {
		return nil
	}
	flags, ok := presetCapabilities[p]
	if !ok {
		return fmt.Errorf("unknown preset %q (supported: fullstack, api, platform, static)", preset)
	}
	for _, name := range flags {
		if f := fs.Lookup(name); f != nil {
			_ = f.Value.Set("true")
		}
	}
	return nil
}

func selectedCapabilityNames(fs *flag.FlagSet, defaultApp bool) []string {
	var names []string
	for _, c := range capabilityFlags {
		if flagBool(fs, c.flag) {
			names = append(names, c.flag)
		}
	}
	if len(names) == 0 && defaultApp && flagValue(fs, "template") == "" {
		names = append(names, "app")
	}
	return names
}

func hasAnyCapabilityFlag(fs *flag.FlagSet) bool {
	for _, c := range capabilityFlags {
		if flagBool(fs, c.flag) {
			return true
		}
	}
	return false
}

func equipSelectedCapabilities(fs *flag.FlagSet, dir, name, modulePath, templateURL string, defaultApp bool) ([]string, error) {
	title := flagValue(fs, "title")
	ver := resolveVersion()
	var created []string

	if templateURL != "" {
		files, err := scaffold.Equip(scaffold.EquipOptions{
			Dir:         dir,
			Name:        name,
			Title:       title,
			TemplateURL: templateURL,
			Variant:     scaffold.VariantTemplate,
		})
		if err != nil {
			return nil, err
		}
		created = append(created, files...)
	}

	equipped := 0
	var apps []string
	if raw := strings.TrimSpace(flagValue(fs, "apps")); raw != "" {
		apps = strings.Split(raw, ",")
	}
	for _, c := range capabilityFlags {
		if !flagBool(fs, c.flag) {
			continue
		}
		files, err := scaffold.Equip(scaffold.EquipOptions{
			Dir:     dir,
			Name:    name,
			Module:  modulePath,
			Title:   firstNonEmpty(title, name),
			Version: ver,
			Variant: c.variant,
			Apps:    apps,
		})
		if err != nil {
			return nil, err
		}
		created = append(created, files...)
		equipped++
	}

	if equipped == 0 && templateURL == "" && defaultApp {
		files, err := scaffold.Equip(scaffold.EquipOptions{
			Dir:     dir,
			Name:    name,
			Module:  modulePath,
			Title:   firstNonEmpty(title, name),
			Version: ver,
			Variant: scaffold.VariantApp,
		})
		if err != nil {
			return nil, err
		}
		created = append(created, files...)
	}
	return created, nil
}

// moduleBase returns the last path segment of a module path, used as the
// project name for the app variant.
func moduleBase(module string) string {
	parts := strings.Split(strings.TrimSuffix(module, "/"), "/")
	return parts[len(parts)-1]
}

// flagBool returns the boolean value of a registered flag.
func flagBool(fs *flag.FlagSet, name string) bool {
	if f := fs.Lookup(name); f != nil {
		return f.Value.String() == "true"
	}
	return false
}

// boolCount returns how many of the given conditions are true.
func boolCount(vals ...bool) int {
	n := 0
	for _, v := range vals {
		if v {
			n++
		}
	}
	return n
}

// isScaffoldUsage reports whether err is a scaffold usage-class error that
// should exit with code 2.
func isScaffoldUsage(err error) bool {
	return errors.Is(err, scaffold.ErrProjectExists) ||
		errors.Is(err, scaffold.ErrNotEmpty) ||
		errors.Is(err, scaffold.ErrConflict)
}

// EcosystemBridge describes an existing language ecosystem detected in a project
// and the corresponding Krewire polyglot bridge package.
type EcosystemBridge struct {
	Language string
	Manifest string
	Bridge   string
}

var polyglotManifests = []EcosystemBridge{
	{Language: "go", Manifest: "go.mod", Bridge: "pkg.krewire.com/go/app"},
	{Language: "ts", Manifest: "package.json", Bridge: "@krewire/core + @krewire/ui"},
	{Language: "py", Manifest: "pyproject.toml", Bridge: "krewire (PyPI)"},
	{Language: "py", Manifest: "requirements.txt", Bridge: "krewire (PyPI)"},
	{Language: "php", Manifest: "composer.json", Bridge: "krewire/core (Composer)"},
	{Language: "rs", Manifest: "Cargo.toml", Bridge: "krewire-core (Cargo)"},
}

// DetectPolyglotEcosystems inspects dir for existing language/framework manifests
// so `krew init` can adopt existing projects into the Krewire ecosystem.
func DetectPolyglotEcosystems(dir string) []EcosystemBridge {
	var out []EcosystemBridge
	seen := make(map[string]bool)
	for _, m := range polyglotManifests {
		if seen[m.Language] {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, m.Manifest)); err == nil {
			seen[m.Language] = true
			out = append(out, m)
		}
	}
	return out
}
