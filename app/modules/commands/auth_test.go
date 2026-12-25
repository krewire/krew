package commands_test

import (
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/krewire/krew/app/modules/commands"
	"pkg.krewire.com/go/core/errors"
)

func TestAuthLoginWithTokenAndLogout(t *testing.T) {
	tmpDir := t.TempDir()
	authFile := filepath.Join(tmpDir, ".krew", "auth.json")
	t.Setenv("KREWIRE_AUTH_FILE", authFile)

	// 1. Initial status: not logged in
	fsStatus := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsStatus)
	_ = fsStatus.Parse([]string{"status"})
	code := commands.RunAuth(fsStatus)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected status to exit 0 when not logged in, got %v", code)
	}

	// 2. Login with token
	fsLogin := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsLogin)
	_ = fsLogin.Parse([]string{"login", "--token", "krw_tok_test999", "--user", "alice@example.com", "--endpoint", "https://auth.example.com"})
	code = commands.RunAuth(fsLogin)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected login to exit 0, got %v", code)
	}

	// Verify file was written with 0600 permissions
	fi, err := os.Stat(authFile)
	if err != nil {
		t.Fatalf("expected auth file to exist: %v", err)
	}
	perm := fi.Mode().Perm()
	if perm != 0600 {
		t.Errorf("expected auth file perm 0600, got %o", perm)
	}

	// Load credentials and assert contents
	creds, err := commands.LoadCredentials()
	if err != nil {
		t.Fatalf("LoadCredentials failed: %v", err)
	}
	if creds == nil {
		t.Fatal("expected creds not nil")
	}
	if creds.Token != "krw_tok_test999" {
		t.Errorf("expected token krw_tok_test999, got %s", creds.Token)
	}
	if creds.User != "alice@example.com" {
		t.Errorf("expected user alice@example.com, got %s", creds.User)
	}
	if creds.Endpoint != "https://auth.example.com" {
		t.Errorf("expected endpoint https://auth.example.com, got %s", creds.Endpoint)
	}

	// 3. Status when logged in
	fsStatus2 := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsStatus2)
	_ = fsStatus2.Parse([]string{"status"})
	code = commands.RunAuth(fsStatus2)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected status to exit 0 when logged in, got %v", code)
	}

	// 4. Logout
	fsLogout := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsLogout)
	_ = fsLogout.Parse([]string{"logout"})
	code = commands.RunAuth(fsLogout)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected logout to exit 0, got %v", code)
	}

	// Verify file was removed
	if _, err := os.Stat(authFile); !os.IsNotExist(err) {
		t.Errorf("expected auth file to be removed, but still exists: %v", err)
	}

	// 5. Logout again (should succeed gracefully)
	fsLogout2 := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsLogout2)
	_ = fsLogout2.Parse([]string{"logout"})
	code = commands.RunAuth(fsLogout2)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected redundant logout to exit 0, got %v", code)
	}
}

func TestAuthLoginDeviceFlowAndLogout(t *testing.T) {
	tmpDir := t.TempDir()
	authFile := filepath.Join(tmpDir, "auth.json")
	t.Setenv("KREWIRE_AUTH_FILE", authFile)

	var polls atomic.Int32
	var revoked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/device/code":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":               "dc_123",
				"user_code":                 "ABCD-EFGH",
				"verification_uri":          "https://auth.krewire.com/login/device",
				"verification_uri_complete": "https://auth.krewire.com/login/device?code=ABCD-EFGH",
				"expires_in":                60,
				"interval":                  5,
			})
		case "/api/device/token":
			if polls.Add(1) == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "authorization_pending"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "krw_pat_device_ok",
				"token_type":   "Bearer",
				"user":         map[string]string{"email": "dev@krewire.com"},
			})
		case "/api/auth/logout":
			if r.Header.Get("Authorization") == "Bearer krw_pat_device_ok" {
				revoked.Store(true)
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "logged_out"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	fs := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fs)
	_ = fs.Parse([]string{"login", "--headless", "--endpoint", srv.URL})
	if code := commands.RunAuth(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("expected headless device login to succeed, got %v", code)
	}

	creds, err := commands.LoadCredentials()
	if err != nil || creds == nil || creds.Token != "krw_pat_device_ok" || creds.User != "dev@krewire.com" {
		t.Fatalf("unexpected saved credentials: %+v (err=%v)", creds, err)
	}

	fsOut := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fsOut)
	_ = fsOut.Parse([]string{"logout"})
	if code := commands.RunAuth(fsOut); code != errs.ExitCodeSuccess {
		t.Fatalf("logout exit=%v, want 0", code)
	}
	if !revoked.Load() {
		t.Fatal("expected logout to revoke token on auth server")
	}
}

func TestAuthHelp(t *testing.T) {
	fs := flag.NewFlagSet("auth", flag.ContinueOnError)
	commands.RegisterAuth(fs)
	_ = fs.Parse([]string{"help"})
	code := commands.RunAuth(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("expected help to exit 0, got %v", code)
	}
}
