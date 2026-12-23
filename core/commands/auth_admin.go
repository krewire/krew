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
	systemID := subFs.String("system-id", firstNonEmpty(os.Getenv("KREWIRE_SYSTEM_ID"), "default"), "system identifier bound to the license")
	licenseKey := subFs.String("license", os.Getenv("KREWIRE_SUPERADMIN_LICENSE"), "permanent superadmin license key (krw_lic_...)")
	licenseHash := subFs.String("hash", os.Getenv("KREWIRE_SUPERADMIN_LICENSE_HASH"), "expected SHA-256 license hash")
	newPassword := subFs.String("new-password", "", "new superadmin password (for recover)")
	resetMFA := subFs.Bool("reset-mfa", false, "clear lost TOTP/MFA enrollment (for recover)")
	reason := subFs.String("reason", "", "mandatory audit reason (for recover)")
	asJSON := subFs.Bool("json", false, "emit output as JSON")
	if err := subFs.Parse(rest); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	switch sub {
	case "license", "keygen":
		em := strings.TrimSpace(*email)
		if em == "" {
			ui.err.Error("krew auth admin license: --email (or AUTH_ADMIN_EMAIL) is required")
			return errs.ExitCodeUsage
		}
		plain, hash, err := identity.GeneratePermanentSuperAdminLicense(em, *systemID)
		if err != nil {
			return fail(err)
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]string{
				"email":                           em,
				"system_id":                       *systemID,
				"krewire_superadmin_license":      plain,
				"krewire_superadmin_license_hash": hash,
			})
			return errs.ExitCodeSuccess
		}
		ui.out.Intro("krew auth admin — Permanent Superadmin License")
		ui.out.Table([]string{"Field", "Value"}, [][]string{
			{"Superadmin Email", em},
			{"KREWIRE_SYSTEM_ID", *systemID},
			{"KREWIRE_SUPERADMIN_LICENSE", plain},
			{"KREWIRE_SUPERADMIN_LICENSE_HASH", hash},
		})
		ui.out.Warn("Store KREWIRE_SUPERADMIN_LICENSE offline in a hardware/password vault. Only KREWIRE_SUPERADMIN_LICENSE_HASH belongs on the server.")
		return errs.ExitCodeSuccess

	case "verify":
		em := strings.TrimSpace(*email)
		if em == "" || strings.TrimSpace(*licenseKey) == "" || strings.TrimSpace(*licenseHash) == "" {
			ui.err.Error("krew auth admin verify: --email, --license, and --hash are required")
			return errs.ExitCodeUsage
		}
		ok := identity.VerifySuperAdminLicense(em, *systemID, *licenseKey, *licenseHash)
		if !ok {
			ui.err.Error("Permanent superadmin license verification failed.")
			return errs.ExitCodeFailure
		}
		ui.out.Success(fmt.Sprintf("Permanent superadmin license verified for %s (system=%s).", em, *systemID))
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
		if strings.TrimSpace(*licenseHash) != "" && !identity.VerifySuperAdminLicense(em, *systemID, *licenseKey, *licenseHash) {
			ui.err.Error("krew auth admin recover: invalid permanent superadmin license")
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
			"-system-id", *systemID,
			"-reason", *reason,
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
		{"license", "Generate a per-system SHA-256 hashed permanent superadmin license"},
		{"verify", "Verify a permanent superadmin license key against its stored hash"},
		{"recover", "Offline break-glass recovery using the permanent superadmin license"},
	})
	ui.out.Info("Examples:")
	ui.out.Info("  krew auth admin license --email admin@krewire.com --system-id sys-prod-01")
	ui.out.Info("  krew auth admin verify --email admin@krewire.com --system-id sys-prod-01 --license <key> --hash <sha256>")
	ui.out.Info("  krew auth admin recover --email admin@krewire.com --license <key> --reset-mfa --reason \"lost token\"")
	return errs.ExitCodeSuccess
}
