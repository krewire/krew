package release

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	uicomponents "github.com/krewire/ui/web/components"
	"pkg.krewire.com/go/core/version"
)

func TestCompatibilityMatrix_InventoryAndOwnership(t *testing.T) {
	matrix := DefaultCompatibilityMatrix()
	if len(matrix) == 0 {
		t.Fatal("expected non-empty compatibility matrix")
	}

	seenIDs := make(map[string]bool)
	for _, b := range matrix {
		if b.ID == "" {
			t.Errorf("boundary missing ID: %+v", b)
		}
		if seenIDs[b.ID] {
			t.Errorf("duplicate boundary ID: %s", b.ID)
		}
		seenIDs[b.ID] = true

		if b.SourceModule == "" || b.TargetModule == "" {
			t.Errorf("boundary %s has empty source or target", b.ID)
		}
		if b.Owner == "" || !strings.HasPrefix(b.Owner, "@krewire/") {
			t.Errorf("boundary %s must have assigned owner starting with @krewire/, got %q", b.ID, b.Owner)
		}
		if b.Status != StatusSupported && b.Status != StatusBeta && b.Status != StatusExperimental && b.Status != StatusPlanned {
			t.Errorf("boundary %s has unknown status %q", b.ID, b.Status)
		}
	}
}

func TestRunQualification_Success(t *testing.T) {
	root, err := FindWorkspaceRoot()
	if err != nil {
		t.Skip("skipping workspace test outside go.work")
	}

	ctx := &QualificationContext{
		WorkspaceRoot: root,
		GitCommit:     "testcommit123",
	}

	report, err := RunQualification(ctx)
	if err != nil {
		t.Fatalf("RunQualification failed: %v", err)
	}

	if !report.OverallPassed {
		t.Errorf("expected qualification to pass, but OverallPassed=false; failedCount=%d", report.FailedCount)
		for _, r := range report.Results {
			if !r.Passed && !r.Skipped {
				t.Errorf("boundary %s failed: %s", r.BoundaryID, r.Error)
			}
		}
	}

	if report.PassedCount == 0 {
		t.Error("expected at least 1 passed boundary")
	}
	if report.SkippedCount == 0 {
		t.Error("expected skipped count > 0 for experimental/planned boundaries")
	}
	if report.GitCommit != "testcommit123" {
		t.Errorf("got GitCommit %q, want testcommit123", report.GitCommit)
	}

	// Verify formatting
	human := FormatHumanReadable(report)
	if !strings.Contains(human, "RELEASE QUALIFICATION REPORT") {
		t.Errorf("formatted text missing header: %s", human)
	}

	// Verify JSON export
	var buf bytes.Buffer
	if err := ExportJSON(report, &buf); err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}
	var unmarshaled QualificationReport
	if err := json.Unmarshal(buf.Bytes(), &unmarshaled); err != nil {
		t.Fatalf("unmarshal exported JSON failed: %v", err)
	}
	if unmarshaled.GitCommit != "testcommit123" {
		t.Errorf("unmarshaled commit %q != testcommit123", unmarshaled.GitCommit)
	}
}

func TestValidateUIPackageManifest(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "styles"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "styles", "krewire.css"), []byte("/* css */"), 0644); err != nil {
		t.Fatal(err)
	}

	valid := &uicomponents.Manifest{
		Package: uicomponents.PackageMeta{
			Name:    "@krewire/ui",
			Version: "0.2.0",
			Styles:  "styles/krewire.css",
		},
		Components: []uicomponents.ComponentMeta{{Name: "Button"}},
	}
	if err := validateUIPackageManifest(tmp, valid); err != nil {
		t.Fatalf("expected valid manifest to pass, got: %v", err)
	}

	cases := []struct {
		name string
		mod  func(m *uicomponents.Manifest)
	}{
		{"missing_name", func(m *uicomponents.Manifest) { m.Package.Name = "" }},
		{"malformed_version", func(m *uicomponents.Manifest) { m.Package.Version = "not-a-semver" }},
		{"empty_components", func(m *uicomponents.Manifest) { m.Components = nil }},
		{"missing_styles", func(m *uicomponents.Manifest) { m.Package.Styles = "styles/missing.css" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cp := *valid
			cp.Components = append([]uicomponents.ComponentMeta(nil), valid.Components...)
			tc.mod(&cp)
			if err := validateUIPackageManifest(tmp, &cp); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestRunQualification_VersionMismatchFails(t *testing.T) {
	ctx := &QualificationContext{
		WorkspaceRoot: "/tmp",
		GitCommit:     "sha123",
		ModuleVersions: map[string]version.Version{
			"krewire": version.MustParseVersion("0.2.0"),
			"ui":      version.MustParseVersion("0.4.0"), // Incompatible minor in 0.y.z!
		},
		ModuleRequirements: map[string]map[string]version.Version{},
	}

	report, err := RunQualification(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.OverallPassed {
		t.Fatal("expected qualification to fail due to incompatible minor version between krewire and ui")
	}

	var foundFail bool
	for _, r := range report.Results {
		if r.BoundaryID == "krewire-ui" {
			if r.Passed {
				t.Error("expected krewire-ui boundary to fail")
			}
			if !strings.Contains(r.Error, "incompatible version pair") {
				t.Errorf("unexpected error message: %s", r.Error)
			}
			foundFail = true
		}
	}
	if !foundFail {
		t.Error("did not find krewire-ui in results")
	}
}

func TestRunQualification_ContractBreakageFails(t *testing.T) {
	// Custom boundary with failing contract
	ctx := &QualificationContext{
		WorkspaceRoot: t.TempDir(),
		GitCommit:     "dummy",
		ModuleVersions: map[string]version.Version{
			"krewire": version.MustParseVersion("0.2.0"),
			"ui":      version.MustParseVersion("0.2.0"),
		},
	}

	// Running in empty temp directory will fail krewire-ui because components.json is missing
	report, err := RunQualification(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.OverallPassed {
		t.Fatal("expected qualification to fail in empty temp dir due to missing manifests")
	}

	if report.FailedCount == 0 {
		t.Fatal("expected failed count > 0")
	}
}

func TestRunQualification_ExperimentalSkippedDistinction(t *testing.T) {
	ctx := &QualificationContext{
		WorkspaceRoot: t.TempDir(),
		GitCommit:     "dummy",
		ModuleVersions: map[string]version.Version{
			"krewire": version.MustParseVersion("0.2.0"),
		},
		IncludeExperimental: false,
	}

	report, err := RunQualification(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var foundExperimental, foundPlanned bool
	for _, r := range report.Results {
		if r.BoundaryID == "cloud-mesh" {
			foundExperimental = true
			if !r.Skipped {
				t.Errorf("expected cloud-mesh to be skipped, got: %+v", r)
			}
			if !strings.Contains(r.Details, "Experimental") {
				t.Errorf("expected Experimental details, got: %s", r.Details)
			}
		}
		if r.BoundaryID == "dash-p2p" {
			foundPlanned = true
			if !r.Skipped {
				t.Errorf("expected dash-p2p to be skipped, got: %+v", r)
			}
			if !strings.Contains(r.Details, "Planned") {
				t.Errorf("expected Planned details, got: %s", r.Details)
			}
		}
	}
	if !foundExperimental {
		t.Error("cloud-mesh boundary not evaluated")
	}
	if !foundPlanned {
		t.Error("dash-p2p boundary not evaluated")
	}
}

func boundaryByID(t *testing.T, id string) IntegrationBoundary {
	t.Helper()
	for _, b := range DefaultCompatibilityMatrix() {
		if b.ID == id {
			return b
		}
	}
	t.Fatalf("boundary %s not in DefaultCompatibilityMatrix", id)
	return IntegrationBoundary{}
}

// TestCheckVersionGate_CompatibilityRule pins the ecosystem compatibility rule:
// the consumer's EcosystemRequires entry is the contract, and while it is
// pre-1.0.0 the producer must have the same minor and a patch >= the required one.
func TestCheckVersionGate_CompatibilityRule(t *testing.T) {
	v := version.MustParseVersion
	type reqs = map[string]map[string]version.Version
	cases := []struct {
		name     string
		boundary string
		actual   map[string]version.Version
		reqs     reqs
		wantErr  string // empty: the pair must be accepted
	}{
		{
			name:     "independently versioned consumer with propagated requirement",
			boundary: "krewire-krew",
			actual:   map[string]version.Version{"krewire": v("0.4.3"), "krew": v("0.2.0")},
			reqs:     reqs{"krew": {"krewire": v("0.4.3")}},
		},
		{
			name:     "pre-1.0 later patch satisfies requirement",
			boundary: "krewire-auth",
			actual:   map[string]version.Version{"krewire": v("0.4.7"), "auth": v("0.2.2")},
			reqs:     reqs{"auth": {"krewire": v("0.4.0")}},
		},
		{
			name:     "pre-1.0 stale minor requirement is rejected",
			boundary: "krewire-auth",
			actual:   map[string]version.Version{"krewire": v("0.4.3"), "auth": v("0.2.0")},
			reqs:     reqs{"auth": {"krewire": v("0.2.0")}},
			wantErr:  "auth requires krewire 0.2.0, but the workspace has krewire 0.4.3",
		},
		{
			name:     "pre-1.0 newer producer minor is rejected",
			boundary: "krewire-cloud",
			actual:   map[string]version.Version{"krewire": v("0.5.0"), "cloud": v("0.2.0")},
			reqs:     reqs{"cloud": {"krewire": v("0.4.3")}},
			wantErr:  "minor must be 0.4",
		},
		{
			name:     "pre-1.0 older producer patch is rejected",
			boundary: "krewire-krew",
			actual:   map[string]version.Version{"krewire": v("0.4.2"), "krew": v("0.2.0")},
			reqs:     reqs{"krew": {"krewire": v("0.4.3")}},
			wantErr:  "patch >= 3",
		},
		{
			name:     "post-1.0 same major and newer version is accepted",
			boundary: "auth-cloud",
			actual:   map[string]version.Version{"auth": v("1.3.0"), "cloud": v("0.9.0")},
			reqs:     reqs{"cloud": {"auth": v("1.2.5")}},
		},
		{
			name:     "post-1.0 different major is rejected",
			boundary: "auth-cloud",
			actual:   map[string]version.Version{"auth": v("2.0.0"), "cloud": v("0.9.0")},
			reqs:     reqs{"cloud": {"auth": v("1.2.5")}},
			wantErr:  "major must be 1",
		},
		{
			name:     "dependent without a declared requirement is rejected",
			boundary: "krewire-krew",
			actual:   map[string]version.Version{"krewire": v("0.4.3"), "krew": v("0.2.0")},
			reqs:     reqs{"krew": {}},
			wantErr:  "declares no EcosystemRequires entry",
		},
		{
			name:     "requirement on a module missing from the workspace is rejected",
			boundary: "auth-cloud",
			actual:   map[string]version.Version{"cloud": v("0.2.0")},
			reqs:     reqs{"cloud": {"auth": v("0.2.0")}},
			wantErr:  "auth is not checked out",
		},
		{
			name:     "consumer not checked out is not version-gated",
			boundary: "krewire-dash",
			actual:   map[string]version.Version{"krewire": v("0.4.3")},
			reqs:     reqs{},
		},
		{
			name:     "peer boundary on the same pre-1.0 line is accepted",
			boundary: "krew-dash",
			actual:   map[string]version.Version{"krew": v("0.2.0"), "dash": v("0.2.2")},
			reqs:     reqs{"dash": {}},
		},
		{
			name:     "peer boundary across pre-1.0 minors is rejected",
			boundary: "krew-dash",
			actual:   map[string]version.Version{"krew": v("0.3.0"), "dash": v("0.2.2")},
			reqs:     reqs{"dash": {}},
			wantErr:  "same minor in pre-1.0.0",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &QualificationContext{
				WorkspaceRoot:      t.TempDir(),
				ModuleVersions:     tc.actual,
				ModuleRequirements: tc.reqs,
			}
			err := checkVersionGate(ctx, boundaryByID(t, tc.boundary))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected %s to be accepted, got: %v", tc.boundary, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected %s to be rejected (%s), got nil", tc.boundary, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not mention %q", err, tc.wantErr)
			}
		})
	}
}

// A first-party module that is checked out but has no version file cannot be
// qualified, rather than being treated as absent.
func TestCheckVersionGate_CheckedOutModuleWithoutVersionFails(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "dash"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := &QualificationContext{
		WorkspaceRoot:      root,
		ModuleVersions:     map[string]version.Version{"krewire": version.MustParseVersion("0.4.3")},
		ModuleRequirements: map[string]map[string]version.Version{},
	}
	err := checkVersionGate(ctx, boundaryByID(t, "krewire-dash"))
	if err == nil || !strings.Contains(err.Error(), "declares no version") {
		t.Fatalf("expected checked-out dash without version file to fail, got: %v", err)
	}
}

// The qualification run must read requirements from the version files in the
// workspace, so a stale declaration fails the matrix end to end.
func TestRunQualification_StaleRequirementInWorkspaceFails(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go/core/version/version.go", "package version\n\nvar CurrentVersion = MustParseVersion(\"0.4.3\")\n")
	write("auth/version/version.go", "package version\n\nvar Version = version.MustParseVersion(\"0.2.0\")\n\nvar EcosystemRequires = map[string]version.Version{\n\t\"krewire\": version.MustParseVersion(\"0.2.0\"),\n}\n")
	write("auth/go.mod", "module github.com/krewire/auth\n\nrequire pkg.krewire.com/go/core v0.0.0\n")

	report, err := RunQualification(&QualificationContext{WorkspaceRoot: root, GitCommit: "dummy"})
	if err != nil {
		t.Fatalf("RunQualification: %v", err)
	}
	for _, r := range report.Results {
		if r.BoundaryID != "krewire-auth" {
			continue
		}
		if r.Passed || !strings.Contains(r.Error, "auth requires krewire 0.2.0, but the workspace has krewire 0.4.3") {
			t.Fatalf("krewire-auth = %+v, want stale-requirement failure", r)
		}
		return
	}
	t.Fatal("krewire-auth boundary not evaluated")
}

func TestDependsOnCore(t *testing.T) {
	cases := []struct {
		manifest string
		want     bool
	}{
		{"go 1.27.3\n\nuse (\n\t./core\n\t../go/app\n)\n", true},
		{"module github.com/krewire/dash\n\nrequire pkg.krewire.com/go/app v0.1.0\n", true},
		{"module github.com/krewire/cloud\n\nrequire github.com/krewire/auth v0.2.0\n", false},
		{"module example.com/other\n", false},
	}
	for _, c := range cases {
		if got := dependsOnCore(c.manifest); got != c.want {
			t.Errorf("dependsOnCore(%q) = %v, want %v", c.manifest, got, c.want)
		}
	}
}
