package commands

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tui "github.com/krewire/ui/tui/core"
	"pkg.krewire.com/go/core/errors"
)

func TestAuditSecurityPosture(t *testing.T) {
	tmp := t.TempDir()
	cleanEnv := "APP_SECRET=${env:APP_SECRET:-default-secret}\n"
	if err := os.WriteFile(filepath.Join(tmp, ".env.example"), []byte(cleanEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	issues := auditSecurityPosture(tmp)
	if len(issues) != 0 {
		t.Fatalf("expected 0 issues for clean config, got: %v", issues)
	}

	leakyEnv := "DB_PASSWORD=supersecretpassword\n"
	if err := os.WriteFile(filepath.Join(tmp, ".env.example"), []byte(leakyEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	issues = auditSecurityPosture(tmp)
	if len(issues) != 1 {
		t.Fatalf("expected 1 issue for leaky config, got: %v", issues)
	}
}

func TestAuditEnvReferences(t *testing.T) {
	tmp := t.TempDir()
	envWithVars := "DB_URL=${env:DB_URL}\nDB_PORT=${DB_PORT:-5432}\n"
	if err := os.WriteFile(filepath.Join(tmp, ".env.example"), []byte(envWithVars), 0o600); err != nil {
		t.Fatal(err)
	}

	// Case 1: DB_URL is missing
	issues := auditEnvReferences(tmp)
	if len(issues) != 1 {
		t.Fatalf("expected 1 issue for missing DB_URL, got: %v", issues)
	}

	// Case 2: DB_URL is defined in .env
	if err := os.WriteFile(filepath.Join(tmp, ".env"), []byte("DB_URL=postgres://localhost/db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	issues = auditEnvReferences(tmp)
	if len(issues) != 0 {
		t.Fatalf("expected 0 issues after adding .env, got: %v", issues)
	}
}

func TestRunVetVuln(t *testing.T) {
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()

	goMod := "module example.com/testvuln\n\ngo 1.27.1\n"
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte(goMod), 0o600); err != nil {
		t.Fatal(err)
	}

	mainCode := `package main

func main() {}
`
	if err := os.WriteFile(filepath.Join(tmp, "main.go"), []byte(mainCode), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(orig) }()

	fs := flag.NewFlagSet("vet", flag.ContinueOnError)
	RegisterVet(fs)
	_ = fs.Set("vuln", "true")

	code := RunVet(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("got exit code %v, want ExitCodeSuccess (0)", code)
	}
}

func TestLintKiwFiles(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "components"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "node_modules", "x"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "components", "Ok.kiw"), []byte("{#if a}<p>{a}</p>{/if}"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "components", "Bad.kiw"), []byte("<div>\n{#if a}\n</div>"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "node_modules", "x", "Skip.kiw"), []byte("{#if"), 0o644)
	issues := lintKiwFiles(root)
	if len(issues) != 1 || !strings.HasPrefix(issues[0], "components/Bad.kiw:2:1: {#if} is never closed") {
		t.Errorf("issues = %q", issues)
	}
}

func TestVetRenderModes(t *testing.T) {
	rep := vetReport{
		Module:     "example.com/demo",
		DurationMS: 42,
		Checks: []vetCheckItem{
			{Category: "go-vet", Name: "go vet ./...", Status: "pass", Detail: "zero static analysis diagnostics"},
			{Category: "sec", Name: "regression", Status: "fail", Detail: ".env.example:1 plaintext secret"},
			{Category: "vuln", Name: "govulncheck", Status: "info", Detail: "not installed"},
		},
	}
	rep.recount()
	if rep.Passed || rep.PassCount != 1 || rep.FailCount != 1 || rep.InfoCount != 1 {
		t.Fatalf("unexpected recount: %+v", rep)
	}

	jsonOut := captureRenderStdout(t, func() { renderVetReport(rep, tui.ModeJSON) })
	var decoded vetReport
	if err := json.Unmarshal([]byte(jsonOut), &decoded); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, jsonOut)
	}
	if decoded.Module != "example.com/demo" || decoded.FailCount != 1 {
		t.Fatalf("unexpected decoded report: %+v", decoded)
	}

	agentOut := captureRenderStdout(t, func() { renderVetReport(rep, tui.ModeAgent) })
	if !strings.Contains(agentOut, "vet status=failed module=example.com/demo pass=1 fail=1") {
		t.Fatalf("unexpected agent output: %s", agentOut)
	}
	if !strings.Contains(agentOut, "FAIL [sec] regression:") {
		t.Fatalf("missing fail line in agent output: %s", agentOut)
	}

	plainOut := captureRenderStdout(t, func() { renderVetReport(rep, tui.ModePlain) })
	if !strings.Contains(plainOut, "krew vet") || !strings.Contains(plainOut, "FAILED") {
		t.Fatalf("unexpected plain output: %s", plainOut)
	}

	coloredOut := captureRenderStdout(t, func() { renderVetReport(rep, tui.ModeColored) })
	if !strings.Contains(coloredOut, "krew vet") || !strings.Contains(coloredOut, "FAILED") {
		t.Fatalf("unexpected colored output: %s", coloredOut)
	}
}

func TestRunVet_JSONAndAgentModes(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/vetmodes\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "main.go"), []byte("package main\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	chdir(t, tmp)

	jsonOut := captureRenderStdout(t, func() {
		fs := flag.NewFlagSet("vet", flag.ContinueOnError)
		RegisterVet(fs)
		if err := fs.Parse([]string{"--json"}); err != nil {
			t.Fatal(err)
		}
		if code := RunVet(fs); code != errs.ExitCodeSuccess {
			t.Fatalf("RunVet(--json) = %v, want 0", code)
		}
	})
	var decoded vetReport
	if err := json.Unmarshal([]byte(jsonOut), &decoded); err != nil {
		t.Fatalf("invalid json output: %v\n%s", err, jsonOut)
	}
	if !decoded.Passed {
		t.Fatalf("expected passed=true, got %+v", decoded)
	}

	agentOut := captureRenderStdout(t, func() {
		fs := flag.NewFlagSet("vet", flag.ContinueOnError)
		RegisterVet(fs)
		if err := fs.Parse([]string{"--agent"}); err != nil {
			t.Fatal(err)
		}
		if code := RunVet(fs); code != errs.ExitCodeSuccess {
			t.Fatalf("RunVet(--agent) = %v, want 0", code)
		}
	})
	if !strings.Contains(agentOut, "vet status=passed module=example.com/vetmodes") {
		t.Fatalf("unexpected agent output: %s", agentOut)
	}
}
