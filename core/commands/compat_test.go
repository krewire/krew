package commands

import (
	"bytes"
	"encoding/json"
	"flag"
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
