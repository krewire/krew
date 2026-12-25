package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/krewire/krew/app/modules/audit"
	errs "pkg.krewire.com/go/core/errors"
)

// RegisterAudit registers flags for `krew audit`.
func RegisterAudit(fs *flag.FlagSet) {
	fs.Bool("json", false, "emit audit report or rules as JSON to stdout")
	fs.String("out", "", "custom JSON output file path (default: .krewire/audit/audit-<timestamp>.json + latest.json)")
	fs.Bool("no-write", false, "do not write JSON report files to .krewire/audit/")
	fs.String("fail-on", "high", "exit non-zero on findings at or above severity: critical, high, medium, low, info, none")
	fs.String("disable", "", "comma-separated rule IDs to skip")
	fs.String("category", "", "comma-separated categories to scan: security, dead-code, health")
}

// RunAudit executes `krew audit [run|rules|help] [target]`.
func RunAudit(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()

	sub := "run"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "run", "check", "rules", "help":
			sub = args[0]
			rest = args[1:]
		}
	}
	if sub == "help" || flagBool(fs, "help") {
		ui.out.Intro("krew audit — Code Health, Dead Code & Security Scanner")
		ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
			{"run", "Scan project and write JSON report to .krewire/audit/*.json (default)"},
			{"rules", "List all built-in security, dead-code, and health rules"},
		})
		return errs.ExitCodeSuccess
	}

	subFs := flag.NewFlagSet("audit "+sub, flag.ContinueOnError)
	RegisterAudit(subFs)
	if err := subFs.Parse(rest); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	asJSON := flagBool(subFs, "json") || flagBool(fs, "json")
	if sub == "rules" {
		rules := audit.Rules()
		if asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{"rules": rules})
			return errs.ExitCodeSuccess
		}
		ui.out.Intro("krew audit — Built-in Rules")
		rows := make([][]string, 0, len(rules))
		for _, r := range rules {
			rows = append(rows, []string{r.ID, string(r.Severity), string(r.Category), r.Title})
		}
		ui.out.Table([]string{"ID", "Severity", "Category", "Title"}, rows)
		return errs.ExitCodeSuccess
	}

	target := "."
	if subFs.NArg() > 0 {
		target = subFs.Arg(0)
	}
	failRaw := firstNonEmpty(flagValue(subFs, "fail-on"), flagValue(fs, "fail-on"), "high")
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
	for _, part := range strings.Split(firstNonEmpty(flagValue(subFs, "category"), flagValue(fs, "category")), ",") {
		if t := strings.ToLower(strings.TrimSpace(part)); t != "" {
			cats = append(cats, audit.Category(t))
		}
	}

	rep, err := audit.Run(target, audit.Options{
		Disable:    disable,
		Categories: cats,
		FailOn:     failOn,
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

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		ui.out.Intro("krew audit — Code Health & Security Report")
		ui.out.Table([]string{"Metric", "Count"}, [][]string{
			{"Files scanned", fmt.Sprintf("%d", rep.Summary.FilesScanned)},
			{"Packages scanned", fmt.Sprintf("%d", rep.Summary.PackagesScanned)},
			{"Critical", fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityCritical])},
			{"High", fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityHigh])},
			{"Medium", fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityMedium])},
			{"Low", fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityLow])},
			{"Info", fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityInfo])},
		})
		if len(rep.Findings) > 0 {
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
				rows = append(rows, []string{string(f.Severity), f.RuleID, loc, f.Message})
			}
			ui.out.Table([]string{"Severity", "Rule", "Location", "Message"}, rows)
			if len(rep.Findings) > limit {
				ui.out.Info(fmt.Sprintf("Showing %d of %d findings. Full report in %s", limit, len(rep.Findings), rep.ReportPath))
			}
		}
		if rep.ReportPath != "" {
			ui.out.Info("Report saved: " + rep.ReportPath)
		}
		if rep.LatestPath != "" {
			ui.out.Info("Latest link:  " + rep.LatestPath)
		}
		if rep.Summary.Passed {
			ui.out.Success("Audit passed.")
		} else {
			ui.err.Error(fmt.Sprintf("Audit failed (threshold: %s).", rep.Summary.FailOn))
		}
	}

	if !rep.Summary.Passed {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}
