package audit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/krewire/krew/app/modules/audit"
)

func TestAuditDetectsDeadCodeAndSecurityIssues(t *testing.T) {
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "sample")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	src := `package sample

import (
	"crypto/md5"
	"crypto/tls"
	"fmt"
)

type deadType struct{}

const deadConst = "x"

func deadHelper() int {
	_ = md5.New()
	_ = &tls.Config{InsecureSkipVerify: true}
	_ = fmt.Sprintf("SELECT * FROM users WHERE name = %s", "alice")
	return 1
	_ = 2
}

// TODO: clean up stub
func Active() string {
	panic("not implemented")
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "sample.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := audit.Run(dir, audit.Options{FailOn: audit.SeverityHigh})
	if err != nil {
		t.Fatalf("audit.Run: %v", err)
	}
	if rep.Summary.Passed {
		t.Fatal("expected audit to fail with FailOn=high")
	}

	seen := make(map[string]bool)
	for _, f := range rep.Findings {
		seen[f.RuleID] = true
	}
	for _, want := range []string{"SEC-002", "SEC-004", "SEC-005", "SEC-008", "DEAD-001", "DEAD-002", "DEAD-003", "DEAD-004", "HLT-002", "HLT-003", "HLT-004"} {
		if !seen[want] {
			t.Errorf("expected rule %s in findings; got %+v", want, rep.Findings)
		}
	}

	stamped, latest, err := audit.WriteReport(dir, rep, "")
	if err != nil {
		t.Fatalf("WriteReport: %v", err)
	}
	if _, err := os.Stat(stamped); err != nil {
		t.Fatalf("stamped report missing: %v", err)
	}
	raw, err := os.ReadFile(latest)
	if err != nil {
		t.Fatalf("read latest report: %v", err)
	}
	var decoded audit.Report
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal latest report: %v", err)
	}
	if decoded.SchemaVersion != audit.SchemaVersion || decoded.Summary.Total != len(rep.Findings) {
		t.Fatalf("unexpected decoded report: %+v", decoded.Summary)
	}
}
