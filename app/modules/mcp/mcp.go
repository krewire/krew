// Package mcp implements a native Model Context Protocol (MCP) server for
// Krewire projects (KWN-MCP-001). It enables AI coding agents (Antigravity,
// Claude, Cursor, OpenCode) to inspect routes, stream dev telemetry, and
// invoke scaffolding tools.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	kiwconfig "github.com/krewire/krew/app/config"
	"github.com/krewire/krew/app/modules/multirepo"
	mcpauth "pkg.krewire.com/go/mcp/auth"
	mcpserver "pkg.krewire.com/go/mcp/server"
	"pkg.krewire.com/go/security/auth/rbac"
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
