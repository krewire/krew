package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderSecurityAssuranceReport_CleanProject(t *testing.T) {
	dir := t.TempDir()

	// Write clean go.mod
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo-service\n\ngo 1.26\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	regressions := renderSecurityAssuranceReport(&buf, dir)

	if len(regressions) != 0 {
		t.Fatalf("expected 0 regressions for clean project, got: %v", regressions)
	}

	out := buf.String()
	if !strings.Contains(out, "Security Assurance Report") {
		t.Errorf("output missing expected workload header: %s", out)
	}
	if !strings.Contains(out, "[VERIFIED CONTROLS — Active By Default]") {
		t.Errorf("output missing verified controls section: %s", out)
	}
	if !strings.Contains(out, "[CONFIGURATION-DEPENDENT CONTROLS") {
		t.Errorf("output missing config-dependent controls section: %s", out)
	}
	if !strings.Contains(out, "[RESIDUAL RISKS & DEVELOPER RESPONSIBILITIES]") {
		t.Errorf("output missing residual risks section: %s", out)
	}
	if !strings.Contains(out, "Zero hardcoded plaintext credentials detected") {
		t.Errorf("output missing secret hygiene confirmation: %s", out)
	}
}

func TestRenderSecurityAssuranceReport_DetectsRegressions(t *testing.T) {
	dir := t.TempDir()

	// Insecure .env.example with plaintext password
	insecureEnv := "DB_PASSWORD=super_secret_hardcoded_pwd\n"
	if err := os.WriteFile(filepath.Join(dir, ".env.example"), []byte(insecureEnv), 0644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	regressions := renderSecurityAssuranceReport(&buf, dir)

	if len(regressions) < 1 {
		t.Fatalf("expected at least 1 regression (plaintext password), got: %v", regressions)
	}

	out := buf.String()
	if !strings.Contains(out, "[REGRESSION]") {
		t.Errorf("expected regression flag in output: %s", out)
	}
	if !strings.Contains(out, "plaintext secret detected") {
		t.Errorf("expected plaintext secret detection: %s", out)
	}
}
