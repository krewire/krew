package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/krewire/krew/app/modules/audit"
	"github.com/krewire/krew/app/modules/buildinfo"
	kiwcontext "github.com/krewire/krew/app/modules/context"
	"github.com/krewire/krew/app/modules/multirepo"
	"github.com/krewire/krew/app/modules/scaffold"
	"github.com/krewire/krew/app/modules/shape"
	"pkg.krewire.com/go/core/model"
	"pkg.krewire.com/go/security/http"
)

func (s *Server) callTool(ctx context.Context, name string, argsRaw json.RawMessage) (string, any, bool) {
	switch name {
	case "krew_inspect_project":
		info := s.collectInfo()
		b, err := json.MarshalIndent(info, "", "  ")
		if err != nil {
			return fmt.Sprintf("failed to serialize project info: %v", err), nil, true
		}
		return string(b), info, false

	case "krew_list_routes":
		routes := s.collectRoutes()
		b, err := json.MarshalIndent(routes, "", "  ")
		if err != nil {
			return fmt.Sprintf("failed to serialize routes: %v", err), nil, true
		}
		return string(b), routes, false

	case "krew_get_metrics":
		metrics := s.collectMetrics()
		b, err := json.MarshalIndent(metrics, "", "  ")
		if err != nil {
			return fmt.Sprintf("failed to serialize metrics: %v", err), nil, true
		}
		return string(b), metrics, false

	case "krew_make_scaffold":
		var p struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			return fmt.Sprintf("invalid arguments: %v", err), nil, true
		}
		if p.Kind == "" || p.Name == "" {
			return "missing required kind or name argument", nil, true
		}
		if err := scaffold.MakeArtifact(s.root, p.Kind, p.Name); err != nil {
			return fmt.Sprintf("scaffolding failed: %v", err), nil, true
		}
		msg := fmt.Sprintf("Successfully scaffolded %s %q in project", p.Kind, p.Name)
		return msg, map[string]any{"success": true, "kind": p.Kind, "name": p.Name}, false

	case "krew_run_tests":
		pkg := "./..."
		var p struct {
			Pkg string `json:"pkg"`
		}
		if len(argsRaw) > 0 {
			_ = json.Unmarshal(argsRaw, &p)
		}
		if p.Pkg != "" {
			pkg = p.Pkg
		}
		cmd := exec.CommandContext(ctx, "go", "test", pkg)
		cmd.Dir = s.root
		out, err := cmd.CombinedOutput()
		outputStr := strings.TrimSpace(string(out))
		if err != nil {
			msg := fmt.Sprintf("Tests failed:\n%s", outputStr)
			return msg, map[string]any{"passed": false, "pkg": pkg, "output": outputStr}, true
		}
		msg := fmt.Sprintf("Tests passed:\n%s", outputStr)
		return msg, map[string]any{"passed": true, "pkg": pkg, "output": outputStr}, false

	case "krew_context":
		projectCtx, err := kiwcontext.Load(s.root)
		if err != nil {
			return fmt.Sprintf("failed to load project context: %v", err), nil, true
		}
		b, err := json.MarshalIndent(projectCtx, "", "  ")
		if err != nil {
			return fmt.Sprintf("failed to serialize context: %v", err), nil, true
		}
		return string(b), projectCtx, false

	case "krew_verify":
		var vp struct {
			TaskID     string `json:"task_id"`
			AgentID    string `json:"agent_id"`
			SaveLedger bool   `json:"save_ledger"`
		}
		if len(argsRaw) > 0 {
			_ = json.Unmarshal(argsRaw, &vp)
		}
		if vp.TaskID == "" {
			vp.TaskID = "mcp-task"
		}
		if vp.AgentID == "" {
			vp.AgentID = "mcp-agent"
		}

		// Verify project root directory exists and is a valid directory
		stat, statErr := os.Stat(s.root)
		if statErr != nil || !stat.IsDir() {
			return fmt.Sprintf("invalid project root directory %q: %v", s.root, statErr), nil, true
		}

		gitCommit := "unversioned"
		workingTreeClean := false

		// Execute Git commands strictly within s.root with context
		revCmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
		revCmd.Dir = s.root
		if out, err := revCmd.Output(); err == nil {
			gitCommit = strings.TrimSpace(string(out))
		}

		statusCmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
		statusCmd.Dir = s.root
		statusOut, statusErr := statusCmd.CombinedOutput()
		if statusErr == nil {
			workingTreeClean = len(strings.TrimSpace(string(statusOut))) == 0
		} else {
			// Do not mistake git failure for clean working tree
			workingTreeClean = false
		}

		pkgPatterns := goVerifyTargets(s.root)
		gateDefs := []struct {
			ID          string
			Type        model.QualityGateType
			Description string
			Command     string
			Args        []string
			Required    bool
		}{
			{ID: "fmt", Type: model.GateTypeFormat, Description: "Go code formatting check (gofmt -l .)", Command: "gofmt", Args: []string{"-l", "."}, Required: true},
			{ID: "vet", Type: model.GateTypeStatic, Description: "Go static analysis and vet checks (go vet ./...)", Command: "go", Args: append([]string{"vet"}, pkgPatterns...), Required: true},
			{ID: "test", Type: model.GateTypeTest, Description: "Automated unit and integration test suite (go test ./...)", Command: "go", Args: append([]string{"test"}, pkgPatterns...), Required: true},
			{ID: "build", Type: model.GateTypeBuild, Description: "Go-First static compilation check (go build ./...)", Command: "go", Args: append([]string{"build"}, pkgPatterns...), Required: true},
		}

		if _, err := os.Stat(filepath.Join(s.root, "layering_test.go")); err == nil {
			gateDefs = append(gateDefs, struct {
				ID          string
				Type        model.QualityGateType
				Description string
				Command     string
				Args        []string
				Required    bool
			}{ID: "layering", Type: model.GateTypeLayering, Description: "Downward-only layering architecture guard (layering_test.go)", Command: "go", Args: []string{"test", "-v", "./layering_test.go"}, Required: true})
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
			cmd := exec.CommandContext(ctx, def.Command, def.Args...)
			cmd.Dir = s.root
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
			out, cmdErr := cmd.CombinedOutput()
			ev.DurationMs = time.Since(start).Milliseconds()
			rawOutput := strings.TrimSpace(string(out))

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

		record := model.NewTaskVerificationRecord(vp.TaskID, vp.AgentID, gitCommit, workingTreeClean, evidences)
		record.WorkspaceRoot = s.root

		if vp.SaveLedger {
			ledgerDir := filepath.Join(s.root, ".krewire")
			if err := os.MkdirAll(ledgerDir, 0755); err != nil {
				return fmt.Sprintf("failed to create ledger directory: %v", err), nil, true
			}
			ledgerPath := filepath.Join(ledgerDir, "ledger.json")
			var l *model.VerificationLedger
			if _, err := os.Stat(ledgerPath); err == nil {
				loaded, err := model.LoadLedgerFile(ledgerPath)
				if err != nil {
					return fmt.Sprintf("failed to load existing verification ledger: %v", err), nil, true
				}
				l = loaded
			} else if os.IsNotExist(err) {
				l = model.NewVerificationLedger(vp.TaskID)
			} else {
				return fmt.Sprintf("failed to access ledger path: %v", err), nil, true
			}

			if _, err := l.AppendBlock(gitCommit, evidences); err != nil {
				return fmt.Sprintf("failed to append verification block to ledger: %v", err), nil, true
			}
			if err := l.SaveFile(ledgerPath); err != nil {
				return fmt.Sprintf("failed to persist verification ledger: %v", err), nil, true
			}
		}

		b, err := json.MarshalIndent(record, "", "  ")
		if err != nil {
			return fmt.Sprintf("failed to serialize record: %v", err), nil, true
		}
		return string(b), record, !record.OverallVerified

	case "krew_ecosystem_topology":
		topo, err := multirepo.DiscoverTopology(s.root)
		if err != nil {
			return fmt.Sprintf("failed to discover ecosystem topology: %v", err), nil, true
		}
		b, _ := json.MarshalIndent(topo, "", "  ")
		return string(b), topo, false

	case "krew_check_import":
		var p struct {
			SourceRepo   string `json:"source_repo"`
			SourceModule string `json:"source_module"`
			TargetImport string `json:"target_import"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			return fmt.Sprintf("invalid arguments: %v", err), nil, true
		}
		if p.SourceRepo == "" || p.TargetImport == "" {
			return "missing required source_repo or target_import", nil, true
		}
		topo, _ := multirepo.DiscoverTopology(s.root)
		res := multirepo.CheckImportWithTopology(topo, p.SourceRepo, p.SourceModule, p.TargetImport)
		b, _ := json.MarshalIndent(res, "", "  ")
		return string(b), res, !res.Allowed

	case "krew_check_docs":
		topo, err := multirepo.DiscoverTopology(s.root)
		if err != nil {
			return fmt.Sprintf("failed to discover topology: %v", err), nil, true
		}
		report := multirepo.CheckDocsIntegrity(topo)
		b, _ := json.MarshalIndent(report, "", "  ")
		return string(b), report, !report.Clean

	case "krew_ws_sync_check":
		topo, err := multirepo.DiscoverTopology(s.root)
		if err != nil {
			return fmt.Sprintf("failed to discover topology: %v", err), nil, true
		}
		report := multirepo.CheckGoWorkSync(topo)
		b, _ := json.MarshalIndent(report, "", "  ")
		return string(b), report, !report.Clean

	case "krew_audit":
		var params struct {
			Disable  []string `json:"disable"`
			FailOn   string   `json:"fail_on"`
			Category []string `json:"category"`
		}
		if len(argsRaw) > 0 {
			_ = json.Unmarshal(argsRaw, &params)
		}
		failOn, err := audit.ParseSeverity(params.FailOn)
		if err != nil {
			return fmt.Sprintf("audit failed: %v", err), nil, true
		}
		var cats []audit.Category
		for _, c := range params.Category {
			if t := strings.ToLower(strings.TrimSpace(c)); t != "" {
				cats = append(cats, audit.Category(t))
			}
		}
		rep, err := audit.Run(s.root, audit.Options{Disable: params.Disable, Categories: cats, FailOn: failOn})
		if err != nil {
			return fmt.Sprintf("audit failed: %v", err), nil, true
		}
		_, _, _ = audit.WriteReport(s.root, rep, "")
		b, _ := json.MarshalIndent(rep, "", "  ")
		return string(b), rep, !rep.Summary.Passed

	case "krew_audit_rules":
		rules := audit.Rules()
		out := map[string]any{"rules": rules}
		b, _ := json.MarshalIndent(out, "", "  ")
		return string(b), out, false

	default:
		return fmt.Sprintf("unknown tool %q", name), nil, true
	}
}

func (s *Server) collectMetrics() map[string]any {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	uptime := int64(time.Since(s.startTime).Seconds())

	return map[string]any{
		"goroutines":     runtime.NumGoroutine(),
		"alloc_mb":       float64(m.Alloc) / 1024 / 1024,
		"total_alloc_mb": float64(m.TotalAlloc) / 1024 / 1024,
		"sys_mb":         float64(m.Sys) / 1024 / 1024,
		"num_gc":         m.NumGC,
		"uptime_seconds": uptime,
		"timestamp":      time.Now().UTC().Format(time.RFC3339),
	}
}

func (s *Server) collectInfo() map[string]any {
	name := ""
	if s.config != nil {
		name = s.config.Title
	}
	if name == "" {
		name = filepath.Base(s.root)
	}

	res, _ := shape.Detect(s.root)

	var svcs []map[string]any
	if s.config != nil {
		for _, svc := range s.config.Services {
			svcs = append(svcs, map[string]any{
				"name": svc.Name,
				"port": svc.Port,
			})
		}
	}

	return map[string]any{
		"name":       name,
		"kind":       res.String(),
		"root":       s.root,
		"go_version": runtime.Version(),
		"platform":   runtime.GOOS + "/" + runtime.GOARCH,
		"version":    func() string { v, _ := buildinfo.ResolveVersion(buildinfo.ModKrewire); return v }(),
		"services":   svcs,
	}
}

func (s *Server) collectRoutes() []map[string]string {
	var routes []map[string]string
	// Scans pages/
	pagesDir := filepath.Join(s.root, "pages")
	_ = filepath.Walk(pagesDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		ext := filepath.Ext(path)
		if ext == ".kiw" || ext == ".html" || ext == ".md" {
			rel, _ := filepath.Rel(pagesDir, path)
			route := "/" + filepath.ToSlash(rel)
			route = strings.TrimSuffix(route, ext)
			if strings.HasSuffix(route, "/index") {
				route = strings.TrimSuffix(route, "index")
			}
			if route == "" {
				route = "/"
			}
			routes = append(routes, map[string]string{
				"path": route,
				"kind": "page",
				"file": filepath.Join("pages", rel),
			})
		}
		return nil
	})
	return routes
}

// goVerifyTargets returns "./..." for single-module directories or expands
// go.work module entries (e.g. "./ai/...") when no root go.mod exists.
func goVerifyTargets(root string) []string {
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
		return []string{"./..."}
	}
	data, err := os.ReadFile(filepath.Join(root, "go.work"))
	if err != nil {
		return []string{"./..."}
	}
	var targets []string
	inUse := false
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "use (") {
			inUse = true
			continue
		}
		if inUse && line == ")" {
			inUse = false
			continue
		}
		if strings.HasPrefix(line, "use ") {
			mod := strings.TrimSpace(strings.TrimPrefix(line, "use "))
			mod = strings.Trim(mod, `"`)
			if mod != "" {
				targets = append(targets, strings.TrimRight(mod, "/")+"/...")
			}
			continue
		}
		if inUse {
			mod := strings.Trim(line, `"`)
			if mod != "" {
				targets = append(targets, strings.TrimRight(mod, "/")+"/...")
			}
		}
	}
	if len(targets) == 0 {
		return []string{"./..."}
	}
	return targets
}
