// Package multirepo provides generic multi-repository and multi-module discovery,
// dependency topology, go.work synchronization checks, architecture import guards,
// and Docs-as-Code integrity verification for both user projects and the Krewire ecosystem.
package multirepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// RepoInfo describes a single repository or workspace unit.
type RepoInfo struct {
	Name         string   `json:"name"`
	Path         string   `json:"path"`
	Layer        int      `json:"layer"`
	ModulePrefix string   `json:"module_prefix,omitempty"`
	HasGoWork    bool     `json:"has_go_work"`
	GoVersion    string   `json:"go_version,omitempty"`
	LocalModules []string `json:"local_modules,omitempty"`
	SiblingDeps  []string `json:"sibling_deps,omitempty"`
	GitBranch    string   `json:"git_branch,omitempty"`
	GitDirty     bool     `json:"git_dirty"`
	HasREADME    bool     `json:"has_readme"`
	HasAGENTS    bool     `json:"has_agents"`
}

// Topology captures the discovered multi-repo graph, affected state, and topological commit order.
type Topology struct {
	EcosystemRoot string     `json:"ecosystem_root"`
	Repos         []RepoInfo `json:"repos"`
	DirtyRepos    []string   `json:"dirty_repos,omitempty"`
	AffectedRepos []string   `json:"affected_repos,omitempty"`
	CommitOrder   []string   `json:"commit_order"`
}

// FindEcosystemRoot walks upward from startDir to locate a multi-repo parent
// directory (a directory without its own go.work that contains 2+ sibling
// project directories with go.work, go.mod, or krewire.yaml).
// If no multi-repo parent exists, it returns the nearest project root (containing
// go.work, go.mod, or krewire.yaml) or startDir itself.
func FindEcosystemRoot(startDir string) string {
	cur, err := filepath.Abs(startDir)
	if err != nil {
		return startDir
	}

	nearestProject := ""
	for {
		if nearestProject == "" && hasProjectMarker(cur) {
			nearestProject = cur
		}
		if looksLikeMultiRepoRoot(cur) {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			if nearestProject != "" {
				return nearestProject
			}
			abs, _ := filepath.Abs(startDir)
			return abs
		}
		cur = parent
	}
}

func hasProjectMarker(dir string) bool {
	for _, m := range []string{"go.work", "go.mod", "krewire.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, m)); err == nil {
			return true
		}
	}
	return false
}

func looksLikeMultiRepoRoot(dir string) bool {
	// A multi-repo root coordinates sibling repositories rather than being a single go.work/go.mod itself.
	if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	matches := 0
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		sub := filepath.Join(dir, entry.Name())
		if hasProjectMarker(sub) {
			matches++
			if matches >= 2 {
				return true
			}
		}
	}
	return false
}

// DiscoverTopology scans root for project repositories, parses their go.work
// manifests and Git status, computes topological layers dynamically from the
// sibling dependency DAG, and derives affected repos and bottom-up commit order.
func DiscoverTopology(startDir string) (*Topology, error) {
	root := FindEcosystemRoot(startDir)

	var repos []RepoInfo
	if looksLikeMultiRepoRoot(root) {
		entries, err := os.ReadDir(root)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			repoDir := filepath.Join(root, entry.Name())
			if !isRepoDir(repoDir) {
				continue
			}
			repos = append(repos, inspectRepo(repoDir, entry.Name()))
		}
	} else {
		// Single-repo mode (user project with go.work, go.mod, or krewire.yaml).
		repos = append(repos, inspectRepo(root, filepath.Base(root)))
	}

	assignTopologicalLayers(repos)

	// Sort deterministically by (Layer, Name) for bottom-up ordering.
	sort.Slice(repos, func(i, j int) bool {
		if repos[i].Layer != repos[j].Layer {
			return repos[i].Layer < repos[j].Layer
		}
		return repos[i].Name < repos[j].Name
	})

	topo := &Topology{
		EcosystemRoot: root,
		Repos:         repos,
	}

	reverseDeps := make(map[string][]string)
	for _, r := range repos {
		topo.CommitOrder = append(topo.CommitOrder, r.Name)
		if r.GitDirty {
			topo.DirtyRepos = append(topo.DirtyRepos, r.Name)
		}
		for _, dep := range r.SiblingDeps {
			reverseDeps[dep] = append(reverseDeps[dep], r.Name)
		}
	}

	// BFS from dirty repos to compute all transitively affected downstream repos.
	affectedSet := make(map[string]bool)
	queue := make([]string, 0, len(topo.DirtyRepos))
	for _, d := range topo.DirtyRepos {
		affectedSet[d] = true
		queue = append(queue, d)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, downstream := range reverseDeps[cur] {
			if !affectedSet[downstream] {
				affectedSet[downstream] = true
				queue = append(queue, downstream)
			}
		}
	}

	for _, r := range repos {
		if affectedSet[r.Name] {
			topo.AffectedRepos = append(topo.AffectedRepos, r.Name)
		}
	}

	return topo, nil
}

func inspectRepo(repoDir, name string) RepoInfo {
	info := RepoInfo{
		Name: name,
		Path: repoDir,
	}

	goWorkPath := filepath.Join(repoDir, "go.work")
	if _, err := os.Stat(goWorkPath); err == nil {
		info.HasGoWork = true
		ver, locals, siblings := parseGoWorkDetails(goWorkPath)
		info.GoVersion = ver
		info.LocalModules = locals
		info.SiblingDeps = siblings
	}

	info.ModulePrefix = detectModulePrefix(repoDir, info.LocalModules)

	if _, err := os.Stat(filepath.Join(repoDir, "README.md")); err == nil {
		info.HasREADME = true
	}
	if _, err := os.Stat(filepath.Join(repoDir, "AGENTS.md")); err == nil {
		info.HasAGENTS = true
	}

	info.GitBranch, info.GitDirty = inspectGit(repoDir)
	return info
}

func isRepoDir(dir string) bool {
	for _, m := range []string{"go.work", "go.mod", "krewire.yaml", ".git"} {
		if _, err := os.Stat(filepath.Join(dir, m)); err == nil {
			return true
		}
	}
	return false
}

// assignTopologicalLayers computes each repo's layer dynamically from its
// SiblingDeps DAG (roots = Layer 1, each dependent = max(dep.Layer) + 1).
// Non-Go / documentation-only repos with no Go workspace are placed at the top layer.
func assignTopologicalLayers(repos []RepoInfo) {
	byName := make(map[string]*RepoInfo, len(repos))
	for i := range repos {
		byName[repos[i].Name] = &repos[i]
	}

	visiting := make(map[string]bool)
	var compute func(name string) int
	compute = func(name string) int {
		r, ok := byName[name]
		if !ok {
			return 0
		}
		if r.Layer > 0 {
			return r.Layer
		}
		if visiting[name] {
			return 1 // cycle guard
		}
		visiting[name] = true
		maxDep := 0
		for _, dep := range r.SiblingDeps {
			if d := compute(dep); d > maxDep {
				maxDep = d
			}
		}
		delete(visiting, name)
		r.Layer = maxDep + 1
		return r.Layer
	}

	maxLayer := 1
	for i := range repos {
		if repos[i].HasGoWork || repos[i].ModulePrefix != "" {
			l := compute(repos[i].Name)
			if l > maxLayer {
				maxLayer = l
			}
		}
	}

	// Place non-Go repos (e.g., docs/static sites) at the top layer.
	for i := range repos {
		if repos[i].Layer == 0 {
			repos[i].Layer = maxLayer + 1
		}
	}
}

func detectModulePrefix(repoDir string, localModules []string) string {
	candidates := []string{filepath.Join(repoDir, "go.mod")}
	for _, m := range localModules {
		candidates = append(candidates, filepath.Join(repoDir, m, "go.mod"))
	}
	for _, gm := range candidates {
		b, err := os.ReadFile(gm)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "module ") {
				modPath := strings.TrimSpace(strings.TrimPrefix(t, "module "))
				parts := strings.Split(modPath, "/")
				if len(parts) >= 3 {
					return strings.Join(parts[:3], "/")
				}
				return modPath
			}
		}
	}
	return ""
}

func parseGoWorkDetails(path string) (goVersion string, localModules []string, siblingDeps []string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", nil, nil
	}
	siblingSet := make(map[string]bool)
	inUse := false
	for _, rawLine := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "go ") && !inUse {
			goVersion = strings.TrimSpace(strings.TrimPrefix(line, "go "))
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
		if entry == "" || strings.HasPrefix(entry, "//") {
			continue
		}
		if strings.HasPrefix(entry, "../") {
			parts := strings.Split(strings.TrimPrefix(entry, "../"), "/")
			if len(parts) > 0 && parts[0] != "" {
				siblingSet[parts[0]] = true
			}
		} else {
			localModules = append(localModules, entry)
		}
	}
	for s := range siblingSet {
		siblingDeps = append(siblingDeps, s)
	}
	sort.Strings(siblingDeps)
	return goVersion, localModules, siblingDeps
}

func inspectGit(repoDir string) (branch string, dirty bool) {
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); err != nil {
		return "", false
	}
	if out, err := exec.Command("git", "-C", repoDir, "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
		branch = strings.TrimSpace(string(out))
	}
	if out, err := exec.Command("git", "-C", repoDir, "status", "--porcelain").Output(); err == nil {
		dirty = len(strings.TrimSpace(string(out))) > 0
	}
	return branch, dirty
}
