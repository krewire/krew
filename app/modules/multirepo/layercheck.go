package multirepo

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
)

const krewireModulePrefix = "github.com/krewire/"

var krewireLayerHints = map[string]int{
	"go":                1,
	"krewire":           1,
	"ui":                2,
	"tui":               2,
	"agent":             2,
	"krew":              3,
	"services":          4,
	"dash":              5,
	"internal":          5,
	"krewire.com":       5,
	"krewire.github.io": 5,
}

// ImportViolation describes an architecture layering, dependency boundary, or isolation violation.
type ImportViolation struct {
	SourceRepo   string `json:"source_repo"`
	SourceModule string `json:"source_module,omitempty"`
	File         string `json:"file,omitempty"`
	TargetImport string `json:"target_import"`
	Rule         string `json:"rule"`
	Message      string `json:"message"`
}

// ImportCheckResult is returned by CheckImport / CheckImportWithTopology for pre-flight validation.
type ImportCheckResult struct {
	Allowed   bool             `json:"allowed"`
	Violation *ImportViolation `json:"violation,omitempty"`
}

// CheckImportWithTopology validates targetImport against both generic workspace
// DAG/layering boundaries (derived from topo's go.work & go.mod prefixes) and
// Krewire-specific ecosystem invariants when sourceRepo is a github.com/krewire/* repo.
func CheckImportWithTopology(topo *Topology, sourceRepo, sourceModule, targetImport string) ImportCheckResult {
	sourceRepo = strings.TrimSpace(sourceRepo)
	sourceModule = strings.TrimSpace(sourceModule)
	targetImport = strings.TrimSpace(targetImport)

	// 1. Generic workspace DAG & sibling boundary check (works for any user project).
	if topo != nil {
		var srcInfo *RepoInfo
		var tgtInfo *RepoInfo
		for i := range topo.Repos {
			r := &topo.Repos[i]
			if r.Name == sourceRepo {
				srcInfo = r
			}
			if r.ModulePrefix != "" && (targetImport == r.ModulePrefix || strings.HasPrefix(targetImport, r.ModulePrefix+"/")) {
				tgtInfo = r
			}
		}

		if srcInfo != nil && tgtInfo != nil && srcInfo.Name != tgtInfo.Name {
			if tgtInfo.Layer > srcInfo.Layer {
				return deny(sourceRepo, sourceModule, "", targetImport, "downward_only_layering",
					fmt.Sprintf("%s (Layer %d) must not import higher-layer %s (Layer %d: %q)", sourceRepo, srcInfo.Layer, tgtInfo.Name, tgtInfo.Layer, targetImport))
			}
			declared := false
			for _, dep := range srcInfo.SiblingDeps {
				if dep == tgtInfo.Name {
					declared = true
					break
				}
			}
			if !declared && srcInfo.HasGoWork {
				return deny(sourceRepo, sourceModule, "", targetImport, "undeclared_sibling_import",
					fmt.Sprintf("%s imports %s (%q) which is not declared in %s/go.work", sourceRepo, tgtInfo.Name, targetImport, sourceRepo))
			}
		}

		// Only apply Krewire-internal rules if this workspace actually belongs to github.com/krewire/*.
		if srcInfo != nil && !strings.HasPrefix(srcInfo.ModulePrefix, krewireModulePrefix) {
			return ImportCheckResult{Allowed: true}
		}
	}

	// 2. Krewire ecosystem-specific invariants.
	return CheckImport(sourceRepo, sourceModule, targetImport)
}

// CheckImport validates whether a Krewire ecosystem repo/module may import targetImport.
func CheckImport(sourceRepo, sourceModule, targetImport string) ImportCheckResult {
	sourceRepo = strings.TrimSpace(sourceRepo)
	sourceModule = strings.TrimSpace(sourceModule)
	targetImport = strings.TrimSpace(targetImport)

	// Rule 1: Third-party isolation guard for foundational `go` / `krewire` monorepo.
	if (sourceRepo == "go" || sourceRepo == "krewire") && isThirdPartyImport(targetImport) {
		switch sourceModule {
		case "data/mysql", "data/postgres", "data/sqlite", "data/redis", "data/orm", "web/server", "web/svelte", "web/tailwind", "web/vue":
		default:
			return deny(sourceRepo, sourceModule, "", targetImport, "third_party_isolation",
				fmt.Sprintf("go/%s cannot import third-party package %q; external dependencies belong in adapter modules", sourceModule, targetImport))
		}
	}

	var rest string
	var targetRepo, targetMod, targetSub string
	if strings.HasPrefix(targetImport, "pkg.krewire.com/go/") {
		targetRepo = "go"
		rest = strings.TrimPrefix(targetImport, "pkg.krewire.com/go/")
		parts := strings.Split(rest, "/")
		if len(parts) > 0 {
			targetMod = parts[0]
		}
		if len(parts) > 1 {
			targetSub = parts[0] + "/" + parts[1]
		}
	} else {
		if !strings.HasPrefix(targetImport, krewireModulePrefix) {
			return ImportCheckResult{Allowed: true}
		}
		rest = strings.TrimPrefix(targetImport, krewireModulePrefix)
		parts := strings.Split(rest, "/")
		targetRepo = parts[0]
		if len(parts) > 1 {
			targetMod = parts[1]
		}
		if len(parts) > 2 {
			targetSub = parts[1] + "/" + parts[2]
		}
	}

	// Rule 2: Layer 1 kernel guards (`go/core/errors` and `go/core/model`).
	if (sourceRepo == "go" || sourceRepo == "krewire") && (sourceModule == "errs" || sourceModule == "core/errors") {
		if (targetRepo != "go" && targetRepo != "krewire") || (targetMod != "errs" && targetSub != "core/errors") {
			return deny(sourceRepo, sourceModule, "", targetImport, "layer1_kernel_guard",
				fmt.Sprintf("go/core/errors (Layer 1) may only depend on the Go standard library, not %q", targetImport))
		}
	}
	if (sourceRepo == "go" || sourceRepo == "krewire") && (sourceModule == "model" || sourceModule == "core/model") {
		if (targetRepo != "go" && targetRepo != "krewire") || (targetMod != "model" && targetSub != "core/model" && targetMod != "errs" && targetSub != "core/errors") {
			return deny(sourceRepo, sourceModule, "", targetImport, "layer1_kernel_guard",
				fmt.Sprintf("go/core/model (Layer 1) may only depend on stdlib and go/core/errors, not %q", targetImport))
		}
	}

	// Rule 3: `tui/term` leaf package guard.
	if sourceRepo == "tui" && sourceModule == "term" && (targetMod == "core" || targetSub == "tui/core") {
		return deny(sourceRepo, sourceModule, "", targetImport, "tui_leaf_guard",
			"tui/term is a leaf package and must never import tui/core")
	}

	// Rule 4: Zero lateral peer coupling at Layer 4 & Layer 5.
	// The `services` repository packages the former `auth` and `cloud` platforms
	// as sub-modules, so those sub-platforms may import one another freely inside
	// the repository. Cross-repository peer coupling still applies: Dash may not
	// link the private Cloud control plane, while Auth's public contracts remain
	// importable by Dash.
	if sourceRepo == "services" && targetRepo == "dash" {
		return deny(sourceRepo, sourceModule, "", targetImport, "zero_peer_coupling",
			fmt.Sprintf("services must never import peer platform dash (%q)", targetImport))
	}
	if sourceRepo == "dash" && targetRepo == "services" && targetMod == "cloud" {
		return deny(sourceRepo, sourceModule, "", targetImport, "zero_peer_coupling",
			fmt.Sprintf("dash must never import private cloud packages from services (%q)", targetImport))
	}

	// Rule 5: Tooling isolation guard — no Layer 2 repo may import `krew`.
	if targetRepo == "krew" && sourceRepo != "krew" {
		return deny(sourceRepo, sourceModule, "", targetImport, "tooling_isolation",
			fmt.Sprintf("%s must never import CLI toolchain krew (%q)", sourceRepo, targetImport))
	}

	// Rule 6: Strict downward-only dependencies (Layer N -> Layer < N).
	srcLayer := krewireLayerHints[sourceRepo]
	tgtLayer := krewireLayerHints[targetRepo]
	if srcLayer > 0 && tgtLayer > 0 {
		if (sourceRepo == "krewire" || sourceRepo == "go") && targetRepo != "krewire" && targetRepo != "go" {
			return deny(sourceRepo, sourceModule, "", targetImport, "downward_only_layering",
				fmt.Sprintf("krewire (Layer 1-2) must not import %s (%q)", targetRepo, targetImport))
		}
		if tgtLayer > srcLayer {
			return deny(sourceRepo, sourceModule, "", targetImport, "downward_only_layering",
				fmt.Sprintf("%s (Layer %d) must not import higher-layer %s (Layer %d: %q)", sourceRepo, srcLayer, targetRepo, tgtLayer, targetImport))
		}
	}

	return ImportCheckResult{Allowed: true}
}

// CheckRepoImports parses all non-vendor Go files in repoDir using go/parser
// (ImportsOnly) and validates every import against workspace & architecture rules.
func CheckRepoImports(topo *Topology, repoDir, repoName string) ([]ImportViolation, error) {
	fset := token.NewFileSet()
	var violations []ImportViolation

	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "node_modules" || name == "testdata" || name == "templates" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}

		rel, _ := filepath.Rel(repoDir, path)
		relSlash := filepath.ToSlash(rel)
		sourceModule := strings.Split(relSlash, "/")[0]

		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return nil
		}
		for _, imp := range file.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			res := CheckImportWithTopology(topo, repoName, sourceModule, impPath)
			if !res.Allowed && res.Violation != nil {
				v := *res.Violation
				v.File = relSlash
				violations = append(violations, v)
			}
		}
		return nil
	})
	return violations, err
}

func isThirdPartyImport(imp string) bool {
	if strings.HasPrefix(imp, krewireModulePrefix) || strings.HasPrefix(imp, "pkg.krewire.com/go/") {
		return false
	}
	firstSeg := strings.Split(imp, "/")[0]
	return strings.Contains(firstSeg, ".")
}

func deny(srcRepo, srcMod, file, target, rule, msg string) ImportCheckResult {
	return ImportCheckResult{
		Allowed: false,
		Violation: &ImportViolation{
			SourceRepo:   srcRepo,
			SourceModule: srcMod,
			File:         file,
			TargetImport: target,
			Rule:         rule,
			Message:      msg,
		},
	}
}
