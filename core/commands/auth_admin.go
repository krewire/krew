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
	email := subFs.String("email", os.Getenv("AUTH_ADMIN_EMAIL"), "designated superadmin email")
	appKey := subFs.String("app-key", "", "application key bound to the license (defaults to APP_KEY)")
	licenseKey := subFs.String("license", firstNonEmpty(os.Getenv("KREWIRE_LICENSE_KEY"), os.Getenv("KREWIRE_LISENCE_KEY"), os.Getenv("KREWIRE_SUPERADMIN_LICENSE")), "unified Krewire license key (krw_lic_...)")
	licenseHash := subFs.String("hash", firstNonEmpty(os.Getenv("KREWIRE_LICENSE_HASH"), os.Getenv("KREWIRE_SUPERADMIN_LICENSE_HASH")), "expected SHA-256 license hash")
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
		if boundKey == "" {
			ui.err.Error("krew auth admin license: APP_KEY is required (run 'krew key generate' first or pass --app-key)")
			return errs.ExitCodeUsage
		}
		plain, hash, err := identity.GenerateLicense(em, boundKey)
		if err != nil {
			return fail(err)
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]string{
				"email":                em,
				"app_key":              boundKey,
				"tier":                 *tier,
				"krewire_license_key":  plain,
				"krewire_license_hash": hash,
			})
			return errs.ExitCodeSuccess
		}
		ui.out.Intro("krew auth admin — Unified Krewire License")
		ui.out.Table([]string{"Field", "Value"}, [][]string{
			{"Email", em},
			{"Tier", *tier},
			{"APP_KEY (bound)", boundKey[:min(len(boundKey), 18)] + "..."},
			{"KREWIRE_LICENSE_KEY", plain},
			{"KREWIRE_LICENSE_HASH", hash},
		})
		ui.out.Warn("Store KREWIRE_LICENSE_KEY securely. Only KREWIRE_LICENSE_HASH belongs on the server.")
		return errs.ExitCodeSuccess

	case "verify":
		em := strings.TrimSpace(*email)
		if em == "" || strings.TrimSpace(*licenseKey) == "" || strings.TrimSpace(*licenseHash) == "" {
			ui.err.Error("krew auth admin verify: --email, --license, and --hash are required")
			return errs.ExitCodeUsage
		}
		ok := identity.VerifyLicense(em, boundKey, *licenseKey, *licenseHash)
		if !ok {
			ui.err.Error("Krewire license verification failed.")
			return errs.ExitCodeFailure
		}
		ui.out.Success(fmt.Sprintf("Krewire license verified for %s.", em))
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
		if strings.TrimSpace(*licenseHash) != "" && !identity.VerifyLicense(em, boundKey, *licenseKey, *licenseHash) {
			ui.err.Error("krew auth admin recover: invalid KREWIRE_LICENSE_KEY")
			return errs.ExitCodeFailure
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
	ui.out.Intro("krew auth admin — Single-Superadmin License & Break-Glass Recovery")
	ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
		{"license", "Generate a SHA-256 hashed permanent superadmin license bound to APP_KEY"},
		{"verify", "Verify a permanent superadmin license key against its stored hash"},
		{"recover", "Offline break-glass recovery using the permanent superadmin license"},
	})
	ui.out.Info("Examples:")
	ui.out.Info("  krew key generate")
	ui.out.Info("  krew auth admin license --email admin@krewire.com")
	ui.out.Info("  krew auth admin verify --email admin@krewire.com --license <key> --hash <sha256>")
	ui.out.Info("  krew auth admin recover --email admin@krewire.com --license <key> --reset-mfa --reason \"lost token\"")
	return errs.ExitCodeSuccess
}
