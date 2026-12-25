package commands_test

import (
	"flag"
	"testing"

	"github.com/krewire/krew/app/modules/commands"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/security/auth/identity"
)

func TestAuthAdminIssueLicenseAndRecover(t *testing.T) {
	appKey, signingKey, err := identity.GenerateLicenseKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	fsIssue := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsIssue)
	_ = fsIssue.Parse([]string{"admin", "issue-license", "--email", "app@tenant.io", "--tier", identity.TierPro, "--signing-key", signingKey})
	if code := commands.RunAuth(fsIssue); code != errs.ExitCodeSuccess {
		t.Fatalf("krew auth admin issue-license exit=%v, want 0", code)
	}

	fsBad := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsBad)
	_ = fsBad.Parse([]string{"admin", "recover", "--email", "admin@krewire.com", "--app-key", appKey, "--license", "krw_lic_forged.sig", "--reset-mfa", "--reason", "lost token"})
	if code := commands.RunAuth(fsBad); code != errs.ExitCodeFailure {
		t.Fatalf("krew auth admin recover invalid license exit=%v, want ExitCodeFailure", code)
	}
}
