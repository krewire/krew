package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/data/db/sqlite"
)

func execDBCmd(t *testing.T, args ...string) (errs.ExitCode, string, string) {
	t.Helper()
	fs := flag.NewFlagSet("db", flag.ContinueOnError)
	RegisterDB(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse %v: %v", args, err)
	}
	var out, errBuf bytes.Buffer
	code := runDBTo(fs, &out, &errBuf)
	return code, out.String(), errBuf.String()
}

func setupTestSQLite(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	conn, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer conn.Close()
	stmts := []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, email TEXT)`,
		`INSERT INTO users (name, email) VALUES ('Alice', 'alice@example.com'), ('Bob', 'bob@example.com')`,
	}
	for _, s := range stmts {
		if _, err := conn.Exec(context.Background(), s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
	return dbPath
}

func TestDBCommands_SQLite(t *testing.T) {
	dbPath := setupTestSQLite(t)

	// ping
	code, out, errOut := execDBCmd(t, "--dsn", dbPath, "--driver", "sqlite", "ping")
	if code != errs.ExitCodeSuccess || !strings.Contains(out, "status:  ok") {
		t.Fatalf("ping failed (%d): out=%q err=%q", code, out, errOut)
	}

	// tables
	code, out, errOut = execDBCmd(t, "--dsn", dbPath, "tables")
	if code != errs.ExitCodeSuccess || !strings.Contains(out, "users") {
		t.Fatalf("tables failed (%d): out=%q err=%q", code, out, errOut)
	}

	// show <table> (table output)
	code, out, errOut = execDBCmd(t, "--dsn", dbPath, "show", "users", "--limit", "1")
	if code != errs.ExitCodeSuccess || !strings.Contains(out, "Alice") || strings.Contains(out, "Bob") {
		t.Fatalf("show failed (%d): out=%q err=%q", code, out, errOut)
	}

	// show <table> --json --where (also exercises trailing flags after positional args)
	code, out, errOut = execDBCmd(t, "show", "users", "--dsn", dbPath, "--where", "name = 'Bob'", "--json")
	if code != errs.ExitCodeSuccess {
		t.Fatalf("show json failed (%d): err=%q", code, errOut)
	}
	var payload struct {
		Count int              `json:"count"`
		Rows  []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil || payload.Count != 1 || payload.Rows[0]["name"] != "Bob" {
		t.Fatalf("unexpected show json payload: %s (err=%v)", out, err)
	}

	// show <table> --compact (TSV without separators or row count trailer)
	code, out, errOut = execDBCmd(t, "show", "users", "--dsn", dbPath, "--compact")
	if code != errs.ExitCodeSuccess || strings.Contains(out, "---") || strings.Contains(out, "(2 rows)") || !strings.Contains(out, "id\tname\temail\n") {
		t.Fatalf("show compact failed (%d): out=%q err=%q", code, out, errOut)
	}

	// schema <table>
	code, out, errOut = execDBCmd(t, "--dsn", dbPath, "schema", "users")
	if code != errs.ExitCodeSuccess || !strings.Contains(out, "email") || !strings.Contains(out, "YES") {
		t.Fatalf("schema failed (%d): out=%q err=%q", code, out, errOut)
	}

	// count <table>
	code, out, errOut = execDBCmd(t, "--dsn", dbPath, "count", "users")
	if code != errs.ExitCodeSuccess || strings.TrimSpace(out) != "2" {
		t.Fatalf("count failed (%d): out=%q err=%q", code, out, errOut)
	}

	// query read-only succeeds
	code, out, errOut = execDBCmd(t, "--dsn", dbPath, "query", "SELECT name FROM users ORDER BY id")
	if code != errs.ExitCodeSuccess || !strings.Contains(out, "Alice") || !strings.Contains(out, "Bob") {
		t.Fatalf("query select failed (%d): out=%q err=%q", code, out, errOut)
	}

	// query mutating blocked without --write
	code, _, errOut = execDBCmd(t, "--dsn", dbPath, "query", "DELETE FROM users WHERE name = 'Bob'")
	if code != errs.ExitCodeUsage || !strings.Contains(errOut, "--write") {
		t.Fatalf("expected mutating query to be blocked, got (%d): err=%q", code, errOut)
	}

	// query mutating allowed with --write
	code, out, errOut = execDBCmd(t, "--dsn", dbPath, "--write", "query", "DELETE FROM users WHERE name = 'Bob'")
	if code != errs.ExitCodeSuccess || !strings.Contains(out, "rows affected: 1") {
		t.Fatalf("query write failed (%d): out=%q err=%q", code, out, errOut)
	}

	// invalid table identifier rejected
	code, _, _ = execDBCmd(t, "--dsn", dbPath, "show", "users; DROP TABLE users")
	if code != errs.ExitCodeUsage {
		t.Fatalf("expected usage error for invalid identifier, got %d", code)
	}
}

func TestDBHelpers(t *testing.T) {
	if got := inferDBDriver("postgres://user:pass@localhost:5432/app", ""); got != "pgx" {
		t.Fatalf("inferDBDriver(postgres) = %q, want pgx", got)
	}
	if got := redactDSN("postgres://admin:supersecret@db:5432/app"); strings.Contains(got, "supersecret") {
		t.Fatalf("redactDSN leaked password: %q", got)
	}
	if got := redactDSN("host=db user=admin password=topsecret dbname=app"); strings.Contains(got, "topsecret") {
		t.Fatalf("redactDSN leaked kv password: %q", got)
	}
}
