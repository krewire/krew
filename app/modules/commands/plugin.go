package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"pkg.krewire.com/go/core/errors"
)

// DefaultEcosystemRegistryURL is the canonical static community ecosystem index.
const DefaultEcosystemRegistryURL = "https://krewire.github.io/registry/ecosystem.json"

// EcosystemPackage describes one entry in the Krewire community ecosystem registry.
type EcosystemPackage struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Module      string `json:"module"`
	Repo        string `json:"repo"`
	Description string `json:"description"`
	Tier        string `json:"tier"`
	Conformance bool   `json:"conformance"`
	License     string `json:"license"`
}

// EcosystemRegistry models the JSON payload served at DefaultEcosystemRegistryURL.
type EcosystemRegistry struct {
	SchemaVersion int                `json:"schema_version"`
	UpdatedAt     string             `json:"updated_at"`
	RegistryURL   string             `json:"registry_url"`
	Packages      []EcosystemPackage `json:"packages"`
}

// InstalledPlugin represents a `krew-<name>` binary discovered on PATH.
type InstalledPlugin struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// RegisterPlugin registers flags for `krew plugin`.
func RegisterPlugin(fs *flag.FlagSet) {
	fs.String("registry", DefaultEcosystemRegistryURL, "ecosystem registry URL or local JSON path")
	fs.Bool("json", false, "emit machine-readable JSON output")
}

// RunPlugin executes `krew plugin <list|search|new>`.
func RunPlugin(fs *flag.FlagSet) errs.ExitCode {
	args := fs.Args()
	if len(args) == 0 {
		printPluginUsage()
		return errs.ExitCodeUsage
	}
	jsonOut := flagBool(fs, "json")
	registrySrc := flagValue(fs, "registry")
	if registrySrc == "" {
		registrySrc = DefaultEcosystemRegistryURL
	}

	switch args[0] {
	case "list", "ls":
		return runPluginList(jsonOut)
	case "search":
		query := ""
		if len(args) > 1 {
			query = strings.Join(args[1:], " ")
		}
		return runPluginSearch(registrySrc, query, jsonOut)
	case "new", "init":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "krew plugin new: missing <name> (e.g., krew plugin new hello)")
			return errs.ExitCodeUsage
		}
		return runPluginNew(args[1])
	case "install", "add":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "krew plugin install: missing <dir-or-module> (e.g., krew plugin install ./krew-hello)")
			return errs.ExitCodeUsage
		}
		return runPluginInstall(args[1])
	case "remove", "uninstall", "rm":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "krew plugin remove: missing <name> (e.g., krew plugin remove hello)")
			return errs.ExitCodeUsage
		}
		return runPluginRemove(args[1])
	case "verify", "check":
		dir := "."
		if len(args) > 1 {
			dir = args[1]
		}
		return runPluginVerify(dir, jsonOut)
	default:
		fmt.Fprintf(os.Stderr, "krew plugin: unknown subcommand %q (supported: list, search, new, install, remove, verify)\n", args[0])
		return errs.ExitCodeUsage
	}
}

func printPluginUsage() {
	fmt.Println(`krew plugin — manage external krew-<name> plugins and community packages

Usage:
  krew plugin list [--json]                  list installed krew-* plugins
  krew plugin search [query] [--json]        search the community ecosystem registry
  krew plugin new <name>                     scaffold a Go-First krew-<name> plugin starter
  krew plugin install <dir-or-module>        build and install a krew-<name> plugin
  krew plugin remove <name>                  remove an installed krew-<name> plugin
  krew plugin verify [dir] [--json]          run conformance and boundary checks

Examples:
  krew plugin list
  krew plugin search postgres
  krew plugin new hello
  krew plugin verify ./krew-hello
  krew plugin install ./krew-hello`)
}

func runPluginList(jsonOut bool) errs.ExitCode {
	searchPath := os.Getenv("PATH")
	if pDir := pluginBinDir(); pDir != "" {
		searchPath = pDir + string(os.PathListSeparator) + searchPath
	}
	plugins := discoverInstalledPlugins(searchPath)
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(plugins)
		return errs.ExitCodeSuccess
	}
	ui := newCmdTUI()
	if len(plugins) == 0 {
		ui.out.Intro("krew plugin — External Plugins")
		ui.out.Warn("No external krew-* plugins found on PATH.")
		ui.out.Info("Create one with: krew plugin new <name>")
		return errs.ExitCodeSuccess
	}
	ui.out.Intro(fmt.Sprintf("Installed external plugins (%d)", len(plugins)))
	rows := make([][]string, 0, len(plugins))
	for _, p := range plugins {
		rows = append(rows, []string{p.Name, p.Path})
	}
	ui.out.Table([]string{"Plugin", "Path"}, rows)
	return errs.ExitCodeSuccess
}

func discoverInstalledPlugins(pathEnv string) []InstalledPlugin {
	seen := make(map[string]bool)
	var out []InstalledPlugin
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if !strings.HasPrefix(name, "krew-") || len(name) <= len("krew-") {
				continue
			}
			pluginName := strings.TrimPrefix(name, "krew-")
			pluginName = strings.TrimSuffix(pluginName, ".exe")
			if seen[pluginName] {
				continue
			}
			full := filepath.Join(dir, name)
			info, err := os.Stat(full)
			if err != nil || info.IsDir() {
				continue
			}
			if info.Mode()&0o111 == 0 && !strings.HasSuffix(strings.ToLower(name), ".exe") {
				continue
			}
			seen[pluginName] = true
			out = append(out, InstalledPlugin{Name: pluginName, Path: full})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func runPluginSearch(registrySrc, query string, jsonOut bool) errs.ExitCode {
	reg, err := loadEcosystemRegistry(registrySrc)
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew plugin search: %v\n", err)
		return errs.ExitCodeFailure
	}

	q := strings.ToLower(strings.TrimSpace(query))
	var matches []EcosystemPackage
	for _, pkg := range reg.Packages {
		if q == "" ||
			strings.Contains(strings.ToLower(pkg.Name), q) ||
			strings.Contains(strings.ToLower(pkg.Kind), q) ||
			strings.Contains(strings.ToLower(pkg.Module), q) ||
			strings.Contains(strings.ToLower(pkg.Description), q) {
			matches = append(matches, pkg)
		}
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(matches)
		return errs.ExitCodeSuccess
	}
	ui := newCmdTUI()
	if len(matches) == 0 {
		ui.out.Warn(fmt.Sprintf("No ecosystem packages matching %q.", query))
		return errs.ExitCodeSuccess
	}
	ui.out.Intro(fmt.Sprintf("Ecosystem packages (%d)", len(matches)))
	rows := make([][]string, 0, len(matches))
	for _, p := range matches {
		badge := p.Tier
		if p.Conformance {
			badge += " · conformance"
		}
		rows = append(rows, []string{p.Name, p.Kind, p.Module, badge, p.Description})
	}
	ui.out.Table([]string{"Name", "Kind", "Module", "Tier", "Description"}, rows)
	return errs.ExitCodeSuccess
}

func loadEcosystemRegistry(src string) (*EcosystemRegistry, error) {
	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
		data, err := os.ReadFile(src)
		if err != nil {
			return nil, fmt.Errorf("read registry %s: %w", src, err)
		}
		return decodeEcosystemRegistry(data)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(src)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", src, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: HTTP %d", src, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("read response from %s: %w", src, err)
	}
	return decodeEcosystemRegistry(data)
}

func decodeEcosystemRegistry(data []byte) (*EcosystemRegistry, error) {
	var reg EcosystemRegistry
	if err := json.Unmarshal(data, &reg); err != nil {
		return nil, fmt.Errorf("parse registry JSON: %w", err)
	}
	return &reg, nil
}

func runPluginNew(rawName string) errs.ExitCode {
	name := strings.TrimPrefix(strings.TrimSpace(rawName), "krew-")
	if !validPluginIdentifier(name) {
		fmt.Fprintf(os.Stderr, "krew plugin new: invalid plugin name %q (use lowercase letters, digits, or hyphens)\n", rawName)
		return errs.ExitCodeUsage
	}

	dirName := "krew-" + name
	if _, err := os.Stat(dirName); err == nil {
		fmt.Fprintf(os.Stderr, "krew plugin new: target directory %s already exists\n", dirName)
		return errs.ExitCodeFailure
	}
	if err := os.MkdirAll(dirName, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "krew plugin new: %v\n", err)
		return errs.ExitCodeFailure
	}

	files := map[string]string{
		"go.mod": fmt.Sprintf("module github.com/example/%s\n\ngo 1.26\n", dirName),
		"main.go": fmt.Sprintf(`package main

import (
	"fmt"
	"os"
)

const version = "0.1.0"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 && (args[0] == "--version" || args[0] == "-v") {
		fmt.Printf("%s %%s\n", version)
		return 0
	}
	fmt.Printf("hello from %s (args: %%v)\n", args)
	return 0
}
`, dirName, dirName),
		"main_test.go": `package main

import "testing"

func TestRun(t *testing.T) {
	if code := run([]string{"--version"}); code != 0 {
		t.Fatalf("run(--version) = %d, want 0", code)
	}
	if code := run([]string{"ping"}); code != 0 {
		t.Fatalf("run(ping) = %d, want 0", code)
	}
}
`,
		"README.md": fmt.Sprintf(`# %s

External Krewire CLI plugin invoked via `+"`krew %s`"+`.

## Build & Install

`+"```bash\nCGO_ENABLED=0 go build -o %s .\n# Move %s into a directory on your PATH, then run:\nkrew %s --version\n```"+`
`, dirName, name, dirName, dirName, name),
		"LICENSE": "MIT License\n",
	}

	for rel, content := range files {
		p := filepath.Join(dirName, rel)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "krew plugin new: write %s: %v\n", p, err)
			return errs.ExitCodeFailure
		}
	}

	fmt.Printf("Created Krewire plugin starter in ./%s\n", dirName)
	fmt.Printf("Next steps:\n  cd %s && go test ./...\n  CGO_ENABLED=0 go build -o %s .\n", dirName, dirName)
	return errs.ExitCodeSuccess
}

func validPluginIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		isDash := c == '-' || c == '_'
		if i == 0 && !(isLower || isDigit) {
			return false
		}
		if !(isLower || isDigit || isDash) {
			return false
		}
	}
	return true
}
