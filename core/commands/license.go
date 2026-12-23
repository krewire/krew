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
			{"verify", "Verify KREWIRE_LICENSE_KEY signature against Official Krewire Root or APP_KEY"},
			{"status", "Inspect active KREWIRE_LICENSE_KEY posture and tier (graceful Free tier if unlicensed)"},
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

	posture := identity.EvaluateLicensePosture(email, appKey, licenseKey)

	if sub == "verify" && licenseKey != "" && !posture.Licensed {
		ui.err.Error("KREWIRE_LICENSE_KEY verification failed.")
		return errs.ExitCodeFailure
	}
	if sub == "verify" && licenseKey == "" {
		ui.err.Error("krew license verify: KREWIRE_LICENSE_KEY (or --license) is required")
		return errs.ExitCodeUsage
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(posture)
		return errs.ExitCodeSuccess
	}

	ui.out.Intro("krew license — Runtime License Posture")
	if !posture.Licensed {
		ui.out.Table([]string{"Field", "Value"}, [][]string{
			{"Status", "unlicensed (graceful free mode)"},
			{"Tier", posture.Tier},
			{"Advanced Security", "disabled"},
		})
		ui.out.Warn("No KREWIRE_LICENSE_KEY active: core application runs normally without advanced security or enterprise features.")
		return errs.ExitCodeSuccess
	}

	authority := "Local APP_KEY (self-signed)"
	if posture.Official {
		authority = "Official Krewire Root"
	}
	advSec := "disabled"
	if posture.AdvancedSecurity {
		advSec = "enabled"
	}
	ui.out.Table([]string{"Field", "Value"}, [][]string{
		{"Status", "valid (Ed25519 signature verified)"},
		{"Authority", authority},
		{"Subject", posture.Subject},
		{"Tier", posture.Tier},
		{"Advanced Security", advSec},
		{"Issued At", time.Unix(posture.IssuedAt, 0).UTC().Format(time.RFC3339)},
	})
	ui.out.Success(fmt.Sprintf("Active license tier: %s (%s)", posture.Tier, authority))
	return errs.ExitCodeSuccess
}
