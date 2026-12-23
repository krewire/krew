package guard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGuard_BuiltInDisableAndCustomRules(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, ".krewire"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := `disable:
  - SLOP-002
rules:
  - id: CUSTOM-001
    description: Forbid raw os.Exit in library packages
    pattern: "os\\.Exit\\("
    include: ["*.go"]
    exclude: ["*_test.go"]
    severity: error
    message: "Return an error instead of os.Exit."
`
	if err := os.WriteFile(filepath.Join(tmp, ".krewire", "guard.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	src := `package demo
import "fmt"
import "os"
func run() {
	fmt.Println("debug")
	os.Exit(1)
}
`
	if err := os.WriteFile(filepath.Join(tmp, "demo.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}

	rep, err := Run(tmp, RunOptions{})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if rep.Passed {
		t.Fatalf("expected guard to fail on CUSTOM-001, got passed=true")
	}
	if rep.DisabledCount != 1 {
		t.Fatalf("DisabledCount = %d, want 1", rep.DisabledCount)
	}
	if len(rep.Findings) != 1 || rep.Findings[0].RuleID != "CUSTOM-001" {
		t.Fatalf("unexpected findings (SLOP-002 should be disabled): %+v", rep.Findings)
	}
}

func TestGuard_InitConfig(t *testing.T) {
	tmp := t.TempDir()
	path, err := InitConfig(tmp)
	if err != nil {
		t.Fatalf("InitConfig failed: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected %s to exist: %v", path, err)
	}
	if _, err := InitConfig(tmp); err == nil {
		t.Fatal("expected second InitConfig call to fail when file already exists")
	}
}

func TestGuard_GoRuleFiles(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "guard"), 0o755); err != nil {
		t.Fatal(err)
	}

	ruleGo := `package guard

var Disable = []string{"SLOP-002"}

var Rule = struct {
	ID          string
	Description string
	Pattern     string
	Include     []string
	Exclude     []string
	Severity    string
	Message     string
}{
	ID:          "GO-CUSTOM-001",
	Description: "Forbid fmt.Print in Go files",
	Pattern:     ` + "`fmt\\.Print`" + `,
	Include:     []string{"*.go"},
	Exclude:     []string{"*_test.go", "guard/*"},
	Severity:    "error",
	Message:     "Use structured logging instead of fmt.Print.",
}
`
	if err := os.WriteFile(filepath.Join(tmp, "guard", "no-fmt-print.go"), []byte(ruleGo), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "app.go"), []byte("package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"hi\") }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	rep, err := Run(tmp, RunOptions{})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if rep.Passed {
		t.Fatal("expected guard to fail on GO-CUSTOM-001")
	}
	if rep.DisabledCount != 1 {
		t.Fatalf("DisabledCount = %d, want 1", rep.DisabledCount)
	}
	if len(rep.Findings) != 1 || rep.Findings[0].RuleID != "GO-CUSTOM-001" {
		t.Fatalf("unexpected findings: %+v", rep.Findings)
	}
}
