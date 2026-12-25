package mcp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"
)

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
