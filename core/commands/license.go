package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	errs "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/security/license"
)

// RegisterLicense registers flags for `krew license`.
func RegisterLicense(fs *flag.FlagSet) {
	fs.String("email", firstNonEmpty(os.Getenv("KREWIRE_LICENSE_SUBJECT"), os.Getenv("AUTH_ADMIN_EMAIL")), "subject email or identifier to verify or issue against (optional)")
	fs.String("subject", "", "subject email or identifier (alias for --email)")
	fs.String("app-key", "", "server Ed25519 public key (defaults to APP_KEY)")
	fs.String("license", firstNonEmpty(os.Getenv("KREWIRE_LICENSE_KEY"), os.Getenv("KREWIRE_LISENCE_KEY")), "signed KREWIRE_LICENSE_KEY (krw_lic_...)")
	fs.String("signing-key", os.Getenv("KREWIRE_SIGNING_KEY"), "offline Ed25519 signing key (krw_priv_...) for `issue`")
	fs.String("tier", license.TierPro, "license tier for `issue` (free, pro, team, enterprise, platform)")
	fs.Int("expires-days", 0, "optional validity duration in days for `issue` (0 = perpetual)")
	fs.String("features", "", "comma-separated feature entitlements for `issue`")
	fs.Bool("json", false, "emit output as JSON")
}

// RunLicense executes `krew license <issue|verify|status>`.
func RunLicense(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		ui.out.Intro("krew license — Unified Krewire License Verification & Issuance")
		ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
			{"issue", "Sign a KREWIRE_LICENSE_KEY offline using KREWIRE_SIGNING_KEY"},
			{"verify", "Verify KREWIRE_LICENSE_KEY signature against Official Krewire Root or APP_KEY"},
			{"status", "Inspect active KREWIRE_LICENSE_KEY posture and tier (graceful Free tier if unlicensed)"},
		})
		ui.out.Info("Example: krew license verify --license <krw_lic_...> [--app-key <base64:...>]")
		return errs.ExitCodeSuccess
	}

	sub := args[0]
	if sub != "issue" && sub != "verify" && sub != "status" {
		ui.err.Error(fmt.Sprintf("krew license: unknown subcommand %q (supported: issue, verify, status)", sub))
		return errs.ExitCodeUsage
	}

	subFs := flag.NewFlagSet("license "+sub, flag.ContinueOnError)
	RegisterLicense(subFs)
	if err := subFs.Parse(args[1:]); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	subject := strings.TrimSpace(firstNonEmpty(flagValue(subFs, "subject"), flagValue(fs, "subject"), flagValue(subFs, "email"), flagValue(fs, "email")))
	asJSON := flagBool(subFs, "json") || flagBool(fs, "json")

	if sub == "issue" {
		return runLicenseIssue(ui, subFs, fs, subject, asJSON)
	}

	appKey := resolveAppKeyFlag(firstNonEmpty(flagValue(subFs, "app-key"), flagValue(fs, "app-key")))
	licenseKey := strings.TrimSpace(firstNonEmpty(flagValue(subFs, "license"), flagValue(fs, "license")))

	posture := license.Evaluate(subject, appKey, licenseKey)

	if sub == "verify" && licenseKey != "" && !posture.Licensed {
		if posture.Expired {
			ui.err.Error("KREWIRE_LICENSE_KEY has expired.")
		} else {
			ui.err.Error("KREWIRE_LICENSE_KEY verification failed.")
		}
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
		statusText := "unlicensed (graceful free mode)"
		if posture.Expired {
			statusText = "expired (graceful free mode)"
		}
		ui.out.Table([]string{"Field", "Value"}, [][]string{
			{"Status", statusText},
			{"Tier", posture.Tier},
			{"Advanced Security", "disabled"},
		})
		if posture.Expired {
			ui.out.Warn("License expired: core application runs normally on Free tier without advanced security or enterprise features.")
		} else {
			ui.out.Warn("No KREWIRE_LICENSE_KEY active: core application runs normally without advanced security or enterprise features.")
		}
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
	expiresText := "perpetual"
	if posture.ExpiresAt > 0 {
		expiresText = time.Unix(posture.ExpiresAt, 0).UTC().Format(time.RFC3339)
	}
	featuresText := "none"
	if len(posture.Features) > 0 {
		featuresText = strings.Join(posture.Features, ", ")
	}
	ui.out.Table([]string{"Field", "Value"}, [][]string{
		{"Status", "valid (Ed25519 signature verified)"},
		{"Authority", authority},
		{"Subject", posture.Subject},
		{"Tier", posture.Tier},
		{"Features", featuresText},
		{"Advanced Security", advSec},
		{"Issued At", time.Unix(posture.IssuedAt, 0).UTC().Format(time.RFC3339)},
		{"Expires At", expiresText},
	})
	ui.out.Success(fmt.Sprintf("Active license tier: %s (%s)", posture.Tier, authority))
	return errs.ExitCodeSuccess
}

func runLicenseIssue(ui cmdTUI, subFs, rootFs *flag.FlagSet, subject string, asJSON bool) errs.ExitCode {
	signingKey := strings.TrimSpace(firstNonEmpty(flagValue(subFs, "signing-key"), flagValue(rootFs, "signing-key")))
	if signingKey == "" {
		ui.err.Error("krew license issue: --signing-key or KREWIRE_SIGNING_KEY is required")
		return errs.ExitCodeUsage
	}
	if subject == "" {
		ui.err.Error("krew license issue: --subject or --email is required")
		return errs.ExitCodeUsage
	}
	tier := strings.TrimSpace(firstNonEmpty(flagValue(subFs, "tier"), flagValue(rootFs, "tier"), license.TierPro))
	var expiresAt int64
	if days := flagInt(subFs, "expires-days"); days > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(days) * 24 * time.Hour).Unix()
	}
	var features []string
	if raw := strings.TrimSpace(firstNonEmpty(flagValue(subFs, "features"), flagValue(rootFs, "features"))); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				features = append(features, p)
			}
		}
	}

	lic, err := license.SignWithOptions(license.SignOptions{
		Subject:   subject,
		Tier:      tier,
		ExpiresAt: expiresAt,
		Features:  features,
	}, signingKey)
	if err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeFailure
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"krewire_license_key": lic,
			"subject":             strings.ToLower(subject),
			"tier":                strings.ToLower(tier),
			"expires_at":          expiresAt,
			"features":            features,
		})
		return errs.ExitCodeSuccess
	}

	ui.out.Intro("krew license issue — Signed License Key")
	ui.out.Table([]string{"Field", "Value"}, [][]string{
		{"Subject", strings.ToLower(subject)},
		{"Tier", strings.ToLower(tier)},
		{"KREWIRE_LICENSE_KEY", lic},
	})
	return errs.ExitCodeSuccess
}
