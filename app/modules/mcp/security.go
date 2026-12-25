package mcp

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	mcpauth "pkg.krewire.com/go/mcp/auth"
	mcpserver "pkg.krewire.com/go/mcp/server"
	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/rbac"
	"pkg.krewire.com/go/security/auth/sso"
	"pkg.krewire.com/go/security/license"
)

// Security error codes aligned with pkg.krewire.com/go/mcp/server.
const (
	CodeUnauthenticated = mcpserver.CodeUnauthenticated
	CodeTierRequired    = mcpserver.CodeTierRequired
	CodeForbidden       = mcpserver.CodeForbidden
	CodeRateLimited     = mcpserver.CodeRateLimited
)

// SecurityConfig configures authentication, SSO, tiering, RBAC, and audit
// logging for the krew CLI MCP server.
type SecurityConfig struct {
	Authenticator  mcpauth.Authenticator
	AllowAnonymous bool
	EnforcePolicy  bool
	RBAC           *rbac.Evaluator
	TierLimiter    *mcpserver.TierLimiter
	AuditLedger    audit.Ledger
	OIDCSSO        *mcpauth.OIDCSSOHandler
	SAMLSSO        *mcpauth.SAMLSSOHandler
	ToolPolicies   map[string]mcpserver.Policy
}

// NewDefaultRBAC returns an rbac.Evaluator pre-populated with standard roles
// plus read-only MCP tool access for developers.
func NewDefaultRBAC() *rbac.Evaluator {
	eval := rbac.NewEvaluator()
	dev := rbac.RoleDeveloper
	dev.Permissions = append(append([]rbac.Permission(nil), dev.Permissions...), rbac.Permission{Resource: "tools", Action: "read"})
	eval.RegisterRole(dev)
	return eval
}

// DefaultToolPolicies returns the default RBAC and license tier policies for
// krew MCP tools.
func DefaultToolPolicies(allowAnon bool) map[string]mcpserver.Policy {
	readPolicy := mcpserver.Policy{
		MinTier:            license.TierFree,
		RequiredPermission: rbac.Permission{Resource: "tools", Action: "read"},
		AllowAnonymous:     allowAnon,
	}
	writePolicy := mcpserver.Policy{
		MinTier:            license.TierPro,
		RequiredPermission: rbac.PermToolsFSWrite,
		AllowAnonymous:     false,
	}
	return map[string]mcpserver.Policy{
		"krew_inspect_project":    readPolicy,
		"krew_list_routes":        readPolicy,
		"krew_get_metrics":        readPolicy,
		"krew_check_guard":        readPolicy,
		"krew_ecosystem_topology": readPolicy,
		"krew_make_scaffold":      writePolicy,
	}
}

func (c *SecurityConfig) withDefaults() *SecurityConfig {
	if c == nil {
		return nil
	}
	if c.RBAC == nil {
		c.RBAC = NewDefaultRBAC()
	}
	if c.TierLimiter == nil {
		c.TierLimiter = mcpserver.NewTierLimiter(mcpserver.DefaultTierQuotas(), time.Minute)
	}
	if c.ToolPolicies == nil {
		c.ToolPolicies = DefaultToolPolicies(c.AllowAnonymous)
	}
	return c
}

// BuildSecurityConfigFromEnv constructs a SecurityConfig from CLI flags and
// environment variables (KREW_MCP_JWT_SECRET, KREW_MCP_REQUIRE_AUTH,
// KREW_MCP_ALLOW_PAT, KREW_MCP_OIDC_*, KREW_MCP_SAML_*, KREWIRE_LICENSE_KEY).
func BuildSecurityConfigFromEnv(jwtSecret string, requireAuth bool) *SecurityConfig {
	if jwtSecret == "" {
		jwtSecret = strings.TrimSpace(os.Getenv("KREW_MCP_JWT_SECRET"))
	}
	if !requireAuth {
		requireAuth = os.Getenv("KREW_MCP_REQUIRE_AUTH") == "1"
	}
	enforcePolicy := os.Getenv("KREW_MCP_ENFORCE_POLICY") == "1" || requireAuth || jwtSecret != ""
	oidcIssuer := strings.TrimSpace(os.Getenv("KREW_MCP_OIDC_ISSUER"))
	samlEntityID := strings.TrimSpace(os.Getenv("KREW_MCP_SAML_ENTITY_ID"))
	authURL := strings.TrimSpace(os.Getenv("KREW_AUTH_URL"))
	if authURL == "" {
		authURL = strings.TrimSpace(os.Getenv("AUTH_URL"))
	}
	if authURL == "" && requireAuth {
		authURL = "https://auth.krewire.com"
	}

	if authURL == "" && jwtSecret == "" && !requireAuth && !enforcePolicy && oidcIssuer == "" && samlEntityID == "" {
		return nil
	}

	var authenticators []mcpauth.Authenticator
	if authURL != "" {
		authenticators = append(authenticators, mcpauth.NewKrewireAuthenticator(authURL))
	}
	if jwtSecret != "" {
		authenticators = append(authenticators, &mcpauth.JWTAuthenticator{
			Secret: []byte(jwtSecret),
		})
	}
	if os.Getenv("KREW_MCP_ALLOW_PAT") == "1" {
		authenticators = append(authenticators, &mcpauth.PATAuthenticator{
			Service: identity.NewTokenService(identity.NewMemoryTokenStore(), nil),
		})
	}

	var issuer *mcpauth.SessionIssuer
	if jwtSecret != "" {
		issuer = &mcpauth.SessionIssuer{
			Secret: []byte(jwtSecret),
			Issuer: "krew-mcp",
			TTL:    time.Hour,
		}
	}

	var oidcHandler *mcpauth.OIDCSSOHandler
	if oidcIssuer != "" {
		if prov, err := sso.NewOIDCProvider(sso.OIDCConfig{
			Name:         "oidc",
			ClientID:     os.Getenv("KREW_MCP_OIDC_CLIENT_ID"),
			ClientSecret: os.Getenv("KREW_MCP_OIDC_CLIENT_SECRET"),
			AuthURL:      os.Getenv("KREW_MCP_OIDC_AUTH_URL"),
			TokenURL:     os.Getenv("KREW_MCP_OIDC_TOKEN_URL"),
			UserInfoURL:  os.Getenv("KREW_MCP_OIDC_USERINFO_URL"),
			JWKSURL:      os.Getenv("KREW_MCP_OIDC_JWKS_URL"),
			Issuer:       oidcIssuer,
			RedirectURL:  os.Getenv("KREW_MCP_OIDC_REDIRECT_URL"),
		}); err == nil {
			authenticators = append(authenticators, &mcpauth.OIDCAuthenticator{Provider: prov})
			if issuer != nil {
				oidcHandler = mcpauth.NewOIDCSSOHandler(prov, issuer, mcpauth.ClaimMapper{})
			}
		}
	}

	var samlHandler *mcpauth.SAMLSSOHandler
	if samlEntityID != "" && issuer != nil {
		samlHandler = mcpauth.NewSAMLSSOHandler(sso.SAMLConfig{
			EntityID:       samlEntityID,
			ACSURL:         os.Getenv("KREW_MCP_SAML_ACS_URL"),
			IdPEntityID:    os.Getenv("KREW_MCP_SAML_IDP_ENTITY_ID"),
			IdPCertificate: os.Getenv("KREW_MCP_SAML_IDP_CERT"),
		}, issuer, mcpauth.ClaimMapper{})
	}

	posture := license.EvaluateFromEnv()
	var comp mcpauth.Authenticator
	if len(authenticators) > 0 {
		comp = &mcpauth.CompositeAuthenticator{
			Authenticators: authenticators,
			TierResolver:   mcpauth.StaticLicenseTierResolver{Posture: posture},
		}
	}

	return (&SecurityConfig{
		Authenticator:  comp,
		AllowAnonymous: !requireAuth,
		EnforcePolicy:  enforcePolicy,
		RBAC:           NewDefaultRBAC(),
		TierLimiter:    mcpserver.NewTierLimiter(mcpserver.DefaultTierQuotas(), time.Minute),
		AuditLedger:    audit.NewMemoryLedger(),
		OIDCSSO:        oidcHandler,
		SAMLSSO:        samlHandler,
	}).withDefaults()
}

func (c *SecurityConfig) authenticateRequest(r *http.Request) (context.Context, *mcpauth.Principal, int, error) {
	if c == nil {
		return r.Context(), nil, http.StatusOK, nil
	}
	cred := mcpauth.ExtractCredential(r)
	if cred.APIKey == "" {
		if tok := strings.TrimSpace(r.Header.Get("X-MCP-Token")); tok != "" {
			cred.BearerToken = tok
		}
	}
	if c.Authenticator == nil {
		if c.AllowAnonymous && cred.BearerToken == "" && cred.APIKey == "" {
			return r.Context(), nil, http.StatusOK, nil
		}
		return nil, nil, http.StatusUnauthorized, errors.New("authenticator not configured")
	}

	p, err := c.Authenticator.Authenticate(r.Context(), cred)
	if err != nil {
		if c.AllowAnonymous && errors.Is(err, mcpauth.ErrUnauthenticated) {
			return r.Context(), nil, http.StatusOK, nil
		}
		c.recordAudit(r.Context(), nil, "auth.failure", "mcp", r.URL.Path, "failure", map[string]any{
			"reason": err.Error(),
		})
		return nil, nil, http.StatusUnauthorized, err
	}

	return mcpauth.WithPrincipal(r.Context(), p), p, http.StatusOK, nil
}

func (c *SecurityConfig) recordAudit(ctx context.Context, p *mcpauth.Principal, action, resource, targetID, status string, meta map[string]any) {
	if c == nil || c.AuditLedger == nil {
		return
	}
	actorID := "anonymous"
	tenantID := ""
	if p != nil {
		actorID = p.UserID
		tenantID = p.TenantID
	}
	_ = c.AuditLedger.Record(ctx, &audit.Event{
		Timestamp: time.Now().UTC(),
		ActorID:   actorID,
		TenantID:  tenantID,
		Action:    action,
		Resource:  resource,
		TargetID:  targetID,
		Status:    status,
		Source:    "krew/mcp",
		Metadata:  meta,
	})
}

func mapPolicyError(err error) *Error {
	switch {
	case errors.Is(err, mcpserver.ErrUnauthenticated):
		return &Error{Code: CodeUnauthenticated, Message: err.Error()}
	case errors.Is(err, mcpserver.ErrTierRequired), errors.Is(err, mcpserver.ErrFeatureRequired):
		return &Error{Code: CodeTierRequired, Message: err.Error()}
	case errors.Is(err, mcpserver.ErrForbidden):
		return &Error{Code: CodeForbidden, Message: err.Error()}
	case errors.Is(err, mcpserver.ErrRateLimited):
		return &Error{Code: CodeRateLimited, Message: err.Error()}
	default:
		return &Error{Code: CodeInternalError, Message: err.Error()}
	}
}
