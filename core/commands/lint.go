package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	errs "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/tui/core/prompt"
	"pkg.krewire.com/go/tui/term"
	"pkg.krewire.com/go/ui/kiw"
)

// RegisterLint registers flags for the `krew lint` command.
func RegisterLint(fs *flag.FlagSet) {
	fs.Bool("deprecated", true, "report deprecated .kiw template syntax ({{if}}, {{range}}, {#if}, {#each})")
	fs.Bool("strict", false, "exit with non-zero status on deprecation warnings")
	fs.Bool("json", false, "emit diagnostics as JSON")
}

// LintResult summarizes findings from `krew lint`.
type LintResult struct {
	FilesChecked int              `json:"files_checked"`
	Errors       []kiw.Diagnostic `json:"errors,omitempty"`
	Warnings     []kiw.Diagnostic `json:"warnings,omitempty"`
}

// RunLint validates .kiw templates for syntax errors and deprecated directives.
func RunLint(fs *flag.FlagSet) errs.ExitCode {
	checkDeprecated := flagValue(fs, "deprecated") != "false"
	strict := flagValue(fs, "strict") == "true"
	asJSON := flagValue(fs, "json") == "true"

	roots := fs.Args()
	if len(roots) == 0 {
		roots = []string{"."}
	}

	res, err := lintKiwRoots(roots, checkDeprecated)
	if err != nil {
		fmt.Fprintln(os.Stderr, "krew lint:", err)
		return errs.ExitCodeUsage
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else {
		renderLintTUI(res)
	}

	if len(res.Errors) > 0 || (strict && len(res.Warnings) > 0) {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func renderLintTUI(res LintResult) {
	tm := term.NewTerminalFor(os.Stdout)
	p := &prompt.IO{
		In:   os.Stdin,
		Out:  os.Stdout,
		Term: tm,
	}

	badgeErr := tm.Paint("[ ERROR ]", term.ColorRed, []term.Style{term.StyleBold})
	badgeWarn := tm.Paint("[ WARN  ]", term.ColorYellow, []term.Style{term.StyleBold})
	badgePass := tm.Paint("[ PASS  ]", term.ColorGreen, []term.Style{term.StyleBold})
	infoText := func(s string) string { return tm.Paint(s, term.ColorCyan, nil) }
	dimText := func(s string) string { return tm.Paint(s, term.ColorDefault, []term.Style{term.StyleDim}) }

	p.Intro("krew lint — .kiw Template & Deprecation Checker")

	for _, d := range res.Errors {
		loc := fmt.Sprintf("%s:%d:%d", d.File, d.Line, d.Col)
		fmt.Fprintf(os.Stderr, "%s  %s %s\n", badgeErr, infoText(loc), tm.Paint(d.Message, term.ColorRed, nil))
		if d.Hint != "" {
			fmt.Fprintf(os.Stderr, "           %s %s\n", dimText("↳ Hint:"), d.Hint)
		}
	}
	for _, d := range res.Warnings {
		loc := fmt.Sprintf("%s:%d:%d", d.File, d.Line, d.Col)
		fmt.Printf("%s  %s %s\n", badgeWarn, infoText(loc), tm.Paint(d.Message, term.ColorYellow, nil))
		if d.Hint != "" {
			fmt.Printf("           %s %s\n", dimText("↳ Hint:"), d.Hint)
		}
	}

	p.Table(
		[]string{"Files Checked", "Errors", "Warnings"},
		[][]string{{
			fmt.Sprintf("%d", res.FilesChecked),
			fmt.Sprintf("%d", len(res.Errors)),
			fmt.Sprintf("%d", len(res.Warnings)),
		}},
	)

	if len(res.Errors) == 0 && len(res.Warnings) == 0 {
		p.Outro(fmt.Sprintf("%s %s", badgePass, infoText("All .kiw templates are clean.")))
	}
}

func lintKiwRoots(roots []string, checkDeprecated bool) (LintResult, error) {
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
				case ".git", "node_modules", ".krewire", "vendor":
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
	}
	return res, nil
}
