package commands

import (
	"flag"
	"testing"

	"github.com/krewire/krewire/errs"
)

func runConfigArgs(t *testing.T, args ...string) errs.ExitCode {
	t.Helper()
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	RegisterConfig(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	return RunConfig(fs)
}

func TestRunConfig_ZeroConfig(t *testing.T) {
	if code := runConfigArgs(t); code != errs.ExitCodeSuccess {
		t.Errorf("RunConfig() = %v, want success", code)
	}
	if code := runConfigArgs(t, "--json"); code != errs.ExitCodeSuccess {
		t.Errorf("RunConfig(--json) = %v, want success", code)
	}
}
