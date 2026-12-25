package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/krewire/krew/app/modules/multirepo"
	"pkg.krewire.com/go/core/errors"
)

func runWsContext(fs *flag.FlagSet, args []string) errs.ExitCode {
	subFS := flag.NewFlagSet("ws context", flag.ContinueOnError)
	jsonOut := subFS.Bool("json", flagBool(fs, "json"), "output ecosystem topology in JSON")
	_ = subFS.Parse(args)

	dir, _ := os.Getwd()
	topo, err := multirepo.DiscoverTopology(dir)
	if err != nil {
		return fail(err)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(topo)
		return errs.ExitCodeSuccess
	}

	fmt.Printf("Ecosystem Root: %s (%d repositories)\n", topo.EcosystemRoot, len(topo.Repos))
	for _, r := range topo.Repos {
		dirtyTag := "clean"
		if r.GitDirty {
			dirtyTag = "dirty"
		}
		goVer := r.GoVersion
		if goVer == "" {
			goVer = "-"
		}
		fmt.Printf("  [L%d] %-18s branch=%-8s status=%-5s go=%-7s modules=%d siblings=%v\n",
			r.Layer, r.Name, r.GitBranch, dirtyTag, goVer, len(r.LocalModules), r.SiblingDeps)
	}
	if len(topo.AffectedRepos) > 0 {
		fmt.Printf("\nAffected (bottom-up): %s\n", strings.Join(topo.AffectedRepos, " -> "))
	}
	return errs.ExitCodeSuccess
}

func runWsCommitOrder(fs *flag.FlagSet, args []string) errs.ExitCode {
	subFS := flag.NewFlagSet("ws commit-order", flag.ContinueOnError)
	jsonOut := subFS.Bool("json", flagBool(fs, "json"), "output commit order in JSON")
	allRepos := subFS.Bool("all", flagBool(fs, "all"), "show commit order for all repositories instead of only affected ones")
	_ = subFS.Parse(args)

	dir, _ := os.Getwd()
	topo, err := multirepo.DiscoverTopology(dir)
	if err != nil {
		return fail(err)
	}

	order := topo.AffectedRepos
	if *allRepos || len(order) == 0 {
		order = topo.CommitOrder
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"ecosystem_root": topo.EcosystemRoot,
			"dirty_repos":    topo.DirtyRepos,
			"affected_repos": topo.AffectedRepos,
			"commit_order":   order,
		})
		return errs.ExitCodeSuccess
	}

	fmt.Println("Bottom-up atomic commit order:")
	for i, name := range order {
		fmt.Printf("  %d. %s\n", i+1, name)
	}
	return errs.ExitCodeSuccess
}

func runWsCheckImports(fs *flag.FlagSet, args []string) errs.ExitCode {
	subFS := flag.NewFlagSet("ws check-imports", flag.ContinueOnError)
	jsonOut := subFS.Bool("json", flagBool(fs, "json"), "output import check results in JSON")
	_ = subFS.Parse(args)

	dir, _ := os.Getwd()
	topo, err := multirepo.DiscoverTopology(dir)
	if err != nil {
		return fail(err)
	}

	var allViolations []multirepo.ImportViolation
	for _, r := range topo.Repos {
		if !r.HasGoWork {
			continue
		}
		vs, err := multirepo.CheckRepoImports(topo, r.Path, r.Name)
		if err != nil {
			return fail(err)
		}
		allViolations = append(allViolations, vs...)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"clean":      len(allViolations) == 0,
			"violations": allViolations,
		})
		if len(allViolations) > 0 {
			return errs.ExitCodeFailure
		}
		return errs.ExitCodeSuccess
	}

	if len(allViolations) == 0 {
		fmt.Println("✓ All Go imports comply with Krewire 6-layer pyramid and zero peer coupling rules.")
		return errs.ExitCodeSuccess
	}
	for _, v := range allViolations {
		fmt.Printf("✗ [%s] %s (%s): %s\n", v.SourceRepo, v.File, v.Rule, v.Message)
	}
	return errs.ExitCodeFailure
}

type wsVerifyRepoResult struct {
	Repo       string                      `json:"repo"`
	Layer      int                         `json:"layer"`
	Passed     bool                        `json:"passed"`
	DurationMs int64                       `json:"duration_ms"`
	Error      string                      `json:"error,omitempty"`
	Imports    []multirepo.ImportViolation `json:"import_violations,omitempty"`
}

func runWsVerify(fs *flag.FlagSet, args []string) errs.ExitCode {
	subFS := flag.NewFlagSet("ws verify", flag.ContinueOnError)
	affectedOnly := subFS.Bool("affected", flagBool(fs, "affected"), "verify only dirty repos and their downstream dependents")
	withDocs := subFS.Bool("docs", flagBool(fs, "docs"), "run Docs-as-Code README/AGENTS and link integrity gate")
	withImports := subFS.Bool("imports", flagBool(fs, "imports"), "run 6-layer pyramid and peer-coupling import guard")
	jsonOut := subFS.Bool("json", flagBool(fs, "json"), "output multi-repo verification report in JSON")
	_ = subFS.Parse(args)

	dir, _ := os.Getwd()
	topo, err := multirepo.DiscoverTopology(dir)
	if err != nil {
		return fail(err)
	}

	targetSet := make(map[string]bool)
	if *affectedOnly {
		for _, name := range topo.AffectedRepos {
			targetSet[name] = true
		}
	} else {
		for _, r := range topo.Repos {
			targetSet[r.Name] = true
		}
	}

	overallPassed := true
	var results []wsVerifyRepoResult

	for _, r := range topo.Repos {
		if !targetSet[r.Name] {
			continue
		}
		start := time.Now()
		res := wsVerifyRepoResult{
			Repo:   r.Name,
			Layer:  r.Layer,
			Passed: true,
		}

		if *withImports && r.HasGoWork {
			vs, err := multirepo.CheckRepoImports(topo, r.Path, r.Name)
			if err != nil {
				res.Passed = false
				res.Error = err.Error()
			} else if len(vs) > 0 {
				res.Passed = false
				res.Imports = vs
				res.Error = fmt.Sprintf("%d layering/import violation(s)", len(vs))
			}
		}

		if res.Passed && r.HasGoWork {
			if err := runRepoQualityGates(r.Path, r.LocalModules); err != nil {
				res.Passed = false
				res.Error = err.Error()
			}
		}

		res.DurationMs = time.Since(start).Milliseconds()
		if !res.Passed {
			overallPassed = false
		}
		results = append(results, res)
	}

	var docsReport *multirepo.DocsReport
	if *withDocs {
		docsReport = multirepo.CheckDocsIntegrity(topo)
		if !docsReport.Clean {
			overallPassed = false
		}
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"overall_passed": overallPassed,
			"repos":          results,
			"docs_report":    docsReport,
		})
		if !overallPassed {
			return errs.ExitCodeFailure
		}
		return errs.ExitCodeSuccess
	}

	for _, res := range results {
		tag := "✓"
		if !res.Passed {
			tag = "✗"
		}
		fmt.Printf("  %s [L%d] %-18s (%dms)", tag, res.Layer, res.Repo, res.DurationMs)
		if res.Error != "" {
			fmt.Printf(" — %s", res.Error)
		}
		fmt.Println()
	}
	if docsReport != nil {
		if docsReport.Clean {
			fmt.Printf("  ✓ [DOCS] %d files checked, 0 broken links\n", docsReport.FilesChecked)
		} else {
			for _, iss := range docsReport.Issues {
				fmt.Printf("  ✗ [DOCS] %s/%s: %s\n", iss.Repo, iss.File, iss.Message)
			}
		}
	}

	if !overallPassed {
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func runRepoQualityGates(repoDir string, localModules []string) error {
	// 1. gofmt -l .
	fmtCmd := exec.Command("gofmt", "-l", ".")
	fmtCmd.Dir = repoDir
	if out, err := fmtCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("gofmt failed: %v", err)
	} else if len(strings.TrimSpace(string(out))) > 0 {
		return fmt.Errorf("unformatted files:\n%s", strings.TrimSpace(string(out)))
	}

	// Build module target patterns (e.g. ./cli/... ./core/...) for pure multi-module go.work repos.
	var targets []string
	for _, m := range localModules {
		clean := strings.TrimSuffix(filepath.ToSlash(m), "/")
		if clean == "." {
			targets = append(targets, "./...")
		} else {
			if !strings.HasPrefix(clean, "./") {
				clean = "./" + clean
			}
			targets = append(targets, clean+"/...")
		}
	}
	if len(targets) == 0 {
		targets = []string{"./..."}
	}

	// 2. go vet, 3. go test, 4. CGO_ENABLED=0 go build
	for _, sub := range []string{"vet", "test", "build"} {
		args := append([]string{sub}, targets...)
		cmd := exec.Command("go", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK="+filepath.Join(repoDir, "go.work"))
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("go %s failed: %v\n%s", sub, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}
