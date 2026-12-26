package commands

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"os"
	"strings"
	"testing"

	tui "github.com/krewire/ui/tui/core"
	"pkg.krewire.com/go/core/model"
)

func captureRenderStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	oldPrompt := promptOut
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	promptOut = w
	fn()
	_ = w.Close()
	os.Stdout = old
	promptOut = oldPrompt
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()
	return buf.String()
}

func TestVerifyRenderModes(t *testing.T) {
	evPass := model.VerificationEvidence{
		GateID:      "fmt",
		Type:        model.GateTypeFormat,
		Description: "Format check",
		Command:     "gofmt -l .",
		Required:    true,
		Status:      model.GatePassed,
		ExitCode:    0,
		DurationMs:  12,
	}
	evPass.EvidenceHash = evPass.ComputeHash("abcdef1234567890")
	evFail := model.VerificationEvidence{
		GateID:      "test",
		Type:        model.GateTypeTest,
		Description: "Test suite",
		Command:     "go test ./...",
		Required:    true,
		Status:      model.GateFailed,
		ExitCode:    1,
		DurationMs:  45,
		Output:      "FAIL example.com/pkg\nexpected 1 got 2",
	}
	evFail.EvidenceHash = evFail.ComputeHash("abcdef1234567890")
	rec := model.NewTaskVerificationRecord("t-1", "my-agent", "abcdef1234567890", true, []model.VerificationEvidence{evPass, evFail})

	jsonOut := captureRenderStdout(t, func() { renderVerifyRecord(rec, "", tui.ModeJSON) })
	var decoded model.TaskVerificationRecord
	if err := json.Unmarshal([]byte(jsonOut), &decoded); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, jsonOut)
	}
	if decoded.TaskID != "t-1" || decoded.AgentID != "my-agent" || decoded.OverallVerified {
		t.Fatalf("unexpected decoded record: %+v", decoded)
	}

	agentOut := captureRenderStdout(t, func() { renderVerifyRecord(rec, "", tui.ModeAgent) })
	if !strings.Contains(agentOut, "verify status=not_verified task=t-1 agent=my-agent") {
		t.Fatalf("unexpected agent output: %s", agentOut)
	}
	if !strings.Contains(agentOut, "ERR test: FAIL example.com/pkg") {
		t.Fatalf("missing ERR line in agent output: %s", agentOut)
	}

	plainOut := captureRenderStdout(t, func() { renderVerifyRecord(rec, "", tui.ModePlain) })
	if !strings.Contains(plainOut, "Task Verification Evidence Record [t-1]") || !strings.Contains(plainOut, "[FAIL] test") {
		t.Fatalf("unexpected plain output: %s", plainOut)
	}

	coloredOut := captureRenderStdout(t, func() { renderVerifyRecord(rec, "", tui.ModeColored) })
	if !strings.Contains(coloredOut, "Task Verification Evidence Record [t-1]") || !strings.Contains(coloredOut, "[FAIL] test") {
		t.Fatalf("unexpected colored output: %s", coloredOut)
	}
}

func TestResolveVerifyOutputModePreservesAgentFlag(t *testing.T) {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	RegisterVerify(fs)
	if err := fs.Parse([]string{"--agent", "custom-agent", "--agent-mode"}); err != nil {
		t.Fatal(err)
	}
	if got := flagValue(fs, "agent"); got != "custom-agent" {
		t.Fatalf("expected agent=custom-agent, got %q", got)
	}
	if got := resolveVerifyOutputMode(fs); got != tui.ModeAgent {
		t.Fatalf("expected ModeAgent, got %v", got)
	}
}
