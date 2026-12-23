package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	errs "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/security/auth/identity"
)

// RegisterLicense registers flags for `krew license`.
func RegisterLicense(fs *flag.FlagSet) {
	fs.String("email", os.Getenv("AUTH_ADMIN_EMAIL"), "subject email to verify against (optional)")
	fs.String("app-key", "", "server Ed25519 public key (defaults to APP_KEY)")
	fs.String("license", firstNonEmpty(os.Getenv("KREWIRE_LICENSE_KEY"), os.Getenv("KREWIRE_LISENCE_KEY")), "signed KREWIRE_LICENSE_KEY (krw_lic_...)")
	fs.Bool("json", false, "emit output as JSON")
}

// RunLicense executes `krew license <verify|status>`.
func RunLicense(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		ui.out.Intro("krew license — Unified Krewire License Verification")
		ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
			{"verify", "Verify KREWIRE_LICENSE_KEY signature and tier against APP_KEY"},
			{"status", "Inspect active KREWIRE_LICENSE_KEY claims and tier"},
		})
		ui.out.Info("Example: krew license verify --license <krw_lic_...> [--app-key <base64:...>]")
		return errs.ExitCodeSuccess
	}

	sub := args[0]
	if sub != "verify" && sub != "status" {
		ui.err.Error(fmt.Sprintf("krew license: unknown subcommand %q (supported: verify, status)", sub))
		return errs.ExitCodeUsage
	}

	subFs := flag.NewFlagSet("license "+sub, flag.ContinueOnError)
	RegisterLicense(subFs)
	if err := subFs.Parse(args[1:]); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	email := strings.TrimSpace(firstNonEmpty(flagValue(subFs, "email"), flagValue(fs, "email")))
	appKey := resolveAppKeyFlag(firstNonEmpty(flagValue(subFs, "app-key"), flagValue(fs, "app-key")))
	licenseKey := strings.TrimSpace(firstNonEmpty(flagValue(subFs, "license"), flagValue(fs, "license")))
	asJSON := flagBool(subFs, "json") || flagBool(fs, "json")

	if appKey == "" || licenseKey == "" {
		ui.err.Error("krew license: APP_KEY and KREWIRE_LICENSE_KEY (or --app-key / --license) are required")
		return errs.ExitCodeUsage
	}

	claims, ok := identity.VerifyLicense(email, appKey, licenseKey)
	if !ok {
		ui.err.Error("KREWIRE_LICENSE_KEY verification failed against APP_KEY.")
		return errs.ExitCodeFailure
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"valid":     true,
			"subject":   claims.Subject,
			"tier":      claims.Tier,
			"issued_at": time.Unix(claims.IssuedAt, 0).UTC().Format(time.RFC3339),
		})
		return errs.ExitCodeSuccess
	}

	ui.out.Intro("krew license — Verified License")
	ui.out.Table([]string{"Field", "Value"}, [][]string{
		{"Status", "valid (Ed25519 signature verified)"},
		{"Subject", claims.Subject},
		{"Tier", claims.Tier},
		{"Issued At", time.Unix(claims.IssuedAt, 0).UTC().Format(time.RFC3339)},
	})
	ui.out.Success(fmt.Sprintf("Active license tier: %s", claims.Tier))
	return errs.ExitCodeSuccess
}
