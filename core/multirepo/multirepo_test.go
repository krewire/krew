package multirepo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckImport_Rules(t *testing.T) {
	cases := []struct {
		name      string
		srcRepo   string
		srcMod    string
		target    string
		wantAllow bool
		wantRule  string
	}{
		{"stdlib_allowed", "krewire", "errs", "fmt", true, ""},
		{"krewire_third_party_denied", "krewire", "orm", "github.com/jackc/pgx/v5", false, "third_party_isolation"},
		{"hub_third_party_allowed", "hub", "postgres", "github.com/jackc/pgx/v5", true, ""},
		{"model_to_errs_allowed", "krewire", "model", "github.com/krewire/krewire/errs", true, ""},
		{"model_to_web_denied", "krewire", "model", "github.com/krewire/krewire/web", false, "layer1_kernel_guard"},
		{"errs_to_model_denied", "krewire", "errs", "github.com/krewire/krewire/model", false, "layer1_kernel_guard"},
		{"tui_term_to_core_denied", "tui", "term", "github.com/krewire/tui/core", false, "tui_leaf_guard"},
		{"krewire_to_krew_denied", "krewire", "web", "github.com/krewire/krew/core", false, "tooling_isolation"},
		{"agent_to_krew_denied", "agent", "core", "github.com/krewire/krew/core", false, "tooling_isolation"},
		{"krew_to_agent_allowed", "krew", "core", "github.com/krewire/agent/core", true, ""},
		{"krew_to_services_denied", "krew", "core", "github.com/krewire/services/cloud/api", false, "downward_only_layering"},
		{"services_auth_to_cloud_allowed", "services", "auth", "github.com/krewire/services/cloud/api", true, ""},
		{"services_cloud_to_auth_allowed", "services", "cloud", "github.com/krewire/services/auth/rbac", true, ""},
		{"services_to_dash_denied", "services", "api", "github.com/krewire/dash/server", false, "zero_peer_coupling"},
		{"dash_to_cloud_denied", "dash", "api", "github.com/krewire/services/cloud/api", false, "zero_peer_coupling"},
		{"dash_to_auth_allowed", "dash", "api", "github.com/krewire/services/auth/identity", true, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := CheckImport(tc.srcRepo, tc.srcMod, tc.target)
			if res.Allowed != tc.wantAllow {
				t.Fatalf("CheckImport(%q, %q, %q) allowed=%v, want %v (violation=%+v)",
					tc.srcRepo, tc.srcMod, tc.target, res.Allowed, tc.wantAllow, res.Violation)
			}
			if !tc.wantAllow && (res.Violation == nil || res.Violation.Rule != tc.wantRule) {
				t.Fatalf("expected rule %q, got %+v", tc.wantRule, res.Violation)
			}
		})
	}
}

func TestCheckGoWorkSync(t *testing.T) {
	tmp := t.TempDir()

	// Repo 1: krewire (clean, go 1.27.3)
	krewireDir := filepath.Join(tmp, "krewire")
	mustMkdirAll(t, filepath.Join(krewireDir, "errs"))
	mustWriteFile(t, filepath.Join(krewireDir, "errs", "go.mod"), "module github.com/krewire/krewire/errs\n\ngo 1.27.3\n")
	mustWriteFile(t, filepath.Join(krewireDir, "go.work"), "go 1.27.3\n\nuse (\n\t./errs\n)\n")
	mustWriteFile(t, filepath.Join(krewireDir, "README.md"), "# krewire\n")
	mustWriteFile(t, filepath.Join(krewireDir, "AGENTS.md"), "# AGENTS\n")

	// Repo 2: hub (has stale use, missing local module, and go version mismatch)
	hubDir := filepath.Join(tmp, "hub")
	mustMkdirAll(t, filepath.Join(hubDir, "sqlite"))
	mustMkdirAll(t, filepath.Join(hubDir, "redis"))
	mustWriteFile(t, filepath.Join(hubDir, "sqlite", "go.mod"), "module github.com/krewire/hub/sqlite\n\ngo 1.27.0\n")
	mustWriteFile(t, filepath.Join(hubDir, "redis", "go.mod"), "module github.com/krewire/hub/redis\n\ngo 1.27.0\n")
	mustWriteFile(t, filepath.Join(hubDir, "go.work"), "go 1.27.0\n\nuse (\n\t./sqlite\n\t./nonexistent\n\t../krewire/errs\n)\n")
	mustWriteFile(t, filepath.Join(hubDir, "README.md"), "# hub\n")
	mustWriteFile(t, filepath.Join(hubDir, "AGENTS.md"), "# AGENTS\n")

	topo, err := DiscoverTopology(tmp)
	if err != nil {
		t.Fatalf("DiscoverTopology failed: %v", err)
	}
	if len(topo.Repos) != 2 {
		t.Fatalf("expected 2 repos, got %d", len(topo.Repos))
	}
	if topo.CommitOrder[0] != "krewire" || topo.CommitOrder[1] != "hub" {
		t.Fatalf("unexpected bottom-up commit order: %v", topo.CommitOrder)
	}

	syncReport := CheckGoWorkSync(topo)
	if syncReport.Clean {
		t.Fatalf("expected sync issues, got clean")
	}
	kinds := map[string]bool{}
	for _, iss := range syncReport.Issues {
		kinds[iss.Kind] = true
	}
	for _, want := range []string{"stale_use", "missing_local_module", "go_version_mismatch"} {
		if !kinds[want] {
			t.Errorf("expected sync issue kind %q, got issues: %+v", want, syncReport.Issues)
		}
	}
}

func TestCheckDocsIntegrity(t *testing.T) {
	tmp := t.TempDir()
	mustWriteFile(t, filepath.Join(tmp, "README.md"), "# OK\nSee [doc](docs/ok.md) and `[example](missing.md)`.\n")
	mustWriteFile(t, filepath.Join(tmp, "AGENTS.md"), "# AGENTS\nBroken: [nope](missing.md)\n")
	mustMkdirAll(t, filepath.Join(tmp, "docs"))
	mustWriteFile(t, filepath.Join(tmp, "docs", "ok.md"), "# OK\n")

	rep := CheckSingleDirDocs(tmp, "testrepo")
	if rep.Clean {
		t.Fatalf("expected broken link issue")
	}
	if len(rep.Issues) != 1 || rep.Issues[0].Target != "missing.md" {
		t.Fatalf("unexpected docs issues: %+v", rep.Issues)
	}
}

func TestGenericUserMultiRepoProject(t *testing.T) {
	tmp := t.TempDir()

	// Generic user workspace: core (Layer 1) <- api (Layer 2) <- web (Layer 3)
	coreDir := filepath.Join(tmp, "acme-core")
	mustMkdirAll(t, filepath.Join(coreDir, "domain"))
	mustWriteFile(t, filepath.Join(coreDir, "domain", "go.mod"), "module github.com/acme/acme-core/domain\n\ngo 1.27.3\n")
	mustWriteFile(t, filepath.Join(coreDir, "go.work"), "go 1.27.3\n\nuse (\n\t./domain\n)\n")
	mustWriteFile(t, filepath.Join(coreDir, "README.md"), "# Acme Core\n")

	apiDir := filepath.Join(tmp, "acme-api")
	mustMkdirAll(t, filepath.Join(apiDir, "srv"))
	mustWriteFile(t, filepath.Join(apiDir, "srv", "go.mod"), "module github.com/acme/acme-api/srv\n\ngo 1.27.3\n")
	mustWriteFile(t, filepath.Join(apiDir, "go.work"), "go 1.27.3\n\nuse (\n\t./srv\n\t../acme-core/domain\n)\n")
	mustWriteFile(t, filepath.Join(apiDir, "README.md"), "# Acme API\n")

	webDir := filepath.Join(tmp, "acme-web")
	mustMkdirAll(t, filepath.Join(webDir, "app"))
	mustWriteFile(t, filepath.Join(webDir, "app", "go.mod"), "module github.com/acme/acme-web/app\n\ngo 1.27.3\n")
	mustWriteFile(t, filepath.Join(webDir, "go.work"), "go 1.27.3\n\nuse (\n\t./app\n\t../acme-api/srv\n)\n")
	mustWriteFile(t, filepath.Join(webDir, "README.md"), "# Acme Web\n")

	topo, err := DiscoverTopology(webDir)
	if err != nil {
		t.Fatalf("DiscoverTopology failed: %v", err)
	}
	if len(topo.Repos) != 3 {
		t.Fatalf("expected 3 repos, got %d", len(topo.Repos))
	}
	if topo.CommitOrder[0] != "acme-core" || topo.CommitOrder[1] != "acme-api" || topo.CommitOrder[2] != "acme-web" {
		t.Fatalf("unexpected generic topological commit order: %v", topo.CommitOrder)
	}

	// api -> core (declared) is allowed; core -> api (upward) is denied; web -> core (undeclared) is denied.
	if res := CheckImportWithTopology(topo, "acme-api", "srv", "github.com/acme/acme-core/domain"); !res.Allowed {
		t.Fatalf("expected declared downward import to be allowed, got %+v", res.Violation)
	}
	if res := CheckImportWithTopology(topo, "acme-core", "domain", "github.com/acme/acme-api/srv"); res.Allowed || res.Violation.Rule != "downward_only_layering" {
		t.Fatalf("expected upward import to fail downward_only_layering, got %+v", res)
	}
	if res := CheckImportWithTopology(topo, "acme-web", "app", "github.com/acme/acme-core/domain"); res.Allowed || res.Violation.Rule != "undeclared_sibling_import" {
		t.Fatalf("expected undeclared sibling import to fail undeclared_sibling_import, got %+v", res)
	}

	// User project without AGENTS.md should pass DocsIntegrity cleanly.
	docsRep := CheckDocsIntegrity(topo)
	if !docsRep.Clean {
		t.Fatalf("expected user project without AGENTS.md to pass docs check, got: %+v", docsRep.Issues)
	}
}

func mustMkdirAll(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0755); err != nil {
		t.Fatal(err)
	}
}

func mustWriteFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
