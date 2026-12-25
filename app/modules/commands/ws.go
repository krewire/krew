package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/krewire/krew/app/modules/gomod"
	"github.com/krewire/krew/app/modules/multirepo"
	"github.com/krewire/krew/app/modules/shape"
	"pkg.krewire.com/go/core/errors"
)

func RegisterWs(fs *flag.FlagSet) {
	fs.Bool("check", false, "audit all go.work files and Go versions across the ecosystem without mutating")
	fs.Bool("json", false, "output structured JSON")
	fs.Bool("affected", false, "verify only dirty repos and their downstream dependents")
	fs.Bool("docs", false, "run Docs-as-Code README/AGENTS and link integrity gate")
	fs.Bool("imports", false, "run 6-layer pyramid and peer-coupling import guard")
	fs.Bool("all", false, "show commit order for all repositories")
}

func RunWs(fs *flag.FlagSet) errs.ExitCode {
	sub := fs.Arg(0)
	args := fs.Args()
	switch sub {
	case "info":
		return runWsInfo(fs)
	case "list", "ls":
		return runWsList(fs)
	case "add":
		return runWsAdd(fs, args[1:])
	case "remove", "rm":
		return runWsRemove(fs, args[1:])
	case "sync":
		return runWsSync(fs, args[1:])
	case "exec":
		return runWsExec(fs, args[1:])
	case "context":
		return runWsContext(fs, args[1:])
	case "verify":
		return runWsVerify(fs, args[1:])
	case "commit-order":
		return runWsCommitOrder(fs, args[1:])
	case "check-imports":
		return runWsCheckImports(fs, args[1:])
	case "", "help", "-h", "--help":
		return wsHelp()
	default:
		fmt.Fprintf(os.Stderr, "krew: unknown ws sub-command %q\n", sub)
		return wsHelp()
	}
}

func wsHelp() errs.ExitCode {
	fmt.Fprint(os.Stdout, `krew ws — workspace for monorepo, multi-repo, multi-project, microservices

Usage:
  krew ws info                    show workspace type and members
  krew ws list                   list projects with kind and module
  krew ws add <path>             add module to go.work (multi-repo)
  krew ws remove <path>          remove module from go.work
  krew ws sync [--check]         run go work sync (or audit go.work consistency with --check)
  krew ws context [--json]       show ecosystem-wide multi-repo topology snapshot
  krew ws verify [flags]         run quality gates across affected/all repos in bottom-up order
  krew ws commit-order [--json]  show bottom-up commit order for dirty/affected repos
  krew ws check-imports [--json] validate 6-layer pyramid & zero peer coupling imports
  krew ws exec <cmd> -- [args]   run command in each workspace member

Examples:
  krew ws info
  krew ws context --json
  krew ws sync --check
  krew ws verify --affected --docs --imports
  krew ws commit-order
  krew ws exec -- go test ./...
`)
	return errs.ExitCodeUsage
}

func findWorkspaceRoot(dir string) (string, string, []string) {
	// returns root, type, members
	cur, err := filepath.Abs(dir)
	if err != nil {
		return dir, "unknown", nil
	}
	for {
		if _, err := os.Stat(filepath.Join(cur, "go.work")); err == nil {
			members := parseGoWork(filepath.Join(cur, "go.work"))
			return cur, "multi-repo (go.work)", members
		}
		if _, err := os.Stat(filepath.Join(cur, "go.mod")); err == nil {
			parent := filepath.Dir(cur)
			if _, err := os.Stat(filepath.Join(parent, "go.work")); err == nil {
				members := parseGoWork(filepath.Join(parent, "go.work"))
				return parent, "multi-repo (go.work)", members
			}
			return cur, "monorepo (go.mod)", []string{cur}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return dir, "unknown", nil
		}
		cur = parent
	}
}

func parseGoWork(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var members []string
	lines := strings.Split(string(b), "\n")
	inUse := false
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "use (" {
			inUse = true
			continue
		}
		if inUse && t == ")" {
			inUse = false
			continue
		}
		if inUse {
			t = strings.Trim(t, `"`)
			if t != "" && !strings.HasPrefix(t, "//") {
				members = append(members, t)
			}
		} else if strings.HasPrefix(t, "use ") {
			v := strings.TrimSpace(strings.TrimPrefix(t, "use"))
			v = strings.Trim(v, `"`)
			if v != "" {
				members = append(members, v)
			}
		}
	}
	return members
}

func runWsInfo(fs *flag.FlagSet) errs.ExitCode {
	dir, _ := os.Getwd()
	root, typ, members := findWorkspaceRoot(dir)
	fmt.Fprintf(os.Stdout, "workspace: %s\n", root)
	fmt.Fprintf(os.Stdout, "type: %s\n", typ)
	if len(members) == 0 {
		fmt.Fprintln(os.Stdout, "members: (none)")
	} else {
		fmt.Fprintln(os.Stdout, "members:")
		for _, m := range members {
			fmt.Fprintf(os.Stdout, "  - %s\n", m)
		}
	}
	goWork := filepath.Join(root, "go.work")
	if _, err := os.Stat(goWork); err == nil {
		fmt.Fprintf(os.Stdout, "go.work: %s\n", goWork)
	}
	return errs.ExitCodeSuccess
}

func runWsList(fs *flag.FlagSet) errs.ExitCode {
	dir, _ := os.Getwd()
	root, _, members := findWorkspaceRoot(dir)
	if len(members) == 0 {
		members = []string{"."}
		root, _ = filepath.Abs(dir)
	}
	fmt.Fprintf(os.Stdout, "%-30s %-12s %s\n", "PROJECT", "KIND", "MODULE")
	fmt.Fprintf(os.Stdout, "%-30s %-12s %s\n", strings.Repeat("-", 30), strings.Repeat("-", 12), strings.Repeat("-", 30))
	for _, m := range members {
		abs := m
		if !filepath.IsAbs(m) {
			abs = filepath.Join(root, m)
		}
		mod, err := gomod.Read(filepath.Join(abs, "go.mod"))
		modPath := "-"
		if err == nil {
			modPath = mod.Path
		}
		marker := "-"
		if res, err := shape.Detect(abs); err == nil && res.Marker != "" {
			marker = res.Marker
		}
		rel := m
		if abs == root {
			rel = "."
		}
		fmt.Fprintf(os.Stdout, "%-30s %-12s %s\n", rel, marker, modPath)
	}
	return errs.ExitCodeSuccess
}

func wsCmd(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("go", append([]string{"work"}, args...)...)
	cmd.Dir = dir
	// If GOWORK=off is present in the environment (e.g. during standalone test suites),
	// point GOWORK explicitly to the discovered go.work file so workspace commands can operate.
	env := os.Environ()
	goWorkPath := filepath.Join(dir, "go.work")
	found := false
	for i, e := range env {
		if strings.HasPrefix(e, "GOWORK=") {
			env[i] = "GOWORK=" + goWorkPath
			found = true
			break
		}
	}
	if !found {
		env = append(env, "GOWORK="+goWorkPath)
	}
	cmd.Env = env
	return cmd
}

func runWsAdd(fs *flag.FlagSet, args []string) errs.ExitCode {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "krew ws add: missing <path> (e.g., krew ws add ./services/payment)")
		return errs.ExitCodeUsage
	}
	dir, _ := os.Getwd()
	root, typ, _ := findWorkspaceRoot(dir)
	if !strings.Contains(typ, "go.work") {
		fmt.Fprintln(os.Stderr, "krew ws add: no go.work found — run 'go work init' first or use monorepo")
		return errs.ExitCodeUsage
	}
	path := args[0]
	cmd := wsCmd(root, "use", path)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fail(err)
	}
	fmt.Fprintf(os.Stdout, "added %s to go.work\n", path)
	return errs.ExitCodeSuccess
}

func runWsRemove(fs *flag.FlagSet, args []string) errs.ExitCode {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "krew ws remove: missing <path>")
		return errs.ExitCodeUsage
	}
	dir, _ := os.Getwd()
	root, typ, _ := findWorkspaceRoot(dir)
	if !strings.Contains(typ, "go.work") {
		fmt.Fprintln(os.Stderr, "krew ws remove: no go.work found")
		return errs.ExitCodeUsage
	}
	path := args[0]
	cmd := wsCmd(root, "edit", "-dropuse", path)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fail(err)
	}
	fmt.Fprintf(os.Stdout, "removed %s from go.work\n", path)
	return errs.ExitCodeSuccess
}

func runWsSync(fs *flag.FlagSet, args []string) errs.ExitCode {
	subFS := flag.NewFlagSet("ws sync", flag.ContinueOnError)
	checkOnly := subFS.Bool("check", flagBool(fs, "check"), "audit all go.work files and Go versions across the ecosystem without mutating")
	jsonOut := subFS.Bool("json", flagBool(fs, "json"), "output sync check report in JSON")
	_ = subFS.Parse(args)

	dir, _ := os.Getwd()
	if *checkOnly {
		topo, err := multirepo.DiscoverTopology(dir)
		if err != nil {
			return fail(err)
		}
		report := multirepo.CheckGoWorkSync(topo)
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
		} else {
			fmt.Printf("Checked %d go.work repositories (expected Go: %s)\n", report.ReposChecked, report.ExpectedGoVersion)
			for _, iss := range report.Issues {
				fmt.Printf("  ✗ [%s] %s: %s\n", iss.Repo, iss.Kind, iss.Message)
			}
			if report.Clean {
				fmt.Println("✓ All go.work files are synchronized and consistent.")
			}
		}
		if !report.Clean {
			return errs.ExitCodeFailure
		}
		return errs.ExitCodeSuccess
	}

	root, _, _ := findWorkspaceRoot(dir)
	cmd := wsCmd(root, "sync")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fail(err)
	}
	fmt.Fprintln(os.Stdout, "go work sync done")
	return errs.ExitCodeSuccess
}

func runWsExec(fs *flag.FlagSet, args []string) errs.ExitCode {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "krew ws exec: missing command (e.g., krew ws exec -- go test ./...)")
		return errs.ExitCodeUsage
	}
	// strip leading -- if present
	if args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "krew ws exec: missing command after --")
		return errs.ExitCodeUsage
	}
	dir, _ := os.Getwd()
	root, _, members := findWorkspaceRoot(dir)
	if len(members) == 0 {
		members = []string{root}
	}
	var failed []string
	for _, m := range members {
		abs := m
		if !filepath.IsAbs(m) {
			abs = filepath.Join(root, m)
		}
		if _, err := os.Stat(filepath.Join(abs, "go.mod")); err != nil {
			continue
		}
		fmt.Fprintf(os.Stdout, "\n==> %s: %s\n", m, strings.Join(args, " "))
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = abs
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "krew ws exec: %s failed: %v\n", m, err)
			failed = append(failed, m)
		}
	}
	if len(failed) > 0 {
		fmt.Fprintf(os.Stderr, "krew ws exec: %d member(s) failed: %s\n", len(failed), strings.Join(failed, ", "))
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}
