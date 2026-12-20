package commands

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"pkg.krewire.com/go/core/errors"
)

const defaultAgentAPIURL = "https://api.krewire.com/agent"

// RegisterAgent registers flags for the `krew agent` command.
func RegisterAgent(fs *flag.FlagSet) {
	fs.String("mode", "hybrid", "assistant mode: hybrid, business, or coding")
	fs.String("session", "", "existing assistant session ID to continue")
	fs.String("url", "", "Krewire Agent API base URL (defaults to AGENT_API_URL or https://api.krewire.com/agent)")
	fs.Bool("json", false, "output raw JSON response")
}

// RunAgent sends a Business or Coding Assistant prompt to Krewire Agent.
func RunAgent(fs *flag.FlagSet) errs.ExitCode {
	prompt := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if prompt == "" {
		fmt.Fprintln(os.Stderr, "usage: krew agent [--mode hybrid|business|coding] [--session <id>] [--url <url>] <prompt>")
		return errs.ExitCodeUsage
	}

	mode := flagValue(fs, "mode")
	if mode == "" {
		mode = "hybrid"
	}
	sessionID := flagValue(fs, "session")
	baseURL := strings.TrimSpace(flagValue(fs, "url"))
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("AGENT_API_URL"))
	}
	if baseURL == "" {
		baseURL = defaultAgentAPIURL
	}
	baseURL = strings.TrimRight(baseURL, "/")

	payload, _ := json.Marshal(map[string]string{
		"mode":       mode,
		"session_id": sessionID,
		"prompt":     prompt,
	})

	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/agent/chat", bytes.NewReader(payload))
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew agent: invalid url: %v\n", err)
		return errs.ExitCodeFailure
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew agent: request failed: %v\n", err)
		return errs.ExitCodeFailure
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew agent: read response: %v\n", err)
		return errs.ExitCodeFailure
	}

	if resp.StatusCode >= 400 {
		fmt.Fprintf(os.Stderr, "krew agent: server returned %d: %s\n", resp.StatusCode, strings.TrimSpace(string(body)))
		return errs.ExitCodeFailure
	}

	if flagBool(fs, "json") {
		fmt.Println(strings.TrimSpace(string(body)))
		return errs.ExitCodeSuccess
	}

	var out struct {
		SessionID string `json:"session_id"`
		Persona   string `json:"persona"`
		Provider  string `json:"provider"`
		Reply     string `json:"reply"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		fmt.Println(string(body))
		return errs.ExitCodeSuccess
	}
	fmt.Printf("[%s | session:%s]\n%s\n", out.Persona, out.SessionID, out.Reply)
	return errs.ExitCodeSuccess
}
