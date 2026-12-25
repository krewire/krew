package release

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"pkg.krewire.com/go/core/version"
)

func checkVersionGate(ctx *QualificationContext, b IntegrationBoundary) error {
	for _, mod := range []string{b.SourceModule, b.TargetModule} {
		if _, ok := ctx.ModuleVersions[mod]; ok {
			continue
		}
		if dir, ok := checkedOutModuleDir(ctx.WorkspaceRoot, mod); ok {
			return fmt.Errorf("%s is checked out at %s but declares no version (%s)",
				mod, dir, manifest(mod).VersionFile)
		}
	}

	srcVer, hasSrc := ctx.ModuleVersions[b.SourceModule]
	tgtVer, hasTgt := ctx.ModuleVersions[b.TargetModule]
	if !hasTgt {
		return nil
	}

	if required, ok := ctx.ModuleRequirements[b.TargetModule][b.SourceModule]; ok {
		if !hasSrc {
			return fmt.Errorf("%s requires %s %s, but %s is not checked out in the workspace",
				b.TargetModule, b.SourceModule, required, b.SourceModule)
		}
		if !srcVer.IsCompatible(required) {
			return fmt.Errorf("incompatible version pair: %s requires %s %s, but the workspace has %s %s (%s)",
				b.TargetModule, b.SourceModule, required, b.SourceModule, srcVer, compatRuleText(required))
		}
		return nil
	}

	if !hasSrc {
		return nil
	}
	if dependsOn(b.TargetModule, b.SourceModule) {
		return fmt.Errorf("%s depends on %s but declares no EcosystemRequires entry for it (%s)",
			b.TargetModule, b.SourceModule, manifest(b.TargetModule).VersionFile)
	}
	if !sameReleaseLine(srcVer, tgtVer) {
		return fmt.Errorf("incompatible version pair: %s %s vs %s %s (must be on the same release line: same minor in pre-1.0.0, same major from 1.0.0)",
			b.SourceModule, srcVer, b.TargetModule, tgtVer)
	}
	return nil
}

// compatRuleText describes the rule that required is checked against.
func compatRuleText(required version.Version) string {
	if required.Major == 0 {
		return fmt.Sprintf("pre-1.0.0: minor must be %d.%d and patch >= %d", required.Major, required.Minor, required.Patch)
	}
	return fmt.Sprintf("major must be %d and version >= %s", required.Major, required)
}

// sameReleaseLine reports whether a and b share a release line: the same
// 0.minor while pre-1.0.0, the same major from 1.0.0 on.
func sameReleaseLine(a, b version.Version) bool {
	if a.Major != b.Major {
		return false
	}
	return a.Major != 0 || a.Minor == b.Minor
}

// dependsOn reports whether the release topology lists consumer as a dependent of producer.
func dependsOn(consumer, producer string) bool {
	for _, d := range dependents[producer] {
		if d == consumer {
			return true
		}
	}
	return false
}

// checkedOutModuleDir returns the workspace directory of first-party module mod
// when that directory exists.
func checkedOutModuleDir(root, mod string) (string, bool) {
	m := manifest(mod)
	if m.Name == "" || root == "" {
		return "", false
	}
	dir := filepath.Join(root, m.Dir)
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
		return dir, true
	}
	return "", false
}

// DiscoverGitCommit returns the active git commit SHA from workspace root or environment.
func DiscoverGitCommit(root string) string {
	if sha := os.Getenv("GITHUB_SHA"); sha != "" {
		return sha
	}
	cmd := exec.Command("git", "rev-parse", "HEAD")
	if root != "" {
		cmd.Dir = root
	}
	out, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	return "dev"
}

// RunQualification executes the compatibility matrix qualification against the workspace.
func RunQualification(ctx *QualificationContext) (*QualificationReport, error) {
	if ctx == nil {
		ctx = &QualificationContext{}
	}
	if ctx.WorkspaceRoot == "" {
		root, err := FindWorkspaceRoot()
		if err != nil {
			return nil, fmt.Errorf("could not locate workspace root (go.work): %w", err)
		}
		ctx.WorkspaceRoot = root
	}
	if ctx.GitCommit == "" {
		ctx.GitCommit = DiscoverGitCommit(ctx.WorkspaceRoot)
	}
	if ctx.ModuleVersions == nil {
		versions, err := ReadEcosystemActualVersions(ctx.WorkspaceRoot)
		if err != nil {
			return nil, fmt.Errorf("failed to read ecosystem versions: %w", err)
		}
		// Also inspect ui/components/components.json if available
		uiPkgPath := filepath.Join(ctx.WorkspaceRoot, "ui", "components", "components.json")
		if data, err := os.ReadFile(uiPkgPath); err == nil {
			var pkg struct {
				Version string `json:"version"`
			}
			if json.Unmarshal(data, &pkg) == nil && pkg.Version != "" {
				if v, verr := version.ParseVersion(pkg.Version); verr == nil {
					versions["ui"] = v
				}
			}
		}
		ctx.ModuleVersions = versions
	}
	if ctx.ModuleRequirements == nil {
		reqs, err := ReadEcosystemRequirements(ctx.WorkspaceRoot)
		if err != nil {
			return nil, fmt.Errorf("failed to read ecosystem requirements: %w", err)
		}
		ctx.ModuleRequirements = reqs
	}

	boundaries := DefaultCompatibilityMatrix()
	report := &QualificationReport{
		Timestamp:       time.Now().UTC().Format(time.RFC3339),
		GitCommit:       ctx.GitCommit,
		WorkspaceRoot:   ctx.WorkspaceRoot,
		ModuleVersions:  make(map[string]string),
		TotalBoundaries: len(boundaries),
		OverallPassed:   true,
		Results:         make([]BoundaryResult, 0, len(boundaries)),
	}

	for mod, ver := range ctx.ModuleVersions {
		report.ModuleVersions[mod] = ver.String()
	}

	for _, b := range boundaries {
		start := time.Now()
		res := BoundaryResult{
			BoundaryID:   b.ID,
			SourceModule: b.SourceModule,
			TargetModule: b.TargetModule,
			Status:       b.Status,
		}

		// Handle Experimental and Planned boundaries
		if b.Status == StatusExperimental && !ctx.IncludeExperimental {
			res.Skipped = true
			res.Details = "Skipped (Experimental: enabled only via --include-experimental)"
			report.SkippedCount++
			res.DurationMs = time.Since(start).Milliseconds()
			report.Results = append(report.Results, res)
			continue
		}
		if b.Status == StatusPlanned {
			res.Skipped = true
			res.Details = "Skipped (Planned: roadmap boundary not yet shipped)"
			report.SkippedCount++
			res.DurationMs = time.Since(start).Milliseconds()
			report.Results = append(report.Results, res)
			continue
		}

		// Check the SemVer compatibility rule before the contract hook.
		if err := checkVersionGate(ctx, b); err != nil {
			res.Passed = false
			res.Error = err.Error()
			report.FailedCount++
			report.OverallPassed = false
			res.DurationMs = time.Since(start).Milliseconds()
			report.Results = append(report.Results, res)
			continue
		}

		// Execute contract check
		if b.ContractCheck != nil {
			err := b.ContractCheck(ctx)
			if err != nil {
				res.Passed = false
				res.Error = err.Error()
				report.FailedCount++
				report.OverallPassed = false
			} else {
				res.Passed = true
				res.Details = fmt.Sprintf("Verified contract %s -> %s (owner: %s)", b.SourceModule, b.TargetModule, b.Owner)
				report.PassedCount++
			}
		} else {
			res.Passed = true
			res.Details = "No dynamic contract hook required"
			report.PassedCount++
		}

		res.DurationMs = time.Since(start).Milliseconds()
		report.Results = append(report.Results, res)
	}

	return report, nil
}

// ExportJSON writes the qualification report to w in formatted JSON.
func ExportJSON(report *QualificationReport, w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

// FormatHumanReadable formats a qualification report as human-readable text.
func FormatHumanReadable(r *QualificationReport) string {
	var b strings.Builder
	b.WriteString("================================================================================\n")
	b.WriteString("                     KREWIRE RELEASE QUALIFICATION REPORT                       \n")
	b.WriteString("================================================================================\n")
	b.WriteString(fmt.Sprintf("Timestamp   : %s\n", r.Timestamp))
	b.WriteString(fmt.Sprintf("Git Commit  : %s\n", r.GitCommit))
	b.WriteString(fmt.Sprintf("Workspace   : %s\n", r.WorkspaceRoot))
	b.WriteString(fmt.Sprintf("Status      : %s\n", map[bool]string{true: "PASSED (RELEASE QUALIFIED)", false: "FAILED (BLOCKED)"}[r.OverallPassed]))
	b.WriteString(fmt.Sprintf("Summary     : %d Total | %d Passed | %d Failed | %d Skipped\n",
		r.TotalBoundaries, r.PassedCount, r.FailedCount, r.SkippedCount))
	b.WriteString("--------------------------------------------------------------------------------\n")
	b.WriteString("Module Versions:\n")
	for mod, ver := range r.ModuleVersions {
		b.WriteString(fmt.Sprintf("  • %-12s : %s\n", mod, ver))
	}
	b.WriteString("--------------------------------------------------------------------------------\n")
	b.WriteString("Boundary Checks:\n")
	for _, res := range r.Results {
		statusTag := "[PASS]"
		if res.Skipped {
			statusTag = "[SKIP]"
		} else if !res.Passed {
			statusTag = "[FAIL]"
		}
		b.WriteString(fmt.Sprintf("  %s %-16s (%s -> %s) [%s]\n",
			statusTag, res.BoundaryID, res.SourceModule, res.TargetModule, res.Status))
		if res.Error != "" {
			b.WriteString(fmt.Sprintf("         Error: %s\n", res.Error))
		} else if res.Details != "" {
			b.WriteString(fmt.Sprintf("         Note : %s\n", res.Details))
		}
	}
	b.WriteString("================================================================================\n")
	return b.String()
}

// dependsOnCore reports whether a repository manifest (its go.work, or its
// go.mod files) pulls in the core monorepo, either by module path or through a
// workspace reference to the sibling ../go checkout.
func dependsOnCore(manifest string) bool {
	return strings.Contains(manifest, "pkg.krewire.com/go/") || strings.Contains(manifest, "../go/")
}

func readRepoManifest(repoDir string) (string, error) {
	if data, err := os.ReadFile(filepath.Join(repoDir, "go.work")); err == nil {
		return string(data), nil
	}
	var b strings.Builder
	_ = filepath.WalkDir(repoDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "go.mod" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err == nil {
			b.Write(data)
			b.WriteString("\n")
		}
		return nil
	})
	if b.Len() > 0 {
		return b.String(), nil
	}
	return "", fmt.Errorf("no go.work or go.mod in %s", repoDir)
}
