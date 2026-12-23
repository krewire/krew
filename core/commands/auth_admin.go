package commands

import (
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
	appKey := subFs.String("app-key", "", "server Ed25519 public key (defaults to APP_KEY)")
	licenseKey := subFs.String("license", firstNonEmpty(os.Getenv("KREWIRE_LICENSE_KEY"), os.Getenv("KREWIRE_LISENCE_KEY")), "signed KREWIRE_LICENSE_KEY (krw_lic_...)")
	newPassword := subFs.String("new-password", "", "new superadmin password (for recover)")
	resetMFA := subFs.Bool("reset-mfa", false, "clear lost TOTP/MFA enrollment (for recover)")
	reason := subFs.String("reason", "", "mandatory audit reason (for recover)")
	if err := subFs.Parse(rest); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	boundKey := resolveAppKeyFlag(*appKey)

	switch sub {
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
		ui.err.Error(fmt.Sprintf("krew auth admin: unknown subcommand %q (supported: recover; use 'krew license' for license verification)", sub))
		return authAdminHelp()
	}
}

func authAdminHelp() errs.ExitCode {
	ui := newCmdTUI()
	ui.out.Intro("krew auth admin — Single-Superadmin Break-Glass Recovery")
	ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
		{"recover", "Offline break-glass recovery verified by KREWIRE_LICENSE_KEY + APP_KEY"},
	})
	ui.out.Info("Examples:")
	ui.out.Info("  krew auth admin recover --email admin@krewire.com --license <krw_lic_...> --reset-mfa --reason \"lost token\"")
	ui.out.Info("  krew license verify --license <krw_lic_...>")
	return errs.ExitCodeSuccess
}
