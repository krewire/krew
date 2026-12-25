package commands

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"pkg.krewire.com/go/core/errors"
)

func TestRunCompat(t *testing.T) {
	var buf bytes.Buffer
	oldOut := promptOut
	promptOut = &buf
	defer func() { promptOut = oldOut }()

	fs := flag.NewFlagSet("compat", flag.ContinueOnError)
	RegisterCompat(fs)
	if got := RunCompat(fs); got != errs.ExitCodeSuccess {
		t.Errorf("RunCompat() = %v, want ExitCodeSuccess (ecosystem should be compatible)", got)
	}
}

func TestRunCompatFlagsAndTarget(t *testing.T) {
	var buf bytes.Buffer
	oldOut := promptOut
	promptOut = &buf
	defer func() { promptOut = oldOut }()

	fs := flag.NewFlagSet("compat", flag.ContinueOnError)
	RegisterCompat(fs)
	if err := fs.Parse([]string{"--strict", "--deprecations", "--target", "0.4.3"}); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	if got := RunCompat(fs); got != errs.ExitCodeSuccess {
		t.Errorf("RunCompat(--strict --deprecations --target 0.4.3) = %v, want ExitCodeSuccess", got)
	}

	// Verify invalid target returns usage error
	fsBad := flag.NewFlagSet("compat", flag.ContinueOnError)
	RegisterCompat(fsBad)
	_ = fsBad.Parse([]string{"--target", "not-a-version"})
	if got := RunCompat(fsBad); got != errs.ExitCodeUsage {
		t.Errorf("RunCompat(--target invalid) = %v, want ExitCodeUsage", got)
	}

	// Ensure CompatReportJSON marshals cleanly
	var js CompatReportJSON
	raw, err := json.Marshal(js)
	if err != nil || len(raw) == 0 {
		t.Fatalf("marshal CompatReportJSON failed: %v", err)
	}
}

func TestScanDeprecatedGoUsages(t *testing.T) {
	tmp := t.TempDir()
	sample := `package main

func main() {
	a.Use(app.ProviderFunc{ProviderName: "old"})
	a.Route(func(r *router.Router) {})
}
`
	if err := os.WriteFile(filepath.Join(tmp, "main.go"), []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}
	findings := scanDeprecatedGoUsages(tmp)
	if len(findings) != 2 {
		t.Fatalf("expected 2 findings, got %d: %+v", len(findings), findings)
	}
	if findings[0].ID != "APP-001" || findings[1].ID != "APP-002" {
		t.Fatalf("unexpected finding IDs: %+v", findings)
	}
}
