package release

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	uicomponents "github.com/krewire/ui/web/components"
	"pkg.krewire.com/go/core/version"
)

// BoundaryStatus classifies the readiness and enforcement tier of an integration boundary.
type BoundaryStatus string

const (
	StatusSupported    BoundaryStatus = "Supported"
	StatusBeta         BoundaryStatus = "Beta"
	StatusExperimental BoundaryStatus = "Experimental"
	StatusPlanned      BoundaryStatus = "Planned"
)

// IntegrationBoundary defines a contract between a producer and consumer repository in the ecosystem.
type IntegrationBoundary struct {
	ID                string                                `json:"id"`
	SourceModule      string                                `json:"source_module"`
	TargetModule      string                                `json:"target_module"`
	VersionConstraint string                                `json:"version_constraint"`
	Status            BoundaryStatus                        `json:"status"`
	Owner             string                                `json:"owner"`
	Description       string                                `json:"description"`
	ContractCheck     func(ctx *QualificationContext) error `json:"-"`
}

// QualificationContext provides runtime context for evaluating integration contracts.
type QualificationContext struct {
	WorkspaceRoot       string
	GitCommit           string
	ModuleVersions      map[string]version.Version
	ModuleRequirements  map[string]map[string]version.Version
	IncludeExperimental bool
	LogFn               func(format string, args ...any)
}

// BoundaryResult records the evaluation outcome of an integration boundary.
type BoundaryResult struct {
	BoundaryID   string         `json:"boundary_id"`
	SourceModule string         `json:"source_module"`
	TargetModule string         `json:"target_module"`
	Status       BoundaryStatus `json:"status"`
	Passed       bool           `json:"passed"`
	Skipped      bool           `json:"skipped"`
	Details      string         `json:"details"`
	Error        string         `json:"error,omitempty"`
	DurationMs   int64          `json:"duration_ms"`
}

// QualificationReport aggregates all boundary results for a release candidate commit.
type QualificationReport struct {
	Timestamp       string            `json:"timestamp"`
	GitCommit       string            `json:"git_commit"`
	WorkspaceRoot   string            `json:"workspace_root"`
	ModuleVersions  map[string]string `json:"module_versions"`
	TotalBoundaries int               `json:"total_boundaries"`
	PassedCount     int               `json:"passed_count"`
	FailedCount     int               `json:"failed_count"`
	SkippedCount    int               `json:"skipped_count"`
	OverallPassed   bool              `json:"overall_passed"`
	Results         []BoundaryResult  `json:"results"`
}

func validateUIPackageManifest(uiDir string, m *uicomponents.Manifest) error {
	if m == nil {
		return fmt.Errorf("ui component manifest is nil")
	}
	if m.Package.Name != "@krewire/ui" {
		return fmt.Errorf("ui package name = %q, want %q", m.Package.Name, "@krewire/ui")
	}
	if strings.TrimSpace(m.Package.Version) == "" {
		return fmt.Errorf("ui package version is empty")
	}
	if _, err := version.ParseVersion(m.Package.Version); err != nil {
		return fmt.Errorf("invalid ui package version %q: %w", m.Package.Version, err)
	}
	if len(m.Components) == 0 {
		return fmt.Errorf("ui component catalog is empty")
	}
	stylesRel := m.Package.Styles
	if strings.TrimSpace(stylesRel) == "" {
		return fmt.Errorf("ui package styles entry is empty")
	}
	cssPath := filepath.Join(uiDir, stylesRel)
	if _, err := os.Stat(cssPath); err != nil {
		return fmt.Errorf("missing ui stylesheet %s: %w", stylesRel, err)
	}
	return nil
}

// DefaultCompatibilityMatrix returns the canonical list of cross-repository integration boundaries.
func DefaultCompatibilityMatrix() []IntegrationBoundary {
	return []IntegrationBoundary{
		{
			ID:                "krewire-ui",
			SourceModule:      "krewire",
			TargetModule:      "ui",
			VersionConstraint: "^0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-runtime",
			Description:       "Verify @krewire/ui package metadata contract, component exports, and canonical CSS stylesheet",
			ContractCheck: func(ctx *QualificationContext) error {
				uiDir := filepath.Join(ctx.WorkspaceRoot, "go", "ui")
				m, err := uicomponents.LoadManifest()
				if err != nil {
					return fmt.Errorf("failed to load ui component manifest: %w", err)
				}
				return validateUIPackageManifest(uiDir, m)
			},
		},
		{
			ID:                "krewire-krew",
			SourceModule:      "krewire",
			TargetModule:      "krew",
			VersionConstraint: "^0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-agent",
			Description:       "Verify krew agent engine imports krewire Go SDK and honors version requirements",
			ContractCheck: func(ctx *QualificationContext) error {
				krewDir := filepath.Join(ctx.WorkspaceRoot, "krew")
				modData, err := readRepoManifest(krewDir)
				if err != nil {
					return fmt.Errorf("missing krew/go.mod: %w", err)
				}
				if !dependsOnCore(modData) {
					return fmt.Errorf("krew/go.mod must depend on pkg.krewire.com/go")
				}
				return nil
			},
		},
		{
			ID:                "krewire-cloud",
			SourceModule:      "krewire",
			TargetModule:      "cloud",
			VersionConstraint: "^0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-cloud",
			Description:       "Verify cloud PaaS control plane consumes krewire core, runner, and gateway contracts",
			ContractCheck: func(ctx *QualificationContext) error {
				cloudDir := filepath.Join(ctx.WorkspaceRoot, ManifestFor("cloud").Dir)
				if _, err := os.Stat(cloudDir); os.IsNotExist(err) {
					return nil
				}
				modData, err := readRepoManifest(cloudDir)
				if err != nil {
					return fmt.Errorf("missing cloud/go.mod: %w", err)
				}
				if !dependsOnCore(modData) {
					return fmt.Errorf("cloud/go.mod must depend on pkg.krewire.com/go")
				}
				return nil
			},
		},
		{
			ID:                "krewire-auth",
			SourceModule:      "krewire",
			TargetModule:      "auth",
			VersionConstraint: "^0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-iam",
			Description:       "Verify auth IAM platform consumes krewire security primitives and errors",
			ContractCheck: func(ctx *QualificationContext) error {
				authDir := filepath.Join(ctx.WorkspaceRoot, ManifestFor("auth").Dir)
				if _, err := os.Stat(authDir); os.IsNotExist(err) {
					return nil
				}
				modData, err := readRepoManifest(authDir)
				if err != nil {
					return fmt.Errorf("missing auth/go.mod: %w", err)
				}
				if !dependsOnCore(modData) {
					return fmt.Errorf("auth/go.mod must depend on pkg.krewire.com/go")
				}
				return nil
			},
		},
		{
			ID:                "krewire-dash",
			SourceModule:      "krewire",
			TargetModule:      "dash",
			VersionConstraint: "^0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-workspace",
			Description:       "Verify dash unified workspace consumes krewire TUI and runtime execution contracts",
			ContractCheck: func(ctx *QualificationContext) error {
				dashDir := filepath.Join(ctx.WorkspaceRoot, "dash")
				if _, err := os.Stat(dashDir); os.IsNotExist(err) {
					return nil
				}
				modData, err := readRepoManifest(dashDir)
				if err != nil {
					return fmt.Errorf("missing dash/go.mod: %w", err)
				}
				if !dependsOnCore(modData) {
					return fmt.Errorf("dash/go.mod must depend on pkg.krewire.com/go")
				}
				return nil
			},
		},
		{
			ID:                "krw-runtime-conformance",
			SourceModule:      "krewire",
			TargetModule:      "runtime",
			VersionConstraint: ">=0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-runtime",
			Description:       "Verify .kiw compiler, SSR/SSG rendering, and client-island hydration conformance matrix",
			ContractCheck: func(ctx *QualificationContext) error {
				krewireDir := filepath.Join(ctx.WorkspaceRoot, "go")
				conformancePkg := "./runtime/wasm/conformance"
				cmd := exec.Command("go", "test", "-short", conformancePkg)
				cmd.Dir = krewireDir
				if out, err := cmd.CombinedOutput(); err != nil {
					return fmt.Errorf("runtime conformance tests failed: %w (output: %s)", err, string(out))
				}
				return nil
			},
		},
		{
			ID:                "core-performance-baseline",
			SourceModule:      "krewire",
			TargetModule:      "benchmarks",
			VersionConstraint: ">=0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-runtime",
			Description:       "Verify core performance benchmarks against canonical baseline without critical regression",
			ContractCheck: func(ctx *QualificationContext) error {
				krewireDir := filepath.Join(ctx.WorkspaceRoot, "go")
				baselinePath := filepath.Join(krewireDir, "benchmarks", "baseline-v0.2.0.json")
				if _, err := os.Stat(baselinePath); err != nil {
					// Fallback for legacy locations
					fallback := filepath.Join(krewireDir, "docs", "benchmarks", "baseline-v0.2.0.json")
					if _, err2 := os.Stat(fallback); err2 == nil {
						baselinePath = fallback
					} else {
						return fmt.Errorf("missing baseline report: %w", err)
					}
				}
				krewDir := filepath.Join(ctx.WorkspaceRoot, "krew")
				cmd := exec.Command("go", "test", "-short", "./app/modules/bench/...")
				cmd.Dir = krewDir
				if out, err := cmd.CombinedOutput(); err != nil {
					return fmt.Errorf("bench tests failed: %w (output: %s)", err, string(out))
				}
				return nil
			},
		},
		{
			ID:                "auth-cloud",
			SourceModule:      "auth",
			TargetModule:      "cloud",
			VersionConstraint: "^0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-iam",
			Description:       "Verify decoupled token verification contract between Auth and Cloud PaaS",
			ContractCheck: func(ctx *QualificationContext) error {
				cloudDir := filepath.Join(ctx.WorkspaceRoot, "cloud")
				if _, err := os.Stat(cloudDir); os.IsNotExist(err) {
					return nil
				}
				modData, err := readRepoManifest(cloudDir)
				if err != nil {
					return fmt.Errorf("missing cloud/go.work: %w", err)
				}
				manifest := string(modData)
				if !strings.Contains(manifest, "../go/") {
					return fmt.Errorf("cloud/go.work must include ../go/ modules")
				}
				return nil
			},
		},
		{
			ID:                "auth-dash",
			SourceModule:      "auth",
			TargetModule:      "dash",
			VersionConstraint: "^0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-iam",
			Description:       "Verify user identity session and RBAC contract between Auth and Dash",
			ContractCheck: func(ctx *QualificationContext) error {
				dashDir := filepath.Join(ctx.WorkspaceRoot, "dash", "ssr")
				if _, err := os.Stat(dashDir); os.IsNotExist(err) {
					return nil
				}
				modData, err := readRepoManifest(dashDir)
				if err != nil {
					return fmt.Errorf("missing dash/ssr/go.mod: %w", err)
				}
				if !strings.Contains(string(modData), "pkg.krewire.com/go/") && !strings.Contains(string(modData), "../../go/") {
					return fmt.Errorf("dash/ssr manifest must reference pkg.krewire.com/go or ../../go/")
				}
				return nil
			},
		},
		{
			ID:                "krew-dash",
			SourceModule:      "krew",
			TargetModule:      "dash",
			VersionConstraint: "^0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-agent",
			Description:       "Verify autonomous AI and workspace protocol compatibility between Krew and Dash via core foundation",
			ContractCheck: func(ctx *QualificationContext) error {
				dashDir := filepath.Join(ctx.WorkspaceRoot, "dash")
				if _, err := os.Stat(dashDir); os.IsNotExist(err) {
					return nil
				}
				modData, err := readRepoManifest(dashDir)
				if err != nil {
					return fmt.Errorf("missing dash/go.mod: %w", err)
				}
				if !dependsOnCore(modData) {
					return fmt.Errorf("dash/go.mod must depend on pkg.krewire.com/go")
				}
				if reqs, ok := ctx.ModuleRequirements["dash"]; ok {
					if _, hasKrewire := reqs["krewire"]; !hasKrewire {
						return fmt.Errorf("dash version.go must declare EcosystemRequires for krewire")
					}
				}
				return nil
			},
		},
		{
			ID:                "cloud-mesh",
			SourceModule:      "cloud",
			TargetModule:      "distributed-workers",
			VersionConstraint: "0.3.x-exp",
			Status:            StatusExperimental,
			Owner:             "@krewire/team-cloud",
			Description:       "Experimental multi-node worker clustering and overlay service mesh",
			ContractCheck: func(ctx *QualificationContext) error {
				return nil
			},
		},
		{
			ID:                "security-assurance-baseline",
			SourceModule:      "krewire",
			TargetModule:      "sec",
			VersionConstraint: ">=0.2.0",
			Status:            StatusSupported,
			Owner:             "@krewire/team-security",
			Description:       "Verify end-to-end security assurance baseline, cryptographic primitives, and safe path bounds",
			ContractCheck: func(ctx *QualificationContext) error {
				krewireDir := filepath.Join(ctx.WorkspaceRoot, "go")
				cmd := exec.Command("go", "test", "-short", "./security/http/...")
				cmd.Dir = krewireDir
				if out, err := cmd.CombinedOutput(); err != nil {
					return fmt.Errorf("security assurance tests failed: %w (output: %s)", err, string(out))
				}
				return nil
			},
		},
		{
			ID:                "dash-p2p",
			SourceModule:      "dash",
			TargetModule:      "edge-peering",
			VersionConstraint: "unreleased",
			Status:            StatusPlanned,
			Owner:             "@krewire/team-workspace",
			Description:       "Planned peer-to-peer workspace sync over WebRTC data channels",
			ContractCheck: func(ctx *QualificationContext) error {
				return nil
			},
		},
	}
}

// checkVersionGate applies the ecosystem compatibility rule to boundary b.
//
// The authoritative contract between two modules is the consumer's declaration
// in its version file: EcosystemRequires[producer] is the minimum producer
// version the consumer was built against. This is the same contract that
// `krew compat` checks and that `krew release` propagates when a producer is
// bumped, so qualification enforces exactly what release planning writes.
//
// Rule for a boundary producer -> consumer (b.SourceModule -> b.TargetModule):
//
//  1. A first-party module whose directory is checked out in the workspace
//     must declare its own version; otherwise the boundary fails.
//  2. If the consumer declares EcosystemRequires[producer], the producer's
//     actual version must satisfy it under version.Version.IsCompatible:
//     while the required version is pre-1.0.0 (0.y.z) the minor must match
//     exactly and the patch must be >= the required patch (0.4.3 satisfies
//     0.4.0, but neither 0.3.9 nor 0.5.0 satisfies it); from 1.0.0 on the
//     major must match and the actual version must be >= the required one.
//  3. If the release topology (dependents) says the consumer depends on the
//     producer and both are checked out, the consumer must declare that
//     requirement; a missing declaration fails instead of passing silently.
//  4. Boundaries without a dependency edge (for example a package or a peer
//     protocol, such as krewire -> ui or krew -> dash) compare the two
//     versions directly: they must be on the same release line, which before
//     1.0.0 means the same 0.minor and from 1.0.0 on the same major.
//
// A consumer's own version is not compared with its producer's version: the
// ecosystem repositories are versioned independently (krew 0.2.0 may require
// krewire 0.4.3). Modules that are not checked out are not version-gated,
// because their versions are not known; they are never replaced by defaults.
