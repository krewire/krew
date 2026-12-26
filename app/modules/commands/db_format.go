package commands

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"text/tabwriter"

	tui "github.com/krewire/ui/tui/core"
	"pkg.krewire.com/go/core/errors"
)

var safeIdentRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func quoteIdent(ident string, dialect dbDialect) (string, error) {
	if !safeIdentRe.MatchString(ident) {
		return "", fmt.Errorf("invalid identifier %q", ident)
	}
	if dialect == dialectMySQL {
		return "`" + ident + "`", nil
	}
	return `"` + ident + `"`, nil
}

func quoteTableName(table string, dialect dbDialect) (string, error) {
	table = strings.TrimSpace(table)
	if table == "" {
		return "", fmt.Errorf("table name is required")
	}
	parts := strings.Split(table, ".")
	if len(parts) > 2 {
		return "", fmt.Errorf("invalid table name %q", table)
	}
	quoted := make([]string, 0, len(parts))
	for _, p := range parts {
		q, err := quoteIdent(p, dialect)
		if err != nil {
			return "", err
		}
		quoted = append(quoted, q)
	}
	return strings.Join(quoted, "."), nil
}

func isReadOnlySQL(stmt string) bool {
	s := strings.TrimSpace(stmt)
	for strings.HasPrefix(s, "--") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = strings.TrimSpace(s[idx+1:])
		} else {
			return false
		}
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return false
	}
	switch strings.ToUpper(fields[0]) {
	case "SELECT", "WITH", "SHOW", "EXPLAIN", "DESCRIBE", "DESC", "PRAGMA", "VALUES":
		return true
	}
	return false
}

func redactDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err == nil && u.User != nil {
		if _, hasPass := u.User.Password(); hasPass {
			u.User = url.UserPassword(u.User.Username(), "***")
			return u.String()
		}
	}
	if idx := strings.Index(strings.ToLower(dsn), "password="); idx >= 0 {
		rest := dsn[idx+len("password="):]
		end := strings.IndexAny(rest, " \t;")
		if end < 0 {
			return dsn[:idx+len("password=")] + "***"
		}
		return dsn[:idx+len("password=")] + "***" + rest[end:]
	}
	return dsn
}

func renderSQLRows(stdout, stderr io.Writer, rows *sql.Rows, jsonOut bool) errs.ExitCode {
	cols, err := rows.Columns()
	if err != nil {
		fmt.Fprintln(stderr, "krew db: "+err.Error())
		return errs.ExitCodeFailure
	}
	rawRecords := make([]map[string]any, 0)
	strRows := make([][]string, 0)

	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			fmt.Fprintln(stderr, "krew db: "+err.Error())
			return errs.ExitCodeFailure
		}
		if jsonOut {
			rec := make(map[string]any, len(cols))
			for i, c := range cols {
				rec[c] = normalizeSQLValue(vals[i])
			}
			rawRecords = append(rawRecords, rec)
		} else {
			line := make([]string, len(cols))
			for i, v := range vals {
				line[i] = truncateCell(formatSQLValue(v), 64)
			}
			strRows = append(strRows, line)
		}
	}
	if err := rows.Err(); err != nil {
		fmt.Fprintln(stderr, "krew db: "+err.Error())
		return errs.ExitCodeFailure
	}

	if jsonOut {
		return writeDBJSON(stdout, stderr, map[string]any{
			"columns": cols,
			"rows":    rawRecords,
			"count":   len(rawRecords),
		})
	}
	if len(strRows) == 0 {
		fmt.Fprintln(stdout, "(0 rows)")
		return errs.ExitCodeSuccess
	}
	if isCompactMode() {
		fmt.Fprintln(stdout, strings.Join(cols, "\t"))
		for _, row := range strRows {
			fmt.Fprintln(stdout, strings.Join(row, "\t"))
		}
		return errs.ExitCodeSuccess
	}
	writeDBTable(stdout, cols, strRows)
	fmt.Fprintf(stdout, "(%d rows)\n", len(strRows))
	return errs.ExitCodeSuccess
}

func normalizeSQLValue(v any) any {
	switch t := v.(type) {
	case nil:
		return nil
	case []byte:
		return string(t)
	default:
		return t
	}
}

func formatSQLValue(v any) string {
	switch t := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		return string(t)
	default:
		return fmt.Sprint(t)
	}
}

func truncateCell(s string, max int) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func isCompactMode() bool {
	return tui.ActiveOutputMode() == tui.ModeCompact
}

func writeDBTable(w io.Writer, headers []string, rows [][]string) {
	if isCompactMode() {
		fmt.Fprintln(w, strings.Join(headers, "\t"))
		for _, row := range rows {
			fmt.Fprintln(w, strings.Join(row, "\t"))
		}
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(headers, "\t"))
	seps := make([]string, len(headers))
	for i, h := range headers {
		seps[i] = strings.Repeat("-", max(len(h), 3))
	}
	fmt.Fprintln(tw, strings.Join(seps, "\t"))
	for _, row := range rows {
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	_ = tw.Flush()
}

func writeDBJSON(stdout, stderr io.Writer, v any) errs.ExitCode {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintln(stderr, "krew db: "+err.Error())
		return errs.ExitCodeFailure
	}
	return errs.ExitCodeSuccess
}

func parsePositiveInt(raw string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func parseNonNegInt(raw string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 {
		return def
	}
	return n
}

// parseDBSubFlags separates trailing flags from positional arguments so both
// `krew db --limit 10 show users` and `krew db show users --limit 10` work.
func parseDBSubFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos, flags []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				continue
			}
			f := fs.Lookup(name)
			if f == nil {
				return nil, fmt.Errorf("unknown flag %q", a)
			}
			if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
				continue
			}
			if i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	if len(flags) > 0 {
		if err := fs.Parse(flags); err != nil {
			return nil, err
		}
	}
	return pos, nil
}
