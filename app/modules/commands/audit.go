package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/krewire/krew/app/modules/audit"
	tui "github.com/krewire/ui/tui/core"
	"github.com/krewire/ui/tui/core/prompt"
	"github.com/krewire/ui/tui/term"
	errs "pkg.krewire.com/go/core/errors"
)

// RegisterAudit registers flags for `krew audit`.
func RegisterAudit(fs *flag.FlagSet) {
	tui.RegisterOutputFlags(fs)
	fs.String("out", "", "custom JSON output file path (default: .krewire/audit/audit-<timestamp>.json + latest.json)")
	if fs.Lookup("compact") == nil {
		fs.Bool("compact", false, "alias for `krew compact audit` (or `krew compact <subcommand>` when given args)")
	}
	fs.Bool("no-write", false, "do not write JSON report files to .krewire/audit/")
	fs.String("fail-on", "high", "exit non-zero on findings at or above severity: critical, high, medium, low, info, none")
	fs.String("disable", "", "comma-separated rule IDs to skip")
	fs.String("category", "", "comma-separated categories to scan: security, dead-code, health, srp")
	fs.Int("max-file-lines", 450, "SRP threshold for Go source file line count")
	fs.Int("max-func-lines", 150, "health threshold for Go function line count")
	fs.Int("max-complexity", 15, "SRP threshold for function cyclomatic complexity")
	fs.Int("max-imports", 15, "SRP threshold for Go file import fan-out")
}

// RunAudit executes `krew audit [run|decompose|rules|help] [target]`.
func RunAudit(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()

	if flagBool(fs, "compact") {
		cargs := append([]string(nil), args...)
		if len(cargs) == 0 {
			cargs = []string{"audit"}
		}
		cfs := flag.NewFlagSet("compact", flag.ContinueOnError)
		RegisterCompact(cfs)
		if err := cfs.Parse(cargs); err != nil {
			ui.err.Error(err.Error())
			return errs.ExitCodeUsage
		}
		return RunCompact(cfs)
	}

	sub := "run"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "run", "check", "decompose", "srp", "rules", "help":
			sub = args[0]
			rest = args[1:]
		}
	}
	if sub == "help" || flagBool(fs, "help") {
		ui.out.Intro("krew audit — Code Health, SRP, Dead Code & Security Scanner")
		ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
			{"run", "Scan project and write JSON report to .krewire/audit/*.json (default)"},
			{"--compact", "Alias for `krew compact audit` (or pass a compact subcommand)"},
			{"decompose", "Focus on SRP violations and emit module split suggestions"},
			{"rules", "List all built-in security, dead-code, health, and SRP rules"},
		})
		return errs.ExitCodeSuccess
	}

	subFs := flag.NewFlagSet("audit "+sub, flag.ContinueOnError)
	RegisterAudit(subFs)
	if err := subFs.Parse(rest); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	mode := resolveCmdOutputMode(subFs, fs)
	tui.SetActiveOutputMode(mode)
	ui = newCmdTUI()
	if sub == "rules" {
		rules := audit.Rules()
		switch mode {
		case tui.ModeJSON:
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{"rules": rules})
			return errs.ExitCodeSuccess
		case tui.ModeAgent, tui.ModeCompact:
			for _, r := range rules {
				fmt.Fprintf(os.Stdout, "%s sev=%s cat=%s title=%q\n", r.ID, r.Severity, r.Category, r.Title)
			}
			return errs.ExitCodeSuccess
		}
		ui.out.Intro("krew audit — Built-in Rules")
		rows := make([][]string, 0, len(rules))
		for _, r := range rules {
			sev := string(r.Severity)
			if mode != tui.ModePlain && mode != tui.ModeAgent && mode != tui.ModeCompact {
				sev = ui.out.Badge(sev, sev)
			}
			rows = append(rows, []string{r.ID, sev, string(r.Category), r.Title})
		}
		ui.out.StyledTable([]string{"ID", "Severity", "Category", "Title"}, rows)
		return errs.ExitCodeSuccess
	}

	target := "."
	if subFs.NArg() > 0 {
		target = subFs.Arg(0)
	}
	failRaw := "high"
	if flagProvided(subFs, "fail-on") {
		failRaw = flagValue(subFs, "fail-on")
	} else if flagProvided(fs, "fail-on") {
		failRaw = flagValue(fs, "fail-on")
	}
	failOn, err := audit.ParseSeverity(failRaw)
	if err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	var disable []string
	for _, part := range strings.Split(firstNonEmpty(flagValue(subFs, "disable"), flagValue(fs, "disable")), ",") {
		if t := strings.TrimSpace(part); t != "" {
			disable = append(disable, t)
		}
	}
	var cats []audit.Category
	if sub == "decompose" || sub == "srp" {
		cats = []audit.Category{audit.CategorySRP}
	}
	for _, part := range strings.Split(firstNonEmpty(flagValue(subFs, "category"), flagValue(fs, "category")), ",") {
		if t := strings.ToLower(strings.TrimSpace(part)); t != "" {
			cats = append(cats, audit.Category(t))
		}
	}

	intFlag := func(name, def string) int {
		raw := def
		if flagProvided(subFs, name) {
			raw = flagValue(subFs, name)
		} else if flagProvided(fs, name) {
			raw = flagValue(fs, name)
		}
		var n int
		_, _ = fmt.Sscanf(raw, "%d", &n)
		return n
	}

	rep, err := audit.Run(target, audit.Options{
		Disable:       disable,
		Categories:    cats,
		FailOn:        failOn,
		MaxFileLines:  intFlag("max-file-lines", "450"),
		MaxFuncLen:    intFlag("max-func-lines", "150"),
		MaxComplexity: intFlag("max-complexity", "15"),
		MaxImports:    intFlag("max-imports", "15"),
	})
	if err != nil {
		ui.err.Error(fmt.Sprintf("audit failed: %v", err))
		return errs.ExitCodeFailure
	}

	noWrite := flagBool(subFs, "no-write") || flagBool(fs, "no-write")
	outPath := firstNonEmpty(flagValue(subFs, "out"), flagValue(fs, "out"))
	if !noWrite {
		if _, _, err := audit.WriteReport(target, rep, outPath); err != nil {
			ui.err.Error(fmt.Sprintf("write audit report: %v", err))
			return errs.ExitCodeFailure
		}
	}

	tui.SetActiveOutputMode(mode)
	ui = newCmdTUI()
	if mode == tui.ModeUI && term.IsTerminal(os.Stdin) && term.IsTerminal(os.Stdout) {
		if err := runAuditUI(rep); err != nil {
			ui.err.Error(fmt.Sprintf("audit ui: %v", err))
		}
	} else if mode == tui.ModeJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else if mode == tui.ModeAgent || mode == tui.ModeCompact {
		status := "passed"
		if !rep.Summary.Passed {
			status = "failed"
		}
		fmt.Fprintf(os.Stdout, "audit status=%s files=%d pkgs=%d total=%d critical=%d high=%d medium=%d low=%d info=%d fail_on=%s ms=%d",
			status, rep.Summary.FilesScanned, rep.Summary.PackagesScanned, rep.Summary.Total,
			rep.Summary.BySeverity[audit.SeverityCritical], rep.Summary.BySeverity[audit.SeverityHigh],
			rep.Summary.BySeverity[audit.SeverityMedium], rep.Summary.BySeverity[audit.SeverityLow],
			rep.Summary.BySeverity[audit.SeverityInfo], firstNonEmpty(string(rep.Summary.FailOn), "none"), rep.DurationMS)
		if rep.LatestPath != "" {
			fmt.Fprintf(os.Stdout, " report=%q", rep.LatestPath)
		}
		fmt.Fprintln(os.Stdout)
		for _, f := range rep.Findings {
			loc := f.File
			if f.Line > 0 {
				loc = fmt.Sprintf("%s:%d", f.File, f.Line)
			}
			fmt.Fprintf(os.Stdout, "%s %s %s %s\n", strings.ToUpper(string(f.Severity)), f.RuleID, loc, f.Message)
		}
		for _, d := range rep.Decomposition {
			fmt.Fprintf(os.Stdout, "DECOMPOSE %s score=%d lines=%d splits=%s\n",
				d.File, d.Score, d.Lines, strings.Join(d.SuggestedSplits, ","))
		}
	} else {
		ui.out.Intro("krew audit — Code Health & Security")
		ui.out.Cards([]prompt.Card{
			{Label: "Files", Value: fmt.Sprintf("%d", rep.Summary.FilesScanned), Color: term.ColorBrightCyan},
			{Label: "Packages", Value: fmt.Sprintf("%d", rep.Summary.PackagesScanned), Color: term.ColorBrightBlue},
			{Label: "Critical", Value: fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityCritical]), Color: term.ColorBrightRed},
			{Label: "High", Value: fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityHigh]), Color: term.ColorRed},
			{Label: "Medium", Value: fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityMedium]), Color: term.ColorBrightYellow},
			{Label: "Low", Value: fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityLow]), Color: term.ColorBrightCyan},
			{Label: "Info", Value: fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityInfo]), Color: term.ColorGray},
		})
		if rep.Summary.Total > 0 {
			ui.out.Divider("Severity Distribution")
			ui.out.BarChart([]prompt.BarRow{
				{Label: "CRITICAL", Value: rep.Summary.BySeverity[audit.SeverityCritical], Total: rep.Summary.Total, Color: term.ColorBrightRed},
				{Label: "HIGH", Value: rep.Summary.BySeverity[audit.SeverityHigh], Total: rep.Summary.Total, Color: term.ColorRed},
				{Label: "MEDIUM", Value: rep.Summary.BySeverity[audit.SeverityMedium], Total: rep.Summary.Total, Color: term.ColorBrightYellow},
				{Label: "LOW", Value: rep.Summary.BySeverity[audit.SeverityLow], Total: rep.Summary.Total, Color: term.ColorBrightCyan},
				{Label: "INFO", Value: rep.Summary.BySeverity[audit.SeverityInfo], Total: rep.Summary.Total, Color: term.ColorGray},
			}, 26)
		}
		if len(rep.Findings) > 0 {
			ui.out.Divider("Findings")
			limit := len(rep.Findings)
			if limit > 25 {
				limit = 25
			}
			rows := make([][]string, 0, limit)
			for _, f := range rep.Findings[:limit] {
				loc := f.File
				if f.Line > 0 {
					loc = fmt.Sprintf("%s:%d", f.File, f.Line)
				}
				rows = append(rows, []string{
					ui.out.Badge(string(f.Severity), string(f.Severity)),
					f.RuleID,
					loc,
					f.Message,
				})
			}
			ui.out.StyledTable([]string{"Severity", "Rule", "Location", "Message"}, rows)
			if len(rep.Findings) > limit {
				ui.out.Info(fmt.Sprintf("Showing %d of %d findings. Full report saved in JSON.", limit, len(rep.Findings)))
			}
		}
		if len(rep.Decomposition) > 0 {
			ui.out.Divider("SRP Decomposition Suggestions")
			limit := len(rep.Decomposition)
			if limit > 15 {
				limit = 15
			}
			drows := make([][]string, 0, limit)
			for _, d := range rep.Decomposition[:limit] {
				details := ""
				if len(d.Concerns) > 0 {
					details = "concerns: " + strings.Join(d.Concerns, ", ")
				}
				if len(d.SymbolGroups) > 0 {
					if details != "" {
						details += " | "
					}
					details += "groups: " + strings.Join(d.SymbolGroups, ", ")
				}
				splits := strings.Join(d.SuggestedSplits, ", ")
				drows = append(drows, []string{
					fmt.Sprintf("%d", d.Score),
					fmt.Sprintf("%s (%dL)", d.File, d.Lines),
					details,
					splits,
				})
			}
			ui.out.StyledTable([]string{"Score", "File", "Coupling Signals", "Suggested Splits"}, drows)
		}
		verdict := ui.out.Badge("PASSED", "ok")
		if !rep.Summary.Passed {
			verdict = ui.out.Badge("FAILED", "critical")
		}
		meta := [][2]string{
			{"Status", verdict},
			{"Threshold", string(firstNonEmpty(string(rep.Summary.FailOn), "none"))},
			{"Duration", fmt.Sprintf("%dms", rep.DurationMS)},
		}
		if rep.ReportPath != "" {
			meta = append(meta, [2]string{"Report", rep.ReportPath})
		}
		if rep.LatestPath != "" {
			meta = append(meta, [2]string{"Latest", rep.LatestPath})
		}
		ui.out.Divider("Summary")
		ui.out.KeyValues(meta)
	}

	if !rep.Summary.Passed {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}
