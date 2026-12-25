package commands

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	errs "pkg.krewire.com/go/core/errors"
)

func TestRunLog_ViewFilterListShowClear(t *testing.T) {
	dir := t.TempDir()

	kvLog := `timestamp=2026-12-26T01:00:00Z
log_id=abc123
service=dash-api
level=ERROR
message=database timeout
route=/api/agencies
`
	if err := os.WriteFile(filepath.Join(dir, "krewire_20261226T010000Z_abc123.log"), []byte(kvLog), 0o640); err != nil {
		t.Fatal(err)
	}
	jsonLines := `{"time":"2026-12-26T01:01:00Z","level":"INFO","msg":"server started"}
{"time":"2026-12-26T01:02:00Z","level":"WARN","msg":"slow query detected"}
`
	if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte(jsonLines), 0o640); err != nil {
		t.Fatal(err)
	}

	entries, files, err := readLogEntries(dir, "", LogFilter{})
	if err != nil {
		t.Fatalf("readLogEntries: %v", err)
	}
	if len(files) != 2 || len(entries) != 3 {
		t.Fatalf("expected 2 files & 3 entries, got files=%d entries=%d", len(files), len(entries))
	}

	errsOnly, _, err := readLogEntries(dir, "", LogFilter{Level: "error"})
	if err != nil {
		t.Fatal(err)
	}
	if len(errsOnly) != 1 || errsOnly[0].LogID != "abc123" || errsOnly[0].Fields["route"] != "/api/agencies" {
		t.Fatalf("unexpected error filter result: %+v", errsOnly)
	}

	grepped, _, err := readLogEntries(dir, "", LogFilter{Grep: "slow query"})
	if err != nil || len(grepped) != 1 {
		t.Fatalf("unexpected grep result: err=%v entries=%+v", err, grepped)
	}

	fsShow := flag.NewFlagSet("log", flag.ContinueOnError)
	RegisterLog(fsShow)
	if err := fsShow.Parse([]string{"show", "--dir", dir, "--agent", "abc123"}); err != nil {
		t.Fatal(err)
	}
	if code := RunLog(fsShow); code != errs.ExitCodeSuccess {
		t.Fatalf("log show failed: %v", code)
	}

	fsList := flag.NewFlagSet("log", flag.ContinueOnError)
	RegisterLog(fsList)
	if err := fsList.Parse([]string{"list", "--dir", dir, "--json"}); err != nil {
		t.Fatal(err)
	}
	if code := RunLog(fsList); code != errs.ExitCodeSuccess {
		t.Fatalf("log list failed: %v", code)
	}

	fsDeny := flag.NewFlagSet("log", flag.ContinueOnError)
	RegisterLog(fsDeny)
	if err := fsDeny.Parse([]string{"clear", "--dir", dir}); err != nil {
		t.Fatal(err)
	}
	if code := RunLog(fsDeny); code != errs.ExitCodeUsage {
		t.Fatalf("expected ExitCodeUsage without --yes, got %v", code)
	}

	fsClear := flag.NewFlagSet("log", flag.ContinueOnError)
	RegisterLog(fsClear)
	if err := fsClear.Parse([]string{"clear", "--dir", dir, "--yes", "--plain"}); err != nil {
		t.Fatal(err)
	}
	if code := RunLog(fsClear); code != errs.ExitCodeSuccess {
		t.Fatalf("log clear failed: %v", code)
	}
	remaining, _ := listLogFiles(dir, 0)
	if len(remaining) != 0 {
		t.Fatalf("expected 0 remaining log files, got %d", len(remaining))
	}
}
