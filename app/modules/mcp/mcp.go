// Package mcp implements a native Model Context Protocol (MCP) server for
// Krewire projects (KWN-MCP-001). It enables AI coding agents (Antigravity,
// Claude, Cursor, OpenCode) to inspect routes, stream dev telemetry, and
// invoke scaffolding tools.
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

	kiwconfig "github.com/krewire/krew/app/config"
	"github.com/krewire/krew/app/modules/audit"
	"github.com/krewire/krew/app/modules/buildinfo"
	kiwcontext "github.com/krewire/krew/app/modules/context"
	"github.com/krewire/krew/app/modules/multirepo"
	"github.com/krewire/krew/app/modules/shape"
	"pkg.krewire.com/go/app/scaffold"
	"pkg.krewire.com/go/core/model"
	mcpauth "pkg.krewire.com/go/mcp/auth"
	mcpserver "pkg.krewire.com/go/mcp/server"
	"pkg.krewire.com/go/security/auth/rbac"
	"pkg.krewire.com/go/security/http"
)

// ProtocolVersion is the MCP specification version supported.
const ProtocolVersion = "2024-11-05"

// Request represents a JSON-RPC 2.0 request or notification.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response represents a JSON-RPC 2.0 response.
type Response struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Result  any    `json:"result,omitempty"`
	Error   *Error `json:"error,omitempty"`
}

// Error represents a JSON-RPC 2.0 error object.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Standard JSON-RPC error codes.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
)

// Server coordinates MCP protocol interactions for a Krewire project.
type Server struct {
	root      string
	config    *kiwconfig.Config
	startTime time.Time
	security  *SecurityConfig
}

// NewServer initializes a new MCP Server for the given project root and config.
func NewServer(root string, config *kiwconfig.Config) *Server {
	return &Server{
		root:      root,
		config:    config,
		startTime: time.Now(),
	}
}

// SetSecurity attaches an optional SecurityConfig for authentication, SSO,
// license tiering, RBAC, and audit logging.
func (s *Server) SetSecurity(cfg *SecurityConfig) {
	s.security = cfg.withDefaults()
}

// HandleRequest processes an incoming JSON-RPC request and returns a response,
// or nil if the request was a notification.
func (s *Server) HandleRequest(ctx context.Context, req Request) *Response {
	if req.ID == nil && strings.HasPrefix(req.Method, "notifications/") {
		return nil // Notifications do not receive a response
	}

	if s.security != nil && s.security.EnforcePolicy && req.Method != "initialize" && req.Method != "ping" {
		p := mcpauth.PrincipalFromContext(ctx)
		if p == nil && !s.security.AllowAnonymous {
			return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{Code: CodeUnauthenticated, Message: "authentication required"}}
		}
		if p != nil && s.security.TierLimiter != nil {
			key := "user:" + p.UserID
			if p.TenantID != "" {
				key = "tenant:" + p.TenantID
			}
			if ok, retryAfter, _ := s.security.TierLimiter.Allow(key, p.EffectiveTier()); !ok {
				s.security.recordAudit(ctx, p, "mcp.quota.exceeded", "mcp", req.Method, "denied", map[string]any{
					"tier":        p.EffectiveTier(),
					"retry_after": retryAfter.Seconds(),
				})
				return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{
					Code:    CodeRateLimited,
					Message: mcpserver.ErrRateLimited.Error(),
					Data:    map[string]any{"retry_after_seconds": int(retryAfter.Seconds()), "tier": p.EffectiveTier()},
				}}
			}
		}
	}

	res, err := s.dispatch(ctx, req.Method, req.Params)
	if err != nil {
		return &Response{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   err,
		}
	}

	return &Response{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  res,
	}
}

func (s *Server) dispatch(ctx context.Context, method string, paramsRaw json.RawMessage) (any, *Error) {
	switch method {
	case "initialize":
		return map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities": map[string]any{
				"tools":     map[string]any{},
				"resources": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "krewire-mcp",
				"version": "0.1.0",
			},
		}, nil

	case "ping":
		return map[string]any{}, nil

	case "resources/list":
		return map[string]any{
			"resources": []map[string]any{
				{
					"uri":         "krewire://project/info",
					"name":        "Project Information",
					"description": "Project structure, capabilities, configuration, Go toolchain, and services manifest",
					"mimeType":    "application/json",
				},
				{
					"uri":         "krewire://project/routes",
					"name":        "Project Routes & Endpoints",
					"description": "List of discovered pages (.kiw), markdown documents, and Go HTTP handlers",
					"mimeType":    "application/json",
				},
				{
					"uri":         "krewire://runtime/metrics",
					"name":        "Runtime Telemetry & Memory",
					"description": "Live goroutine count, memory allocations (MB), and GC statistics",
					"mimeType":    "application/json",
				},
				{
					"uri":         "krewire://runtime/health",
					"name":        "Health Probe Status",
					"description": "Project uptime and health check status",
					"mimeType":    "application/json",
				},
				{
					"uri":         "krewire://ecosystem/topology",
					"name":        "Multi-Repo Ecosystem Topology",
					"description": "12-repository topology, go.work modules, dirty/affected repos, and bottom-up commit order",
					"mimeType":    "application/json",
				},
			},
		}, nil

	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(paramsRaw, &p); err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: "invalid resource uri parameter"}
		}
		text, err := s.readResource(p.URI)
		if err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: err.Error()}
		}
		return map[string]any{
			"contents": []map[string]any{
				{
					"uri":      p.URI,
					"mimeType": "application/json",
					"text":     text,
				},
			},
		}, nil

	case "tools/list":
		return map[string]any{
			"tools": []map[string]any{
				{
					"name":        "krew_inspect_project",
					"description": "Inspect Krewire project metadata, environment, Go toolchain, and services.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
				{
					"name":        "krew_list_routes",
					"description": "List all discovered pages (.kiw), markdown documents, and Go HTTP handlers in the project.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
				{
					"name":        "krew_make_scaffold",
					"description": "Scaffold a new component, page, handler, model, middleware, or service using Krewire generators.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"kind": map[string]any{
								"type":        "string",
								"description": "Generator kind: component, page, handler, migration, model, middleware, service",
								"enum":        []string{"component", "page", "handler", "migration", "model", "middleware", "service"},
							},
							"name": map[string]any{
								"type":        "string",
								"description": "Name for the artifact (e.g. Card, UserHandler, AuthMiddleware)",
							},
						},
						"required": []string{"kind", "name"},
					},
				},
				{
					"name":        "krew_get_metrics",
					"description": "Retrieve live goroutine count, memory allocations, total sys memory, and GC statistics.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
				{
					"name":        "krew_run_tests",
					"description": "Run the project test suite (go test ./...) and return structured test outcome.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"pkg": map[string]any{
								"type":        "string",
								"description": "Target package path (default: ./...)",
							},
						},
					},
				},
				{
					"name":        "krew_context",
					"description": "Inspect authoritative project context (metadata, Go version, tier, Three Pillars invariants) as machine-readable JSON per ENG-AI-001.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
				{
					"name":        "krew_verify",
					"description": "Execute canonical quality gates (fmt, vet, test, build, layering) and generate a tamper-evident task verification record, optionally appending to the verification ledger.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"task_id": map[string]any{
								"type":        "string",
								"description": "Task or issue identifier (e.g. issue-42)",
							},
							"agent_id": map[string]any{
								"type":        "string",
								"description": "Agent identifier performing verification",
							},
							"save_ledger": map[string]any{
								"type":        "boolean",
								"description": "Whether to append evidence block to .krewire/ledger.json",
							},
						},
					},
				},
				{
					"name":        "krew_ecosystem_topology",
					"description": "Inspect the 12-repository Krewire ecosystem topology, go.work sibling graph, dirty/affected repos, and bottom-up commit order.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
				{
					"name":        "krew_check_import",
					"description": "Pre-flight check whether a Go import complies with Krewire's 6-layer pyramid, third-party isolation, and zero peer coupling rules.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"source_repo": map[string]any{
								"type":        "string",
								"description": "Source repository name (e.g. krewire, hub, krew, auth, cloud, dash)",
							},
							"source_module": map[string]any{
								"type":        "string",
								"description": "Optional source module name (e.g. model, errs, term)",
							},
							"target_import": map[string]any{
								"type":        "string",
								"description": "Target Go import path to validate",
							},
						},
						"required": []string{"source_repo", "target_import"},
					},
				},
				{
					"name":        "krew_check_docs",
					"description": "Verify README.md and AGENTS.md presence and relative Markdown link integrity across the ecosystem.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
				{
					"name":        "krew_ws_sync_check",
					"description": "Audit go.work files and Go toolchain versions across all ecosystem repositories without mutating files.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
				{
					"name":        "krew_audit",
					"description": "Run code health, SRP, dead-code, and security audit checks and write JSON reports to .krewire/audit/.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"disable": map[string]any{
								"type":        "array",
								"items":       map[string]any{"type": "string"},
								"description": "Optional rule IDs to disable for this run",
							},
							"fail_on": map[string]any{
								"type":        "string",
								"description": "Severity threshold: critical, high, medium, low, info, none",
							},
							"category": map[string]any{
								"type":        "array",
								"items":       map[string]any{"type": "string"},
								"description": "Filter categories: security, dead-code, health, srp",
							},
						},
					},
				},
				{
					"name":        "krew_audit_rules",
					"description": "List all built-in audit rules (security, dead-code, health, srp) with severities.",
					"inputSchema": map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
			},
		}, nil

	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			TenantID  string          `json:"tenant_id,omitempty"`
		}
		if err := json.Unmarshal(paramsRaw, &p); err != nil {
			return nil, &Error{Code: CodeInvalidParams, Message: "invalid tool call parameters"}
		}
		if s.security != nil && s.security.EnforcePolicy {
			principal := mcpauth.PrincipalFromContext(ctx)
			pol, hasPol := s.security.ToolPolicies[p.Name]
			if !hasPol {
				pol = mcpserver.Policy{AllowAnonymous: s.security.AllowAnonymous}
			}
			defaultPerm := rbac.Permission{Resource: "tools", Action: p.Name}
			if err := mcpserver.Authorize(s.security.RBAC, principal, p.TenantID, pol, defaultPerm); err != nil {
				s.security.recordAudit(ctx, principal, "mcp.tool.denied", "tools", p.Name, "denied", map[string]any{"reason": err.Error()})
				return nil, mapPolicyError(err)
			}
			s.security.recordAudit(ctx, principal, "mcp.tool.call", "tools", p.Name, "success", nil)
		}
		resultText, structured, isErr := s.callTool(ctx, p.Name, p.Arguments)
		resp := map[string]any{
			"content": []map[string]any{
				{
					"type": "text",
					"text": resultText,
				},
			},
			"isError": isErr,
		}
		if structured != nil {
			resp["structuredContent"] = structured
		}
		return resp, nil

	default:
		return nil, &Error{Code: CodeMethodNotFound, Message: fmt.Sprintf("method not found: %s", method)}
	}
}

func (s *Server) readResource(uri string) (string, error) {
	switch uri {
	case "krewire://project/info":
		info := s.collectInfo()
		b, _ := json.MarshalIndent(info, "", "  ")
		return string(b), nil
	case "krewire://project/routes":
		routes := s.collectRoutes()
		b, _ := json.MarshalIndent(routes, "", "  ")
		return string(b), nil
	case "krewire://runtime/metrics":
		metrics := s.collectMetrics()
		b, _ := json.MarshalIndent(metrics, "", "  ")
		return string(b), nil
	case "krewire://runtime/health":
		m := s.collectMetrics()
		health := map[string]any{
			"status":         "ok",
			"uptime_seconds": m["uptime_seconds"],
			"goroutines":     m["goroutines"],
			"timestamp":      m["timestamp"],
		}
		b, _ := json.MarshalIndent(health, "", "  ")
		return string(b), nil
	case "krewire://ecosystem/topology":
		topo, err := multirepo.DiscoverTopology(s.root)
		if err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(topo, "", "  ")
		return string(b), nil
	default:
		return "", fmt.Errorf("unknown resource uri: %s", uri)
	}
}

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
