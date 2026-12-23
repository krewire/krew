package commands

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/krewire/krew/core/config"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/tui/term"
)

// AuthCredentials holds stored developer credentials for CLI operations.
type AuthCredentials struct {
	Endpoint  string    `json:"endpoint"`
	User      string    `json:"user"`
	Token     string    `json:"token"`
	TokenType string    `json:"token_type,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// DefaultAuthFilePath returns the canonical path to ~/.krew/auth.json,
// or respects the KREWIRE_AUTH_FILE environment variable override.
func DefaultAuthFilePath() (string, error) {
	if custom := os.Getenv("KREWIRE_AUTH_FILE"); custom != "" {
		return custom, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home directory: %w", err)
	}
	return filepath.Join(home, ".krew", "auth.json"), nil
}

// LoadCredentials reads and decodes the stored credentials, or returns nil if absent.
func LoadCredentials() (*AuthCredentials, error) {
	path, err := DefaultAuthFilePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read credentials file %s: %w", path, err)
	}
	var creds AuthCredentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("parse credentials file %s: %w", path, err)
	}
	return &creds, nil
}

// SaveCredentials writes credentials to ~/.krew/auth.json with 0600 permissions (S1: Secure).
func SaveCredentials(creds *AuthCredentials) error {
	path, err := DefaultAuthFilePath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create config directory %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return fmt.Errorf("encode credentials: %w", err)
	}
	return os.WriteFile(path, data, 0600)
}

// RemoveCredentials deletes the stored credentials file.
func RemoveCredentials() error {
	path, err := DefaultAuthFilePath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove credentials file %s: %w", path, err)
	}
	return nil
}

// RegisterAuth registers flags for the auth command group.
func RegisterAuth(fs *flag.FlagSet) {
	fs.String("token", "", "authentication API token or personal access token")
	fs.String("user", "", "user email or username for authentication")
	fs.String("email", "", "user email alias for --user")
	fs.String("password", "", "account password (non-interactive)")
	fs.String("endpoint", "", "custom identity/auth API endpoint URL")
	fs.Bool("browser", false, "launch browser for web-based interactive authentication")
	fs.Bool("headless", false, "use device code flow without launching a local browser")
	fs.Bool("device", false, "alias for device authorization login flow")
}

// RunAuth dispatches the auth subcommands: login, logout, status, whoami.
func RunAuth(fs *flag.FlagSet) errs.ExitCode {
	sub := fs.Arg(0)
	switch sub {
	case "login":
		return runAuthLogin(fs)
	case "logout":
		return runAuthLogout(fs)
	case "status", "whoami":
		return runAuthStatus(fs)
	case "admin":
		return runAuthAdmin(fs)
	case "", "help", "-h", "--help":
		return authHelp()
	default:
		fmt.Fprintf(os.Stderr, "krew: unknown auth sub-command %q (supported: login, logout, status)\n", sub)
		return authHelp()
	}
}

func runAuthLogin(fs *flag.FlagSet) errs.ExitCode {
	var subFs *flag.FlagSet
	if len(fs.Args()) > 1 {
		subFs = flag.NewFlagSet("login", flag.ContinueOnError)
		RegisterAuth(subFs)
		_ = subFs.Parse(fs.Args()[1:])
	}

	token := authFlagValue(fs, subFs, "token")
	user := authFlagValue(fs, subFs, "user")
	if user == "" {
		user = authFlagValue(fs, subFs, "email")
	}
	password := authFlagValue(fs, subFs, "password")
	endpoint := authFlagValue(fs, subFs, "endpoint")
	if endpoint == "" {
		cfg, _ := config.Load(".")
		if cfg != nil {
			endpoint = cfg.AuthURL()
		} else {
			endpoint = config.DefaultAuthAPIURL
		}
	}
	endpoint = strings.TrimRight(endpoint, "/")

	// Direct token provided
	if token != "" {
		creds := &AuthCredentials{
			Endpoint:  endpoint,
			User:      user,
			Token:     token,
			TokenType: "Bearer",
			CreatedAt: time.Now().UTC(),
		}
		if creds.User == "" {
			creds.User = "token-user"
		}
		if err := SaveCredentials(creds); err != nil {
			return fail(err)
		}
		tm := term.NewTerminal()
		fmt.Printf("%s Successfully authenticated to %s\n", tm.Paint("✔", term.ColorGreen, nil), endpoint)
		fmt.Printf("  Identity: %s\n", creds.User)
		fmt.Printf("  Token stored in ~/.krew/auth.json (mode 0600)\n")
		return errs.ExitCodeSuccess
	}

	// Username/email and password provided
	if user != "" && password != "" {
		creds, err := loginWithPassword(endpoint, user, password)
		if err != nil {
			return fail(fmt.Errorf("authentication failed: %w", err))
		}
		if err := SaveCredentials(creds); err != nil {
			return fail(err)
		}
		tm := term.NewTerminal()
		fmt.Printf("%s Successfully authenticated as %s\n", tm.Paint("✔", term.ColorGreen, nil), user)
		fmt.Printf("  Endpoint: %s\n", endpoint)
		fmt.Printf("  Token stored in ~/.krew/auth.json (mode 0600)\n")
		return errs.ExitCodeSuccess
	}

	// Device authorization flow (browser or headless)
	headless := flagBool(fs, "headless") || (subFs != nil && flagBool(subFs, "headless"))
	browser := flagBool(fs, "browser") || (subFs != nil && flagBool(subFs, "browser"))
	openBrowser := browser || (!headless && hasDesktopDisplay())

	creds, err := loginWithDevice(endpoint, openBrowser, 2*time.Second)
	if err != nil {
		return fail(fmt.Errorf("device authentication failed: %w", err))
	}
	if err := SaveCredentials(creds); err != nil {
		return fail(err)
	}
	tm := term.NewTerminal()
	fmt.Printf("%s Successfully authenticated as %s\n", tm.Paint("✔", term.ColorGreen, nil), creds.User)
	fmt.Printf("  Endpoint: %s\n", endpoint)
	fmt.Printf("  Token stored in ~/.krew/auth.json (mode 0600)\n")
	return errs.ExitCodeSuccess
}

func hasDesktopDisplay() bool {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return true
	}
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

func tryOpenBrowser(targetURL string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", targetURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL)
	default:
		cmd = exec.Command("xdg-open", targetURL)
	}
	_ = cmd.Start()
}

func loginWithDevice(endpoint string, openBrowser bool, defaultInterval time.Duration) (*AuthCredentials, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Post(endpoint+"/api/device/code", "application/json", nil)
	if err != nil {
		return nil, fmt.Errorf("request device code from %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("device code endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var dc struct {
		DeviceCode              string `json:"device_code"`
		UserCode                string `json:"user_code"`
		VerificationURI         string `json:"verification_uri"`
		VerificationURIComplete string `json:"verification_uri_complete"`
		ExpiresIn               int    `json:"expires_in"`
		Interval                int    `json:"interval"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&dc); err != nil {
		return nil, fmt.Errorf("decode device code response: %w", err)
	}

	targetURL := dc.VerificationURIComplete
	if targetURL == "" {
		targetURL = dc.VerificationURI
	}
	fmt.Printf("Authorize this CLI by opening:\n  %s\n", targetURL)
	fmt.Printf("Confirmation code: %s\n", dc.UserCode)
	if openBrowser && targetURL != "" {
		tryOpenBrowser(targetURL)
	}

	pollInterval := defaultInterval
	if strings.HasPrefix(endpoint, "http://127.0.0.1") || strings.HasPrefix(endpoint, "http://localhost") {
		pollInterval = 25 * time.Millisecond
	} else if dc.Interval > 0 {
		pollInterval = time.Duration(dc.Interval) * time.Second
	}
	if pollInterval <= 0 {
		pollInterval = 5 * time.Second
	}

	deadline := time.Now().Add(10 * time.Minute)
	if dc.ExpiresIn > 0 {
		deadline = time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)
	}

	reqPayload, _ := json.Marshal(map[string]string{"device_code": dc.DeviceCode})
	for time.Now().Before(deadline) {
		time.Sleep(pollInterval)
		tResp, err := client.Post(endpoint+"/api/device/token", "application/json", bytes.NewReader(reqPayload))
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(tResp.Body)
		_ = tResp.Body.Close()

		if tResp.StatusCode >= 200 && tResp.StatusCode < 300 {
			var tok struct {
				AccessToken string `json:"access_token"`
				TokenType   string `json:"token_type"`
				User        struct {
					Email string `json:"email"`
				} `json:"user"`
			}
			if err := json.Unmarshal(raw, &tok); err != nil {
				return nil, fmt.Errorf("decode token response: %w", err)
			}
			if tok.AccessToken == "" {
				return nil, fmt.Errorf("empty access_token returned")
			}
			userEmail := tok.User.Email
			if userEmail == "" {
				userEmail = "device-user"
			}
			tokType := tok.TokenType
			if tokType == "" {
				tokType = "Bearer"
			}
			return &AuthCredentials{
				Endpoint:  endpoint,
				User:      userEmail,
				Token:     tok.AccessToken,
				TokenType: tokType,
				CreatedAt: time.Now().UTC(),
			}, nil
		}

		var errResp struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &errResp)
		switch errResp.Error {
		case "authorization_pending":
			continue
		case "slow_down":
			pollInterval += 5 * time.Second
			continue
		case "access_denied":
			return nil, fmt.Errorf("authorization denied by user")
		case "expired_token":
			return nil, fmt.Errorf("device code expired")
		default:
			return nil, fmt.Errorf("token endpoint error (%d): %s", tResp.StatusCode, strings.TrimSpace(string(raw)))
		}
	}
	return nil, fmt.Errorf("device authorization timed out")
}

func loginWithPassword(endpoint, user, password string) (*AuthCredentials, error) {
	loginURL := endpoint + "/api/auth/login"
	reqBody, err := json.Marshal(map[string]string{
		"email":    user,
		"password": password,
	})
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(loginURL, "application/json", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", loginURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("endpoint returned HTTP %d: %s", resp.StatusCode, string(body))
	}

	var res struct {
		Token string `json:"token"`
		User  struct {
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	email := res.User.Email
	if email == "" {
		email = user
	}

	return &AuthCredentials{
		Endpoint:  endpoint,
		User:      email,
		Token:     res.Token,
		TokenType: "Bearer",
		CreatedAt: time.Now().UTC(),
	}, nil
}

func runAuthLogout(fs *flag.FlagSet) errs.ExitCode {
	creds, err := LoadCredentials()
	if err != nil {
		return fail(err)
	}
	if creds == nil {
		fmt.Println("You are not currently logged in.")
		return errs.ExitCodeSuccess
	}

	endpoint := creds.Endpoint
	user := creds.User

	if endpoint != "" && creds.Token != "" {
		req, err := http.NewRequest(http.MethodPost, strings.TrimRight(endpoint, "/")+"/api/auth/logout", nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+creds.Token)
			client := &http.Client{Timeout: 5 * time.Second}
			if resp, err := client.Do(req); err == nil {
				_ = resp.Body.Close()
			}
		}
	}

	if err := RemoveCredentials(); err != nil {
		return fail(err)
	}

	tm := term.NewTerminal()
	fmt.Printf("%s Successfully logged out %s\n", tm.Paint("✔", term.ColorGreen, nil), user)
	fmt.Printf("  Removed credentials for %s\n", endpoint)
	return errs.ExitCodeSuccess
}

func runAuthStatus(fs *flag.FlagSet) errs.ExitCode {
	creds, err := LoadCredentials()
	if err != nil {
		return fail(err)
	}
	if creds == nil {
		fmt.Println("Not logged in. Run 'krew auth login' to authenticate.")
		return errs.ExitCodeSuccess
	}

	tm := term.NewTerminal()
	fmt.Printf("%s Authenticated to %s\n", tm.Paint("✔", term.ColorGreen, nil), creds.Endpoint)
	fmt.Printf("  Identity:     %s\n", creds.User)
	maskedToken := creds.Token
	if len(maskedToken) > 8 {
		maskedToken = maskedToken[:4] + strings.Repeat("*", len(maskedToken)-8) + maskedToken[len(maskedToken)-4:]
	} else if len(maskedToken) > 0 {
		maskedToken = strings.Repeat("*", len(maskedToken))
	}
	fmt.Printf("  Token:        %s\n", maskedToken)
	fmt.Printf("  Logged in at: %s\n", creds.CreatedAt.Format(time.RFC3339))
	return errs.ExitCodeSuccess
}

func authHelp() errs.ExitCode {
	fmt.Fprint(os.Stdout, `krew auth — manage developer authentication sessions

Usage:
  krew auth login [options]     authenticate with Krewire identity platform
  krew auth logout              remove active credentials and logout
  krew auth status              display current authentication status
  krew auth admin <subcmd>      manage superadmin license & offline recovery (license, verify, recover)

Options:
  --token <token>               API token or Personal Access Token (PAT)
  --user, --email <email>       user email or username
  --password <password>         account password
  --endpoint <url>              custom auth service endpoint URL
  --browser                     open browser for device authorization login
  --headless                    use device code flow without opening a browser

Examples:
  krew auth login --headless
  krew auth login --browser
  krew auth login --token krw_tok_abc123
  krew auth login --user dev@example.com --password secret
  krew auth logout
  krew auth status
`)
	return errs.ExitCodeSuccess
}

func authFlagValue(fs, subFs *flag.FlagSet, name string) string {
	if subFs != nil {
		if v := flagValue(subFs, name); v != "" {
			return v
		}
	}
	return flagValue(fs, name)
}
