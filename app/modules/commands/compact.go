package commands

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

// RegisterCompact registers flags for the compact command.
func RegisterCompact(fs *flag.FlagSet) {
	fs.String("dir", ".", "working directory for the subcommand")
}

// RunCompact executes token-efficient wrappers around common dev commands.
// Supported subcommands: go-test, go-vet, git-status, git-diff, map, slice, guard, stats, run.
func RunCompact(fs *flag.FlagSet) errs.ExitCode {
	args := fs.Args()
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: krew compact <go-test|go-vet|git-status|git-diff|map|slice|guard|stats|run> [args...]")
		return errs.ExitCodeFailure
	}
	dir := "."
	if f := fs.Lookup("dir"); f != nil && f.Value.String() != "" {
		dir = f.Value.String()
	}
	sub := args[0]
	rest := args[1:]

	switch sub {
	case "go-test":
		return runCompactGoTest(dir, rest)
	case "go-vet":
		return runCompactGoVet(dir, rest)
	case "git-status":
		return runCompactGitStatus(dir, rest)
	case "git-diff":
		return runCompactGitDiff(dir, rest)
	case "map":
		target := dir
		if len(rest) > 0 {
			target = rest[0]
		}
		fmt.Print(formatCompactMap(target))
		return errs.ExitCodeSuccess
	case "slice":
		return runCompactSlice(rest)
	case "guard":
		raw, _ := io.ReadAll(os.Stdin)
		for _, tip := range evaluateCompactGuard(raw) {
			fmt.Fprintln(os.Stderr, tip)
		}
		return errs.ExitCodeSuccess
	case "stats":
		target := dir
		if len(rest) > 0 {
			target = rest[0]
		}
		fmt.Print(formatCompactStats(target))
		return errs.ExitCodeSuccess
	case "run":
		if len(rest) > 0 && rest[0] == "--" {
			rest = rest[1:]
		}
		return runCompactGeneric(dir, rest)
	default:
		fmt.Fprintf(os.Stderr, "krew compact: unknown subcommand %q\n", sub)
		return errs.ExitCodeFailure
	}
}

func runExecCapture(dir string, name string, args ...string) (string, int) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	if err == nil {
		return buf.String(), 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return buf.String(), ee.ExitCode()
	}
	return buf.String() + err.Error() + "\n", 1
}

func formatCompactGoTest(out string, exitCode int) string {
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	if exitCode == 0 {
		okCount, cachedCount := 0, 0
		for _, line := range lines {
			if strings.HasPrefix(line, "ok ") {
				okCount++
				if strings.Contains(line, "(cached)") {
					cachedCount++
				}
			}
		}
		return fmt.Sprintf("PASS: %d ok, %d cached\n", okCount, cachedCount)
	}
	var fails []string
	for _, line := range lines {
		if strings.HasPrefix(line, "FAIL") || strings.HasPrefix(line, "--- FAIL") || strings.Contains(line, "Error") || strings.Contains(line, "panic:") {
			fails = append(fails, truncateLine(line, 180))
		}
	}
	if len(fails) == 0 {
		for _, line := range lines {
			if strings.TrimSpace(line) != "" {
				fails = append(fails, truncateLine(line, 180))
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "FAIL (exit %d):\n", exitCode)
	limit := len(fails)
	if limit > 40 {
		limit = 40
	}
	for _, line := range fails[:limit] {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if len(fails) > 40 {
		fmt.Fprintf(&b, "... [%d lines omitted] ...\n", len(fails)-40)
	}
	return b.String()
}

func runCompactGoTest(dir string, extra []string) errs.ExitCode {
	args := []string{"test"}
	if len(extra) == 0 {
		args = append(args, "./...")
	} else {
		args = append(args, extra...)
	}
	out, code := runExecCapture(dir, "go", args...)
	fmt.Print(formatCompactGoTest(out, code))
	if code != 0 {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func runCompactGoVet(dir string, extra []string) errs.ExitCode {
	args := []string{"vet"}
	if len(extra) == 0 {
		args = append(args, "./...")
	} else {
		args = append(args, extra...)
	}
	out, code := runExecCapture(dir, "go", args...)
	if code == 0 {
		fmt.Println("VET: OK")
		return errs.ExitCodeSuccess
	}
	lines := nonEmptyLines(out)
	fmt.Printf("VET FAIL (exit %d):\n", code)
	printCapped(lines, 30, 180)
	return errs.ExitCodeFailure
}

func runCompactGitStatus(dir string, extra []string) errs.ExitCode {
	args := append([]string{"status", "-sb"}, extra...)
	out, code := runExecCapture(dir, "git", args...)
	if code != 0 {
		fmt.Print(out)
		return errs.ExitCodeFailure
	}
	lines := nonEmptyLines(out)
	printCapped(lines, 30, 140)
	return errs.ExitCodeSuccess
}

func runCompactGitDiff(dir string, extra []string) errs.ExitCode {
	statArgs := append([]string{"diff", "--stat"}, extra...)
	statOut, code := runExecCapture(dir, "git", statArgs...)
	if code != 0 {
		fmt.Print(statOut)
		return errs.ExitCodeFailure
	}
	statOut = strings.TrimSpace(statOut)
	if statOut == "" {
		fmt.Println("No unstaged changes.")
		return errs.ExitCodeSuccess
	}
	fmt.Println(statOut)
	diffArgs := append([]string{"diff"}, extra...)
	diffOut, _ := runExecCapture(dir, "git", diffArgs...)
	printCapped(strings.Split(strings.ReplaceAll(diffOut, "\r\n", "\n"), "\n"), 30, 180)
	return errs.ExitCodeSuccess
}

var compactSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	".krewire":     true,
	"dist":         true,
	"build":        true,
	"vendor":       true,
	"testdata":     true,
	"target":       true,
	"__pycache__":  true,
}

func formatCompactMap(root string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	var entries []string
	_ = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != abs && compactSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		return nil
	})
	_ = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if p != abs && compactSkipDirs[d.Name()] {
			return filepath.SkipDir
		}
		dirEntries, readErr := os.ReadDir(p)
		if readErr != nil {
			return nil
		}
		rel, err := filepath.Rel(abs, p)
		if err != nil || rel == "" {
			rel = "."
		}
		rel = filepath.ToSlash(rel)
		goCount := 0
		var kiwFiles []string
		for _, de := range dirEntries {
			if de.IsDir() {
				continue
			}
			name := de.Name()
			if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
				goCount++
			} else if strings.HasSuffix(name, ".kiw") {
				kiwFiles = append(kiwFiles, name)
			}
		}
		if goCount > 0 {
			if filepath.Base(filepath.Dir(p)) == "cmd" {
				entries = append(entries, fmt.Sprintf("cmd  %s (%d go)", rel, goCount))
			} else {
				entries = append(entries, fmt.Sprintf("go   %s (%d go)", rel, goCount))
			}
		}
		if len(kiwFiles) > 0 {
			sort.Strings(kiwFiles)
			sample := strings.Join(kiwFiles[:minInt(len(kiwFiles), 4)], ",")
			if len(kiwFiles) > 4 {
				sample += fmt.Sprintf(",+%d", len(kiwFiles)-4)
			}
			entries = append(entries, fmt.Sprintf("kiw  %s [%s]", rel, sample))
		}
		return nil
	})
	if len(entries) == 0 {
		return fmt.Sprintf("No Go/KIW packages found in %s\n", abs)
	}
	var b strings.Builder
	limit := minInt(len(entries), 60)
	for _, e := range entries[:limit] {
		b.WriteString(truncateLine(e, 140))
		b.WriteByte('\n')
	}
	if len(entries) > 60 {
		fmt.Fprintf(&b, "... [%d entries omitted] ...\n", len(entries)-60)
	}
	return b.String()
}

func runCompactSlice(args []string) errs.ExitCode {
	if len(args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: krew compact slice <file> <start> <end>")
		return errs.ExitCodeFailure
	}
	start, err1 := strconv.Atoi(args[1])
	end, err2 := strconv.Atoi(args[2])
	if err1 != nil || err2 != nil || start < 1 || end < start {
		fmt.Fprintln(os.Stderr, "krew compact slice: start and end must be valid positive integers with end >= start")
		return errs.ExitCodeFailure
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew compact slice: %v\n", err)
		return errs.ExitCodeFailure
	}
	fmt.Print(formatCompactSlice(string(data), start, end))
	return errs.ExitCodeSuccess
}

func formatCompactSlice(content string, start, end int) string {
	if end-start+1 > 120 {
		end = start + 119
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var b strings.Builder
	for i := start; i <= end && i <= len(lines); i++ {
		fmt.Fprintf(&b, "%4d: %s\n", i, lines[i-1])
	}
	return b.String()
}

var (
	reGoTestV    = regexp.MustCompile(`\bgo\s+test\b[^|;&]*\s-v\b`)
	reGitLog     = regexp.MustCompile(`\bgit\s+log\b`)
	reGitLogLim  = regexp.MustCompile(`(-n\s*\d+|--oneline|-\d+)`)
	reDockerBld  = regexp.MustCompile(`\bdocker\s+build\b`)
	reFindCmd    = regexp.MustCompile(`\bfind\b`)
	reBareCat    = regexp.MustCompile(`(^|[;&|]\s*)cat\s+`)
	reCatPiped   = regexp.MustCompile(`\|\s*(head|tail|wc|grep|rg)\b`)
	reGitDiffCmd = regexp.MustCompile(`\bgit\s+diff\b`)
)

func evaluateCompactGuard(raw []byte) []string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	cmd := ""
	for _, key := range []string{"tool_input", "input"} {
		if v, ok := payload[key]; ok {
			switch t := v.(type) {
			case map[string]any:
				if c, ok := t["CommandLine"].(string); ok && c != "" {
					cmd = c
				} else if c, ok := t["command"].(string); ok && c != "" {
					cmd = c
				}
			case string:
				cmd = t
			}
			if cmd != "" {
				break
			}
		}
	}
	if cmd == "" {
		return nil
	}
	var tips []string
	if reGoTestV.MatchString(cmd) && !strings.Contains(cmd, "-run") {
		tips = append(tips, "Tip: use `krew compact go-test` instead of `go test -v` to save tokens.")
	}
	if reGitLog.MatchString(cmd) && !reGitLogLim.MatchString(cmd) {
		tips = append(tips, "Tip: add `-n <limit> --oneline` to `git log` to save tokens.")
	}
	if reDockerBld.MatchString(cmd) && !strings.Contains(cmd, "--quiet") && !strings.Contains(cmd, " -q") {
		tips = append(tips, "Tip: add `--quiet` to `docker build` to reduce log noise.")
	}
	if reFindCmd.MatchString(cmd) && !strings.Contains(cmd, "-maxdepth") {
		tips = append(tips, "Tip: add `-maxdepth` or use `krew compact map` / `rg --files` to save tokens.")
	}
	if reBareCat.MatchString(cmd) && !reCatPiped.MatchString(cmd) {
		tips = append(tips, "Tip: use `read_file` with StartLine/EndLine or `krew compact slice` to save tokens.")
	}
	if reGitDiffCmd.MatchString(cmd) && !strings.Contains(cmd, "--stat") && !strings.Contains(cmd, "--name-only") {
		tips = append(tips, "Tip: use `krew compact git-diff` to keep diff output compact.")
	}
	return tips
}

func formatCompactStats(dir string) string {
	var b strings.Builder
	agentsPath := filepath.Join(dir, "AGENTS.md")
	if data, err := os.ReadFile(agentsPath); err == nil {
		lines := bytes.Count(data, []byte{'\n'})
		if len(data) > 0 && data[len(data)-1] != '\n' {
			lines++
		}
		fmt.Fprintf(&b, "AGENTS.md: %d bytes, %d lines\n", len(data), lines)
	} else {
		fmt.Fprintln(&b, "AGENTS.md: missing")
	}
	skills, _ := filepath.Glob(filepath.Join(dir, ".agents", "skills", "*", "SKILL.md"))
	hooksCount := 0
	if data, err := os.ReadFile(filepath.Join(dir, ".agents", "hooks.json")); err == nil {
		var m map[string]any
		if json.Unmarshal(data, &m) == nil {
			hooksCount = len(m)
		}
	}
	fmt.Fprintf(&b, ".agents/: %d skills, %d hooks\n", len(skills), hooksCount)
	if _, err := os.Stat(filepath.Join(dir, "llms.txt")); err == nil {
		fmt.Fprintln(&b, "llms.txt: present")
	} else {
		fmt.Fprintln(&b, "llms.txt: missing")
	}
	return b.String()
}

func runCompactGeneric(dir string, cmdArgs []string) errs.ExitCode {
	if len(cmdArgs) == 0 {
		fmt.Fprintln(os.Stderr, "usage: krew compact run -- <command...>")
		return errs.ExitCodeFailure
	}
	out, code := runExecCapture(dir, cmdArgs[0], cmdArgs[1:]...)
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(out, "\r\n", "\n"), "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		if code != 0 {
			return errs.ExitCodeFailure
		}
		return errs.ExitCodeSuccess
	}
	if len(lines) <= 40 {
		for _, line := range lines {
			fmt.Println(line)
		}
	} else {
		for _, line := range lines[:15] {
			fmt.Println(line)
		}
		fmt.Printf("... [%d lines omitted] ...\n", len(lines)-30)
		for _, line := range lines[len(lines)-15:] {
			fmt.Println(line)
		}
	}
	if code != 0 {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func truncateLine(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func printCapped(lines []string, limit, maxLen int) {
	n := minInt(len(lines), limit)
	for _, line := range lines[:n] {
		fmt.Println(truncateLine(line, maxLen))
	}
	if len(lines) > limit {
		fmt.Printf("... [%d lines omitted] ...\n", len(lines)-limit)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
