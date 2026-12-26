package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	tui "github.com/krewire/ui/tui/core"
	"github.com/krewire/ui/tui/term"
	errs "pkg.krewire.com/go/core/errors"
)

var (
	doctorFlagJSON bool
)

// RegisterDoctor configures flags for the `krew doctor` command.
func RegisterDoctor(fs *flag.FlagSet) {
	fs.BoolVar(&doctorFlagJSON, "json", false, "output diagnostic report in structured JSON format")
}

// CheckStatus represents the outcome of an individual diagnostic check.
type CheckStatus string

const (
	StatusPass CheckStatus = "pass"
	StatusWarn CheckStatus = "warn"
	StatusFail CheckStatus = "fail"
)

// DoctorCheck represents a single diagnostic evaluation.
type DoctorCheck struct {
	Category    string      `json:"category"`
	Name        string      `json:"name"`
	Status      CheckStatus `json:"status"`
	Message     string      `json:"message"`
	Remediation string      `json:"remediation,omitempty"`
}

// DoctorReport holds the complete diagnostic evaluation of the environment.
type DoctorReport struct {
	Timestamp   string            `json:"timestamp"`
	Environment map[string]string `json:"environment"`
	Checks      []DoctorCheck     `json:"checks"`
	Passed      bool              `json:"passed"`
	Summary     string            `json:"summary"`
}

// RunDoctor performs system, toolchain, and workspace diagnostics.
func RunDoctor(fs *flag.FlagSet) errs.ExitCode {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}

	report := DiagnoseEnvironment(cwd)
	mode := resolveCmdOutputMode(fs)
	if doctorFlagJSON {
		mode = tui.ModeJSON
	}

	switch mode {
	case tui.ModeJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return fail(err)
		}
	case tui.ModeAgent:
		status := "passed"
		if !report.Passed {
			status = "failed"
		}
		fmt.Fprintf(os.Stdout, "doctor status=%s checks=%d os=%s/%s go=%q\n",
			status, len(report.Checks), report.Environment["os"], report.Environment["arch"], report.Environment["go_compiler"])
		for _, c := range report.Checks {
			if c.Status != StatusPass {
				fmt.Fprintf(os.Stdout, "%s %s %s\n", c.Status, c.Name, c.Message)
			}
		}
	case tui.ModeCompact:
		status := "OK"
		if !report.Passed {
			status = "FAIL"
		}
		fmt.Fprintf(os.Stdout, "%s doctor (%d checks, %s/%s, %s)\n",
			status, len(report.Checks), report.Environment["os"], report.Environment["arch"], report.Environment["go_compiler"])
		for _, c := range report.Checks {
			if c.Status != StatusPass {
				fmt.Fprintf(os.Stdout, "  - %s: %s\n", c.Name, c.Message)
			}
		}
	case tui.ModeUI:
		if term.IsTerminal(os.Stdin) && term.IsTerminal(os.Stdout) {
			if err := runDoctorUI(report); err != nil {
				newCmdTUI().err.Error(fmt.Sprintf("doctor ui: %v", err))
			}
		} else {
			renderDoctorConsole(report)
		}
	default:
		renderDoctorConsole(report)
	}

	if !report.Passed {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}
