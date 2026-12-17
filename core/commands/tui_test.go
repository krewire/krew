package commands

import (
	"testing"

	"go.krewire.com/core/errors"
)

func TestRunTUI(t *testing.T) {
	for _, args := range [][]string{{}, {"demo"}, {"info"}, {"help"}} {
		if code := runWith(t, RegisterTUI, RunTUI, args...); code != errs.ExitCodeSuccess {
			t.Errorf("krew tui %v: code %v, want success", args, code)
		}
	}
	if code := runWith(t, RegisterTUI, RunTUI, "unknown"); code != errs.ExitCodeUsage {
		t.Errorf("unknown subcommand: code %v, want usage", code)
	}
}
