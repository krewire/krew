package commands_test

import (
	"flag"
	"testing"

	"github.com/krewire/krew/core/commands"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/security/auth/identity"
)

func TestAuthAdminLicenseAndVerify(t *testing.T) {
	appKey, signingKey, err := identity.GenerateLicenseKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	lic, err := identity.SignLicense("admin@krewire.com", identity.TierPlatform, signingKey)
	if err != nil {
		t.Fatal(err)
	}

	fsGen := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsGen)
	_ = fsGen.Parse([]string{"admin", "license", "--email", "admin@krewire.com", "--tier", identity.TierPlatform, "--signing-key", signingKey})
	if code := commands.RunAuth(fsGen); code != errs.ExitCodeSuccess {
		t.Fatalf("krew auth admin license exit=%v, want 0", code)
	}

	fsVerifyOK := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsVerifyOK)
	_ = fsVerifyOK.Parse([]string{"admin", "verify", "--email", "admin@krewire.com", "--app-key", appKey, "--license", lic})
	if code := commands.RunAuth(fsVerifyOK); code != errs.ExitCodeSuccess {
		t.Fatalf("krew auth admin verify valid exit=%v, want 0", code)
	}

	fsVerifyBad := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsVerifyBad)
	_ = fsVerifyBad.Parse([]string{"admin", "verify", "--email", "admin@krewire.com", "--app-key", appKey, "--license", "krw_lic_forged.sig"})
	if code := commands.RunAuth(fsVerifyBad); code != errs.ExitCodeFailure {
		t.Fatalf("krew auth admin verify invalid exit=%v, want ExitCodeFailure", code)
	}
}
