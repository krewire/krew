package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	tui "github.com/krewire/ui/tui/core"
	"github.com/krewire/ui/tui/core/prompt"
	"github.com/krewire/ui/tui/term"
	"pkg.krewire.com/go/core/model"
)

type vetCheckItem struct {
	Category string `json:"category"` // go-vet, kiw, sec, vuln, module
	Name     string `json:"name"`
	Status   string `json:"status"` // pass, fail, warn, info
	Detail   string `json:"detail,omitempty"`
}

type vetReport struct {
	Module      string                  `json:"module"`
	Passed      bool                    `json:"passed"`
	PassCount   int                     `json:"pass_count"`
	FailCount   int                     `json:"fail_count"`
	WarnCount   int                     `json:"warn_count"`
	InfoCount   int                     `json:"info_count"`
	DurationMS  int64                   `json:"duration_ms"`
	Checks      []vetCheckItem          `json:"checks"`
	SecBaseline *model.SecurityBaseline `json:"sec_baseline,omitempty"`
}

func (r *vetReport) recount() {
	r.PassCount, r.FailCount, r.WarnCount, r.InfoCount = 0, 0, 0, 0
	for _, c := range r.Checks {
		switch c.Status {
		case "pass":
			r.PassCount++
		case "fail":
			r.FailCount++
		case "warn":
			r.WarnCount++
		default:
			r.InfoCount++
		}
	}
	r.Passed = r.FailCount == 0
}

func vetStatusKind(status string) string {
	switch status {
	case "pass":
		return "ok"
	case "fail":
		return "critical"
	case "warn":
		return "medium"
	default:
		return "low"
	}
}

func renderVetReport(rep vetReport, mode tui.OutputMode) {
	if mode == tui.ModeUI && term.IsTerminal(os.Stdin) && term.IsTerminal(os.Stdout) {
		if err := runVetUI(rep); err == nil {
			return
		}
	}
	switch mode {
	case tui.ModeJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return
	case tui.ModeAgent:
		status := "passed"
		if !rep.Passed {
			status = "failed"
		}
		fmt.Fprintf(os.Stdout, "vet status=%s module=%s pass=%d fail=%d warn=%d info=%d ms=%d\n",
			status, rep.Module, rep.PassCount, rep.FailCount, rep.WarnCount, rep.InfoCount, rep.DurationMS)
		for _, c := range rep.Checks {
			if c.Status == "fail" || c.Status == "warn" {
				firstLine := strings.Split(c.Detail, "\n")[0]
				fmt.Fprintf(os.Stdout, "%s [%s] %s: %s\n", strings.ToUpper(c.Status), c.Category, c.Name, firstLine)
			}
		}
		return
	case tui.ModeCompact:
		status := "PASS"
		if !rep.Passed {
			status = "FAIL"
		}
		fmt.Fprintf(os.Stdout, "%s vet %s (%d pass, %d fail, %d warn, %dms)\n",
			status, rep.Module, rep.PassCount, rep.FailCount, rep.WarnCount, rep.DurationMS)
		for _, c := range rep.Checks {
			if c.Status == "fail" || c.Status == "warn" {
				firstLine := strings.Split(c.Detail, "\n")[0]
				fmt.Fprintf(os.Stdout, "  - [%s] %s: %s\n", c.Category, c.Name, firstLine)
			}
		}
		return
	}

	tui.SetActiveOutputMode(mode)
	ui := newCmdTUI()
	ui.out.Intro("krew vet — Static Analysis & Posture Report")
	ui.out.Cards([]prompt.Card{
		{Label: "Checks", Value: fmt.Sprintf("%d", len(rep.Checks)), Color: term.ColorBrightCyan},
		{Label: "Passed", Value: fmt.Sprintf("%d", rep.PassCount), Color: term.ColorBrightGreen},
		{Label: "Failed", Value: fmt.Sprintf("%d", rep.FailCount), Color: term.ColorBrightRed},
		{Label: "Warnings", Value: fmt.Sprintf("%d", rep.WarnCount), Color: term.ColorBrightYellow},
		{Label: "Duration", Value: fmt.Sprintf("%dms", rep.DurationMS), Color: term.ColorBrightBlue},
	})

	if rep.Module != "" {
		ui.out.KeyValues([][2]string{{"Module", rep.Module}})
	}

	if len(rep.Checks) > 0 {
		ui.out.Divider("Checks")
		rows := make([][]string, 0, len(rep.Checks))
		for _, c := range rep.Checks {
			st := strings.ToUpper(c.Status)
			if mode != tui.ModePlain {
				st = ui.out.Badge(st, vetStatusKind(c.Status))
			}
			firstLine := strings.Split(strings.TrimSpace(c.Detail), "\n")[0]
			if len(firstLine) > 72 {
				firstLine = firstLine[:69] + "..."
			}
			rows = append(rows, []string{st, c.Category, c.Name, firstLine})
		}
		ui.out.StyledTable([]string{"Status", "Category", "Check", "Detail"}, rows)
	}

	for _, c := range rep.Checks {
		if c.Status != "fail" || !strings.Contains(c.Detail, "\n") {
			continue
		}
		ui.out.Divider("FAIL: " + c.Category + " / " + c.Name)
		fmt.Fprintln(os.Stderr, c.Detail)
	}

	verdict := "PASSED"
	if !rep.Passed {
		verdict = "FAILED"
	}
	if mode != tui.ModePlain {
		if rep.Passed {
			verdict = ui.out.Badge("PASSED", "ok")
		} else {
			verdict = ui.out.Badge("FAILED", "critical")
		}
	}
	ui.out.Divider("Verdict")
	ui.out.KeyValues([][2]string{
		{"Status", verdict},
		{"Checks", fmt.Sprintf("%d passed, %d failed, %d warn, %d info", rep.PassCount, rep.FailCount, rep.WarnCount, rep.InfoCount)},
		{"Duration", fmt.Sprintf("%dms", rep.DurationMS)},
	})
}
