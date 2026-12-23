package commands

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	errs "pkg.krewire.com/go/core/errors"
)

func TestRunLint_DetectsDeprecatedAndCleanFiles(t *testing.T) {
	dir := t.TempDir()
	cleanFile := filepath.Join(dir, "clean.kiw")
	if err := os.WriteFile(cleanFile, []byte("<if={ok}><for x in={items}><span>{x}</span></for></if>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyFile := filepath.Join(dir, "legacy.kiw")
	if err := os.WriteFile(legacyFile, []byte("{{if .Ok}}<p>hi</p>{{end}}\n{#each xs as x}<span>{x}</span>{/each}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := lintKiwRoots([]string{cleanFile}, true)
	if err != nil {
		t.Fatalf("lintKiwRoots(clean): %v", err)
	}
	if len(res.Errors) != 0 || len(res.Warnings) != 0 {
		t.Fatalf("expected 0 issues for clean.kiw, got errors=%v warnings=%v", res.Errors, res.Warnings)
	}

	resLegacy, err := lintKiwRoots([]string{legacyFile}, true)
	if err != nil {
		t.Fatalf("lintKiwRoots(legacy): %v", err)
	}
	if len(resLegacy.Warnings) == 0 {
		t.Fatalf("expected deprecation warnings for legacy.kiw")
	}

	fs := flag.NewFlagSet("lint", flag.ContinueOnError)
	RegisterLint(fs)
	if err := fs.Parse([]string{"--strict", legacyFile}); err != nil {
		t.Fatal(err)
	}
	if code := RunLint(fs); code != errs.ExitCodeFailure {
		t.Fatalf("expected ExitCodeFailure under --strict, got %v", code)
	}
}
