package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	errs "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/security/auth/identity"
)

// RegisterKey registers flags for `krew key`.
func RegisterKey(fs *flag.FlagSet) {
	fs.Bool("show", false, "display the generated APP_KEY instead of writing .env")
	fs.Bool("force", false, "overwrite an existing non-empty APP_KEY in .env")
	fs.String("env", ".env", "target env file path (default .env)")
	fs.Bool("json", false, "emit output as JSON")
}

// GenerateAppKey creates an Ed25519 APP_KEY public key ("base64:...") for verifying KREWIRE_LICENSE_KEY.
func GenerateAppKey() (string, error) {
	pub, _, err := identity.GenerateLicenseKeyPair()
	return pub, err
}

// RunKey executes `krew key <generate>`.
func RunKey(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		ui.out.Intro("krew key — Application Encryption & Identity Key")
		ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
			{"generate", "Generate a 256-bit APP_KEY and write it to .env"},
		})
		ui.out.Info("Example: krew key generate [--show] [--force] [--env .env.production]")
		return errs.ExitCodeSuccess
	}

	if args[0] != "generate" {
		ui.err.Error(fmt.Sprintf("krew key: unknown subcommand %q (supported: generate)", args[0]))
		return errs.ExitCodeUsage
	}

	subFs := flag.NewFlagSet("key generate", flag.ContinueOnError)
	RegisterKey(subFs)
	if err := subFs.Parse(args[1:]); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	show := flagBool(fs, "show") || flagBool(subFs, "show")
	force := flagBool(fs, "force") || flagBool(subFs, "force")
	asJSON := flagBool(fs, "json") || flagBool(subFs, "json")
	envPath := firstNonEmpty(flagValue(subFs, "env"), flagValue(fs, "env"), ".env")

	key, priv, err := identity.GenerateLicenseKeyPair()
	if err != nil {
		return fail(err)
	}

	if show {
		if asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]string{"app_key": key, "signing_key": priv})
			return errs.ExitCodeSuccess
		}
		ui.out.Intro("krew key generate — Ed25519 Keypair")
		ui.out.Table([]string{"Key", "Value"}, [][]string{
			{"APP_KEY (public, server .env)", key},
			{"KREWIRE_SIGNING_KEY (private, offline)", priv},
		})
		return errs.ExitCodeSuccess
	}

	absEnv, err := filepath.Abs(envPath)
	if err != nil {
		return fail(err)
	}
	if err := upsertEnvKey(absEnv, "APP_KEY", key, force); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeFailure
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]string{"app_key": key, "signing_key": priv, "env_file": absEnv})
		return errs.ExitCodeSuccess
	}
	ui.out.Intro("krew key generate — Application Public Key Set")
	ui.out.Success(fmt.Sprintf("APP_KEY written to %s", envPath))
	ui.out.Info("Keep signing key offline for issuing KREWIRE_LICENSE_KEY: " + priv)
	return errs.ExitCodeSuccess
}

func upsertEnvKey(path, name, value string, force bool) error {
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	prefix := name + "="
	if len(raw) > 0 {
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		found := false
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, prefix) {
				existing := strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
				if existing != "" && !force {
					return fmt.Errorf("%s already contains a non-empty %s (use --force to overwrite)", path, name)
				}
				lines[i] = prefix + value
				found = true
				break
			}
		}
		if !found {
			if len(lines) > 0 && lines[len(lines)-1] == "" {
				lines[len(lines)-1] = prefix + value
				lines = append(lines, "")
			} else {
				lines = append(lines, prefix+value, "")
			}
		}
		return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(prefix+value+"\n"), 0o600)
}
