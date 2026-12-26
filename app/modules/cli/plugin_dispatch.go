package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/krewire/krew/app/modules/commands"
	kapp "pkg.krewire.com/go/app"
	errs "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/tui/core"
)

// PluginBinDir returns the managed user plugin binary directory
// ($KREW_PLUGIN_DIR, or ~/.krew/plugins).
func PluginBinDir() string {
	return commands.ExternalPluginBinDir()
}

// DiscoverPlugins scans dir for executable krew-<name> binaries whose names
// pass validation and returns the sorted list of plugin command names.
func DiscoverPlugins(dir string) []string {
	return commands.DiscoverExternalPlugins(dir)
}

// ExternalPlugin implements kapp.Plugin to discover managed krew-<name>
// binaries inside PluginBinDir (or an explicit directory) and bind both
// "plugin_dir" and "external_plugins" into the application container.
type ExternalPlugin struct {
	kapp.BasePlugin
	dir     string
	version string
	found   []string
}

// NewExternalPlugin creates an ExternalPlugin that discovers binaries inside
// PluginBinDir ($KREW_PLUGIN_DIR or ~/.krew/plugins) during Register.
func NewExternalPlugin(version string) *ExternalPlugin {
	if version == "" {
		version = "0.1.0"
	}
	return &ExternalPlugin{version: version}
}

// NewExternalPluginWithDir creates an ExternalPlugin scoped to dir.
func NewExternalPluginWithDir(dir, version string) *ExternalPlugin {
	p := NewExternalPlugin(version)
	p.dir = dir
	return p
}

// Name returns the plugin identifier.
func (p *ExternalPlugin) Name() string { return "krew-external-plugins" }

// Version returns the plugin version string.
func (p *ExternalPlugin) Version() string { return p.version }

// Register scans the plugin directory and binds plugin_dir and external_plugins
// into the application container.
func (p *ExternalPlugin) Register(app *kapp.Application) error {
	dir := p.dir
	if dir == "" {
		dir = PluginBinDir()
	}
	p.found = DiscoverPlugins(dir)
	commands.SetExternalPlugins(dir, p.found)
	if app != nil {
		app.Bind("plugin_dir", dir)
		app.Bind("external_plugins", p.Discovered())
	}
	return nil
}

// Boot logs discovered managed plugins at debug level.
func (p *ExternalPlugin) Boot(_ context.Context, app *kapp.Application) error {
	if len(p.found) > 0 && app != nil && app.Logger() != nil {
		app.Logger().Debug("discovered external krew plugins", "count", len(p.found), "plugins", p.found)
	}
	return nil
}

// Discovered returns a copy of the plugin command names found during Register.
func (p *ExternalPlugin) Discovered() []string {
	if len(p.found) == 0 {
		return nil
	}
	out := make([]string, len(p.found))
	copy(out, p.found)
	return out
}

// RunWithPlugins dispatches built-in commands through app.Run and falls back
// to external `krew-<name>` binaries in PluginBinDir or on PATH when an
// unknown subcommand is invoked. When displaying top-level help, discovered
// managed plugins are listed in a concise footer.
func RunWithPlugins(app *tui.App, args []string) errs.ExitCode {
	if len(args) > 0 && shouldTryExternalPlugin(app, args[0]) {
		binName := "krew-" + args[0]
		if pDir := PluginBinDir(); pDir != "" {
			candidate := filepath.Join(pDir, binName)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
				return runExternalPlugin(candidate, args[1:])
			}
		}
		if binPath, err := exec.LookPath(binName); err == nil {
			return runExternalPlugin(binPath, args[1:])
		}
	}
	code := app.Run(args)
	if isTopLevelHelpArgs(args) {
		printExternalPluginsFooter()
	}
	return code
}

func isTopLevelHelpArgs(args []string) bool {
	if len(args) == 0 {
		return true
	}
	if len(args) == 1 {
		switch args[0] {
		case "help", "--help", "-h", "-help":
			return true
		}
	}
	return false
}

func printExternalPluginsFooter() {
	dir, names := commands.ExternalPlugins()
	if len(names) == 0 {
		return
	}
	prefixed := make([]string, len(names))
	for i, n := range names {
		prefixed[i] = "krew-" + n
	}
	fmt.Printf("\nExternal plugins (%s):\n  %s\n", dir, strings.Join(prefixed, ", "))
}

func shouldTryExternalPlugin(app *tui.App, cmd string) bool {
	if cmd == "" || cmd == "help" || strings.HasPrefix(cmd, "-") {
		return false
	}
	if app.HasCommand(cmd) {
		return false
	}
	return isValidExternalPluginName(cmd)
}

// isValidExternalPluginName restricts plugin names to safe identifier characters,
// preventing path traversal or shell metacharacter injection.
func isValidExternalPluginName(name string) bool {
	return commands.IsValidExternalPluginName(name)
}

func runExternalPlugin(binPath string, args []string) errs.ExitCode {
	cmd := exec.Command(binPath, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return errs.ExitCode(exitErr.ExitCode())
		}
		fmt.Fprintf(os.Stderr, "krew: failed to execute plugin %s: %v\n", binPath, err)
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}
