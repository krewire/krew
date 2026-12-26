package commands

import (
	"bytes"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	kiwconfig "github.com/krewire/krew/app/config"
	"github.com/krewire/krew/app/modules/gomod"
	tui "github.com/krewire/ui/tui/core"
	"pkg.krewire.com/go/config"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/model"
)

// RegisterVet configures flags for the `krew vet` command.
func RegisterVet(fs *flag.FlagSet) {
	fs.Bool("sec", false, "run security posture checks (secrets scan, config hygiene, gitignore)")
	fs.Bool("vuln", false, "run vulnerability audit (govulncheck / checksum verification)")
	tui.RegisterOutputFlags(fs)
}

// RunVet runs `go vet`, lints every .kiw template (kiw.Lint), and runs the
// optional security posture and vulnerability audits.
func RunVet(fs *flag.FlagSet) errs.ExitCode {
	mode := resolveCmdOutputMode(fs)
	tui.SetActiveOutputMode(mode)

	dir, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	mod, err := gomod.Find(dir)
	if err != nil {
		if mode == tui.ModeJSON || mode == tui.ModeAgent || mode == tui.ModeCompact {
			rep := vetReport{
				Passed: false,
				Checks: []vetCheckItem{{Category: "module", Name: "go.mod", Status: "fail", Detail: "not inside a Go module — run 'krew new <project>' first"}},
			}
			rep.recount()
			renderVetReport(rep, mode)
		} else {
			fmt.Fprintln(os.Stderr, "krew: not inside a Go module — run 'krew new <project>' first")
		}
		return errs.ExitCodeUsage
	}

	secCheck := flagValue(fs, "sec") == "true"
	vulnCheck := flagValue(fs, "vuln") == "true"
	var filtered []string
	if fs != nil {
		for _, a := range fs.Args() {
			switch a {
			case "--sec", "-sec", "sec":
				secCheck = true
			case "--vuln", "-vuln", "vuln":
				vulnCheck = true
			default:
				filtered = append(filtered, a)
			}
		}
	}

	start := time.Now()
	slog.Info("running vet", "module", mod.Path)

	rep := vetReport{Module: mod.Path}

	// 1. go vet
	args := []string{"vet", "./..."}
	if len(filtered) > 0 {
		args = append([]string{"vet"}, filtered...)
	}
	var vetOut bytes.Buffer
	cmd := exec.Command("go", args...) // #nosec G204 — user-invoked devtool
	cmd.Dir = dir
	cmd.Stdout = &vetOut
	cmd.Stderr = &vetOut
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(vetOut.String())
		if detail == "" {
			detail = err.Error()
		}
		rep.Checks = append(rep.Checks, vetCheckItem{
			Category: "go-vet",
			Name:     strings.Join(append([]string{"go"}, args...), " "),
			Status:   "fail",
			Detail:   detail,
		})
	} else {
		rep.Checks = append(rep.Checks, vetCheckItem{
			Category: "go-vet",
			Name:     strings.Join(append([]string{"go"}, args...), " "),
			Status:   "pass",
			Detail:   "zero static analysis diagnostics",
		})
	}

	// 2. .kiw template lint
	if issues := lintKiwFiles(dir); len(issues) > 0 {
		for _, iss := range issues {
			rep.Checks = append(rep.Checks, vetCheckItem{
				Category: "kiw",
				Name:     "kiw lint",
				Status:   "fail",
				Detail:   iss,
			})
		}
	} else {
		rep.Checks = append(rep.Checks, vetCheckItem{
			Category: "kiw",
			Name:     "kiw lint",
			Status:   "pass",
			Detail:   "all .kiw templates valid",
		})
	}

	// 3. Optional security posture checks
	if secCheck {
		baseline := model.GetSecurityBaseline()
		rep.SecBaseline = &baseline
		for _, ctrl := range baseline.Controls {
			st := "info"
			switch ctrl.Status {
			case model.ControlVerified:
				st = "pass"
			case model.ControlConfigDependent:
				st = "warn"
			}
			detail := ctrl.Description
			if ctrl.Responsibility != "" {
				detail += " (responsibility: " + string(ctrl.Responsibility) + ")"
			}
			rep.Checks = append(rep.Checks, vetCheckItem{
				Category: "sec",
				Name:     ctrl.Name,
				Status:   st,
				Detail:   detail,
			})
		}
		postureIssues := auditSecurityPosture(dir)
		if len(postureIssues) > 0 {
			for _, iss := range postureIssues {
				rep.Checks = append(rep.Checks, vetCheckItem{
					Category: "sec",
					Name:     "regression",
					Status:   "fail",
					Detail:   iss,
				})
			}
		} else {
			rep.Checks = append(rep.Checks, vetCheckItem{
				Category: "sec",
				Name:     "regression",
				Status:   "pass",
				Detail:   "zero plaintext secrets; dynamic env references upheld",
			})
		}
	}

	// 4. Optional vulnerability & supply-chain checks
	if vulnCheck {
		verifyCmd := exec.Command("go", "mod", "verify")
		verifyCmd.Dir = dir
		if out, err := verifyCmd.CombinedOutput(); err != nil {
			rep.Checks = append(rep.Checks, vetCheckItem{
				Category: "vuln",
				Name:     "go mod verify",
				Status:   "fail",
				Detail:   strings.TrimSpace(string(out)),
			})
		} else {
			rep.Checks = append(rep.Checks, vetCheckItem{
				Category: "vuln",
				Name:     "go mod verify",
				Status:   "pass",
				Detail:   "module checksums verified",
			})
		}

		if mod.GoVersion != "" {
			if err := gomod.CheckGoVersion(runtime.Version(), mod.GoVersion); err != nil {
				rep.Checks = append(rep.Checks, vetCheckItem{
					Category: "vuln",
					Name:     "go toolchain",
					Status:   "fail",
					Detail:   err.Error(),
				})
			} else {
				rep.Checks = append(rep.Checks, vetCheckItem{
					Category: "vuln",
					Name:     "go toolchain",
					Status:   "pass",
					Detail:   fmt.Sprintf("%s satisfies minimum %s", runtime.Version(), mod.GoVersion),
				})
			}
		}

		if out, err := runGovulncheckCapture(dir); err != nil {
			detail := strings.TrimSpace(out)
			if detail == "" {
				detail = err.Error()
			}
			rep.Checks = append(rep.Checks, vetCheckItem{
				Category: "vuln",
				Name:     "govulncheck",
				Status:   "fail",
				Detail:   detail,
			})
		} else if out == "MISSING" {
			rep.Checks = append(rep.Checks, vetCheckItem{
				Category: "vuln",
				Name:     "govulncheck",
				Status:   "info",
				Detail:   "govulncheck not found in PATH (install golang.org/x/vuln/cmd/govulncheck@latest for deep CVE scans)",
			})
		} else {
			rep.Checks = append(rep.Checks, vetCheckItem{
				Category: "vuln",
				Name:     "govulncheck",
				Status:   "pass",
				Detail:   "zero known CVEs",
			})
		}
	}

	rep.DurationMS = time.Since(start).Milliseconds()
	rep.recount()
	renderVetReport(rep, mode)
	if !rep.Passed {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func runGovulncheckCapture(dir string) (string, error) {
	bin, err := exec.LookPath("govulncheck")
	if err != nil {
		return "MISSING", nil
	}
	var buf bytes.Buffer
	cmd := exec.Command(bin, "./...")
	cmd.Dir = dir
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err = cmd.Run()
	return buf.String(), err
}

func auditSecurityPosture(dir string) []string {
	var issues []string
	cfgPath := filepath.Join(dir, ".env.example")
	if data, err := os.ReadFile(cfgPath); err == nil {
		content := string(data)
		lines := strings.Split(content, "\n")
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(trimmed, "#") {
				continue
			}
			if (strings.Contains(lower, "password=") || strings.Contains(lower, "api_key=") ||
				strings.Contains(lower, "secret=") || strings.Contains(lower, "token=")) &&
				!strings.Contains(trimmed, "${env:") && !strings.Contains(trimmed, "${") {
				parts := strings.SplitN(trimmed, "=", 2)
				if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" && strings.TrimSpace(parts[1]) != `""` {
					issues = append(issues, fmt.Sprintf(".env.example:%d plaintext secret detected in %q — use ${env:VAR_NAME}", i+1, trimmed))
				}
			}
		}
	}
	issues = append(issues, auditEnvReferences(dir)...)
	return issues
}

var envRefRegex = regexp.MustCompile(`\$\{(?:env:)?([a-zA-Z_][a-zA-Z0-9_]*)(?::-([^}]+))?\}`)

func auditEnvReferences(dir string) []string {
	var issues []string
	cfgPath := filepath.Join(dir, ".env.example")
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}

	cfg, _ := kiwconfig.Load(dir)
	envFile := ".env"
	if cfg != nil && cfg.Runtime.EnvFile != "" {
		envFile = cfg.Runtime.EnvFile
	}
	envMap := make(map[string]string)
	if envData, err := os.ReadFile(filepath.Join(dir, envFile)); err == nil {
		if pairs, err := config.ParseDotEnv(envData); err == nil {
			for _, p := range pairs {
				envMap[p.Key] = p.Value
			}
		}
	}

	lines := strings.Split(string(data), "\n")
	for lineIdx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		matches := envRefRegex.FindAllStringSubmatch(line, -1)
		for _, m := range matches {
			if len(m) >= 2 {
				varName := m[1]
				hasDefault := len(m) >= 3 && m[2] != ""
				if hasDefault {
					continue
				}
				_, inDotenv := envMap[varName]
				_, inSys := os.LookupEnv(varName)
				if !inDotenv && !inSys {
					issues = append(issues, fmt.Sprintf(".env.example:%d variable %q has no default value and is not defined in %s", lineIdx+1, varName, envFile))
				}
			}
		}
	}
	return issues
}
