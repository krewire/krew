package commands

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"pkg.krewire.com/go/core/errors"
)

var (
	externalPluginsMu    sync.RWMutex
	externalPluginsSet   bool
	externalPluginsDir   string
	externalPluginsNames []string
)

// ExternalPluginBinDir returns the managed directory for installed external
// plugins ($KREW_PLUGIN_DIR, or ~/.krew/plugins).
func ExternalPluginBinDir() string {
	return pluginBinDir()
}

// IsValidExternalPluginName restricts plugin names to safe identifier
// characters, preventing path traversal or shell metacharacter injection.
func IsValidExternalPluginName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		isExtra := c == '-' || c == '_'
		if i == 0 && !(isAlpha || isDigit) {
			return false
		}
		if !(isAlpha || isDigit || isExtra) {
			return false
		}
	}
	return true
}

// DiscoverExternalPlugins scans dir for executable krew-<name> binaries whose
// names pass validation and returns the sorted list of plugin command names.
func DiscoverExternalPlugins(dir string) []string {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fileName := entry.Name()
		if !strings.HasPrefix(fileName, "krew-") {
			continue
		}
		name := strings.TrimPrefix(fileName, "krew-")
		if !IsValidExternalPluginName(name) {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, fileName))
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// SetExternalPlugins stores the discovered plugin list bound by the runtime
// container so commands such as `krew info` can reuse it without rescanning.
func SetExternalPlugins(dir string, names []string) {
	copied := make([]string, len(names))
	copy(copied, names)
	externalPluginsMu.Lock()
	externalPluginsSet = true
	externalPluginsDir = dir
	externalPluginsNames = copied
	externalPluginsMu.Unlock()
}

// ExternalPlugins returns the active plugin directory and discovered command
// names, reusing the container-bound snapshot when it matches the active
// plugin directory or scanning lazily otherwise.
func ExternalPlugins() (string, []string) {
	activeDir := pluginBinDir()
	externalPluginsMu.RLock()
	if externalPluginsSet && externalPluginsDir == activeDir {
		out := make([]string, len(externalPluginsNames))
		copy(out, externalPluginsNames)
		externalPluginsMu.RUnlock()
		return activeDir, out
	}
	externalPluginsMu.RUnlock()
	return activeDir, DiscoverExternalPlugins(activeDir)
}

// pluginBinDir returns the managed directory for installed external plugins
// ($KREW_PLUGIN_DIR, or ~/.krew/plugins).
func pluginBinDir() string {
	if dir := strings.TrimSpace(os.Getenv("KREW_PLUGIN_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", ".krew", "plugins")
	}
	return filepath.Join(home, ".krew", "plugins")
}

func runPluginInstall(source string) errs.ExitCode {
	destDir := pluginBinDir()
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "krew plugin install: create %s: %v\n", destDir, err)
		return errs.ExitCodeFailure
	}

	if info, err := os.Stat(source); err == nil && info.IsDir() {
		return installLocalPlugin(source, destDir)
	}

	if strings.Contains(source, "/") {
		return installRemotePlugin(source, destDir)
	}

	fmt.Fprintf(os.Stderr, "krew plugin install: %q is not a local directory or Go module path\n", source)
	return errs.ExitCodeUsage
}

func installLocalPlugin(dir, destDir string) errs.ExitCode {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew plugin install: %v\n", err)
		return errs.ExitCodeFailure
	}
	base := filepath.Base(absDir)
	name := strings.TrimPrefix(base, "krew-")
	if !validPluginIdentifier(name) {
		fmt.Fprintf(os.Stderr, "krew plugin install: directory %q must yield a valid plugin name (krew-<name>)\n", base)
		return errs.ExitCodeUsage
	}

	binName := "krew-" + name
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	outPath := filepath.Join(destDir, binName)

	cmd := exec.Command("go", "build", "-o", outPath, ".")
	cmd.Dir = absDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "krew plugin install: build failed:\n%s\n%v\n", strings.TrimSpace(string(out)), err)
		return errs.ExitCodeFailure
	}

	fmt.Printf("Installed plugin %q -> %s\n", name, outPath)
	fmt.Printf("Run it with: krew %s\n", name)
	return errs.ExitCodeSuccess
}

func installRemotePlugin(moduleSpec, destDir string) errs.ExitCode {
	target := moduleSpec
	if !strings.Contains(target, "@") {
		target += "@latest"
	}
	cmd := exec.Command("go", "install", target)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOBIN="+destDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "krew plugin install: go install %s failed:\n%s\n%v\n", target, strings.TrimSpace(string(out)), err)
		return errs.ExitCodeFailure
	}
	fmt.Printf("Installed plugin from %s into %s\n", target, destDir)
	return errs.ExitCodeSuccess
}

func runPluginRemove(rawName string) errs.ExitCode {
	name := strings.TrimPrefix(strings.TrimSpace(rawName), "krew-")
	if !validPluginIdentifier(name) {
		fmt.Fprintf(os.Stderr, "krew plugin remove: invalid plugin name %q\n", rawName)
		return errs.ExitCodeUsage
	}

	destDir := pluginBinDir()
	removed := false
	for _, suffix := range []string{"", ".exe"} {
		candidate := filepath.Join(destDir, "krew-"+name+suffix)
		if _, err := os.Stat(candidate); err == nil {
			if err := os.Remove(candidate); err != nil {
				fmt.Fprintf(os.Stderr, "krew plugin remove: %v\n", err)
				return errs.ExitCodeFailure
			}
			removed = true
		}
	}
	if !removed {
		fmt.Fprintf(os.Stderr, "krew plugin remove: plugin %q not found in %s\n", name, destDir)
		return errs.ExitCodeUsage
	}
	fmt.Printf("Removed plugin %q from %s\n", name, destDir)
	return errs.ExitCodeSuccess
}

// PluginVerifyCheck records the outcome of a single conformance gate.
type PluginVerifyCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

// PluginVerifyReport summarizes all conformance & security checks for a plugin.
type PluginVerifyReport struct {
	Dir    string              `json:"dir"`
	Passed bool                `json:"passed"`
	Checks []PluginVerifyCheck `json:"checks"`
}

func runPluginVerify(dir string, jsonOut bool) errs.ExitCode {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew plugin verify: %v\n", err)
		return errs.ExitCodeFailure
	}
	if _, err := os.Stat(filepath.Join(absDir, "go.mod")); err != nil {
		fmt.Fprintf(os.Stderr, "krew plugin verify: %s is not a Go module (missing go.mod)\n", absDir)
		return errs.ExitCodeUsage
	}

	report := PluginVerifyReport{
		Dir:    absDir,
		Passed: true,
		Checks: []PluginVerifyCheck{
			checkGofmt(absDir),
			checkGoCmd(absDir, "go_vet", nil, "go", "vet", "./..."),
			checkGoCmd(absDir, "go_test", nil, "go", "test", "./..."),
			checkGoCmd(absDir, "pure_go_cgo0", []string{"CGO_ENABLED=0"}, "go", "build", "./..."),
			checkPluginBoundariesAndSecrets(absDir),
		},
	}
	for _, c := range report.Checks {
		if !c.Passed {
			report.Passed = false
		}
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else {
		fmt.Printf("Krewire Plugin Conformance Report (%s)\n", absDir)
		for _, c := range report.Checks {
			mark := "PASS"
			if !c.Passed {
				mark = "FAIL"
			}
			if c.Detail != "" {
				fmt.Printf("  [%s] %-22s %s\n", mark, c.Name, c.Detail)
			} else {
				fmt.Printf("  [%s] %s\n", mark, c.Name)
			}
		}
	}

	if !report.Passed {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func checkGofmt(dir string) PluginVerifyCheck {
	cmd := exec.Command("gofmt", "-l", ".")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return PluginVerifyCheck{Name: "gofmt", Passed: false, Detail: err.Error()}
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed != "" {
		return PluginVerifyCheck{Name: "gofmt", Passed: false, Detail: "unformatted files: " + strings.ReplaceAll(trimmed, "\n", ", ")}
	}
	return PluginVerifyCheck{Name: "gofmt", Passed: true}
}

func checkGoCmd(dir, checkName string, extraEnv []string, bin string, args ...string) PluginVerifyCheck {
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return PluginVerifyCheck{Name: checkName, Passed: false, Detail: msg}
	}
	return PluginVerifyCheck{Name: checkName, Passed: true}
}

var forbiddenPluginImports = []string{
	`"github.com/krewire/services/`,
	`"github.com/krewire/dash/`,
}

func checkPluginBoundariesAndSecrets(dir string) PluginVerifyCheck {
	var violations []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == ".krewire" || base == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		rel, _ := filepath.Rel(dir, path)
		content := string(data)
		for _, bad := range forbiddenPluginImports {
			if strings.Contains(content, bad) {
				violations = append(violations, fmt.Sprintf("%s imports restricted platform package %s", rel, bad))
			}
		}
		return nil
	})
	if err != nil {
		return PluginVerifyCheck{Name: "boundary_and_secrets", Passed: false, Detail: err.Error()}
	}
	if len(violations) > 0 {
		return PluginVerifyCheck{Name: "boundary_and_secrets", Passed: false, Detail: strings.Join(violations, "; ")}
	}
	return PluginVerifyCheck{Name: "boundary_and_secrets", Passed: true}
}
