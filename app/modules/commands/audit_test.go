package commands

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	errs "pkg.krewire.com/go/core/errors"
)

func TestRunAuditWritesReportAndEnforcesThreshold(t *testing.T) {
	dir := t.TempDir()
	src := `package app
import "crypto/md5"
func Demo() { _ = md5.New() }
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	RegisterAudit(fs)
	if err := fs.Parse([]string{"run", "--fail-on", "high", dir}); err != nil {
		t.Fatal(err)
	}
	if code := RunAudit(fs); code != errs.ExitCodeFailure {
		t.Fatalf("expected ExitCodeFailure on weak hash with fail-on=high, got %v", code)
	}
	if _, err := os.Stat(filepath.Join(dir, ".krewire", "audit", "latest.json")); err != nil {
		t.Fatalf("expected latest.json report: %v", err)
	}

	fsPass := flag.NewFlagSet("audit", flag.ContinueOnError)
	RegisterAudit(fsPass)
	if err := fsPass.Parse([]string{"run", "--fail-on", "critical", "--no-write", dir}); err != nil {
		t.Fatal(err)
	}
	if code := RunAudit(fsPass); code != errs.ExitCodeSuccess {
		t.Fatalf("expected ExitCodeSuccess with fail-on=critical, got %v", code)
	}
}

func TestRunAuditCompactAlias(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	RegisterAudit(fs)
	if err := fs.Parse([]string{"--compact", "map", dir}); err != nil {
		t.Fatal(err)
	}
	if code := RunAudit(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("expected ExitCodeSuccess for krew audit --compact map, got %v", code)
	}
}
