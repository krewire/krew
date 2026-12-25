package commands_test

import (
	"flag"
	"testing"

	"github.com/krewire/krew/app/modules/commands"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/security/auth/identity"
)

func TestRunLicenseVerifyAndStatus(t *testing.T) {
	appKey, signingKey, err := identity.GenerateLicenseKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	lic, err := identity.SignLicense("org@krewire.com", identity.TierEnterprise, signingKey)
	if err != nil {
		t.Fatal(err)
	}

	fsOK := flag.NewFlagSet("license", flag.ContinueOnError)
	commands.RegisterLicense(fsOK)
	_ = fsOK.Parse([]string{"verify", "--app-key", appKey, "--license", lic})
	if code := commands.RunLicense(fsOK); code != errs.ExitCodeSuccess {
		t.Fatalf("krew license verify valid exit=%v, want 0", code)
	}

	fsStatus := flag.NewFlagSet("license", flag.ContinueOnError)
	commands.RegisterLicense(fsStatus)
	_ = fsStatus.Parse([]string{"status", "--email", "org@krewire.com", "--app-key", appKey, "--license", lic})
	if code := commands.RunLicense(fsStatus); code != errs.ExitCodeSuccess {
		t.Fatalf("krew license status valid exit=%v, want 0", code)
	}

	fsBad := flag.NewFlagSet("license", flag.ContinueOnError)
	commands.RegisterLicense(fsBad)
	_ = fsBad.Parse([]string{"verify", "--app-key", appKey, "--license", "krw_lic_forged.sig"})
	if code := commands.RunLicense(fsBad); code != errs.ExitCodeFailure {
		t.Fatalf("krew license verify forged exit=%v, want ExitCodeFailure", code)
	}

	// Unlicensed status succeeds gracefully on Free tier without SPOF.
	t.Setenv("KREWIRE_LICENSE_KEY", "")
	t.Setenv("KREWIRE_LISENCE_KEY", "")
	fsUnlicensed := flag.NewFlagSet("license", flag.ContinueOnError)
	commands.RegisterLicense(fsUnlicensed)
	_ = fsUnlicensed.Parse([]string{"status"})
	if code := commands.RunLicense(fsUnlicensed); code != errs.ExitCodeSuccess {
		t.Fatalf("krew license status unlicensed exit=%v, want 0 (graceful free mode)", code)
	}

	// Issue a team license offline via krew license issue.
	fsIssue := flag.NewFlagSet("license", flag.ContinueOnError)
	commands.RegisterLicense(fsIssue)
	_ = fsIssue.Parse([]string{"issue", "--subject", "team@krewire.com", "--tier", identity.TierTeam, "--signing-key", signingKey, "--expires-days", "30", "--features", "sso,audit"})
	if code := commands.RunLicense(fsIssue); code != errs.ExitCodeSuccess {
		t.Fatalf("krew license issue exit=%v, want 0", code)
	}
}
