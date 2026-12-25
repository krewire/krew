package commands

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// LogEntry represents a parsed log record from a local .log file or container stream.
type LogEntry struct {
	Timestamp string            `json:"timestamp,omitempty"`
	Level     string            `json:"level"`
	Service   string            `json:"service,omitempty"`
	LogID     string            `json:"log_id,omitempty"`
	Source    string            `json:"source"`
	Line      int               `json:"line,omitempty"`
	Message   string            `json:"message"`
	Fields    map[string]string `json:"fields,omitempty"`
}

// LogFileMeta describes one discovered log file inside data/logs/.
type LogFileMeta struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	LogID   string    `json:"log_id,omitempty"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
}

// LogFilter controls entry filtering and tail truncation.
type LogFilter struct {
	Level string
	Grep  string
	Tail  int
	Since time.Duration
}

func defaultLogDir() string {
	if d := strings.TrimSpace(os.Getenv("KREWIRE_LOG_DIR")); d != "" {
		return d
	}
	return filepath.Join("data", "logs")
}

func listLogFiles(dir string, since time.Duration) ([]LogFileMeta, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	cutoff := time.Time{}
	if since > 0 {
		cutoff = time.Now().Add(-since)
	}
	var out []LogFileMeta
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".log") && !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		info, iErr := e.Info()
		if iErr != nil {
			continue
		}
		if !cutoff.IsZero() && info.ModTime().Before(cutoff) {
			continue
		}
		out = append(out, LogFileMeta{
			Name:    name,
			Path:    filepath.Join(dir, name),
			LogID:   extractMetaLogID(name),
			Size:    info.Size(),
			ModTime: info.ModTime().UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ModTime.Equal(out[j].ModTime) {
			return out[i].Name > out[j].Name
		}
		return out[i].ModTime.After(out[j].ModTime)
	})
	return out, nil
}

func extractMetaLogID(name string) string {
	if !strings.HasPrefix(name, "krewire_") {
		return ""
	}
	trimmed := strings.TrimSuffix(strings.TrimPrefix(name, "krewire_"), ".log")
	if idx := strings.IndexByte(trimmed, '_'); idx >= 0 && idx+1 < len(trimmed) {
		return trimmed[idx+1:]
	}
	return trimmed
}

func readLogEntries(dir string, target string, flt LogFilter) ([]LogEntry, []LogFileMeta, error) {
	files, err := listLogFiles(dir, flt.Since)
	if err != nil {
		return nil, nil, err
	}
	if len(files) == 0 {
		return nil, nil, nil
	}

	var selected []LogFileMeta
	if target != "" {
		for _, f := range files {
			if f.Name == target || f.Path == target || (f.LogID != "" && f.LogID == target) {
				selected = append(selected, f)
			}
		}
		if len(selected) == 0 {
			if _, statErr := os.Stat(target); statErr == nil {
				info, _ := os.Stat(target)
				selected = []LogFileMeta{{Name: filepath.Base(target), Path: target, ModTime: info.ModTime().UTC(), Size: info.Size()}}
			} else {
				return nil, files, fmt.Errorf("log file or ID %q not found in %s", target, dir)
			}
		}
	} else {
		selected = files
	}

	var out []LogEntry
	for _, f := range selected {
		entries, parseErr := parseLogFile(f)
		if parseErr != nil {
			continue
		}
		for _, e := range entries {
			if matchLogFilter(e, flt) {
				out = append(out, e)
			}
		}
	}

	if flt.Tail > 0 && len(out) > flt.Tail {
		out = out[len(out)-flt.Tail:]
	}
	return out, selected, nil
}

func parseLogFile(meta LogFileMeta) ([]LogEntry, error) {
	raw, err := os.ReadFile(meta.Path)
	if err != nil {
		return nil, err
	}
	content := string(raw)
	if strings.HasPrefix(meta.Name, "krewire_") && strings.Contains(content, "\nlog_id=") {
		entry := parseStructuredKV(meta.Name, content)
		return []LogEntry{entry}, nil
	}

	var out []LogEntry
	sc := bufio.NewScanner(strings.NewReader(content))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		out = append(out, parseLogLine(meta.Name, lineNo, line))
	}
	return out, nil
}

func parseStructuredKV(source, content string) LogEntry {
	e := LogEntry{
		Source: source,
		Level:  "INFO",
		Fields: make(map[string]string),
	}
	for _, rawLine := range strings.Split(content, "\n") {
		k, v, ok := strings.Cut(rawLine, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "timestamp":
			e.Timestamp = v
		case "log_id":
			e.LogID = v
		case "service":
			e.Service = v
		case "level":
			e.Level = normalizeLogLevel(v)
		case "message":
			e.Message = v
		default:
			if k != "" {
				e.Fields[k] = v
			}
		}
	}
	if len(e.Fields) == 0 {
		e.Fields = nil
	}
	return e
}

func parseLogLine(source string, lineNo int, line string) LogEntry {
	e := LogEntry{
		Source:  source,
		Line:    lineNo,
		Level:   "INFO",
		Message: line,
	}
	if strings.HasPrefix(line, "{") && strings.HasSuffix(line, "}") {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil {
			fields := make(map[string]string)
			for k, v := range m {
				sv := fmt.Sprint(v)
				switch strings.ToLower(k) {
				case "time", "timestamp", "ts":
					e.Timestamp = sv
				case "level", "lvl", "severity":
					e.Level = normalizeLogLevel(sv)
				case "msg", "message":
					e.Message = sv
				case "service", "app":
					e.Service = sv
				case "log_id":
					e.LogID = sv
				default:
					fields[k] = sv
				}
			}
			if len(fields) > 0 {
				e.Fields = fields
			}
			return e
		}
	}

	upper := strings.ToUpper(line)
	switch {
	case strings.Contains(upper, "FATAL") || strings.Contains(upper, "PANIC"):
		e.Level = "FATAL"
	case strings.Contains(upper, "ERROR") || strings.Contains(upper, "ERR "):
		e.Level = "ERROR"
	case strings.Contains(upper, "WARN"):
		e.Level = "WARN"
	case strings.Contains(upper, "DEBUG"):
		e.Level = "DEBUG"
	}
	return e
}

func normalizeLogLevel(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "DEBUG", "TRACE":
		return "DEBUG"
	case "INFO":
		return "INFO"
	case "WARN", "WARNING":
		return "WARN"
	case "ERROR", "ERR":
		return "ERROR"
	case "FATAL", "PANIC", "CRITICAL":
		return "FATAL"
	default:
		if raw == "" {
			return "INFO"
		}
		return strings.ToUpper(strings.TrimSpace(raw))
	}
}

func logLevelRank(lvl string) int {
	switch normalizeLogLevel(lvl) {
	case "FATAL":
		return 5
	case "ERROR":
		return 4
	case "WARN":
		return 3
	case "INFO":
		return 2
	case "DEBUG":
		return 1
	default:
		return 0
	}
}

func matchLogFilter(e LogEntry, flt LogFilter) bool {
	if flt.Level != "" && logLevelRank(e.Level) < logLevelRank(flt.Level) {
		return false
	}
	if flt.Grep != "" {
		needle := strings.ToLower(flt.Grep)
		hay := strings.ToLower(e.Message + " " + e.Service + " " + e.Source + " " + e.LogID)
		if !strings.Contains(hay, needle) {
			return false
		}
	}
	return true
}

func resolveDockerContainer(service string) string {
	s := strings.TrimSpace(service)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "krewire-") {
		return s
	}
	return "krewire-" + s
}

func listDockerContainers(ctx context.Context) ([]string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "docker", "ps", "--filter", "name=krewire-", "--format", "{{.Names}}")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, ln := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			names = append(names, t)
		}
	}
	sort.Strings(names)
	return names, nil
}

func readDockerLogs(ctx context.Context, service string, flt LogFilter) ([]LogEntry, string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, "", errors.New("docker CLI not found in PATH")
	}
	container := resolveDockerContainer(service)
	tail := flt.Tail
	if tail <= 0 {
		tail = 50
	}
	args := []string{"logs", "--tail", fmt.Sprintf("%d", tail)}
	if flt.Since > 0 {
		args = append(args, "--since", flt.Since.String())
	}
	args = append(args, container)
	cmd := exec.CommandContext(ctx, "docker", args...)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return nil, container, fmt.Errorf("docker logs %s: %w", container, err)
	}
	var out []LogEntry
	lineNo := 0
	for _, rawLine := range strings.Split(string(raw), "\n") {
		lineNo++
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		e := parseLogLine(container, lineNo, line)
		e.Service = container
		if matchLogFilter(e, flt) {
			out = append(out, e)
		}
	}
	return out, container, nil
}

func followDockerLogs(ctx context.Context, service string, flt LogFilter, out io.Writer) error {
	container := resolveDockerContainer(service)
	tail := flt.Tail
	if tail <= 0 {
		tail = 20
	}
	args := []string{"logs", "-f", "--tail", fmt.Sprintf("%d", tail), container}
	cmd := exec.CommandContext(ctx, "docker", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		e := parseLogLine(container, 0, line)
		e.Service = container
		if matchLogFilter(e, flt) {
			fmt.Fprintln(out, formatLogCompact(e))
		}
	}
	return cmd.Wait()
}

func followLocalLogFile(ctx context.Context, path string, flt LogFilter, out io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		return err
	}
	name := filepath.Base(path)
	reader := bufio.NewReader(f)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			for {
				line, rErr := reader.ReadString('\n')
				if trimmed := strings.TrimSpace(line); trimmed != "" {
					e := parseLogLine(name, 0, trimmed)
					if matchLogFilter(e, flt) {
						fmt.Fprintln(out, formatLogCompact(e))
					}
				}
				if rErr != nil {
					break
				}
			}
		}
	}
}

func formatLogCompact(e LogEntry) string {
	var b strings.Builder
	if e.Timestamp != "" {
		b.WriteString(e.Timestamp)
		b.WriteByte(' ')
	}
	b.WriteString(normalizeLogLevel(e.Level))
	b.WriteByte(' ')
	if e.Service != "" {
		b.WriteString(e.Service)
		b.WriteByte(' ')
	} else if e.Source != "" {
		b.WriteString(e.Source)
		b.WriteByte(' ')
	}
	b.WriteString(e.Message)
	return b.String()
}
