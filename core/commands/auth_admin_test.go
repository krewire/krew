package commands_test

import (
	"flag"
	"testing"

	"github.com/krewire/krew/core/commands"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/security/auth/identity"
)

func TestAuthAdminRecoverRejectsInvalidLicense(t *testing.T) {
	appKey, _, err := identity.GenerateLicenseKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	fsBad := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsBad)
	_ = fsBad.Parse([]string{"admin", "recover", "--email", "admin@krewire.com", "--app-key", appKey, "--license", "krw_lic_forged.sig", "--reset-mfa", "--reason", "lost token"})
	if code := commands.RunAuth(fsBad); code != errs.ExitCodeFailure {
		t.Fatalf("krew auth admin recover invalid license exit=%v, want ExitCodeFailure", code)
	}
}
