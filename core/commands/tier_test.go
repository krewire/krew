package commands

import (
	"flag"
	"testing"

	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/security/license"
)

func TestRunTier_Basic(t *testing.T) {
	fs := flag.NewFlagSet("tier", flag.ContinueOnError)
	RegisterTier(fs)
	_ = fs.Parse([]string{})

	code := RunTier(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected ExitCodeSuccess for krew tier, got %v", code)
	}
}

func TestRunTier_JSON(t *testing.T) {
	fs := flag.NewFlagSet("tier", flag.ContinueOnError)
	RegisterTier(fs)
	_ = fs.Parse([]string{"--json"})

	code := RunTier(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected ExitCodeSuccess for krew tier --json, got %v", code)
	}
}

func TestRunTier_CheckSuccess(t *testing.T) {
	fs := flag.NewFlagSet("tier", flag.ContinueOnError)
	RegisterTier(fs)
	_ = fs.Parse([]string{"--check", "free"})

	code := RunTier(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected ExitCodeSuccess for --check free on free workspace, got %v", code)
	}
}

func TestRunTier_CheckInvalidTier(t *testing.T) {
	fs := flag.NewFlagSet("tier", flag.ContinueOnError)
	RegisterTier(fs)
	_ = fs.Parse([]string{"--check", "invalid-tier"})

	code := RunTier(fs)
	if code != errs.ExitCodeUsage {
		t.Fatalf("expected ExitCodeUsage for invalid tier, got %v", code)
	}
}

func TestRunTier_ReflectsActiveLicense(t *testing.T) {
	appKey, signingKey, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	lic, err := license.Sign("team@krewire.com", license.TierTeam, signingKey)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("APP_KEY", appKey)
	t.Setenv("KREWIRE_LICENSE_KEY", lic)
	t.Setenv("KREWIRE_LICENSE_SUBJECT", "team@krewire.com")

	fsFail := flag.NewFlagSet("tier", flag.ContinueOnError)
	RegisterTier(fsFail)
	_ = fsFail.Parse([]string{"--check", "pro"})
	if code := RunTier(fsFail); code != errs.ExitCodeFailure {
		t.Fatalf("expected ExitCodeFailure when team license checked against pro, got %v", code)
	}

	fsPass := flag.NewFlagSet("tier", flag.ContinueOnError)
	RegisterTier(fsPass)
	_ = fsPass.Parse([]string{"--check", "team"})
	if code := RunTier(fsPass); code != errs.ExitCodeSuccess {
		t.Fatalf("expected ExitCodeSuccess when team license checked against team, got %v", code)
	}
}
