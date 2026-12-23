package commands

import (
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"pkg.krewire.com/go/core/errors"
)

func TestRunCloud_RequiresAuthLogin(t *testing.T) {
	t.Setenv("KREWIRE_AUTH_FILE", filepath.Join(t.TempDir(), "auth.json"))

	fs := flag.NewFlagSet("cloud", flag.ContinueOnError)
	RegisterCloud(fs)
	_ = fs.Parse([]string{"cron", "list"})
	if code := RunCloud(fs); code != errs.ExitCodeFailure {
		t.Fatalf("expected ExitCodeFailure when not logged in, got %v", code)
	}
}

func TestRunCloud_CronLifecycleWithToken(t *testing.T) {
	authFile := filepath.Join(t.TempDir(), "auth.json")
	t.Setenv("KREWIRE_AUTH_FILE", authFile)
	if err := SaveCredentials(&AuthCredentials{
		Endpoint:  "https://auth.krewire.com",
		User:      "dev@krewire.com",
		Token:     "tok-secret-123",
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/cron/jobs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jobs": []map[string]any{
					{"id": "cron_1", "name": "nightly", "schedule": "@daily", "enabled": true, "last_status": "succeeded"},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/cron/jobs":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "cron_2"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/cron/jobs/cron_1/run":
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "crun_1", "status": "running"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	fsList := flag.NewFlagSet("cloud", flag.ContinueOnError)
	RegisterCloud(fsList)
	_ = fsList.Parse([]string{"cron", "list", "--endpoint", srv.URL, "--json"})
	if code := RunCloud(fsList); code != errs.ExitCodeSuccess {
		t.Fatalf("cloud cron list exit=%v, want 0", code)
	}
	if gotAuth != "Bearer tok-secret-123" {
		t.Fatalf("Authorization = %q, want Bearer tok-secret-123", gotAuth)
	}

	fsCreate := flag.NewFlagSet("cloud", flag.ContinueOnError)
	RegisterCloud(fsCreate)
	_ = fsCreate.Parse([]string{"cron", "create", "--endpoint", srv.URL, "--name", "nightly", "--schedule", "@daily", "--command", "echo ok"})
	if code := RunCloud(fsCreate); code != errs.ExitCodeSuccess {
		t.Fatalf("cloud cron create exit=%v, want 0", code)
	}

	fsRun := flag.NewFlagSet("cloud", flag.ContinueOnError)
	RegisterCloud(fsRun)
	_ = fsRun.Parse([]string{"cron", "run", "--endpoint", srv.URL, "cron_1"})
	if code := RunCloud(fsRun); code != errs.ExitCodeSuccess {
		t.Fatalf("cloud cron run exit=%v, want 0", code)
	}
}
