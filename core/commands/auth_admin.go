package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	errs "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/security/auth/identity"
)

func resolveAppKeyFlag(flagVal string) string {
	if v := strings.TrimSpace(flagVal); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("APP_KEY")); v != "" {
		return v
	}
	if raw, err := os.ReadFile(".env"); err == nil {
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "APP_KEY=") {
				if val := strings.TrimSpace(strings.TrimPrefix(line, "APP_KEY=")); val != "" {
					return val
				}
			}
		}
	}
	return ""
}

func runAuthAdmin(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()
	if len(args) < 2 {
		return authAdminHelp()
	}

	sub := args[1]
	rest := args[2:]

	subFs := flag.NewFlagSet("auth admin "+sub, flag.ContinueOnError)
	email := subFs.String("email", os.Getenv("AUTH_ADMIN_EMAIL"), "license subject email")
	appKey := subFs.String("app-key", "", "server Ed25519 public key (defaults to APP_KEY)")
	signingKey := subFs.String("signing-key", os.Getenv("KREWIRE_SIGNING_KEY"), "offline Ed25519 signing private key (krw_priv_...)")
	licenseKey := subFs.String("license", firstNonEmpty(os.Getenv("KREWIRE_LICENSE_KEY"), os.Getenv("KREWIRE_LISENCE_KEY"), os.Getenv("KREWIRE_SUPERADMIN_LICENSE")), "signed KREWIRE_LICENSE_KEY (krw_lic_...)")
	tier := subFs.String("tier", identity.TierPlatform, "license tier (free, pro, enterprise, platform)")
	newPassword := subFs.String("new-password", "", "new superadmin password (for recover)")
	resetMFA := subFs.Bool("reset-mfa", false, "clear lost TOTP/MFA enrollment (for recover)")
	reason := subFs.String("reason", "", "mandatory audit reason (for recover)")
	asJSON := subFs.Bool("json", false, "emit output as JSON")
	if err := subFs.Parse(rest); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	boundKey := resolveAppKeyFlag(*appKey)

	switch sub {
	case "license", "keygen":
		em := strings.TrimSpace(*email)
		if em == "" {
			ui.err.Error("krew auth admin license: --email (or AUTH_ADMIN_EMAIL) is required")
			return errs.ExitCodeUsage
		}
		sk := strings.TrimSpace(*signingKey)
		if sk == "" {
			ui.err.Error("krew auth admin license: --signing-key (or KREWIRE_SIGNING_KEY) is required")
			return errs.ExitCodeUsage
		}
		lic, err := identity.SignLicense(em, *tier, sk)
		if err != nil {
			return fail(err)
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]string{
				"email":               em,
				"tier":                *tier,
				"krewire_license_key": lic,
			})
			return errs.ExitCodeSuccess
		}
		ui.out.Intro("krew auth admin — Signed Krewire License")
		ui.out.Table([]string{"Field", "Value"}, [][]string{
			{"Subject", em},
			{"Tier", *tier},
			{"KREWIRE_LICENSE_KEY", lic},
		})
		ui.out.Info("Verified directly against the server's public APP_KEY (no separate hash required).")
		return errs.ExitCodeSuccess

	case "verify":
		em := strings.TrimSpace(*email)
		if em == "" || boundKey == "" || strings.TrimSpace(*licenseKey) == "" {
			ui.err.Error("krew auth admin verify: --email, --app-key (or APP_KEY), and --license are required")
			return errs.ExitCodeUsage
		}
		claims, ok := identity.VerifyLicense(em, boundKey, *licenseKey)
		if !ok {
			ui.err.Error("KREWIRE_LICENSE_KEY signature verification failed against APP_KEY.")
			return errs.ExitCodeFailure
		}
		ui.out.Success(fmt.Sprintf("Verified KREWIRE_LICENSE_KEY for %s (tier=%s).", claims.Subject, claims.Tier))
		return errs.ExitCodeSuccess

	case "recover":
		em := strings.TrimSpace(*email)
		if em == "" || strings.TrimSpace(*licenseKey) == "" || strings.TrimSpace(*reason) == "" {
			ui.err.Error("krew auth admin recover: --email, --license, and --reason are required")
			return errs.ExitCodeUsage
		}
		if strings.TrimSpace(*newPassword) == "" && !*resetMFA {
			ui.err.Error("krew auth admin recover: specify --new-password and/or --reset-mfa")
			return errs.ExitCodeUsage
		}
		if boundKey != "" {
			if _, ok := identity.VerifyLicense(em, boundKey, *licenseKey); !ok {
				ui.err.Error("krew auth admin recover: invalid KREWIRE_LICENSE_KEY for APP_KEY")
				return errs.ExitCodeFailure
			}
		}
		bin, err := exec.LookPath("krewire-auth-server")
		if err != nil {
			ui.err.Error("krew auth admin recover: krewire-auth-server binary not found on PATH; run inside the auth host/container")
			return errs.ExitCodeFailure
		}
		cmdArgs := []string{
			"recover-superadmin",
			"-email", em,
			"-license", *licenseKey,
			"-reason", *reason,
		}
		if boundKey != "" {
			cmdArgs = append(cmdArgs, "-app-key", boundKey)
		}
		if pw := strings.TrimSpace(*newPassword); pw != "" {
			cmdArgs = append(cmdArgs, "-new-password", pw)
		}
		if *resetMFA {
			cmdArgs = append(cmdArgs, "-reset-mfa")
		}
		cmd := exec.Command(bin, cmdArgs...) // #nosec G204 — fixed auth server recovery command
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fail(err)
		}
		ui.out.Success("Superadmin break-glass recovery completed.")
		return errs.ExitCodeSuccess

	case "help", "-h", "--help":
		return authAdminHelp()

	default:
		ui.err.Error(fmt.Sprintf("krew auth admin: unknown subcommand %q (supported: license, verify, recover)", sub))
		return authAdminHelp()
	}
}

func authAdminHelp() errs.ExitCode {
	ui := newCmdTUI()
	ui.out.Intro("krew auth admin — Asymmetric License & Break-Glass Recovery")
	ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
		{"license", "Sign a KREWIRE_LICENSE_KEY for a subject and tier using the offline signing key"},
		{"verify", "Verify KREWIRE_LICENSE_KEY directly against the server's public APP_KEY"},
		{"recover", "Offline break-glass recovery verified by KREWIRE_LICENSE_KEY + APP_KEY"},
	})
	ui.out.Info("Examples:")
	ui.out.Info("  krew key generate")
	ui.out.Info("  krew auth admin license --email admin@krewire.com --tier platform --signing-key <krw_priv_...>")
	ui.out.Info("  krew auth admin verify --email admin@krewire.com --license <krw_lic_...>")
	ui.out.Info("  krew auth admin recover --email admin@krewire.com --license <krw_lic_...> --reset-mfa --reason \"lost token\"")
	return errs.ExitCodeSuccess
}
