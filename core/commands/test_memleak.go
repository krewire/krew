package commands

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

const (
	defaultMemleakRuns           = 5
	defaultMemleakThresholdBytes = 1 << 20 // 1 MiB
)

// MemleakOptions configures differential heap-growth detection for `krew test --memleak`.
type MemleakOptions struct {
	Enabled        bool
	Runs           int
	ThresholdBytes int64
	Filter         string
	Verbose        bool
}

// MemleakResult records baseline vs repeated inuse_space for a tested Go package.
type MemleakResult struct {
	Package     string
	BaseBytes   int64
	RepeatBytes int64
	DeltaBytes  int64
	Leaked      bool
	TopSummary  string
}

func resolveMemleakOptions(fs *flag.FlagSet, filter string, verbose bool) (MemleakOptions, error) {
	opts := MemleakOptions{
		Runs:           defaultMemleakRuns,
		ThresholdBytes: defaultMemleakThresholdBytes,
		Filter:         filter,
		Verbose:        verbose,
	}
	if fs == nil {
		return opts, nil
	}
	opts.Enabled = flagBool(fs, "memleak")
	if runs := flagInt(fs, "memleak-runs"); runs > 0 {
		opts.Runs = runs
	}
	if opts.Runs < 2 {
		return opts, errs.UsageError("--memleak-runs must be at least 2")
	}
	if rawThresh := strings.TrimSpace(flagValue(fs, "memleak-threshold")); rawThresh != "" {
		b, err := parseByteSize(rawThresh)
		if err != nil {
			return opts, errs.UsageError(fmt.Sprintf("invalid --memleak-threshold %q: %v", rawThresh, err))
		}
		opts.ThresholdBytes = b
	}
	return opts, nil
}

// runTestMemleak runs differential heap profiling per package (count=1 vs count=N)
// and fails if retained inuse_space grows beyond opts.ThresholdBytes.
func runTestMemleak(dir string, pkgs []string, opts MemleakOptions, env []string, stdout, stderr io.Writer) errs.ExitCode {
	resolved, err := listGoPackages(dir, pkgs, env)
	if err != nil {
		fmt.Fprintf(stderr, "krew test --memleak: %v\n", err)
		return errs.ExitCodeFailure
	}
	if len(resolved) == 0 {
		fmt.Fprintln(stdout, "krew test --memleak: no packages matched")
		return errs.ExitCodeSuccess
	}

	tmpDir, err := os.MkdirTemp("", "krew-memleak-*")
	if err != nil {
		fmt.Fprintf(stderr, "krew test --memleak: %v\n", err)
		return errs.ExitCodeFailure
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	leakedCount := 0
	for i, pkg := range resolved {
		res, code := checkPackageMemleak(dir, pkg, i, tmpDir, opts, env, stdout, stderr)
		if code != errs.ExitCodeSuccess {
			return code
		}
		if res.BaseBytes == 0 && res.RepeatBytes == 0 {
			continue
		}
		if res.Leaked {
			leakedCount++
			fmt.Fprintf(stderr, "LEAK  %s  baseline=%s  repeat(x%d)=%s  delta=+%s (threshold=%s)\n",
				res.Package, formatBytes(res.BaseBytes), opts.Runs, formatBytes(res.RepeatBytes),
				formatBytes(res.DeltaBytes), formatBytes(opts.ThresholdBytes))
			if res.TopSummary != "" {
				fmt.Fprintln(stderr, res.TopSummary)
			}
		} else {
			fmt.Fprintf(stdout, "OK    %s  baseline=%s  repeat(x%d)=%s  delta=%s\n",
				res.Package, formatBytes(res.BaseBytes), opts.Runs, formatBytes(res.RepeatBytes),
				formatSignedBytes(res.DeltaBytes))
		}
	}

	if leakedCount > 0 {
		fmt.Fprintf(stderr, "krew test --memleak: detected potential memory leak in %d package(s)\n", leakedCount)
		return errs.ExitCodeFailure
	}
	fmt.Fprintf(stdout, "krew test --memleak: 0 leaks detected across %d package(s)\n", len(resolved))
	return errs.ExitCodeSuccess
}

func checkPackageMemleak(dir, pkg string, idx int, tmpDir string, opts MemleakOptions, env []string, stdout, stderr io.Writer) (MemleakResult, errs.ExitCode) {
	baseProf := filepath.Join(tmpDir, fmt.Sprintf("base_%d.prof", idx))
	repeatProf := filepath.Join(tmpDir, fmt.Sprintf("repeat_%d.prof", idx))

	if code := runProfiledTest(dir, pkg, 1, baseProf, opts, env, stdout, stderr); code != errs.ExitCodeSuccess {
		return MemleakResult{}, code
	}
	if _, err := os.Stat(baseProf); os.IsNotExist(err) {
		// Package has no test files; skip cleanly.
		return MemleakResult{Package: pkg}, errs.ExitCodeSuccess
	}

	if code := runProfiledTest(dir, pkg, opts.Runs, repeatProf, opts, env, stdout, stderr); code != errs.ExitCodeSuccess {
		return MemleakResult{}, code
	}

	baseBytes, _, err := inspectPprofInuse(dir, baseProf, env)
	if err != nil {
		fmt.Fprintf(stderr, "krew test --memleak: pprof baseline %s: %v\n", pkg, err)
		return MemleakResult{}, errs.ExitCodeFailure
	}
	repeatBytes, topOut, err := inspectPprofInuse(dir, repeatProf, env)
	if err != nil {
		fmt.Fprintf(stderr, "krew test --memleak: pprof repeat %s: %v\n", pkg, err)
		return MemleakResult{}, errs.ExitCodeFailure
	}

	delta := repeatBytes - baseBytes
	return MemleakResult{
		Package:     pkg,
		BaseBytes:   baseBytes,
		RepeatBytes: repeatBytes,
		DeltaBytes:  delta,
		Leaked:      delta > opts.ThresholdBytes,
		TopSummary:  topOut,
	}, errs.ExitCodeSuccess
}

func runProfiledTest(dir, pkg string, count int, profPath string, opts MemleakOptions, env []string, stdout, stderr io.Writer) errs.ExitCode {
	args := []string{"test", fmt.Sprintf("-count=%d", count), "-memprofile=" + profPath}
	if opts.Verbose {
		args = append(args, "-v")
	}
	if opts.Filter != "" && !isPackageFilter(opts.Filter) {
		args = append(args, "-run", opts.Filter)
	}
	args = append(args, pkg)

	cmd := exec.Command("go", args...) // #nosec G204 — user-invoked devtool
	cmd.Dir = dir
	cmd.Env = env
	var outBuf bytes.Buffer
	if opts.Verbose {
		cmd.Stdout = stdout
		cmd.Stderr = stderr
	} else {
		cmd.Stdout = &outBuf
		cmd.Stderr = &outBuf
	}
	if err := cmd.Run(); err != nil {
		if !opts.Verbose {
			_, _ = io.Copy(stderr, &outBuf)
		}
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func listGoPackages(dir string, pkgs []string, env []string) ([]string, error) {
	args := append([]string{"list"}, pkgs...)
	cmd := exec.Command("go", args...) // #nosec G204 — user-invoked devtool
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, strings.TrimSpace(string(out)))
	}
	var res []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			res = append(res, trimmed)
		}
	}
	return res, nil
}

func inspectPprofInuse(dir, profPath string, env []string) (int64, string, error) {
	cmd := exec.Command("go", "tool", "pprof", "-top", "-inuse_space", "-unit=B", "-nodecount=8", profPath) // #nosec G204
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return 0, "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	text := string(out)
	total, ok := parsePprofInuseTotal(text)
	if !ok {
		return 0, text, fmt.Errorf("could not parse pprof inuse_space total")
	}
	return total, strings.TrimSpace(text), nil
}

var pprofTotalRe = regexp.MustCompile(`of\s+([0-9]+(?:\.[0-9]+)?)\s*([KMGT]?i?B)?\s+total`)

func parsePprofInuseTotal(output string) (int64, bool) {
	m := pprofTotalRe.FindStringSubmatch(output)
	if len(m) != 3 {
		return 0, false
	}
	b, err := parseByteSize(m[1] + m[2])
	if err != nil {
		return 0, false
	}
	return b, true
}

func parseByteSize(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty size")
	}
	i := 0
	for i < len(s) && ((s[i] >= '0' && s[i] <= '9') || s[i] == '.') {
		i++
	}
	if i == 0 {
		return 0, fmt.Errorf("missing numeric value")
	}
	val, err := strconv.ParseFloat(s[:i], 64)
	if err != nil || val < 0 {
		return 0, fmt.Errorf("invalid numeric value")
	}
	unit := strings.ToUpper(strings.TrimSpace(s[i:]))
	mult := float64(1)
	switch unit {
	case "", "B":
		mult = 1
	case "K", "KB", "KIB":
		mult = 1024
	case "M", "MB", "MIB":
		mult = 1024 * 1024
	case "G", "GB", "GIB":
		mult = 1024 * 1024 * 1024
	default:
		return 0, fmt.Errorf("unsupported unit %q", unit)
	}
	return int64(val * mult), nil
}

func formatBytes(b int64) string {
	switch {
	case b >= 1024*1024:
		return fmt.Sprintf("%.2fMB", float64(b)/(1024*1024))
	case b >= 1024:
		return fmt.Sprintf("%.2fKB", float64(b)/1024)
	default:
		return fmt.Sprintf("%dB", b)
	}
}

func formatSignedBytes(b int64) string {
	if b > 0 {
		return "+" + formatBytes(b)
	}
	if b < 0 {
		return "-" + formatBytes(-b)
	}
	return "0B"
}

func listGoWorkModules(dir string, env []string) ([]string, error) {
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}") // #nosec G204
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("go list -m: %w: %s", err, strings.TrimSpace(string(out)))
	}
	var dirs []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			dirs = append(dirs, trimmed)
		}
	}
	return dirs, nil
}

func runGoWorkMemleak(dir string, opts MemleakOptions, env []string, stdout, stderr io.Writer) errs.ExitCode {
	modDirs, err := listGoWorkModules(dir, env)
	if err != nil {
		fmt.Fprintf(stderr, "krew test --memleak: %v\n", err)
		return errs.ExitCodeFailure
	}
	exitCode := errs.ExitCodeSuccess
	for _, modDir := range modDirs {
		if code := runTestMemleak(modDir, []string{"./..."}, opts, env, stdout, stderr); code != errs.ExitCodeSuccess {
			exitCode = code
		}
	}
	return exitCode
}

func runGoWorkTests(dir string, args []string, env []string) errs.ExitCode {
	modDirs, err := listGoWorkModules(dir, env)
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew test: %v\n", err)
		return errs.ExitCodeFailure
	}
	for _, modDir := range modDirs {
		if code := runTestOnce(modDir, args, env); code != errs.ExitCodeSuccess {
			return code
		}
	}
	return errs.ExitCodeSuccess
}
