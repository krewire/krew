package audit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func TestAuditDetectsSRPViolationsAndKiwSecurity(t *testing.T) {
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "monolith")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var b strings.Builder
	b.WriteString(`package monolith

import (
	"crypto/tls"
	"database/sql"
	"html/template"
	"net/http"
	"os/exec"
)

type GodService struct {
	F1, F2, F3, F4, F5, F6, F7, F8, F9, F10, F11, F12, F13 int
}

func (g *GodService) HandleAll(a, b, c, d, e, f, h int) {
	_ = tls.Config{}
	_ = sql.DB{}
	_ = template.Template{}
	_ = http.Client{}
	_ = exec.Cmd{}
	if a > 0 && b > 0 && c > 0 && d > 0 && e > 0 && f > 0 && h > 0 {
		if a == 1 || b == 1 || c == 1 || d == 1 || e == 1 || f == 1 || h == 1 {
			if a == 2 || b == 2 || c == 2 || d == 2 || e == 2 {
				_ = g
			}
		}
	}
}
`)
	if err := os.WriteFile(filepath.Join(pkgDir, "service.go"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	kiwSrc := `<a href="https://example.com" target="_blank">ext</a>
<button onclick="alert(1)">click</button>
<a href="javascript:void(0)">js</a>
`
	if err := os.WriteFile(filepath.Join(dir, "page.kiw"), []byte(kiwSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := audit.Run(dir, audit.Options{FailOn: audit.SeverityHigh, MaxFileLines: 20})
	if err != nil {
		t.Fatalf("audit.Run: %v", err)
	}
	seen := make(map[string]bool)
	for _, f := range rep.Findings {
		seen[f.RuleID] = true
	}
	for _, want := range []string{"SRP-001", "SRP-002", "SRP-003", "SRP-005", "SEC-009", "SEC-010", "SEC-011"} {
		if !seen[want] {
			t.Errorf("expected rule %s in findings; got %+v", want, rep.Findings)
		}
	}
	if len(rep.Decomposition) == 0 || len(rep.Decomposition[0].SuggestedSplits) == 0 {
		t.Fatalf("expected decomposition hints with suggested splits, got %+v", rep.Decomposition)
	}
}
