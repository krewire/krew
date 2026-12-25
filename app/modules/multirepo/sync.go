package multirepo

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SyncIssue describes a go.work or Go toolchain consistency issue.
type SyncIssue struct {
	Repo    string `json:"repo"`
	Kind    string `json:"kind"` // "stale_use", "missing_local_module", "go_version_mismatch", "root_gomod_violation"
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// SyncReport summarizes cross-repo go.work and Go toolchain consistency.
type SyncReport struct {
	ExpectedGoVersion string      `json:"expected_go_version,omitempty"`
	ReposChecked      int         `json:"repos_checked"`
	Issues            []SyncIssue `json:"issues,omitempty"`
	Clean             bool        `json:"clean"`
}

// CheckGoWorkSync audits every repository's go.work file in topo for:
// 1. Forbidden root go.mod (Pure Multi-Module Monorepo rule).
// 2. Consistent Go toolchain version across all go.work files.
// 3. Stale `use` entries that do not exist or lack a go.mod on disk.
// 4. Unregistered local `<module>/go.mod` directories missing from `go.work`.
func CheckGoWorkSync(topo *Topology) *SyncReport {
	report := &SyncReport{}
	if topo == nil {
		report.Clean = true
		return report
	}

	// Determine the canonical/majority Go version across go.work files.
	versionCounts := make(map[string]int)
	for _, r := range topo.Repos {
		if r.HasGoWork && r.GoVersion != "" {
			versionCounts[r.GoVersion]++
		}
	}
	maxCount := 0
	for ver, count := range versionCounts {
		if count > maxCount || (count == maxCount && ver > report.ExpectedGoVersion) {
			maxCount = count
			report.ExpectedGoVersion = ver
		}
	}

	for _, r := range topo.Repos {
		if !r.HasGoWork {
			continue
		}
		report.ReposChecked++

		// Rule 1: No root go.mod allowed.
		if _, err := os.Stat(filepath.Join(r.Path, "go.mod")); err == nil {
			report.Issues = append(report.Issues, SyncIssue{
				Repo:    r.Name,
				Kind:    "root_gomod_violation",
				Path:    filepath.Join(r.Name, "go.mod"),
				Message: "forbidden root go.mod detected (violates Pure Multi-Module Monorepo rule)",
			})
		}

		// Rule 2: Go version consistency.
		if report.ExpectedGoVersion != "" && r.GoVersion != report.ExpectedGoVersion {
			report.Issues = append(report.Issues, SyncIssue{
				Repo:    r.Name,
				Kind:    "go_version_mismatch",
				Path:    filepath.Join(r.Name, "go.work"),
				Message: fmt.Sprintf("go.work declares go %q, expected %q", r.GoVersion, report.ExpectedGoVersion),
			})
		}

		goWorkPath := filepath.Join(r.Path, "go.work")
		allUses := parseAllGoWorkUses(goWorkPath)
		registeredLocal := make(map[string]bool)

		// Rule 3: Verify every `use` target exists and has go.mod.
		for _, u := range allUses {
			target := filepath.Clean(filepath.Join(r.Path, u))
			if _, err := os.Stat(filepath.Join(target, "go.mod")); err != nil {
				report.Issues = append(report.Issues, SyncIssue{
					Repo:    r.Name,
					Kind:    "stale_use",
					Path:    u,
					Message: fmt.Sprintf("go.work use entry %q has no go.mod on disk", u),
				})
			}
			if !strings.HasPrefix(u, "..") {
				cleanRel := filepath.ToSlash(filepath.Clean(u))
				registeredLocal[cleanRel] = true
			}
		}

		// Rule 4: Discover local go.mod files and ensure they are registered.
		localGoMods := findLocalGoMods(r.Path)
		for _, rel := range localGoMods {
			if !registeredLocal[rel] {
				report.Issues = append(report.Issues, SyncIssue{
					Repo:    r.Name,
					Kind:    "missing_local_module",
					Path:    rel,
					Message: fmt.Sprintf("local module %q has go.mod but is not listed in go.work", rel),
				})
			}
		}
	}

	report.Clean = len(report.Issues) == 0
	return report
}

func parseAllGoWorkUses(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var uses []string
	inUse := false
	for _, rawLine := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if line == "use (" {
			inUse = true
			continue
		}
		if inUse && line == ")" {
			inUse = false
			continue
		}
		var entry string
		if inUse {
			entry = strings.Trim(line, `"`)
		} else if strings.HasPrefix(line, "use ") {
			entry = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "use ")), `"`)
		}
		if entry != "" && !strings.HasPrefix(entry, "//") {
			uses = append(uses, entry)
		}
	}
	return uses
}

func findLocalGoMods(repoRoot string) []string {
	var found []string
	_ = filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "go.mod" {
			dir := filepath.Dir(path)
			if dir == repoRoot {
				return nil // handled by root_gomod_violation
			}
			rel, relErr := filepath.Rel(repoRoot, dir)
			if relErr == nil {
				found = append(found, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(found)
	return found
}
