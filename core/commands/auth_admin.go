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
	email := subFs.String("email", os.Getenv("AUTH_ADMIN_EMAIL"), "subject email")
	appKey := subFs.String("app-key", "", "server Ed25519 public key (defaults to APP_KEY)")
	signingKey := subFs.String("signing-key", os.Getenv("KREWIRE_SIGNING_KEY"), "issuer Ed25519 signing private key (krw_priv_...)")
	tier := subFs.String("tier", identity.TierPlatform, "license tier granted by issuer (free, pro, enterprise, platform)")
	licenseKey := subFs.String("license", firstNonEmpty(os.Getenv("KREWIRE_LICENSE_KEY"), os.Getenv("KREWIRE_LISENCE_KEY")), "signed KREWIRE_LICENSE_KEY (krw_lic_...)")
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
	case "issue-license":
		em := strings.TrimSpace(*email)
		if em == "" {
			ui.err.Error("krew auth admin issue-license: --email is required")
			return errs.ExitCodeUsage
		}
		sk := strings.TrimSpace(*signingKey)
		if sk == "" {
			ui.err.Error("krew auth admin issue-license: --signing-key (or KREWIRE_SIGNING_KEY) is required")
			return errs.ExitCodeUsage
		}
		t := strings.ToLower(strings.TrimSpace(*tier))
		switch t {
		case identity.TierFree, identity.TierPro, identity.TierEnterprise, identity.TierPlatform:
		default:
			ui.err.Error("krew auth admin issue-license: --tier must be free, pro, enterprise, or platform")
			return errs.ExitCodeUsage
		}
		lic, err := identity.SignLicense(em, t, sk)
		if err != nil {
			return fail(err)
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]string{
				"subject":             em,
				"tier":                t,
				"krewire_license_key": lic,
			})
			return errs.ExitCodeSuccess
		}
		ui.out.Intro("krew auth admin — Issued Signed KREWIRE_LICENSE_KEY")
		ui.out.Table([]string{"Field", "Value"}, [][]string{
			{"Subject", em},
			{"Tier", t},
			{"KREWIRE_LICENSE_KEY", lic},
		})
		ui.out.Success("License issued. Verify on any target app with `krew license verify`.")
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
		ui.err.Error(fmt.Sprintf("krew auth admin: unknown subcommand %q (supported: issue-license, recover)", sub))
		return authAdminHelp()
	}
}

func authAdminHelp() errs.ExitCode {
	ui := newCmdTUI()
	ui.out.Intro("krew auth admin — Krewire Issuer & Superadmin Operations")
	ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
		{"issue-license", "Issuer-only: sign a KREWIRE_LICENSE_KEY for a subject and tier using KREWIRE_SIGNING_KEY"},
		{"recover", "Offline break-glass recovery verified by KREWIRE_LICENSE_KEY + APP_KEY"},
	})
	ui.out.Info("Examples:")
	ui.out.Info("  krew auth admin issue-license --email app@tenant.io --tier enterprise --signing-key <krw_priv_...>")
	ui.out.Info("  krew auth admin recover --email admin@krewire.com --license <krw_lic_...> --reset-mfa --reason \"lost token\"")
	return errs.ExitCodeSuccess
}
