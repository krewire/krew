package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/krewire/krewire/errs"
	"github.com/krewire/tui/core"
)

// RunWithPlugins dispatches built-in commands through app.Run and falls back
// to external `krew-<name>` binaries on PATH when an unknown subcommand is
// invoked.
func RunWithPlugins(app *tui.App, args []string) errs.ExitCode {
	if len(args) > 0 && shouldTryExternalPlugin(app, args[0]) {
		if binPath, err := exec.LookPath("krew-" + args[0]); err == nil {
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
