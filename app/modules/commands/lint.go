package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/krewire/ui/kiw"
	tui "github.com/krewire/ui/tui/core"
	"github.com/krewire/ui/tui/core/prompt"
	"github.com/krewire/ui/tui/term"
	errs "pkg.krewire.com/go/core/errors"
)

// RegisterLint registers flags for the `krew lint` command.
func RegisterLint(fs *flag.FlagSet) {
	tui.RegisterOutputFlags(fs)
	fs.Bool("go", true, "lint Go source files for formatting and authoring style")
	fs.Bool("kiw", true, "lint .kiw templates for syntax, balance, deprecations, and authoring style")
	fs.Bool("deprecated", true, "report deprecated .kiw template syntax ({{if}}, {{range}}, {#if}, {#each}, {#for})")
	fs.Bool("quality", true, "report .kiw authoring and accessibility style issues (alt, button type, duplicate id)")
	fs.Bool("strict", false, "exit with non-zero status on warnings")
}

// LintResult summarizes findings from `krew lint`.
type LintResult struct {
	FilesChecked    int              `json:"files_checked"`
	GoFilesChecked  int              `json:"go_files_checked"`
	KiwFilesChecked int              `json:"kiw_files_checked"`
	Errors          []kiw.Diagnostic `json:"errors,omitempty"`
	Warnings        []kiw.Diagnostic `json:"warnings,omitempty"`
}

// RunLint validates .go and .kiw code formatting, syntax, and authoring style.
// Security and architectural health checks (dead code, SRP) live in `krew audit`.
func RunLint(fs *flag.FlagSet) errs.ExitCode {
	mode := resolveCmdOutputMode(fs, nil)
	tui.SetActiveOutputMode(mode)

	checkGo := flagValue(fs, "go") != "false"
	checkKiw := flagValue(fs, "kiw") != "false"
	checkDeprecated := flagValue(fs, "deprecated") != "false"
	checkQuality := flagValue(fs, "quality") != "false"
	strict := flagValue(fs, "strict") == "true"

	roots := fs.Args()
	if len(roots) == 0 {
		roots = []string{"."}
	}

	var res LintResult
	if checkKiw {
		kiwRes, err := lintKiwRootsOpts(roots, checkDeprecated, checkQuality)
		if err != nil {
			fmt.Fprintln(os.Stderr, "krew lint:", err)
			return errs.ExitCodeUsage
		}
		res.KiwFilesChecked = kiwRes.FilesChecked
		res.FilesChecked += kiwRes.FilesChecked
		res.Errors = append(res.Errors, kiwRes.Errors...)
		res.Warnings = append(res.Warnings, kiwRes.Warnings...)
	}
	if checkGo {
		goCount, goErrs, goWarns, err := lintGoRoots(roots)
		if err != nil {
			fmt.Fprintln(os.Stderr, "krew lint:", err)
			return errs.ExitCodeUsage
		}
		res.GoFilesChecked = goCount
		res.FilesChecked += goCount
		res.Errors = append(res.Errors, goErrs...)
		res.Warnings = append(res.Warnings, goWarns...)
	}

	switch mode {
	case tui.ModeJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	case tui.ModeAgent:
		status := "passed"
		if len(res.Errors) > 0 || (strict && len(res.Warnings) > 0) {
			status = "failed"
		}
		fmt.Fprintf(os.Stdout, "lint status=%s files=%d go=%d kiw=%d errors=%d warnings=%d\n",
			status, res.FilesChecked, res.GoFilesChecked, res.KiwFilesChecked, len(res.Errors), len(res.Warnings))
		for _, d := range res.Errors {
			fmt.Fprintf(os.Stdout, "ERROR %s:%d:%d %s\n", d.File, d.Line, d.Col, d.Message)
		}
		for _, d := range res.Warnings {
			fmt.Fprintf(os.Stdout, "WARN %s:%d:%d %s\n", d.File, d.Line, d.Col, d.Message)
		}
	case tui.ModeCompact:
		status := "PASS"
		if len(res.Errors) > 0 || (strict && len(res.Warnings) > 0) {
			status = "FAIL"
		}
		fmt.Fprintf(os.Stdout, "%s lint (%d files, %d errors, %d warnings)\n",
			status, res.FilesChecked, len(res.Errors), len(res.Warnings))
		for _, d := range res.Errors {
			fmt.Fprintf(os.Stdout, "  - err %s:%d:%d %s\n", d.File, d.Line, d.Col, d.Message)
		}
		for _, d := range res.Warnings {
			fmt.Fprintf(os.Stdout, "  - warn %s:%d:%d %s\n", d.File, d.Line, d.Col, d.Message)
		}
	default:
		renderLintTUI(res, mode)
	}

	if len(res.Errors) > 0 || (strict && len(res.Warnings) > 0) {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func renderLintTUI(res LintResult, mode tui.OutputMode) {
	ui := newCmdTUI()
	ui.out.Intro("krew lint — Go & .kiw Format and Style Checker")
	ui.out.Cards([]prompt.Card{
		{Label: "Files", Value: fmt.Sprintf("%d", res.FilesChecked), Color: term.ColorBrightCyan},
		{Label: "Go", Value: fmt.Sprintf("%d", res.GoFilesChecked), Color: term.ColorBrightBlue},
		{Label: ".kiw", Value: fmt.Sprintf("%d", res.KiwFilesChecked), Color: term.ColorBrightCyan},
		{Label: "Errors", Value: fmt.Sprintf("%d", len(res.Errors)), Color: term.ColorBrightRed},
		{Label: "Warnings", Value: fmt.Sprintf("%d", len(res.Warnings)), Color: term.ColorBrightYellow},
	})

	if len(res.Errors) > 0 || len(res.Warnings) > 0 {
		limit := 40
		rows := make([][]string, 0, min(limit, len(res.Errors)+len(res.Warnings)))
		addRows := func(level string, list []kiw.Diagnostic) {
			for _, d := range list {
				if len(rows) >= limit {
					return
				}
				lbl := level
				if mode != tui.ModePlain && mode != tui.ModeAgent && mode != tui.ModeCompact {
					badgeKind := "medium"
					if level == "ERROR" {
						badgeKind = "critical"
					}
					lbl = ui.out.Badge(level, badgeKind)
				}
				loc := fmt.Sprintf("%s:%d:%d", d.File, d.Line, d.Col)
				rows = append(rows, []string{lbl, loc, d.Message})
			}
		}
		addRows("ERROR", res.Errors)
		addRows("WARN", res.Warnings)
		ui.out.Divider("Diagnostics")
		ui.out.StyledTable([]string{"Level", "Location", "Message"}, rows)
		if total := len(res.Errors) + len(res.Warnings); total > limit {
			ui.out.Info(fmt.Sprintf("Showing %d of %d diagnostics. Use --json for full output.", limit, total))
		}
	}

	if len(res.Errors) == 0 && len(res.Warnings) == 0 {
		ui.out.Success("All .go and .kiw files pass formatting and style checks.")
	}
}

func lintKiwRoots(roots []string, checkDeprecated bool) (LintResult, error) {
	return lintKiwRootsOpts(roots, checkDeprecated, true)
}

func lintKiwRootsOpts(roots []string, checkDeprecated, checkQuality bool) (LintResult, error) {
	var res LintResult
	var files []string
	seen := make(map[string]bool)

	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil {
			return res, err
		}
		if !info.IsDir() {
			if strings.HasSuffix(root, ".kiw") && !seen[root] {
				seen[root] = true
				files = append(files, root)
			}
			continue
		}
		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if d.IsDir() {
				switch d.Name() {
				case ".git", "node_modules", ".krewire", "vendor", "testdata", "data":
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(d.Name(), ".kiw") && !seen[p] {
				seen[p] = true
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return res, err
		}
	}

	sort.Strings(files)
	res.FilesChecked = len(files)
	res.KiwFilesChecked = len(files)
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if err != nil {
			return res, err
		}
		src := string(raw)
		res.Errors = append(res.Errors, kiw.Lint(p, src)...)
		if checkDeprecated {
			res.Warnings = append(res.Warnings, kiw.LintDeprecations(p, src)...)
		}
		if checkQuality {
			res.Warnings = append(res.Warnings, kiw.LintQuality(p, src)...)
			res.Warnings = append(res.Warnings, lintKiwNaming(p)...)
		}
	}
	return res, nil
}

var (
	kiwPascalRe = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)
	kiwKebabRe  = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
)

// lintKiwNaming enforces the canonical .kiw filename convention:
//   - components/, layouts/, templates/: PascalCase (e.g. Button.kiw, App.kiw)
//   - pages/: kebab-case (e.g. index.kiw, device-login.kiw)
func lintKiwNaming(p string) []kiw.Diagnostic {
	dir := filepath.Base(filepath.Dir(p))
	stem := strings.TrimSuffix(filepath.Base(p), ".kiw")
	switch dir {
	case "components", "layouts", "templates":
		if !kiwPascalRe.MatchString(stem) {
			return []kiw.Diagnostic{{
				File:    p,
				Line:    1,
				Col:     1,
				Message: fmt.Sprintf("KIW-NAME-001: %s/%s.kiw must use PascalCase", dir, stem),
				Hint:    fmt.Sprintf("rename %s.kiw to PascalCase (e.g. Button.kiw, App.kiw) because %s/ defines reusable symbol names", stem, dir),
			}}
		}
	case "pages":
		if !kiwKebabRe.MatchString(stem) {
			return []kiw.Diagnostic{{
				File:    p,
				Line:    1,
				Col:     1,
				Message: fmt.Sprintf("KIW-NAME-002: pages/%s.kiw must use kebab-case", stem),
				Hint:    fmt.Sprintf("rename %s.kiw to kebab-case (e.g. index.kiw, device-login.kiw) because pages/ maps to URL routes", stem),
			}}
		}
	}
	return nil
}
