package commands

import (
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"testing"

	"pkg.krewire.com/go/core/errors"
)

func TestRunAgent_ForwardsPromptAndMode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/chat" || r.Method != http.MethodPost {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var in map[string]string
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if in["mode"] != "business" || in["prompt"] != "Draft Q4 KPIs" {
			t.Fatalf("unexpected payload: %+v", in)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session_id": "sess-1",
			"persona":    "business-analyst",
			"provider":   "mock",
			"reply":      "KPI plan ready",
		})
	}))
	defer srv.Close()

	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	RegisterAgent(fs)
	if err := fs.Parse([]string{"--mode", "business", "--url", srv.URL, "Draft", "Q4", "KPIs"}); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	if code := RunAgent(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("expected ExitCodeSuccess, got %d", code)
	}
}
