package commands

import (
	"bytes"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/krewire/krew/app/config"
	"github.com/krewire/krew/app/modules/gomod"
	tui "github.com/krewire/ui/tui/core"
	"pkg.krewire.com/go/core/errors"
)

// RegisterTest configures flags for the `krew test` command.
func RegisterTest(fs *flag.FlagSet) {
	tui.RegisterOutputFlags(fs)
	fs.String("filter", "", "filter tests by name or package path pattern")
	fs.Bool("watch", false, "watch files and rerun tests on change")
	fs.Bool("w", false, "alias for --watch")
	fs.Bool("coverage", false, "run with coverage (go test -cover)")
	fs.Bool("cover", false, "alias for --coverage")
	fs.String("coverprofile", "", "write coverage profile to file (go test -coverprofile)")
	fs.String("html", "", "generate HTML coverage report to file (e.g. coverage.html)")
	fs.String("cover-html", "", "alias for --html")
	fs.Float64("threshold", 0, "fail if total coverage percentage is below threshold (e.g. 80.0)")
	fs.Float64("min", 0, "alias for --threshold")
	fs.Bool("summary", false, "display detailed per-package coverage summary table")
	fs.Bool("breakdown", false, "alias for --summary")
	fs.Bool("verbose", false, "verbose streaming output (go test -v)")
	fs.Bool("v", false, "alias for --verbose")
	fs.Bool("update", false, "update snapshots/golden files (UPDATE_GOLDEN=1)")
	fs.Bool("u", false, "alias for --update")
	fs.String("run", "", "run only tests matching regexp (go test -run)")
	fs.String("count", "", "go test -count value (e.g., 1 to disable cache)")
	fs.Bool("list", false, "list tests instead of running (go test -list)")
	fs.String("reporter", "", "reporter: verbose, dot, json (raw go test -json stream)")
	fs.Bool("memleak", false, "detect heap memory leaks via differential -memprofile runs")
	fs.Int("memleak-runs", defaultMemleakRuns, "number of repeated test runs for --memleak (default 5)")
	fs.String("memleak-threshold", "1MB", "max allowed retained heap growth between 1 and N runs (e.g. 512KB, 1MB)")
}

func detectPolyglotTestCommand(dir, filter string) (string, []string, string, bool) {
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	switch {
	case exists("package.json"):
		args := []string{"test"}
		if filter != "" {
			args = append(args, "--", "--test-name-pattern="+filter)
		}
		return "npm", args, "typescript", true
	case exists("Cargo.toml"):
		args := []string{"test", "--workspace"}
		if filter != "" {
			args = append(args, filter)
		}
		return "cargo", args, "rust", true
	case exists("composer.json"):
		return "composer", []string{"test"}, "php", true
	case exists("pyproject.toml"):
		args := []string{"-m", "unittest", "discover", "-s", "tests"}
		if filter != "" {
			args = append(args, "-k", filter)
		}
		return "python3", args, "python", true
	default:
		return "", nil, "", false
	}
}

// RunTest executes tests for the current Go module project.
func RunTest(fs *flag.FlagSet) errs.ExitCode {
	dir, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	mod, err := gomod.Find(dir)
	inGoWork := false
	if err != nil {
		if workFile := findGoWork(dir); workFile != "" {
			inGoWork = true
			slog.Info("running tests", "workspace", workFile)
		} else if bin, args, lang, ok := detectPolyglotTestCommand(dir, flagValue(fs, "filter")); ok {
			slog.Info("running polyglot tests", "runtime", lang)
			cmd := exec.Command(bin, args...)
			cmd.Dir = dir
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			cmd.Stdin = os.Stdin
			if runErr := cmd.Run(); runErr != nil {
				return errs.ExitCodeFailure
			}
			return errs.ExitCodeSuccess
		} else {
			fmt.Fprintln(os.Stderr, "krew: not inside a Go module, go.work workspace, or polyglot Krewire project — run 'krew new <project>' first")
			return errs.ExitCodeUsage
		}
	} else {
		slog.Info("running tests", "module", mod.Path)
	}

	filter := flagValue(fs, "filter")
	if v := flagValue(fs, "run"); v != "" && filter == "" {
		filter = v
	}

	watch := flagValue(fs, "watch") == "true" || flagValue(fs, "w") == "true"
	covOpts, err := resolveCoverageOptions(fs)
	if err != nil {
		return fail(err)
	}
	if covOpts.TempProfile {
		defer func() {
			_ = os.Remove(covOpts.ProfilePath)
		}()
	}

	mode := resolveCmdOutputMode(fs, nil)
	tui.SetActiveOutputMode(mode)
	verbose := flagValue(fs, "verbose") == "true" || flagValue(fs, "v") == "true"
	rawJSONStream := flagValue(fs, "reporter") == "json"
	update := flagValue(fs, "update") == "true" || flagValue(fs, "u") == "true"
	count := flagValue(fs, "count")
	list := flagValue(fs, "list") == "true"
	reporter := flagValue(fs, "reporter")
	if reporter == "verbose" {
		verbose = true
	}

	memleakOpts, err := resolveMemleakOptions(fs, filter, verbose)
	if err != nil {
		return fail(err)
	}

	// collect positional package args (after --) and optional subcommand
	var pkgs []string
	var subcommand string
	if fs != nil {
		for _, a := range fs.Args() {
			if strings.HasPrefix(a, "-") {
				continue
			}
			if a == filter {
				continue
			}
			if subcommand == "" && len(pkgs) == 0 {
				switch strings.ToLower(a) {
				case "run", "watch", "coverage", "cover", "list", "update", "gate", "memleak":
					subcommand = strings.ToLower(a)
					continue
				}
			}
			pkgs = append(pkgs, a)
		}
	}

	switch subcommand {
	case "watch":
		watch = true
	case "coverage", "cover":
		covOpts.Enabled = true
	case "list":
		list = true
	case "update":
		update = true
	case "memleak":
		memleakOpts.Enabled = true
	case "gate":
		gateArgs := append([]string{"run", "pkg.krewire.com/go/testing/cmd/testgate"}, pkgs...)
		cmd := exec.Command("go", gateArgs...)
		cmd.Dir = dir
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		if runErr := cmd.Run(); runErr != nil {
			return errs.ExitCodeFailure
		}
		return errs.ExitCodeSuccess
	}

	args := []string{"test"}
	if verbose {
		args = append(args, "-v")
	}
	if rawJSONStream {
		args = append(args, "-json")
	}
	if covOpts.Enabled {
		args = append(args, "-coverprofile="+covOpts.ProfilePath)
	}
	if count != "" {
		args = append(args, "-count="+count)
	}
	if list {
		pattern := filter
		if pattern == "" {
			pattern = ".*"
		}
		if isPackageFilter(pattern) {
			pattern = ".*"
		}
		args = append(args, "-list", pattern)
		filter = ""
	} else if filter != "" {
		if !isPackageFilter(filter) {
			args = append(args, "-run", filter)
		}
	}

	if filter != "" && isPackageFilter(filter) && len(pkgs) == 0 {
		pkgs = []string{filter}
		filter = ""
	}

	if len(pkgs) == 0 {
		if fs != nil && containsGoPackageArg(fs.Args()) {
			// already has package, don't add ./...
		} else {
			pkgs = []string{"./..."}
		}
	}
	args = append(args, pkgs...)

	if fs != nil {
		for _, a := range fs.Args() {
			if strings.HasPrefix(a, "-") && !isKnownTestFlag(a) {
				args = append(args, a)
			}
		}
	}

	env := os.Environ()
	if update {
		env = append(env, "UPDATE_GOLDEN=1")
	}

	if memleakOpts.Enabled {
		if inGoWork && len(pkgs) == 1 && pkgs[0] == "./..." {
			return runGoWorkMemleak(dir, memleakOpts, env, os.Stdout, os.Stderr)
		}
		return runTestMemleak(dir, pkgs, memleakOpts, env, os.Stdout, os.Stderr)
	}

	if inGoWork && len(pkgs) == 1 && pkgs[0] == "./..." {
		return runGoWorkTests(dir, args, env)
	}

	if watch {
		return runTestWatch(dir, args, env, covOpts)
	}

	if !verbose && !list && !rawJSONStream {
		code := runTestFormatted(dir, args, env, mode)
		if code != errs.ExitCodeSuccess {
			return code
		}
		if covOpts.Enabled {
			return processCoverageResults(covOpts, os.Stdout, os.Stderr)
		}
		return errs.ExitCodeSuccess
	}

	code := runTestOnce(dir, args, env)
	if code != errs.ExitCodeSuccess {
		return code
	}
	if covOpts.Enabled {
		return processCoverageResults(covOpts, os.Stdout, os.Stderr)
	}
	return errs.ExitCodeSuccess
}

func runTestFormatted(dir string, args []string, env []string, mode tui.OutputMode) errs.ExitCode {
	jArgs := make([]string, 0, len(args)+1)
	jArgs = append(jArgs, args[0], "-json")
	jArgs = append(jArgs, args[1:]...)
	start := time.Now()
	var buf bytes.Buffer
	cmd := exec.Command("go", jArgs...) // #nosec G204 — user-invoked devtool
	cmd.Dir = dir
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	cmd.Env = env
	err := cmd.Run()
	sum := parseGoTestJSON(buf.Bytes(), time.Since(start).Milliseconds(), err == nil)
	renderTestSummary(sum, mode)
	if !sum.Passed {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func runTestOnce(dir string, args []string, env []string) errs.ExitCode {
	slog.Info("go test", "args", strings.Join(args, " "))
	cmd := exec.Command("go", args...) // #nosec G204 — user-invoked devtool
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func runTestWatch(dir string, args []string, env []string, covOpts CoverageOptions) errs.ExitCode {
	root := dir
	if mod, err := gomod.Find(dir); err == nil {
		if mdir := moduleDir(dir); mdir != "" {
			root = mdir
		} else {
			_ = mod
		}
	}
	cfg, _ := config.Load(root)
	w := newWatcher(root, 500*time.Millisecond, cfg)
	defer func() { close(w.done) }()

	code := runTestOnce(dir, args, env)
	if code != errs.ExitCodeSuccess {
		slog.Info("watch: initial run failed, waiting for changes...")
	} else if covOpts.Enabled {
		_ = processCoverageResults(covOpts, os.Stdout, os.Stderr)
	}
	fmt.Fprintln(os.Stdout, "watching for changes (Ctrl+C to stop)...")

	for {
		select {
		case <-w.Changed():
			fmt.Fprintln(os.Stdout, "\n--- change detected, rerunning ---")
			w.Reset()
			code := runTestOnce(dir, args, env)
			if code == errs.ExitCodeSuccess && covOpts.Enabled {
				_ = processCoverageResults(covOpts, os.Stdout, os.Stderr)
			}
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func isPackageFilter(s string) bool {
	if strings.Contains(s, "/") || strings.HasPrefix(s, "./") || s == "." || s == "..." {
		return true
	}
	if strings.HasSuffix(s, ".go") {
		return true
	}
	return false
}

func isKnownTestFlag(a string) bool {
	known := []string{
		"-filter", "--filter",
		"-watch", "--watch", "-w",
		"-coverage", "--coverage",
		"-cover", "--cover",
		"-coverprofile", "--coverprofile",
		"-html", "--html",
		"-cover-html", "--cover-html",
		"-threshold", "--threshold",
		"-min", "--min",
		"-summary", "--summary",
		"-breakdown", "--breakdown",
		"-verbose", "--verbose", "-v",
		"-colored", "--colored",
		"-plain", "--plain",
		"-ui", "--ui",
		"-agent", "--agent",
		"-json", "--json",
		"-update", "--update", "-u",
		"-run", "--run",
		"-count", "--count",
		"-list", "--list",
		"-reporter", "--reporter",
		"-memleak", "--memleak",
		"-memleak-runs", "--memleak-runs",
		"-memleak-threshold", "--memleak-threshold",
	}
	for _, k := range known {
		if a == k || strings.HasPrefix(a, k+"=") {
			return true
		}
	}
	return false
}
