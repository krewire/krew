package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/krewire/krew/app/modules/multirepo"
	tui "github.com/krewire/ui/tui/core"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/model"
	"pkg.krewire.com/go/security/http"
)

// RegisterVerify registers flags for the krew verify command.
func RegisterVerify(fs *flag.FlagSet) {
	fs.Bool("json", false, "output verification record in machine-readable JSON format")
	fs.String("task", "active-task", "task identifier for evidence tracking")
	fs.String("agent", "krewire-agent", "agent identifier performing the verification")
	fs.Bool("agent-mode", false, "compact deterministic output for AI agents")
	fs.String("ledger", "", "path to tamper-evident ledger JSON file to append evidence block")
	fs.Bool("verify-ledger", false, "verify cryptographic integrity of existing ledger file without running gates")
	fs.Bool("docs", false, "include Docs-as-Code README/AGENTS and relative link integrity gate")
	tui.RegisterOutputFlags(fs)
}

func resolveVerifyOutputMode(fs *flag.FlagSet) tui.OutputMode {
	if fs != nil && isBoolSet(fs, "json") {
		return tui.ModeJSON
	}
	if fs != nil && isBoolSet(fs, "agent-mode") {
		return tui.ModeAgent
	}
	return resolveCmdOutputMode(fs)
}

// RunVerify executes the canonical verification quality gates and constructs
// a tamper-evident, reproducible task verification evidence record.
func RunVerify(fs *flag.FlagSet) errs.ExitCode {
	mode := resolveVerifyOutputMode(fs)
	tui.SetActiveOutputMode(mode)

	dir, err := os.Getwd()
	if err != nil {
		return fail(err)
	}

	taskID := flagValue(fs, "task")
	if taskID == "" {
		taskID = "active-task"
	}
	agentID := flagValue(fs, "agent")
	if agentID == "" {
		agentID = "krewire-agent"
	}
	ledgerPath := flagValue(fs, "ledger")
	verifyLedgerOnly := flagBool(fs, "verify-ledger")

	if verifyLedgerOnly {
		if ledgerPath == "" {
			ledgerPath = filepath.Join(dir, ".krewire", "ledger.json")
		}
		l, err := model.LoadLedgerFile(ledgerPath)
		if err != nil {
			if mode == tui.ModeJSON {
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"verified": false, "ledger": ledgerPath, "error": err.Error()})
			} else if mode == tui.ModeAgent || mode == tui.ModeCompact {
				fmt.Fprintf(os.Stdout, "verify-ledger status=failed file=%s error=%q\n", ledgerPath, err.Error())
			} else {
				fmt.Fprintf(os.Stderr, "Error: ledger verification failed: %v\n", err)
			}
			return errs.ExitCodeFailure
		}
		if mode == tui.ModeJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{"verified": true, "blocks": len(l.Blocks), "task_id": l.TaskID, "ledger": ledgerPath})
		} else if mode == tui.ModeAgent || mode == tui.ModeCompact {
			fmt.Fprintf(os.Stdout, "verify-ledger status=passed blocks=%d task=%s file=%s\n", len(l.Blocks), l.TaskID, ledgerPath)
		} else {
			fmt.Printf("✓ Verification ledger integrity verified (%d blocks, task: %s, file: %s)\n", len(l.Blocks), l.TaskID, ledgerPath)
		}
		return errs.ExitCodeSuccess
	}

	// Determine git commit and working tree status
	gitCommit := "unversioned"
	workingTreeClean := false
	if out, err := exec.Command("git", "rev-parse", "HEAD").Output(); err == nil {
		gitCommit = strings.TrimSpace(string(out))
	}
	if out, err := exec.Command("git", "status", "--porcelain").Output(); err == nil {
		workingTreeClean = len(strings.TrimSpace(string(out))) == 0
	}

	// Define canonical quality gates
	gateDefs := []struct {
		ID          string
		Type        model.QualityGateType
		Description string
		Command     string
		Args        []string
		Required    bool
	}{
		{
			ID:          "fmt",
			Type:        model.GateTypeFormat,
			Description: "Go code formatting check (gofmt -l .)",
			Command:     "gofmt",
			Args:        []string{"-l", "."},
			Required:    true,
		},
		{
			ID:          "vet",
			Type:        model.GateTypeStatic,
			Description: "Go static analysis and vet checks (go vet ./...)",
			Command:     "go",
			Args:        []string{"vet", "./..."},
			Required:    true,
		},
		{
			ID:          "test",
			Type:        model.GateTypeTest,
			Description: "Automated unit and integration test suite (go test ./...)",
			Command:     "go",
			Args:        []string{"test", "./..."},
			Required:    true,
		},
		{
			ID:          "build",
			Type:        model.GateTypeBuild,
			Description: "Go-First static compilation check (go build ./...)",
			Command:     "go",
			Args:        []string{"build", "./..."},
			Required:    true,
		},
	}

	// Check if layering_test.go exists in the directory
	if _, err := os.Stat(filepath.Join(dir, "layering_test.go")); err == nil {
		gateDefs = append(gateDefs, struct {
			ID          string
			Type        model.QualityGateType
			Description string
			Command     string
			Args        []string
			Required    bool
		}{
			ID:          "layering",
			Type:        model.GateTypeLayering,
			Description: "Downward-only layering architecture guard (layering_test.go)",
			Command:     "go",
			Args:        []string{"test", "-v", "./layering_test.go"},
			Required:    true,
		})
	}

	var evidences []model.VerificationEvidence

	for _, def := range gateDefs {
		cmdStr := def.Command + " " + strings.Join(def.Args, " ")
		ev := model.VerificationEvidence{
			GateID:      def.ID,
			Type:        def.Type,
			Description: def.Description,
			Command:     cmdStr,
			Required:    def.Required,
			Status:      model.GateAttempted,
		}

		start := time.Now()
		cmd := exec.Command(def.Command, def.Args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")

		out, cmdErr := cmd.CombinedOutput()
		ev.DurationMs = time.Since(start).Milliseconds()
		rawOutput := strings.TrimSpace(string(out))

		// For gofmt, non-empty output indicates unformatted files
		if def.ID == "fmt" && len(rawOutput) > 0 {
			ev.Status = model.GateFailed
			ev.ExitCode = 1
			ev.Output = fmt.Sprintf("unformatted files detected:\n%s", rawOutput)
		} else if cmdErr != nil {
			ev.Status = model.GateFailed
			if exitErr, ok := cmdErr.(*exec.ExitError); ok {
				ev.ExitCode = exitErr.ExitCode()
			} else {
				ev.ExitCode = 1
			}
			ev.Output = sec.RedactSensitiveOutput(rawOutput)
		} else {
			ev.Status = model.GatePassed
			ev.ExitCode = 0
			ev.Output = sec.RedactSensitiveOutput(rawOutput)
		}

		ev.EvidenceHash = ev.ComputeHash(gitCommit)
		evidences = append(evidences, ev)
	}

	if flagBool(fs, "docs") {
		start := time.Now()
		docsReport := multirepo.CheckSingleDirDocs(dir, filepath.Base(dir))
		ev := model.VerificationEvidence{
			GateID:      "docs",
			Type:        model.GateTypeCustom,
			Description: "Docs-as-Code README/AGENTS and relative link integrity gate",
			Command:     "krew verify --docs",
			Required:    true,
			DurationMs:  time.Since(start).Milliseconds(),
		}
		if docsReport.Clean {
			ev.Status = model.GatePassed
			ev.ExitCode = 0
			ev.Output = fmt.Sprintf("%d documentation files verified with 0 broken links", docsReport.FilesChecked)
		} else {
			ev.Status = model.GateFailed
			ev.ExitCode = 1
			var msgs []string
			for _, iss := range docsReport.Issues {
				msgs = append(msgs, iss.Message)
			}
			ev.Output = strings.Join(msgs, "; ")
		}
		ev.EvidenceHash = ev.ComputeHash(gitCommit)
		evidences = append(evidences, ev)
	}

	record := model.NewTaskVerificationRecord(taskID, agentID, gitCommit, workingTreeClean, evidences)

	if ledgerPath != "" {
		var l *model.VerificationLedger
		if _, err := os.Stat(ledgerPath); err == nil {
			if loaded, err := model.LoadLedgerFile(ledgerPath); err == nil {
				l = loaded
			}
		}
		if l == nil {
			l = model.NewVerificationLedger(taskID)
		}
		if _, err := l.AppendBlock(gitCommit, evidences); err == nil {
			_ = l.SaveFile(ledgerPath)
		}
	}

	renderVerifyRecord(record, ledgerPath, mode)

	if record.OverallVerified {
		return errs.ExitCodeSuccess
	}
	return errs.ExitCodeFailure
}

func formatOverallVerified(v bool) string {
	if v {
		return "✓ FULLY VERIFIED (All required quality gates passed)"
	}
	return "✗ NOT VERIFIED (One or more required quality gates failed or were skipped)"
}

func formatGateStatus(s model.VerificationStatus) string {
	switch s {
	case model.GatePassed:
		return "✓ [PASS]"
	case model.GateFailed:
		return "✗ [FAIL]"
	case model.GateSkipped:
		return "⚠ [SKIP]"
	case model.GateBlocked:
		return "⛔ [BLOCK]"
	default:
		return "ℹ [" + string(s) + "]"
	}
}
