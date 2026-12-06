package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newUnifiedTestMux(t *testing.T) *http.ServeMux {
	t.Helper()
	srv, _ := setupTestServer(t)
	mux := http.NewServeMux()
	NewHTTPTransport(srv).Mount(mux, "/mcp")
	return mux
}

func TestUnifiedEndpoint_JSONRPCPost(t *testing.T) {
	server := httptest.NewServer(newUnifiedTestMux(t))
	defer server.Close()

	resp, err := http.Post(server.URL+"/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":"unified-1","method":"initialize"}`))
	if err != nil {
		t.Fatalf("POST /mcp failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on POST /mcp, got %d", resp.StatusCode)
	}

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("failed to decode JSON-RPC response: %v", err)
	}
	if jsonResp.ID != "unified-1" {
		t.Errorf("expected id 'unified-1', got %v", jsonResp.ID)
	}
}

func TestUnifiedEndpoint_Metadata(t *testing.T) {
	server := httptest.NewServer(newUnifiedTestMux(t))
	defer server.Close()

	resp, err := http.Get(server.URL + "/mcp")
	if err != nil {
		t.Fatalf("GET /mcp failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on GET /mcp, got %d", resp.StatusCode)
	}

	var info struct {
		Endpoint  string            `json:"endpoint"`
		Endpoints map[string]string `json:"endpoints"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatalf("invalid metadata JSON: %v", err)
	}
	if info.Endpoint != "/mcp" {
		t.Errorf("expected endpoint /mcp, got %q", info.Endpoint)
	}
	for _, key := range []string{"mcp", "legacy_sse", "legacy_message"} {
		if info.Endpoints[key] == "" {
			t.Errorf("expected endpoints.%s to be advertised", key)
		}
	}
}

func TestUnifiedEndpoint_RejectsUnknownSubpath(t *testing.T) {
	server := httptest.NewServer(newUnifiedTestMux(t))
	defer server.Close()

	resp, err := http.Get(server.URL + "/mcp/unknown")
	if err != nil {
		t.Fatalf("GET /mcp/unknown failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on unknown /mcp subpath, got %d", resp.StatusCode)
	}
}

func readUnifiedSSEEndpoint(t *testing.T, url string) string {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("failed to build request: %v", err)
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to open SSE stream: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on SSE stream, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		}
	}
	if err := scanner.Err(); err != nil && err != io.EOF {
		t.Fatalf("failed reading SSE stream: %v", err)
	}
	t.Fatal("no endpoint frame received on SSE stream")
	return ""
}

func TestUnifiedEndpoint_SSEStream(t *testing.T) {
	server := httptest.NewServer(newUnifiedTestMux(t))
	defer server.Close()

	endpoint := readUnifiedSSEEndpoint(t, server.URL+"/mcp")
	if !strings.HasPrefix(endpoint, "/mcp?sessionId=") {
		t.Fatalf("expected unified SSE endpoint /mcp?sessionId=..., got %q", endpoint)
	}
}

func TestUnifiedEndpoint_LegacyAliasesPreserved(t *testing.T) {
	server := httptest.NewServer(newUnifiedTestMux(t))
	defer server.Close()

	endpoint := readUnifiedSSEEndpoint(t, server.URL+"/mcp/sse")
	if !strings.HasPrefix(endpoint, "/mcp/message?sessionId=") {
		t.Fatalf("expected legacy SSE endpoint /mcp/message?sessionId=..., got %q", endpoint)
	}
}

func TestUnifiedEndpoint_AuthRequired(t *testing.T) {
	srv, _ := setupTestServer(t)
	mux := http.NewServeMux()
	NewHTTPTransport(srv, SecurityOptions{AuthToken: "secret-token", AllowedHosts: []string{"127.0.0.1"}}).Mount(mux, "/mcp")
	server := httptest.NewServer(mux)
	defer server.Close()

	resp, err := http.Get(server.URL + "/mcp")
	if err != nil {
		t.Fatalf("GET /mcp failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, server.URL+"/mcp", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	authorized, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("authorized GET /mcp failed: %v", err)
	}
	defer authorized.Body.Close()

	if authorized.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with token, got %d", authorized.StatusCode)
	}
}
