package commands

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/krewire/krew/app/modules/release"
	kiwver "github.com/krewire/krew/app/modules/version"
	tui "github.com/krewire/ui/tui/core"
	errs "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/version"
)

// RegisterCompat registers flags for `krew compat`.
func RegisterCompat(fs *flag.FlagSet) {
	fs.Bool("json", false, "emit compatibility, deprecation, and EOL report as JSON")
	fs.Bool("strict", false, "exit with non-zero status if deprecated or EOL versions are detected")
	fs.Bool("check-eol", true, "evaluate release lifecycle, deprecation, and End-of-Life status")
	fs.Bool("go", true, "verify Go toolchain compatibility")
	fs.Bool("deprecations", false, "list active API and template deprecation notices")
	fs.Bool("scan", false, "scan Go sources for deprecated API usages requiring migration")
	fs.String("target", "", "check compatibility and upgrade path against a target Krewire version")
}

// CompatModuleStatus summarizes a checked module's version and lifecycle state.
type CompatModuleStatus struct {
	Module    string                  `json:"module"`
	Version   string                  `json:"version"`
	Range     string                  `json:"range"`
	Lifecycle version.LifecycleReport `json:"lifecycle"`
	Requires  []string                `json:"requires,omitempty"`
}

// CompatMigrationFinding records a source location using a deprecated API.
type CompatMigrationFinding struct {
	ID          string `json:"id"`
	File        string `json:"file"`
	Line        int    `json:"line"`
	Snippet     string `json:"snippet"`
	Replacement string `json:"replacement"`
}

// CompatReportJSON is the structured JSON output of `krew compat --json`.
type CompatReportJSON struct {
	GoToolchain       string                      `json:"go_toolchain"`
	GoCompatible      bool                        `json:"go_compatible"`
	Target            string                      `json:"target,omitempty"`
	Modules           []CompatModuleStatus        `json:"modules"`
	Absent            []string                    `json:"absent,omitempty"`
	Issues            []version.CompatIssue       `json:"issues,omitempty"`
	Deprecations      []version.DeprecationNotice `json:"deprecations,omitempty"`
	MigrationFindings []CompatMigrationFinding    `json:"migration_findings,omitempty"`
}

// RunCompat validates version compatibility, deprecation, and EOL posture across
// the Krewire ecosystem.
func RunCompat(fs *flag.FlagSet) errs.ExitCode {
	strict := flagValue(fs, "strict") == "true"
	checkEOL := flagValue(fs, "check-eol") != "false"
	checkGo := flagValue(fs, "go") != "false"
	showDeprecations := flagValue(fs, "deprecations") == "true"
	scanMigrations := flagValue(fs, "scan") == "true"
	targetStr := strings.TrimSpace(flagValue(fs, "target"))

	ui := newCmdTUI()
	now := time.Now().UTC()

	actual := make(map[string]version.Version)
	reqs := make(map[string]map[string]version.Version)

	if root, err := release.FindWorkspaceRoot(); err == nil {
		wsActual, aerr := release.ReadEcosystemActualVersions(root)
		wsReqs, rerr := release.ReadEcosystemRequirements(root)
		if aerr != nil || rerr != nil {
			ui.err.Error(fmt.Sprintf("cannot read ecosystem versions in %s: %v", root, errors.Join(aerr, rerr)))
			return errs.ExitCodeFailure
		}
		for k, v := range wsActual {
			actual[k] = v
		}
		for k, v := range wsReqs {
			sub := make(map[string]version.Version, len(v))
			for sk, sv := range v {
				sub[sk] = sv
			}
			reqs[k] = sub
		}
	}

	if _, ok := actual["krewire"]; !ok {
		actual["krewire"] = version.CurrentVersion
	}
	if _, ok := actual["krew"]; !ok {
		actual["krew"] = kiwver.Version
	}

	krewireVer := actual["krewire"]
	if krewireVer.String() == "" {
		krewireVer = version.CurrentVersion
	}
	for _, sub := range []string{"model", "version", "testing", "hub", "kiw", "boost"} {
		if _, exists := actual[sub]; !exists {
			actual[sub] = krewireVer
		}
	}

	if _, ok := reqs["krew"]; !ok {
		reqs["krew"] = make(map[string]version.Version)
	}
	for k, v := range kiwver.EcosystemRequires {
		reqs["krew"][k] = v
	}

	var targetVer version.Version
	hasTarget := false
	if targetStr != "" {
		v, err := version.ParseVersion(targetStr)
		if err != nil {
			ui.err.Error(err.Error())
			return errs.ExitCodeUsage
		}
		targetVer = v
		hasTarget = true
	}

	issues := version.CheckCompatibilityReport(actual, reqs, now)
	if !checkEOL {
		filtered := issues[:0]
		for _, is := range issues {
			if is.Kind != "deprecated" && is.Kind != "eol" {
				filtered = append(filtered, is)
			}
		}
		issues = filtered
	}

	goOK := true
	goErr := error(nil)
	if checkGo {
		goErr = version.CheckGoToolchain(runtime.Version(), version.MinGoVersion)
		if goErr != nil {
			goOK = false
			issues = append(issues, version.CompatIssue{
				Consumer:    "go",
				Required:    version.MinGoVersion,
				Actual:      runtime.Version(),
				Severity:    "error",
				Kind:        "incompatible",
				Message:     goErr.Error(),
				UpgradeHint: fmt.Sprintf("Install Go >= %s", version.MinGoVersion),
			})
		}
	}

	var modNames, absent []string
	for _, m := range release.Modules {
		if _, ok := actual[m.Name]; ok {
			modNames = append(modNames, m.Name)
		} else {
			absent = append(absent, m.Name)
		}
	}
	sort.Strings(modNames)
	sort.Strings(absent)

	modStatuses := make([]CompatModuleStatus, 0, len(modNames))
	for _, name := range modNames {
		actVer := actual[name]
		depReqs := reqs[name]
		var parts []string
		var depKeys []string
		for k := range depReqs {
			depKeys = append(depKeys, k)
		}
		sort.Strings(depKeys)
		for _, k := range depKeys {
			parts = append(parts, fmt.Sprintf("%s@%s", k, depReqs[k]))
		}
		rep := version.EvaluateLifecycle(actVer, now)
		switch name {
		case "krew", "auth", "cloud", "dash", "course":
			rep.Status = version.StatusActive
			rep.Deprecated = false
			rep.EOL = false
			rep.EOLDate = ""
			rep.Reason = "Product/CLI release track"
		}
		modStatuses = append(modStatuses, CompatModuleStatus{
			Module:    name,
			Version:   actVer.String(),
			Range:     actVer.CompatibleRange(),
			Lifecycle: rep,
			Requires:  parts,
		})
	}

	deprecations := version.AllDeprecations()
	var findings []CompatMigrationFinding
	if scanMigrations {
		scanRoot, err := os.Getwd()
		if err != nil {
			scanRoot = "."
		}
		findings = scanDeprecatedGoUsages(scanRoot)
	}

	mode := resolveCmdOutputMode(fs)
	if mode == tui.ModeJSON {
		out := CompatReportJSON{
			GoToolchain:  runtime.Version(),
			GoCompatible: goOK,
			Target:       targetStr,
			Modules:      modStatuses,
			Absent:       absent,
			Issues:       issues,
		}
		if showDeprecations {
			out.Deprecations = deprecations
		}
		if scanMigrations {
			out.MigrationFindings = findings
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
	} else if mode == tui.ModeAgent || mode == tui.ModeCompact {
		fmt.Fprintf(os.Stdout, "compat go=%s go_ok=%t modules=%d issues=%d absent=%d\n",
			runtime.Version(), goOK, len(modStatuses), len(issues), len(absent))
		for _, is := range issues {
			fmt.Fprintf(os.Stdout, "%s %s\n", strings.ToUpper(is.Severity), is.Message)
		}
	} else {
		renderCompatTUI(ui, modStatuses, absent, issues, deprecations, showDeprecations, findings, scanMigrations, hasTarget, targetVer, krewireVer, goOK)
	}

	hasError := false
	hasWarning := false
	for _, is := range issues {
		if is.Severity == "error" {
			hasError = true
		} else if is.Severity == "warning" {
			hasWarning = true
		}
	}
	if hasError || (strict && hasWarning) {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func renderCompatTUI(
	ui cmdTUI,
	mods []CompatModuleStatus,
	absent []string,
	issues []version.CompatIssue,
	deprecations []version.DeprecationNotice,
	showDeprecations bool,
	findings []CompatMigrationFinding,
	scanMigrations bool,
	hasTarget bool,
	targetVer version.Version,
	krewireVer version.Version,
	goOK bool,
) {
	ui.out.Intro("krew compat — Ecosystem Compatibility, Deprecation & EOL")

	rows := make([][]string, 0, len(mods))
	for _, m := range mods {
		reqStr := "none"
		if len(m.Requires) > 0 {
			reqStr = strings.Join(m.Requires, ", ")
		}
		eolStr := "-"
		if m.Lifecycle.EOLDate != "" {
			eolStr = m.Lifecycle.EOLDate
		}
		rows = append(rows, []string{
			m.Module,
			m.Version,
			m.Range,
			string(m.Lifecycle.Status),
			eolStr,
			reqStr,
		})
	}
	if len(rows) > 0 {
		ui.out.Table([]string{"Module", "Version", "Compatible Range", "Lifecycle", "EOL Date", "Requires"}, rows)
	}

	if goOK {
		ui.out.Info(fmt.Sprintf("Go toolchain: %s (min %s)", runtime.Version(), version.MinGoVersion))
	}

	if hasTarget {
		if krewireVer.IsCompatible(targetVer) {
			ui.out.Success(fmt.Sprintf("Target %s is backwards-compatible with workspace core %s", targetVer, krewireVer))
		} else {
			ui.out.Warn(fmt.Sprintf("Target %s crosses compatibility boundary from %s (next breaking: %s)", targetVer, krewireVer, krewireVer.NextBreakingVersion()))
		}
	}

	for _, name := range absent {
		ui.out.Info(fmt.Sprintf("%s: not checked out in this workspace (skipped)", name))
	}

	for _, is := range issues {
		if is.Severity == "error" {
			ui.err.Error(is.Message)
		} else {
			ui.out.Warn(is.Message)
		}
		if is.UpgradeHint != "" {
			ui.out.Info("Upgrade: " + is.UpgradeHint)
		}
	}

	if showDeprecations && len(deprecations) > 0 {
		depRows := make([][]string, 0, len(deprecations))
		for _, d := range deprecations {
			depRows = append(depRows, []string{d.ID, d.Symbol, d.Since, d.RemovedIn, d.Replacement})
		}
		ui.out.Table([]string{"ID", "Deprecated", "Since", "Removed In", "Replacement"}, depRows)
	}

	if scanMigrations {
		if len(findings) == 0 {
			ui.out.Success("Migration scan: 0 deprecated API usages found.")
		} else {
			fRows := make([][]string, 0, len(findings))
			for _, f := range findings {
				fRows = append(fRows, []string{f.ID, fmt.Sprintf("%s:%d", f.File, f.Line), f.Snippet, f.Replacement})
			}
			ui.out.Table([]string{"ID", "Location", "Usage", "Migrate To"}, fRows)
			ui.out.Warn(fmt.Sprintf("Migration scan: %d deprecated usage(s) found.", len(findings)))
		}
	}

	if len(issues) == 0 {
		ui.out.Success(fmt.Sprintf("Checked %d ecosystem modules (and 6 core packages): all compatible and supported.", len(mods)))
	}
}

func scanDeprecatedGoUsages(root string) []CompatMigrationFinding {
	var findings []CompatMigrationFinding
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "dist" || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			rel = path
		}
		relSlash := filepath.ToSlash(rel)
		// Skip the canonical definitions themselves.
		if strings.HasSuffix(relSlash, "go/app/app.go") || relSlash == "app.go" ||
			strings.HasSuffix(relSlash, "go/app/core/provider.go") || relSlash == "core/provider.go" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		lines := strings.Split(string(raw), "\n")
		for idx, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			if strings.Contains(trimmed, "ProviderFunc{") || strings.Contains(trimmed, "ProviderFunc(") {
				findings = append(findings, CompatMigrationFinding{
					ID:          "APP-001",
					File:        relSlash,
					Line:        idx + 1,
					Snippet:     trimmed,
					Replacement: "app.AppProvider (Register, Boot, Routes)",
				})
			}
			if strings.Contains(trimmed, ".Route(func(") {
				findings = append(findings, CompatMigrationFinding{
					ID:          "APP-002",
					File:        relSlash,
					Line:        idx + 1,
					Snippet:     trimmed,
					Replacement: "routes/{web,api,mcp}.go + RegisterRoutes(...)",
				})
			}
		}
		return nil
	})
	return findings
}
