package commands

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	tui "github.com/krewire/ui/tui/core"
	"github.com/krewire/ui/tui/core/prompt"
	"github.com/krewire/ui/tui/term"
	errs "pkg.krewire.com/go/core/errors"
)

// RegisterLog registers flags for `krew log`.
func RegisterLog(fs *flag.FlagSet) {
	tui.RegisterOutputFlags(fs)
	fs.String("dir", "", "log directory (default: $KREWIRE_LOG_DIR or data/logs)")
	fs.String("service", "", "read logs from a Docker container (e.g. dash-api, auth, web)")
	fs.Bool("docker", false, "list running krewire-* Docker containers when listing logs")
	fs.Int("tail", 50, "maximum number of log entries/lines to show")
	fs.Int("n", 50, "alias for --tail")
	fs.String("level", "", "minimum log level filter: debug, info, warn, error, fatal")
	fs.String("grep", "", "case-insensitive substring filter")
	fs.String("since", "", "only include logs within duration (e.g. 15m, 1h, 24h)")
	fs.Bool("follow", false, "stream new log entries live until interrupted")
	fs.Bool("f", false, "alias for --follow")
	fs.Bool("yes", false, "skip confirmation prompt for `clear`")
}

// RunLog executes `krew log [view|list|show|tail|clear|help] [target]`.
func RunLog(fs *flag.FlagSet) errs.ExitCode {
	ui := newCmdTUI()
	args := fs.Args()

	sub := "view"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "view", "list", "ls", "show", "tail", "clear", "help":
			sub = args[0]
			rest = args[1:]
		}
	}
	if sub == "help" || flagBool(fs, "help") {
		ui.out.Intro("krew log — Application Log Viewer")
		ui.out.Table([]string{"Subcommand", "Description"}, [][]string{
			{"view", "Show recent entries from data/logs/*.log or --service <name> (default)"},
			{"list", "List persisted log files in data/logs/ and optional Docker containers"},
			{"show <id>", "Print the full contents of one log file by name or log_id"},
			{"tail [file]", "Follow live log output until Ctrl+C"},
			{"clear", "Delete *.log and *.jsonl files in data/logs/ (requires --yes)"},
		})
		return errs.ExitCodeSuccess
	}

	subFs := flag.NewFlagSet("log "+sub, flag.ContinueOnError)
	RegisterLog(subFs)
	if err := subFs.Parse(rest); err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeUsage
	}

	mode := resolveCmdOutputMode(subFs, fs)
	tui.SetActiveOutputMode(mode)
	ui = newCmdTUI()

	dir := firstNonEmpty(flagValue(subFs, "dir"), flagValue(fs, "dir"), defaultLogDir())
	service := firstNonEmpty(flagValue(subFs, "service"), flagValue(fs, "service"))
	if service == "" && (flagBool(subFs, "docker") || flagBool(fs, "docker")) && sub != "list" && sub != "ls" && subFs.NArg() > 0 {
		service = subFs.Arg(0)
	}
	tail := resolveLogTail(subFs, fs)
	since, err := parseOptionalDuration(firstNonEmpty(flagValue(subFs, "since"), flagValue(fs, "since")))
	if err != nil {
		ui.err.Error(fmt.Sprintf("invalid --since duration: %v", err))
		return errs.ExitCodeUsage
	}
	flt := LogFilter{
		Level: firstNonEmpty(flagValue(subFs, "level"), flagValue(fs, "level")),
		Grep:  firstNonEmpty(flagValue(subFs, "grep"), flagValue(fs, "grep")),
		Tail:  tail,
		Since: since,
	}
	follow := flagBool(subFs, "follow") || flagBool(subFs, "f") || flagBool(fs, "follow") || flagBool(fs, "f") || sub == "tail"

	switch sub {
	case "list", "ls":
		return runLogList(ui, mode, dir, flt.Since)
	case "show":
		return runLogShow(ui, mode, dir, subFs.Arg(0))
	case "clear":
		return runLogClear(ui, mode, dir, flagBool(subFs, "yes") || flagBool(fs, "yes"))
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	target := subFs.Arg(0)
	if follow {
		if service != "" {
			if err := followDockerLogs(ctx, service, flt, os.Stdout); err != nil {
				ui.err.Error(err.Error())
				return errs.ExitCodeFailure
			}
			return errs.ExitCodeSuccess
		}
		_, selected, err := readLogEntries(dir, target, flt)
		if err != nil {
			ui.err.Error(err.Error())
			return errs.ExitCodeFailure
		}
		if len(selected) == 0 {
			ui.err.Error(fmt.Sprintf("no log files found in %s", dir))
			return errs.ExitCodeFailure
		}
		if err := followLocalLogFile(ctx, selected[0].Path, flt, os.Stdout); err != nil {
			ui.err.Error(err.Error())
			return errs.ExitCodeFailure
		}
		return errs.ExitCodeSuccess
	}

	var entries []LogEntry
	sourceLabel := dir
	if service != "" {
		var container string
		entries, container, err = readDockerLogs(ctx, service, flt)
		if err != nil {
			ui.err.Error(err.Error())
			return errs.ExitCodeFailure
		}
		sourceLabel = "docker:" + container
	} else {
		var selected []LogFileMeta
		entries, selected, err = readLogEntries(dir, target, flt)
		if err != nil {
			ui.err.Error(err.Error())
			return errs.ExitCodeFailure
		}
		if len(selected) == 1 {
			sourceLabel = selected[0].Path
		}
	}

	return renderLogEntries(ui, mode, sourceLabel, entries, flt)
}

func resolveLogTail(subFs, rootFs *flag.FlagSet) int {
	raw := "50"
	for _, pair := range []struct {
		fs   *flag.FlagSet
		name string
	}{
		{subFs, "tail"},
		{subFs, "n"},
		{rootFs, "tail"},
		{rootFs, "n"},
	} {
		if flagProvided(pair.fs, pair.name) {
			raw = flagValue(pair.fs, pair.name)
			break
		}
	}
	var n int
	_, _ = fmt.Sscanf(raw, "%d", &n)
	if n <= 0 {
		return 50
	}
	return n
}

func parseOptionalDuration(raw string) (time.Duration, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	return time.ParseDuration(strings.TrimSpace(raw))
}

func runLogList(ui cmdTUI, mode tui.OutputMode, dir string, since time.Duration) errs.ExitCode {
	files, err := listLogFiles(dir, since)
	if err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeFailure
	}
	containers, _ := listDockerContainers(context.Background())

	switch mode {
	case tui.ModeJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"dir":        dir,
			"files":      files,
			"containers": containers,
		})
		return errs.ExitCodeSuccess
	case tui.ModeAgent, tui.ModeCompact:
		fmt.Fprintf(os.Stdout, "logs dir=%s files=%d containers=%d\n", dir, len(files), len(containers))
		for _, f := range files {
			fmt.Fprintf(os.Stdout, "FILE %s size=%d modified=%s\n", f.Name, f.Size, f.ModTime.Format(time.RFC3339))
		}
		for _, c := range containers {
			fmt.Fprintf(os.Stdout, "CONTAINER %s\n", c)
		}
		return errs.ExitCodeSuccess
	}

	ui.out.Intro("krew log — Available Log Sources")
	if len(files) > 0 {
		ui.out.Divider("Files (" + dir + ")")
		rows := make([][]string, 0, len(files))
		for _, f := range files {
			rows = append(rows, []string{f.Name, f.LogID, fmt.Sprintf("%dB", f.Size), f.ModTime.Format("2006-01-02 15:04:05Z")})
		}
		ui.out.StyledTable([]string{"File", "Log ID", "Size", "Modified"}, rows)
	} else {
		ui.out.Info(fmt.Sprintf("No log files in %s.", dir))
	}
	if len(containers) > 0 {
		ui.out.Divider("Running Docker Containers")
		crows := make([][]string, 0, len(containers))
		for _, c := range containers {
			crows = append(crows, []string{c, "krew log --service " + strings.TrimPrefix(c, "krewire-")})
		}
		ui.out.StyledTable([]string{"Container", "Command"}, crows)
	}
	return errs.ExitCodeSuccess
}

func runLogShow(ui cmdTUI, mode tui.OutputMode, dir, target string) errs.ExitCode {
	if strings.TrimSpace(target) == "" {
		ui.err.Error("usage: krew log show <file|log_id>")
		return errs.ExitCodeUsage
	}
	entries, selected, err := readLogEntries(dir, target, LogFilter{})
	if err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeFailure
	}
	return renderLogEntries(ui, mode, selected[0].Path, entries, LogFilter{})
}

func runLogClear(ui cmdTUI, mode tui.OutputMode, dir string, confirmed bool) errs.ExitCode {
	files, err := listLogFiles(dir, 0)
	if err != nil {
		ui.err.Error(err.Error())
		return errs.ExitCodeFailure
	}
	if len(files) == 0 {
		if mode == tui.ModeJSON {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"removed": 0, "dir": dir})
		} else {
			ui.out.Info(fmt.Sprintf("No log files to remove in %s.", dir))
		}
		return errs.ExitCodeSuccess
	}
	if !confirmed {
		ui.err.Error(fmt.Sprintf("refusing to delete %d log file(s) without --yes", len(files)))
		return errs.ExitCodeUsage
	}
	removed := 0
	for _, f := range files {
		if rmErr := os.Remove(f.Path); rmErr == nil {
			removed++
		}
	}
	if mode == tui.ModeJSON {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"removed": removed, "dir": dir})
	} else if mode == tui.ModeAgent || mode == tui.ModeCompact {
		fmt.Fprintf(os.Stdout, "logs cleared removed=%d dir=%s\n", removed, dir)
	} else {
		ui.out.Success(fmt.Sprintf("Removed %d log file(s) from %s.", removed, dir))
	}
	return errs.ExitCodeSuccess
}

func renderLogEntries(ui cmdTUI, mode tui.OutputMode, source string, entries []LogEntry, flt LogFilter) errs.ExitCode {
	if mode == tui.ModeUI && term.IsTerminal(os.Stdin) && term.IsTerminal(os.Stdout) {
		if err := runLogUI(source, entries); err != nil {
			ui.err.Error(fmt.Sprintf("log ui: %v", err))
		}
		return errs.ExitCodeSuccess
	}
	if mode == tui.ModeJSON {
		if entries == nil {
			entries = []LogEntry{}
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"source":  source,
			"count":   len(entries),
			"entries": entries,
		})
		return errs.ExitCodeSuccess
	}
	if mode == tui.ModeAgent || mode == tui.ModeCompact {
		fmt.Fprintf(os.Stdout, "log source=%s count=%d\n", source, len(entries))
		for _, e := range entries {
			fmt.Fprintln(os.Stdout, formatLogCompact(e))
		}
		return errs.ExitCodeSuccess
	}

	errCnt, warnCnt, infoCnt := 0, 0, 0
	for _, e := range entries {
		switch normalizeLogLevel(e.Level) {
		case "FATAL", "ERROR":
			errCnt++
		case "WARN":
			warnCnt++
		default:
			infoCnt++
		}
	}
	ui.out.Intro("krew log — Application Logs")
	ui.out.Cards([]prompt.Card{
		{Label: "Entries", Value: fmt.Sprintf("%d", len(entries)), Color: term.ColorBrightCyan},
		{Label: "Errors", Value: fmt.Sprintf("%d", errCnt), Color: term.ColorBrightRed},
		{Label: "Warnings", Value: fmt.Sprintf("%d", warnCnt), Color: term.ColorBrightYellow},
		{Label: "Info/Other", Value: fmt.Sprintf("%d", infoCnt), Color: term.ColorBrightBlue},
	})
	if len(entries) == 0 {
		msg := fmt.Sprintf("No matching log entries in %s.", source)
		if flt.Level != "" || flt.Grep != "" {
			msg += " Try loosening --level or --grep."
		}
		ui.out.Info(msg)
		return errs.ExitCodeSuccess
	}
	ui.out.Divider(source)
	rows := make([][]string, 0, len(entries))
	for _, e := range entries {
		lvl := normalizeLogLevel(e.Level)
		if mode != tui.ModePlain && mode != tui.ModeAgent {
			kind := "info"
			switch lvl {
			case "FATAL":
				kind = "critical"
			case "ERROR":
				kind = "high"
			case "WARN":
				kind = "medium"
			}
			lvl = ui.out.Badge(lvl, kind)
		}
		ts := e.Timestamp
		if len(ts) > 19 {
			ts = ts[:19]
		}
		src := e.Service
		if src == "" {
			src = e.Source
		}
		rows = append(rows, []string{lvl, ts, src, e.Message})
	}
	ui.out.StyledTable([]string{"Level", "Time", "Source", "Message"}, rows)
	return errs.ExitCodeSuccess
}
