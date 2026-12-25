package mcp

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SecurityOptions defines origin allowlists, host validation, authentication, rate limiting,
// and resource bounds for the local MCP HTTP transport.
type SecurityOptions struct {
	// AllowedOrigins lists explicit origins permitted to make cross-origin requests.
	// Supported IDE schemes (vscode-webview://, cursor://, jetbrains://, antigravity://)
	// and localhost origins are permitted by default.
	AllowedOrigins []string

	// AllowedHosts lists valid Host header values permitted to access the server.
	// Standard loopback addresses (127.0.0.1, localhost, [::1]) are permitted by default.
	AllowedHosts []string

	// AuthToken specifies the bearer token required for requests.
	// Mandatory when binding to non-loopback addresses; optional on loopback.
	AuthToken string

	// RateLimit specifies the maximum requests per window per IP (default: 120).
	RateLimit int

	// RateWindow specifies the sliding window duration for rate limiting (default: 1 minute).
	RateWindow time.Duration

	// MaxRequestBodySize limits the maximum allowed request body size in bytes (default: 4MB).
	MaxRequestBodySize int64

	// MaxSessions limits the maximum concurrent SSE sessions (default: 64).
	MaxSessions int

	// QueueSize limits the buffered responses per SSE session (default: 32).
	QueueSize int

	// Security configures JWT/PAT/OIDC/SAML authentication, tiering, RBAC, and audit logging.
	Security *SecurityConfig
}

// ipRateLimiter implements an in-memory sliding window rate limiter per client IP.
type ipRateLimiter struct {
	mu      sync.Mutex
	records map[string][]time.Time
	limit   int
	window  time.Duration
}

func newIPRateLimiter(limit int, window time.Duration) *ipRateLimiter {
	if limit <= 0 {
		limit = 120
	}
	if window <= 0 {
		window = time.Minute
	}
	return &ipRateLimiter{
		records: make(map[string][]time.Time),
		limit:   limit,
		window:  window,
	}
}

func (rl *ipRateLimiter) Allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-rl.window)

	timestamps := rl.records[ip]
	valid := timestamps[:0]
	for _, t := range timestamps {
		if t.After(cutoff) {
			valid = append(valid, t)
		}
	}

	if len(valid) >= rl.limit {
		rl.records[ip] = valid
		return false
	}

	valid = append(valid, now)
	rl.records[ip] = valid

	if len(rl.records) > 1000 {
		for k, v := range rl.records {
			if len(v) == 0 || v[len(v)-1].Before(cutoff) {
				delete(rl.records, k)
			}
		}
	}
	return true
}

// HTTPTransport coordinates SSE and HTTP message endpoints for an MCP Server with strict security controls.
type HTTPTransport struct {
	srv      *Server
	sec      SecurityOptions
	limiter  *ipRateLimiter
	prefix   string
	mu       sync.RWMutex
	sessions map[string]chan *Response
}

// NewHTTPTransport creates an HTTP transport handler for the MCP Server with security controls.
func NewHTTPTransport(srv *Server, opts ...SecurityOptions) *HTTPTransport {
	var sec SecurityOptions
	if len(opts) > 0 {
		sec = opts[0]
	}
	if sec.RateLimit <= 0 {
		sec.RateLimit = 120
	}
	if sec.RateWindow <= 0 {
		sec.RateWindow = time.Minute
	}
	if sec.MaxRequestBodySize <= 0 {
		sec.MaxRequestBodySize = 4 * 1024 * 1024 // 4 MB default
	}
	if sec.MaxSessions <= 0 {
		sec.MaxSessions = 64
	}
	if sec.QueueSize <= 0 {
		sec.QueueSize = 32
	}
	if sec.Security != nil {
		srv.SetSecurity(sec.Security.withDefaults())
	}
	return &HTTPTransport{
		srv:      srv,
		sec:      sec,
		limiter:  newIPRateLimiter(sec.RateLimit, sec.RateWindow),
		prefix:   "/mcp",
		sessions: make(map[string]chan *Response),
	}
}

// Mount attaches the unified MCP endpoint, its backward-compatible /sse and
// /message aliases under prefix to the given mux.
//
// The canonical entry point is prefix itself: POST carries JSON-RPC messages,
// GET with "Accept: text/event-stream" opens the SSE stream, and any other GET
// returns endpoint metadata.
func (h *HTTPTransport) Mount(mux *http.ServeMux, prefix string) {
	prefix = stringsTrimSlash(prefix)
	if prefix == "" {
		prefix = "/mcp"
	}
	h.mu.Lock()
	h.prefix = prefix
	h.mu.Unlock()

	ssePath := prefix + "/sse"
	msgPath := prefix + "/message"

	mux.HandleFunc(prefix, h.handleRoot)
	mux.HandleFunc(prefix+"/", h.handleRoot)
	mux.HandleFunc(ssePath, h.handleSSE)
	mux.HandleFunc(msgPath, h.handleMessage)

	if sec := h.srv.security; sec != nil {
		if sec.OIDCSSO != nil {
			mux.HandleFunc(prefix+"/sso/oidc/login", sec.OIDCSSO.HandleLogin)
			mux.HandleFunc(prefix+"/sso/oidc/callback", sec.OIDCSSO.HandleCallback)
		}
		if sec.SAMLSSO != nil {
			mux.HandleFunc(prefix+"/sso/saml/metadata", sec.SAMLSSO.HandleMetadata)
			mux.HandleFunc(prefix+"/sso/saml/acs", sec.SAMLSSO.HandleACS)
		}
	}
}

// wantsEventStream reports whether the client asked for an SSE stream, either
// through the standard Accept header or an explicit stream query parameter.
func wantsEventStream(r *http.Request) bool {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("stream"))) {
	case "1", "true", "sse":
		return true
	}
	for _, part := range strings.Split(r.Header.Get("Accept"), ",") {
		if strings.Contains(strings.ToLower(part), "text/event-stream") {
			return true
		}
	}
	return false
}

func (h *HTTPTransport) prefixPath() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.prefix == "" {
		return "/mcp"
	}
	return h.prefix
}

// handleRoot serves the unified MCP endpoint with the same security controls as
// the dedicated transport routes.
func (h *HTTPTransport) handleRoot(w http.ResponseWriter, r *http.Request) {
	if !h.applyCORS(w, r) {
		return
	}

	prefix := h.prefixPath()
	if stringsTrimSlash(r.URL.Path) != prefix {
		http.NotFound(w, r)
		return
	}

	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-MCP-Token, X-MCP-Session-ID")
		w.Header().Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method == http.MethodPost {
		h.handleMessage(w, r)
		return
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, POST, OPTIONS")
		http.Error(w, "method not allowed: unified MCP endpoint accepts GET, POST, and OPTIONS", http.StatusMethodNotAllowed)
		return
	}

	if !h.isAuthorized(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="krew-mcp"`)
		http.Error(w, "unauthorized: valid authentication token required", http.StatusUnauthorized)
		return
	}

	if sec := h.srv.security; sec != nil {
		ctx, _, code, err := sec.authenticateRequest(r)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="krew-mcp"`)
			http.Error(w, "unauthorized: "+err.Error(), code)
			return
		}
		r = r.WithContext(ctx)
	}

	if !h.checkRateLimit(w, r) {
		return
	}

	if wantsEventStream(r) {
		h.serveSSE(w, r, prefix)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"server":           "krew",
		"description":      "Krewire Workspace Model Context Protocol (MCP) Server",
		"protocol_version": ProtocolVersion,
		"endpoint":         prefix,
		"transports": map[string]string{
			"http": "POST " + prefix,
			"sse":  "GET " + prefix + " with Accept: text/event-stream",
		},
		"endpoints": map[string]string{
			"mcp":            prefix,
			"legacy_sse":     prefix + "/sse",
			"legacy_message": prefix + "/message",
		},
	})
}

func stringsTrimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

func (h *HTTPTransport) registerSession(id string) (chan *Response, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.sessions) >= h.sec.MaxSessions {
		return nil, false
	}
	ch := make(chan *Response, h.sec.QueueSize)
	h.sessions[id] = ch
	return ch, true
}

func (h *HTTPTransport) unregisterSession(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ch, ok := h.sessions[id]; ok {
		delete(h.sessions, id)
		close(ch)
	}
}

func (h *HTTPTransport) getSession(id string) (chan *Response, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ch, ok := h.sessions[id]
	return ch, ok
}

// isHostAllowed validates the Host header against loopback addresses and explicitly configured hosts
// to protect against DNS rebinding attacks.
func (h *HTTPTransport) isHostAllowed(hostHeader string) bool {
	host := strings.TrimSpace(hostHeader)
	if host == "" {
		return false
	}
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		host = parsedHost
	}
	host = strings.Trim(strings.ToLower(host), "[]")

	// Standard loopback addresses are always permitted
	if host == "127.0.0.1" || host == "localhost" || host == "::1" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}

	// Explicitly configured allowed hosts
	for _, allowed := range h.sec.AllowedHosts {
		a := strings.TrimSpace(allowed)
		if parsedA, _, err := net.SplitHostPort(a); err == nil {
			a = parsedA
		}
		a = strings.Trim(strings.ToLower(a), "[]")
		if a == host {
			return true
		}
		// If bound to 0.0.0.0 or ::, any IP literal is safe from DNS rebinding
		if (a == "0.0.0.0" || a == "::") && net.ParseIP(host) != nil {
			return true
		}
	}

	return false
}

// isOriginAllowed validates browser Origin headers against supported IDE webview schemes,
// local loopback origins, and explicitly configured allowed origins.
func (h *HTTPTransport) isOriginAllowed(origin string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		// Non-browser clients (curl, IDE language servers, native stdio proxies)
		// do not send an Origin header and are not subject to browser CORS vulnerabilities.
		return true
	}

	lower := strings.ToLower(origin)

	// 1. Supported IDE webview schemes
	if strings.HasPrefix(lower, "vscode-webview://") ||
		strings.HasPrefix(lower, "vscode-file://") ||
		strings.HasPrefix(lower, "cursor://") ||
		strings.HasPrefix(lower, "jetbrains://") ||
		strings.HasPrefix(lower, "antigravity://") {
		return true
	}

	// 2. Local browser loopback origins (e.g. http://localhost:3000, http://127.0.0.1:8080)
	if u, err := url.Parse(origin); err == nil && u.Host != "" {
		host := u.Hostname()
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return true
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return true
		}
	}

	// 3. User-configured allowed origins (supports exact match or prefix* matching)
	for _, allowed := range h.sec.AllowedOrigins {
		allowed = strings.TrimSpace(allowed)
		if allowed == "" {
			continue
		}
		if strings.HasSuffix(allowed, "*") {
			prefix := strings.TrimSuffix(allowed, "*")
			if strings.HasPrefix(lower, strings.ToLower(prefix)) {
				return true
			}
		} else if strings.EqualFold(allowed, origin) {
			return true
		}
	}

	return false
}

// applyCORS checks the Host and Origin headers, rejecting untrusted origins or invalid hosts.
// For valid cross-origin requests, it echoes the specific trusted origin (never wildcard *).
func (h *HTTPTransport) applyCORS(w http.ResponseWriter, r *http.Request) bool {
	// Validate Host header to protect against DNS rebinding attacks
	if !h.isHostAllowed(r.Host) {
		http.Error(w, "invalid or unexpected Host header", http.StatusForbidden)
		return false
	}

	// Validate Origin header to protect against untrusted browser cross-origin requests
	origin := r.Header.Get("Origin")
	if origin != "" {
		if !h.isOriginAllowed(origin) {
			http.Error(w, fmt.Sprintf("untrusted origin: %s", origin), http.StatusForbidden)
			return false
		}
		// Echo exact matching origin; never emit wildcard "*"
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
	}

	return true
}

// isAuthorized verifies the Bearer capability token when authentication is configured.
func (h *HTTPTransport) isAuthorized(r *http.Request) bool {
	if h.sec.AuthToken == "" {
		return true
	}

	token := ""
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		token = strings.TrimSpace(authHeader[7:])
	} else if tok := r.Header.Get("X-MCP-Token"); tok != "" {
		token = tok
	} else if tok := r.URL.Query().Get("token"); tok != "" {
		token = tok
	}

	if token == "" {
		return false
	}

	return subtle.ConstantTimeCompare([]byte(token), []byte(h.sec.AuthToken)) == 1
}

// checkRateLimit enforces per-IP sliding window rate limiting.
func (h *HTTPTransport) checkRateLimit(w http.ResponseWriter, r *http.Request) bool {
	if h.limiter == nil {
		return true
	}
	clientIP := r.RemoteAddr
	if ip, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		clientIP = ip
	}
	if !h.limiter.Allow(clientIP) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "rate limit exceeded: too many requests", http.StatusTooManyRequests)
		return false
	}
	return true
}

func (h *HTTPTransport) handleSSE(w http.ResponseWriter, r *http.Request) {
	if !h.applyCORS(w, r) {
		return
	}

	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-MCP-Token, X-MCP-Session-ID")
		w.Header().Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, OPTIONS")
		http.Error(w, "method not allowed: only GET and OPTIONS are supported", http.StatusMethodNotAllowed)
		return
	}

	if !h.isAuthorized(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="krew-mcp"`)
		http.Error(w, "unauthorized: valid authentication token required", http.StatusUnauthorized)
		return
	}

	if sec := h.srv.security; sec != nil {
		ctx, _, code, err := sec.authenticateRequest(r)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="krew-mcp"`)
			http.Error(w, "unauthorized: "+err.Error(), code)
			return
		}
		r = r.WithContext(ctx)
	}

	if !h.checkRateLimit(w, r) {
		return
	}

	h.serveSSE(w, r, h.prefixPath()+"/message")
}

// serveSSE streams JSON-RPC responses as Server-Sent Events. Clients post their
// requests back to endpointBase with the sessionId query parameter attached.
func (h *HTTPTransport) serveSSE(w http.ResponseWriter, r *http.Request, endpointBase string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	sessionID := generateSessionID()
	respCh, ok := h.registerSession(sessionID)
	if !ok {
		w.Header().Set("Retry-After", "5")
		http.Error(w, "maximum concurrent SSE sessions reached", http.StatusServiceUnavailable)
		return
	}
	defer h.unregisterSession(sessionID)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	// Send endpoint event for MCP clients on the endpoint the request arrived at
	endpointURI := fmt.Sprintf("%s?sessionId=%s", endpointBase, sessionID)
	fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", endpointURI)
	flusher.Flush()

	// Keepalive ticker to prevent connection drops across proxies/NATs
	keepaliveTicker := time.NewTicker(15 * time.Second)
	defer keepaliveTicker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-keepaliveTicker.C:
			fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		case resp, ok := <-respCh:
			if !ok {
				return
			}
			if resp == nil {
				continue
			}
			b, err := json.Marshal(resp)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", string(b))
			flusher.Flush()
		}
	}
}

func (h *HTTPTransport) handleMessage(w http.ResponseWriter, r *http.Request) {
	if !h.applyCORS(w, r) {
		return
	}

	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-MCP-Token, X-MCP-Session-ID")
		w.Header().Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		http.Error(w, "method not allowed: only POST and OPTIONS are supported", http.StatusMethodNotAllowed)
		return
	}

	// Content-Type enforcement
	ct := r.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(ct)
	if mediaType != "application/json" {
		http.Error(w, "unsupported content type: application/json required", http.StatusUnsupportedMediaType)
		return
	}

	if !h.isAuthorized(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="krew-mcp"`)
		http.Error(w, "unauthorized: valid authentication token required", http.StatusUnauthorized)
		return
	}

	if sec := h.srv.security; sec != nil {
		ctx, _, code, err := sec.authenticateRequest(r)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="krew-mcp"`)
			http.Error(w, "unauthorized: "+err.Error(), code)
			return
		}
		r = r.WithContext(ctx)
	}

	if !h.checkRateLimit(w, r) {
		return
	}

	// Bound request body to prevent unbounded memory allocation (HTTP 413)
	r.Body = http.MaxBytesReader(w, r.Body, h.sec.MaxRequestBodySize)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, fmt.Sprintf("request payload exceeds maximum limit of %d bytes", h.sec.MaxRequestBodySize), http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "error reading request body", http.StatusBadRequest)
		return
	}

	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(&Response{
			JSONRPC: "2.0",
			Error: &Error{
				Code:    CodeParseError,
				Message: fmt.Sprintf("invalid JSON payload: %v", err),
			},
		})
		return
	}

	resp := h.srv.HandleRequest(r.Context(), req)

	// Check if this request is part of an active SSE session
	sessionID := r.Header.Get("X-MCP-Session-ID")
	if sessionID == "" {
		sessionID = r.URL.Query().Get("sessionId")
	}
	if sessionID == "" {
		sessionID = r.URL.Query().Get("session_id")
	}

	if sessionID != "" {
		ch, ok := h.getSession(sessionID)
		if !ok {
			http.Error(w, "session not found or expired", http.StatusNotFound)
			return
		}

		if resp != nil {
			select {
			case ch <- resp:
				w.WriteHeader(http.StatusAccepted)
				return
			default:
				// Buffer is saturated; return deterministic overload response instead of silently dropping
				w.Header().Set("Retry-After", "1")
				http.Error(w, "session queue saturated: response channel is full", http.StatusServiceUnavailable)
				return
			}
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}

	// Direct synchronous HTTP response
	w.Header().Set("Content-Type", "application/json")
	if resp != nil {
		status := http.StatusOK
		if resp.Error != nil {
			switch resp.Error.Code {
			case CodeUnauthenticated:
				status = http.StatusUnauthorized
			case CodeTierRequired:
				status = http.StatusPaymentRequired
			case CodeForbidden:
				status = http.StatusForbidden
			case CodeRateLimited:
				status = http.StatusTooManyRequests
				if data, ok := resp.Error.Data.(map[string]any); ok {
					if secVal, ok := data["retry_after_seconds"].(int); ok && secVal > 0 {
						w.Header().Set("Retry-After", strconv.Itoa(secVal))
					}
				}
			}
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(resp)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

func generateSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
