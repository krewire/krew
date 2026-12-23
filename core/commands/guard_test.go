package commands

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"pkg.krewire.com/go/core/errors"
)

func TestRunGuard_InitListCheck(t *testing.T) {
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(orig) }()

	fsInit := flag.NewFlagSet("guard", flag.ContinueOnError)
	RegisterGuard(fsInit)
	_ = fsInit.Parse([]string{"init"})
	if code := RunGuard(fsInit); code != errs.ExitCodeSuccess {
		t.Fatalf("krew guard init exit=%v, want 0", code)
	}

	fsList := flag.NewFlagSet("guard", flag.ContinueOnError)
	RegisterGuard(fsList)
	_ = fsList.Parse([]string{"list", "--json"})
	if code := RunGuard(fsList); code != errs.ExitCodeSuccess {
		t.Fatalf("krew guard list exit=%v, want 0", code)
	}

	// File triggering starter PROJ-001 (TODO_BLOCKER) should fail guard check.
	if err := os.WriteFile(filepath.Join(tmp, "app.go"), []byte("package main\n// TODO_BLOCKER\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fsCheck := flag.NewFlagSet("guard", flag.ContinueOnError)
	RegisterGuard(fsCheck)
	_ = fsCheck.Parse([]string{"check", "--json"})
	if code := RunGuard(fsCheck); code != errs.ExitCodeFailure {
		t.Fatalf("krew guard check exit=%v, want ExitCodeFailure", code)
	}

	// Disabling PROJ-001 via --disable should pass.
	fsDisabled := flag.NewFlagSet("guard", flag.ContinueOnError)
	RegisterGuard(fsDisabled)
	_ = fsDisabled.Parse([]string{"check", "--disable=PROJ-001"})
	if code := RunGuard(fsDisabled); code != errs.ExitCodeSuccess {
		t.Fatalf("krew guard check --disable=PROJ-001 exit=%v, want 0", code)
	}
}
