package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/krewire/krewire/errs"
	"github.com/krewire/tui/core"
)

// PluginBinDir returns the managed user plugin binary directory
// ($KREW_PLUGIN_DIR, or ~/.krew/plugins).
func PluginBinDir() string {
	if dir := strings.TrimSpace(os.Getenv("KREW_PLUGIN_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".krew", "plugins")
}

// RunWithPlugins dispatches built-in commands through app.Run and falls back
// to external `krew-<name>` binaries in PluginBinDir or on PATH when an
// unknown subcommand is invoked.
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
	return app.Run(args)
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
