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

func verifyGateStats(record model.TaskVerificationRecord) (passed, failed, skipped int, totalMS int64) {
	for _, g := range record.Gates {
		totalMS += g.DurationMs
		switch g.Status {
		case model.GatePassed:
			passed++
		case model.GateFailed, model.GateBlocked:
			failed++
		case model.GateSkipped:
			skipped++
		}
	}
	return passed, failed, skipped, totalMS
}

func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

func verifyStatusKind(s model.VerificationStatus) string {
	switch s {
	case model.GatePassed:
		return "ok"
	case model.GateFailed, model.GateBlocked:
		return "critical"
	case model.GateSkipped:
		return "medium"
	default:
		return "low"
	}
}

func renderVerifyRecord(record model.TaskVerificationRecord, ledgerPath string, mode tui.OutputMode) {
	if mode == tui.ModeUI && term.IsTerminal(os.Stdin) && term.IsTerminal(os.Stdout) {
		if err := runVerifyUI(record, ledgerPath); err == nil {
			return
		}
	}

	switch mode {
	case tui.ModeJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(record)
		return
	case tui.ModeAgent:
		passed, failed, skipped, totalMS := verifyGateStats(record)
		status := "verified"
		if !record.OverallVerified {
			status = "not_verified"
		}
		fmt.Fprintf(os.Stdout, "verify status=%s task=%s agent=%s commit=%s clean=%v pass=%d fail=%d skip=%d ms=%d\n",
			status, record.TaskID, record.AgentID, shortHash(record.GitCommit), record.WorkingTreeClean,
			passed, failed, skipped, totalMS)
		for _, g := range record.Gates {
			fmt.Fprintf(os.Stdout, "%s gate=%s exit=%d ms=%d hash=%s\n",
				strings.ToUpper(string(g.Status)), g.GateID, g.ExitCode, g.DurationMs, shortHash(g.EvidenceHash))
			if g.Status == model.GateFailed && g.Output != "" {
				fmt.Fprintf(os.Stdout, "ERR %s: %s\n", g.GateID, strings.Split(g.Output, "\n")[0])
			}
		}
		return
	case tui.ModeCompact:
		passed, failed, skipped, totalMS := verifyGateStats(record)
		status := "VERIFIED"
		if !record.OverallVerified {
			status = "FAILED"
		}
		fmt.Fprintf(os.Stdout, "%s verify %s (%d pass, %d fail, %d skip, %dms)\n",
			status, record.TaskID, passed, failed, skipped, totalMS)
		for _, g := range record.Gates {
			if g.Status == model.GateFailed {
				line := ""
				if g.Output != "" {
					line = ": " + strings.Split(g.Output, "\n")[0]
				}
				fmt.Fprintf(os.Stdout, "  - %s (exit %d)%s\n", g.GateID, g.ExitCode, line)
			}
		}
		return
	}

	tui.SetActiveOutputMode(mode)
	ui := newCmdTUI()
	passed, failed, _, totalMS := verifyGateStats(record)

	if mode == tui.ModePlain {
		fmt.Fprintf(ui.out.Out, "\n── Task Verification Evidence Record [%s] ─────────────\n", record.TaskID)
		fmt.Fprintf(ui.out.Out, "  Agent ID:           %s\n", record.AgentID)
		fmt.Fprintf(ui.out.Out, "  Git Commit:         %s\n", record.GitCommit)
		fmt.Fprintf(ui.out.Out, "  Working Tree Clean: %v\n", record.WorkingTreeClean)
		if ledgerPath != "" {
			fmt.Fprintf(ui.out.Out, "  Evidence Ledger:    Appended to %s\n", ledgerPath)
		}
		fmt.Fprintf(ui.out.Out, "  Verified Status:    %s\n\n", formatOverallVerified(record.OverallVerified))
		for _, g := range record.Gates {
			fmt.Fprintf(ui.out.Out, "  %s %s (%dms) — %s\n", formatGateStatus(g.Status), g.GateID, g.DurationMs, g.Description)
			fmt.Fprintf(ui.out.Out, "    Command: %s | Exit: %d | Hash: %s\n", g.Command, g.ExitCode, g.EvidenceHash)
			if g.Status == model.GateFailed && g.Output != "" {
				fmt.Fprintf(ui.out.Out, "    Error:   %s\n", strings.Split(g.Output, "\n")[0])
			}
		}
		fmt.Fprintf(ui.out.Out, "\n  Summary: %s\n\n", record.Summary)
		return
	}

	ui.out.Intro(fmt.Sprintf("Task Verification Evidence Record [%s]", record.TaskID))
	ui.out.Cards([]prompt.Card{
		{Label: "Gates", Value: fmt.Sprintf("%d", len(record.Gates)), Color: term.ColorBrightCyan},
		{Label: "Passed", Value: fmt.Sprintf("%d", passed), Color: term.ColorBrightGreen},
		{Label: "Failed", Value: fmt.Sprintf("%d", failed), Color: term.ColorBrightRed},
		{Label: "Commit", Value: shortHash(record.GitCommit), Color: term.ColorBrightBlue},
		{Label: "Duration", Value: fmt.Sprintf("%dms", totalMS), Color: term.ColorBrightYellow},
	})

	meta := [][2]string{
		{"Agent ID", record.AgentID},
		{"Working Tree Clean", fmt.Sprintf("%v", record.WorkingTreeClean)},
		{"Verified Status", formatOverallVerified(record.OverallVerified)},
	}
	if ledgerPath != "" {
		meta = append(meta, [2]string{"Evidence Ledger", "Appended to " + ledgerPath})
	}
	ui.out.KeyValues(meta)

	ui.out.Divider("Evaluated Quality Gates")
	rows := make([][]string, 0, len(record.Gates))
	for _, g := range record.Gates {
		statusCell := ui.out.Badge(strings.ToUpper(string(g.Status)), verifyStatusKind(g.Status))
		if ui.out.Term == nil || !ui.out.Term.ColorSupported {
			statusCell = formatGateStatus(g.Status)
		}
		rows = append(rows, []string{
			statusCell,
			g.GateID,
			fmt.Sprintf("%dms", g.DurationMs),
			fmt.Sprintf("%d", g.ExitCode),
			g.Command,
			shortHash(g.EvidenceHash),
		})
	}
	ui.out.StyledTable([]string{"Status", "Gate", "Time", "Exit", "Command", "Hash"}, rows)

	for _, g := range record.Gates {
		if g.Status == model.GateFailed && g.Output != "" {
			ui.out.Divider(fmt.Sprintf("[FAIL] %s", g.GateID))
			firstLines := strings.Split(g.Output, "\n")
			if len(firstLines) > 15 {
				firstLines = append(firstLines[:15], "... (truncated; rerun with --ui or --json for full output)")
			}
			fmt.Fprintln(ui.out.Out, strings.Join(firstLines, "\n"))
		}
	}

	ui.out.Divider("Summary")
	fmt.Fprintf(ui.out.Out, "  %s\n\n", record.Summary)
}
