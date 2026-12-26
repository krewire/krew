package commands

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	tui "github.com/krewire/ui/tui/core"
	"github.com/krewire/ui/tui/core/prompt"
	"github.com/krewire/ui/tui/term"
)

type goTestEvent struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Elapsed float64 `json:"Elapsed"`
	Output  string  `json:"Output"`
}

// testCaseSummary holds outcome and captured output for one top-level test.
type testCaseSummary struct {
	Package string  `json:"package"`
	Name    string  `json:"name"`
	Status  string  `json:"status"` // pass, fail, skip
	Elapsed float64 `json:"elapsed_s"`
	Output  string  `json:"output,omitempty"`
}

// testPackageSummary aggregates results for one Go package.
type testPackageSummary struct {
	Package  string  `json:"package"`
	Status   string  `json:"status"` // pass, fail, skip
	Passed   int     `json:"passed"`
	Failed   int     `json:"failed"`
	Skipped  int     `json:"skipped"`
	Elapsed  float64 `json:"elapsed_s"`
	Coverage string  `json:"coverage,omitempty"`
}

// testRunSummary summarizes a `go test -json` execution across all packages.
type testRunSummary struct {
	Passed      bool                 `json:"passed"`
	Packages    int                  `json:"packages"`
	TotalPassed int                  `json:"total_passed"`
	TotalFailed int                  `json:"total_failed"`
	TotalSkip   int                  `json:"total_skipped"`
	DurationMS  int64                `json:"duration_ms"`
	PkgResults  []testPackageSummary `json:"package_results"`
	Tests       []testCaseSummary    `json:"tests"`
	BuildErrors []string             `json:"build_errors,omitempty"`
}

var coverPctRe = regexp.MustCompile(`coverage:\s+([0-9]+(?:\.[0-9]+)?%)`)

func parseGoTestJSON(data []byte, durationMS int64, exitOK bool) testRunSummary {
	pkgMap := make(map[string]*testPackageSummary)
	testMap := make(map[string]*testCaseSummary)
	testBuf := make(map[string]*strings.Builder)
	var buildErrs []string

	getPkg := func(name string) *testPackageSummary {
		p, ok := pkgMap[name]
		if !ok {
			p = &testPackageSummary{Package: name, Status: "pass"}
			pkgMap[name] = p
		}
		return p
	}
	getTest := func(pkg, name string) *testCaseSummary {
		key := pkg + "::" + name
		tc, ok := testMap[key]
		if !ok {
			tc = &testCaseSummary{Package: pkg, Name: name, Status: "pass"}
			testMap[key] = tc
			testBuf[key] = &strings.Builder{}
		}
		return tc
	}

	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if line[0] != '{' {
			buildErrs = append(buildErrs, line)
			continue
		}
		var ev goTestEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Package == "" {
			continue
		}
		pkg := getPkg(ev.Package)

		if ev.Test != "" {
			isTop := !strings.Contains(ev.Test, "/")
			key := ev.Package + "::" + ev.Test
			if ev.Action == "output" {
				if isTop {
					tc := getTest(ev.Package, ev.Test)
					_ = tc
					testBuf[key].WriteString(ev.Output)
				} else {
					parent := ev.Test[:strings.IndexByte(ev.Test, '/')]
					pkey := ev.Package + "::" + parent
					getTest(ev.Package, parent)
					testBuf[pkey].WriteString(ev.Output)
				}
				continue
			}
			if !isTop {
				continue
			}
			tc := getTest(ev.Package, ev.Test)
			switch ev.Action {
			case "pass":
				tc.Status = "pass"
				tc.Elapsed = ev.Elapsed
			case "fail":
				tc.Status = "fail"
				tc.Elapsed = ev.Elapsed
			case "skip":
				tc.Status = "skip"
				tc.Elapsed = ev.Elapsed
			}
			continue
		}

		switch ev.Action {
		case "output":
			if m := coverPctRe.FindStringSubmatch(ev.Output); m != nil {
				pkg.Coverage = m[1]
			}
			if strings.Contains(ev.Output, "build failed") || strings.Contains(ev.Output, "FAIL\t") {
				if trimmed := strings.TrimSpace(ev.Output); trimmed != "" {
					buildErrs = append(buildErrs, trimmed)
				}
			}
		case "pass":
			pkg.Status = "pass"
			pkg.Elapsed = ev.Elapsed
		case "fail":
			pkg.Status = "fail"
			pkg.Elapsed = ev.Elapsed
		case "skip":
			if pkg.Status != "fail" {
				pkg.Status = "skip"
			}
			pkg.Elapsed = ev.Elapsed
		}
	}

	var tests []testCaseSummary
	totalPass, totalFail, totalSkip := 0, 0, 0
	for key, tc := range testMap {
		if b := testBuf[key]; b != nil && tc.Status == "fail" {
			tc.Output = strings.TrimSpace(b.String())
		}
		tests = append(tests, *tc)
		pkg := getPkg(tc.Package)
		switch tc.Status {
		case "pass":
			pkg.Passed++
			totalPass++
		case "fail":
			pkg.Failed++
			totalFail++
			pkg.Status = "fail"
		case "skip":
			pkg.Skipped++
			totalSkip++
		}
	}

	sort.Slice(tests, func(i, j int) bool {
		if tests[i].Status != tests[j].Status {
			if tests[i].Status == "fail" {
				return true
			}
			if tests[j].Status == "fail" {
				return false
			}
		}
		if tests[i].Package != tests[j].Package {
			return tests[i].Package < tests[j].Package
		}
		return tests[i].Name < tests[j].Name
	})

	pkgs := make([]testPackageSummary, 0, len(pkgMap))
	for _, p := range pkgMap {
		pkgs = append(pkgs, *p)
	}
	sort.Slice(pkgs, func(i, j int) bool {
		if pkgs[i].Status != pkgs[j].Status {
			if pkgs[i].Status == "fail" {
				return true
			}
			if pkgs[j].Status == "fail" {
				return false
			}
		}
		return pkgs[i].Package < pkgs[j].Package
	})

	passed := exitOK && totalFail == 0
	for _, p := range pkgs {
		if p.Status == "fail" {
			passed = false
			break
		}
	}

	return testRunSummary{
		Passed:      passed,
		Packages:    len(pkgs),
		TotalPassed: totalPass,
		TotalFailed: totalFail,
		TotalSkip:   totalSkip,
		DurationMS:  durationMS,
		PkgResults:  pkgs,
		Tests:       tests,
		BuildErrors: buildErrs,
	}
}

func shortPkgName(full string) string {
	parts := strings.Split(full, "/")
	if len(parts) > 3 {
		return strings.Join(parts[len(parts)-3:], "/")
	}
	return full
}

func renderTestSummary(sum testRunSummary, mode tui.OutputMode) {
	if mode == tui.ModeUI && term.IsTerminal(os.Stdin) && term.IsTerminal(os.Stdout) {
		if err := runTestUI(sum); err == nil {
			return
		}
	}
	switch mode {
	case tui.ModeJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(sum)
		return
	case tui.ModeAgent:
		status := "passed"
		if !sum.Passed {
			status = "failed"
		}
		fmt.Fprintf(os.Stdout, "test status=%s pkgs=%d pass=%d fail=%d skip=%d ms=%d\n",
			status, sum.Packages, sum.TotalPassed, sum.TotalFailed, sum.TotalSkip, sum.DurationMS)
		for _, tc := range sum.Tests {
			if tc.Status == "fail" {
				fmt.Fprintf(os.Stdout, "FAIL %s/%s %.2fs\n", shortPkgName(tc.Package), tc.Name, tc.Elapsed)
			}
		}
		for _, be := range sum.BuildErrors {
			fmt.Fprintf(os.Stdout, "BUILD_ERR %s\n", be)
		}
		return
	case tui.ModeCompact:
		status := "PASS"
		if !sum.Passed {
			status = "FAIL"
		}
		fmt.Fprintf(os.Stdout, "%s test (%d pkgs: %d pass, %d fail, %d skip, %dms)\n",
			status, sum.Packages, sum.TotalPassed, sum.TotalFailed, sum.TotalSkip, sum.DurationMS)
		for _, tc := range sum.Tests {
			if tc.Status == "fail" {
				fmt.Fprintf(os.Stdout, "  - %s/%s (%.2fs)\n", shortPkgName(tc.Package), tc.Name, tc.Elapsed)
			}
		}
		for _, be := range sum.BuildErrors {
			fmt.Fprintf(os.Stdout, "  - build error: %s\n", be)
		}
		return
	}

	tui.SetActiveOutputMode(mode)
	ui := newCmdTUI()
	ui.out.Intro("krew test — Test Suite Summary")
	ui.out.Cards([]prompt.Card{
		{Label: "Packages", Value: fmt.Sprintf("%d", sum.Packages), Color: term.ColorBrightCyan},
		{Label: "Passed", Value: fmt.Sprintf("%d", sum.TotalPassed), Color: term.ColorBrightGreen},
		{Label: "Failed", Value: fmt.Sprintf("%d", sum.TotalFailed), Color: term.ColorBrightRed},
		{Label: "Skipped", Value: fmt.Sprintf("%d", sum.TotalSkip), Color: term.ColorBrightYellow},
		{Label: "Duration", Value: fmt.Sprintf("%dms", sum.DurationMS), Color: term.ColorBrightBlue},
	})

	totalTests := sum.TotalPassed + sum.TotalFailed + sum.TotalSkip
	if totalTests > 0 && mode != tui.ModePlain {
		ui.out.Divider("Outcome Distribution")
		ui.out.BarChart([]prompt.BarRow{
			{Label: "PASS", Value: sum.TotalPassed, Total: totalTests, Color: term.ColorBrightGreen},
			{Label: "FAIL", Value: sum.TotalFailed, Total: totalTests, Color: term.ColorBrightRed},
			{Label: "SKIP", Value: sum.TotalSkip, Total: totalTests, Color: term.ColorBrightYellow},
		}, 28)
	}

	if len(sum.PkgResults) > 0 {
		ui.out.Divider("Packages")
		rows := make([][]string, 0, len(sum.PkgResults))
		for _, p := range sum.PkgResults {
			st := strings.ToUpper(p.Status)
			if mode != tui.ModePlain {
				kind := "ok"
				if p.Status == "fail" {
					kind = "critical"
				} else if p.Status == "skip" {
					kind = "medium"
				}
				st = ui.out.Badge(st, kind)
			}
			cov := p.Coverage
			if cov == "" {
				cov = "-"
			}
			rows = append(rows, []string{
				st,
				shortPkgName(p.Package),
				fmt.Sprintf("%d", p.Passed),
				fmt.Sprintf("%d", p.Failed),
				fmt.Sprintf("%d", p.Skipped),
				cov,
				fmt.Sprintf("%.2fs", p.Elapsed),
			})
		}
		ui.out.StyledTable([]string{"Status", "Package", "Pass", "Fail", "Skip", "Cover", "Time"}, rows)
	}

	for _, tc := range sum.Tests {
		if tc.Status != "fail" {
			continue
		}
		ui.out.Divider("FAIL: " + shortPkgName(tc.Package) + "." + tc.Name)
		if tc.Output != "" {
			lines := strings.Split(tc.Output, "\n")
			if len(lines) > 25 {
				lines = lines[:25]
				lines = append(lines, "... (truncated; rerun with --verbose or --ui for full output)")
			}
			fmt.Fprintln(os.Stderr, strings.Join(lines, "\n"))
		}
	}

	if len(sum.BuildErrors) > 0 && !sum.Passed {
		ui.out.Divider("Build Errors")
		for _, be := range sum.BuildErrors {
			ui.err.Error(be)
		}
	}

	verdict := "PASSED"
	if !sum.Passed {
		verdict = "FAILED"
	}
	if mode != tui.ModePlain {
		if sum.Passed {
			verdict = ui.out.Badge("PASSED", "ok")
		} else {
			verdict = ui.out.Badge("FAILED", "critical")
		}
	}
	ui.out.Divider("Verdict")
	ui.out.KeyValues([][2]string{
		{"Status", verdict},
		{"Total Tests", fmt.Sprintf("%d", totalTests)},
		{"Duration", fmt.Sprintf("%dms", sum.DurationMS)},
	})
}
