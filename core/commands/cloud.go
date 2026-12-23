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

// RegisterCloud registers flags for `krew cloud`.
func RegisterCloud(fs *flag.FlagSet) {
	fs.String("endpoint", "", "Krewire Cloud endpoint URL (default from KREWIRE_CLOUD_URL or https://cloud.krewire.com)")
	fs.String("name", "", "cron job name")
	fs.String("schedule", "", "cron schedule expression (e.g. '*/15 * * * *', '@daily', '@every 1h')")
	fs.String("command", "", "shell command to execute")
	fs.String("project", "", "optional project ID")
	fs.Bool("json", false, "emit JSON output")
}

// RunCloud dispatches `krew cloud <resource> <action>`, requiring `krew auth login`.
func RunCloud(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()
	if len(args) == 0 || args[0] == "help" || flagBool(fs, "help") {
		ui.out.Intro("krew cloud — Manage Krewire Cloud Workloads & Cron Jobs")
		ui.out.Table([]string{"Command", "Description"}, [][]string{
			{"krew cloud cron list", "List scheduled cron jobs"},
			{"krew cloud cron create --name N --schedule S --command C", "Create a scheduled cron job"},
			{"krew cloud cron enable <id>", "Enable a cron job"},
			{"krew cloud cron disable <id>", "Disable a cron job"},
			{"krew cloud cron run <id>", "Trigger a cron job immediately"},
			{"krew cloud cron runs <id>", "List recent execution runs"},
			{"krew cloud cron delete <id>", "Delete a cron job"},
		})
		return errs.ExitCodeSuccess
	}

	creds, err := LoadCredentials()
	if err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeFailure
	}
	if creds == nil || strings.TrimSpace(creds.Token) == "" {
		ui.err.Error("not logged in; run 'krew auth login' first")
		return errs.ExitCodeFailure
	}

	if args[0] != "cron" {
		ui.err.Error(fmt.Sprintf("unknown cloud resource %q (supported: cron)", args[0]))
		return errs.ExitCodeUsage
	}
	if len(args) < 2 {
		ui.err.Error("usage: krew cloud cron <list|create|enable|disable|run|runs|delete>")
		return errs.ExitCodeUsage
	}

	action := args[1]
	subFs := flag.NewFlagSet("cloud cron "+action, flag.ContinueOnError)
	RegisterCloud(subFs)
	if err := subFs.Parse(args[2:]); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	endpoint := firstNonEmpty(flagValue(subFs, "endpoint"), flagValue(fs, "endpoint"), os.Getenv("KREWIRE_CLOUD_URL"), "https://cloud.krewire.com")
	endpoint = strings.TrimRight(endpoint, "/")
	asJSON := flagBool(subFs, "json") || flagBool(fs, "json")
	client := &http.Client{Timeout: 20 * time.Second}

	switch action {
	case "list":
		body, code, err := cloudDo(client, creds.Token, http.MethodGet, endpoint+"/api/v1/cron/jobs", nil)
		if err != nil {
			ui.err.Error(err.Error())
			return errs.ExitCodeFailure
		}
		if code >= 400 {
			ui.err.Error(fmt.Sprintf("cloud API error (%d): %s", code, strings.TrimSpace(string(body))))
			return errs.ExitCodeFailure
		}
		if asJSON {
			fmt.Println(string(body))
			return errs.ExitCodeSuccess
		}
		var resp struct {
			Jobs []struct {
				ID         string `json:"id"`
				Name       string `json:"name"`
				Schedule   string `json:"schedule"`
				Enabled    bool   `json:"enabled"`
				LastStatus string `json:"last_status"`
			} `json:"jobs"`
		}
		_ = json.Unmarshal(body, &resp)
		if len(resp.Jobs) == 0 {
			ui.out.Info("No cron jobs configured.")
			return errs.ExitCodeSuccess
		}
		rows := make([][]string, 0, len(resp.Jobs))
		for _, j := range resp.Jobs {
			state := "disabled"
			if j.Enabled {
				state = "enabled"
			}
			rows = append(rows, []string{j.ID, j.Name, j.Schedule, state, j.LastStatus})
		}
		ui.out.Table([]string{"ID", "Name", "Schedule", "State", "Last Status"}, rows)
		return errs.ExitCodeSuccess

	case "create":
		name := flagValue(subFs, "name")
		sched := flagValue(subFs, "schedule")
		cmdStr := flagValue(subFs, "command")
		if name == "" || sched == "" || cmdStr == "" {
			ui.err.Error("--name, --schedule, and --command are required")
			return errs.ExitCodeUsage
		}
		payload := map[string]string{
			"name":       name,
			"schedule":   sched,
			"command":    cmdStr,
			"project_id": flagValue(subFs, "project"),
		}
		body, code, err := cloudDo(client, creds.Token, http.MethodPost, endpoint+"/api/v1/cron/jobs", payload)
		if err != nil || code >= 400 {
			if err != nil {
				ui.err.Error(err.Error())
			} else {
				ui.err.Error(fmt.Sprintf("cloud API error (%d): %s", code, strings.TrimSpace(string(body))))
			}
			return errs.ExitCodeFailure
		}
		if asJSON {
			fmt.Println(string(body))
			return errs.ExitCodeSuccess
		}
		ui.out.Success("Cron job created.")
		return errs.ExitCodeSuccess

	case "enable", "disable":
		if subFs.NArg() < 1 {
			ui.err.Error("usage: krew cloud cron " + action + " <id>")
			return errs.ExitCodeUsage
		}
		id := subFs.Arg(0)
		body, code, err := cloudDo(client, creds.Token, http.MethodPut, endpoint+"/api/v1/cron/jobs/"+id+"/status", map[string]bool{"enabled": action == "enable"})
		if err != nil || code >= 400 {
			if err != nil {
				ui.err.Error(err.Error())
			} else {
				ui.err.Error(fmt.Sprintf("cloud API error (%d): %s", code, strings.TrimSpace(string(body))))
			}
			return errs.ExitCodeFailure
		}
		ui.out.Success("Cron job " + action + "d.")
		return errs.ExitCodeSuccess

	case "run":
		if subFs.NArg() < 1 {
			ui.err.Error("usage: krew cloud cron run <id>")
			return errs.ExitCodeUsage
		}
		id := subFs.Arg(0)
		body, code, err := cloudDo(client, creds.Token, http.MethodPost, endpoint+"/api/v1/cron/jobs/"+id+"/run", nil)
		if err != nil || code >= 400 {
			if err != nil {
				ui.err.Error(err.Error())
			} else {
				ui.err.Error(fmt.Sprintf("cloud API error (%d): %s", code, strings.TrimSpace(string(body))))
			}
			return errs.ExitCodeFailure
		}
		if asJSON {
			fmt.Println(string(body))
			return errs.ExitCodeSuccess
		}
		ui.out.Success("Cron job triggered.")
		return errs.ExitCodeSuccess

	case "runs":
		if subFs.NArg() < 1 {
			ui.err.Error("usage: krew cloud cron runs <id>")
			return errs.ExitCodeUsage
		}
		id := subFs.Arg(0)
		body, code, err := cloudDo(client, creds.Token, http.MethodGet, endpoint+"/api/v1/cron/jobs/"+id+"/runs", nil)
		if err != nil || code >= 400 {
			if err != nil {
				ui.err.Error(err.Error())
			} else {
				ui.err.Error(fmt.Sprintf("cloud API error (%d): %s", code, strings.TrimSpace(string(body))))
			}
			return errs.ExitCodeFailure
		}
		fmt.Println(string(body))
		return errs.ExitCodeSuccess

	case "delete":
		if subFs.NArg() < 1 {
			ui.err.Error("usage: krew cloud cron delete <id>")
			return errs.ExitCodeUsage
		}
		id := subFs.Arg(0)
		body, code, err := cloudDo(client, creds.Token, http.MethodDelete, endpoint+"/api/v1/cron/jobs/"+id, nil)
		if err != nil || code >= 400 {
			if err != nil {
				ui.err.Error(err.Error())
			} else {
				ui.err.Error(fmt.Sprintf("cloud API error (%d): %s", code, strings.TrimSpace(string(body))))
			}
			return errs.ExitCodeFailure
		}
		ui.out.Success("Cron job deleted.")
		return errs.ExitCodeSuccess

	default:
		ui.err.Error(fmt.Sprintf("unknown cron action %q", action))
		return errs.ExitCodeUsage
	}
}

func cloudDo(client *http.Client, token, method, urlStr string, payload any) ([]byte, int, error) {
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, urlStr, bodyReader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return data, resp.StatusCode, err
}
