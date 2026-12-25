package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/krewire/krew/app/modules/mcp"
	mcpauth "pkg.krewire.com/go/mcp/auth"
	mcpserver "pkg.krewire.com/go/mcp/server"
	secauth "pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/license"
)

var krewTestSecret = []byte("abcdef0123456789abcdef0123456789")

func mintKrewJWT(t *testing.T, sub, tenant, tier string, roles []string) string {
	t.Helper()
	claims := secauth.DefaultClaims(sub, time.Hour)
	claims["tenant_id"] = tenant
	claims["tier"] = tier
	claims["roles"] = roles
	tok, err := secauth.SignJWT(krewTestSecret, claims)
	if err != nil {
		t.Fatalf("SignJWT: %v", err)
	}
	return tok
}

func doKrewRPC(h http.Handler, token, apiKey, method string, params any) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Host = "127.0.0.1:4000"
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestKrewMCP_AuthTieringRBACAndAudit(t *testing.T) {
	ctx := context.Background()
	patSvc := identity.NewTokenService(identity.NewMemoryTokenStore(), nil)
	patPlain, _, err := patSvc.Generate(ctx, "cli_bot", "t_pro", []string{"developer"}, time.Hour)
	if err != nil {
		t.Fatalf("Generate PAT: %v", err)
	}

	ledger := audit.NewMemoryLedger()
	srv := mcp.NewServer(t.TempDir(), nil)
	tr := mcp.NewHTTPTransport(srv, mcp.SecurityOptions{
		Security: &mcp.SecurityConfig{
			Authenticator: &mcpauth.CompositeAuthenticator{
				Authenticators: []mcpauth.Authenticator{
					&mcpauth.JWTAuthenticator{Secret: krewTestSecret},
					&mcpauth.PATAuthenticator{
						Service: patSvc,
						TierLookup: func(_ context.Context, _ *identity.PersonalAccessToken) (string, []string) {
							return license.TierPro, nil
						},
					},
				},
			},
			AllowAnonymous: false,
			EnforcePolicy:  true,
			RBAC:           mcp.NewDefaultRBAC(),
			TierLimiter: mcpserver.NewTierLimiter(map[string]mcpserver.TierQuota{
				license.TierFree: {RequestsPerMinute: 2},
				license.TierPro:  {RequestsPerMinute: 10},
			}, time.Minute),
			AuditLedger: ledger,
		},
	})

	mux := http.NewServeMux()
	tr.Mount(mux, "/mcp")

	// 1. Unauthenticated request rejected (401).
	if rec := doKrewRPC(mux, "", "", "tools/call", map[string]any{"name": "krew_get_metrics"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 2. Free viewer can call krew_get_metrics, denied krew_make_scaffold (402).
	freeViewer := mintKrewJWT(t, "u_free", "t_free", license.TierFree, []string{"viewer"})
	if rec := doKrewRPC(mux, freeViewer, "", "tools/call", map[string]any{"name": "krew_get_metrics"}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 krew_get_metrics, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doKrewRPC(mux, freeViewer, "", "tools/call", map[string]any{
		"name":      "krew_make_scaffold",
		"arguments": map[string]any{"kind": "component", "name": "Card"},
	}); rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 tier required for free scaffold, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Free tier 3rd request hits rate limit (429).
	if rec := doKrewRPC(mux, freeViewer, "", "tools/call", map[string]any{"name": "krew_get_metrics"}); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 rate limited, got %d", rec.Code)
	}

	// 4. Pro viewer denied krew_make_scaffold by RBAC (403).
	proViewer := mintKrewJWT(t, "u_pro_v", "t_pro", license.TierPro, []string{"viewer"})
	if rec := doKrewRPC(mux, proViewer, "", "tools/call", map[string]any{
		"name":      "krew_make_scaffold",
		"arguments": map[string]any{"kind": "component", "name": "Card"},
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 RBAC denial for pro viewer, got %d", rec.Code)
	}

	// 5. Pro developer via PAT succeeds on krew_inspect_project.
	if rec := doKrewRPC(mux, "", patPlain, "tools/call", map[string]any{"name": "krew_inspect_project"}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for PAT developer, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Audit ledger verified.
	report, err := ledger.Verify(ctx)
	if err != nil || report.Checked == 0 {
		t.Fatalf("expected valid audit chain, got report=%+v err=%v", report, err)
	}
}
