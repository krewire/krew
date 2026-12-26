package commands

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/krewire/krew/app/config"
	tui "github.com/krewire/ui/tui/core"
	"pkg.krewire.com/go/core/errors"
	_ "pkg.krewire.com/go/data/db/mysql"    // registers "mysql" driver
	_ "pkg.krewire.com/go/data/db/postgres" // registers "pgx" driver
	"pkg.krewire.com/go/data/db/sqlite"
)

const dbUsage = `usage: krew db <command> [args] [flags]

commands:
  tables              list tables in the database (aliases: list, ls)
  show <table>        display rows from a table (aliases: select, rows)
  schema <table>      inspect table columns, types, and keys (aliases: desc, describe)
  count <table>       count rows in a table
  query <sql>         run a read-only SQL query (pass --write for mutations)
  ping                verify connectivity, driver, and latency (alias: status)
  seed [flags]        delegate to krew seed

common flags:
  --dsn <dsn>         database DSN (overrides APP_DATABASE_DSN, DATABASE_URL, krewire.yaml)
  --driver <name>     sqlite, postgres, pgx, mysql, or mariadb (auto-detected from DSN)
  --limit <n>         maximum rows for show (default 50)
  --offset <n>        row offset for show (default 0)
  --where <expr>      SQL WHERE filter for show and count
  --order <expr>      ORDER BY clause for show (e.g. "created_at DESC")
  --columns <list>    comma-separated column list for show
  --write             allow mutating SQL statements in query
  --json              output results as JSON
  --timeout <dur>     query timeout (default 15s)`

type dbDialect string

const (
	dialectSQLite   dbDialect = "sqlite"
	dialectPostgres dbDialect = "postgres"
	dialectMySQL    dbDialect = "mysql"
)

// RegisterDB registers flags for the `krew db` command.
func RegisterDB(fs *flag.FlagSet) {
	fs.String("dsn", "", "database DSN (overrides APP_DATABASE_DSN, DATABASE_URL, and database.dsn)")
	fs.String("driver", "", "database driver: sqlite, postgres, pgx, mysql, mariadb")
	fs.Int("limit", 50, "maximum rows returned by show")
	fs.Int("offset", 0, "number of rows to skip in show")
	fs.String("where", "", "optional SQL WHERE filter expression for show and count")
	fs.String("order", "", "optional ORDER BY expression for show")
	fs.String("columns", "", "comma-separated columns to select in show")
	fs.Bool("write", false, "allow mutating SQL statements in query")
	fs.Bool("json", false, "format output as JSON")
	if fs.Lookup("compact") == nil {
		fs.Bool("compact", false, "concise low-noise output friendly for both humans and AI")
	}
	fs.Duration("timeout", 15*time.Second, "database operation timeout")
}

// RunDB executes database inspection and query subcommands.
func RunDB(fs *flag.FlagSet) errs.ExitCode {
	return runDBTo(fs, os.Stdout, os.Stderr)
}

func runDBTo(fs *flag.FlagSet, stdout, stderr io.Writer) errs.ExitCode {
	args := fs.Args()
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(stdout, dbUsage)
		if len(args) == 0 {
			return errs.ExitCodeUsage
		}
		return errs.ExitCodeSuccess
	}

	sub, rest := args[0], args[1:]
	if sub == "seed" {
		seedFS := flag.NewFlagSet("seed", flag.ContinueOnError)
		RegisterSeed(seedFS)
		if err := seedFS.Parse(rest); err != nil {
			fmt.Fprintln(stderr, "krew db seed: "+err.Error())
			return errs.ExitCodeUsage
		}
		return RunSeed(seedFS)
	}

	// Allow flags after positional arguments (e.g. `krew db show users --limit 20`).
	posArgs, err := parseDBSubFlags(fs, rest)
	if err != nil {
		fmt.Fprintln(stderr, "krew db: "+err.Error())
		return errs.ExitCodeUsage
	}
	rest = posArgs
	prevMode := tui.ActiveOutputMode()
	mode := resolveCmdOutputMode(fs)
	tui.SetActiveOutputMode(mode)
	defer tui.SetActiveOutputMode(prevMode)

	root, err := findRoot()
	if err != nil {
		root, _ = os.Getwd()
	}

	dbCfg, err := resolveDBCommandConfig(root, fs)
	if err != nil {
		fmt.Fprintln(stderr, "krew db: "+err.Error())
		return errs.ExitCodeUsage
	}

	timeout, err := time.ParseDuration(flagValue(fs, "timeout"))
	if err != nil || timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	sqlDB, dialect, closeDB, err := openDBHandle(root, dbCfg)
	if err != nil {
		fmt.Fprintln(stderr, "krew db: "+err.Error())
		if hint := errs.HintOf(err); hint != "" {
			fmt.Fprintln(stderr, "hint: "+hint)
		}
		return errs.ExitCodeFailure
	}
	defer closeDB()

	jsonOut := flagValue(fs, "json") == "true"

	switch sub {
	case "ping", "status":
		return dbPing(ctx, stdout, stderr, sqlDB, dialect, dbCfg.DSN, jsonOut)
	case "tables", "list", "ls":
		return dbListTables(ctx, stdout, stderr, sqlDB, dialect, jsonOut)
	case "show", "select", "rows":
		if len(rest) != 1 {
			fmt.Fprintln(stderr, "krew db: usage: krew db show <table> [flags]")
			return errs.ExitCodeUsage
		}
		return dbShowTable(ctx, stdout, stderr, sqlDB, dialect, rest[0], fs, jsonOut)
	case "schema", "desc", "describe":
		if len(rest) != 1 {
			fmt.Fprintln(stderr, "krew db: usage: krew db schema <table> [flags]")
			return errs.ExitCodeUsage
		}
		return dbDescribeTable(ctx, stdout, stderr, sqlDB, dialect, rest[0], jsonOut)
	case "count":
		if len(rest) != 1 {
			fmt.Fprintln(stderr, "krew db: usage: krew db count <table> [flags]")
			return errs.ExitCodeUsage
		}
		return dbCountTable(ctx, stdout, stderr, sqlDB, dialect, rest[0], flagValue(fs, "where"), jsonOut)
	case "query", "sql":
		if len(rest) == 0 {
			fmt.Fprintln(stderr, "krew db: usage: krew db query \"<sql>\" [--write] [--json]")
			return errs.ExitCodeUsage
		}
		stmt := strings.Join(rest, " ")
		return dbExecQuery(ctx, stdout, stderr, sqlDB, stmt, flagValue(fs, "write") == "true", jsonOut)
	default:
		fmt.Fprintf(stderr, "krew db: unknown command %q\n%s\n", sub, dbUsage)
		return errs.ExitCodeUsage
	}
}

func resolveDBCommandConfig(root string, fs *flag.FlagSet) (config.DatabaseConfig, error) {
	cfg, err := config.Load(root)
	if err != nil {
		// Allow `krew db --dsn ...` even outside a project with krewire.yaml.
		cfg = nil
	} else {
		_ = cfg.LoadDotEnv(root)
	}
	override := config.DatabaseConfig{
		Driver: flagValue(fs, "driver"),
		DSN:    flagValue(fs, "dsn"),
	}
	if override.DSN == "" {
		if dsn, ok := os.LookupEnv("APP_DATABASE_DSN"); ok && strings.TrimSpace(dsn) != "" {
			override.DSN = strings.TrimSpace(dsn)
		} else if dsn, ok := os.LookupEnv("DATABASE_URL"); ok && strings.TrimSpace(dsn) != "" {
			override.DSN = strings.TrimSpace(dsn)
		}
	}
	var db config.DatabaseConfig
	if cfg != nil {
		db, err = cfg.ResolveDatabase(os.LookupEnv, override)
		if err != nil {
			return config.DatabaseConfig{}, err
		}
	} else {
		db = override
	}
	if strings.TrimSpace(db.DSN) == "" {
		return config.DatabaseConfig{}, errs.WithHint(errors.New("no database configured"),
			"pass --dsn <dsn>, set APP_DATABASE_DSN / DATABASE_URL, or configure database.dsn in krewire.yaml")
	}
	if strings.TrimSpace(db.Driver) == "" || (override.Driver == "" && (cfg == nil || cfg.Database.Driver == "")) {
		db.Driver = inferDBDriver(db.DSN, db.Driver)
	}
	return db, nil
}

func inferDBDriver(dsn, fallback string) string {
	lower := strings.ToLower(strings.TrimSpace(dsn))
	switch {
	case strings.HasPrefix(lower, "postgres://"), strings.HasPrefix(lower, "postgresql://"):
		return "pgx"
	case strings.HasPrefix(lower, "mysql://"):
		return "mysql"
	case strings.Contains(lower, "host=") && strings.Contains(lower, "dbname="):
		return "pgx"
	}
	if fallback != "" {
		return fallback
	}
	return "sqlite"
}

func openDBHandle(root string, db config.DatabaseConfig) (*sql.DB, dbDialect, func(), error) {
	driver := strings.ToLower(strings.TrimSpace(db.Driver))
	if driver == "" {
		driver = inferDBDriver(db.DSN, "sqlite")
	}
	switch driver {
	case "sqlite", "sqlite3":
		conn, err := sqlite.Open(db.SQLitePath(root))
		if err != nil {
			return nil, "", nil, err
		}
		return conn.SQLDB(), dialectSQLite, func() { _ = conn.Close() }, nil
	case "postgres", "postgresql", "pgx":
		sqlDB, err := sql.Open("pgx", db.DSN)
		if err != nil {
			return nil, "", nil, err
		}
		return sqlDB, dialectPostgres, func() { _ = sqlDB.Close() }, nil
	case "mysql", "mariadb":
		dsn := strings.TrimPrefix(db.DSN, "mysql://")
		sqlDB, err := sql.Open("mysql", dsn)
		if err != nil {
			return nil, "", nil, err
		}
		return sqlDB, dialectMySQL, func() { _ = sqlDB.Close() }, nil
	default:
		sqlDB, err := sql.Open(driver, db.DSN)
		if err != nil {
			return nil, "", nil, errs.WithHint(fmt.Errorf("unsupported database driver %q: %w", driver, err),
				"supported built-in drivers: sqlite, postgres (pgx), mysql")
		}
		return sqlDB, dialectSQLite, func() { _ = sqlDB.Close() }, nil
	}
}

func dbPing(ctx context.Context, stdout, stderr io.Writer, db *sql.DB, dialect dbDialect, dsn string, jsonOut bool) errs.ExitCode {
	start := time.Now()
	if err := db.PingContext(ctx); err != nil {
		fmt.Fprintln(stderr, "krew db ping: "+err.Error())
		return errs.ExitCodeFailure
	}
	latency := time.Since(start).Round(time.Microsecond)
	info := map[string]any{
		"status":  "ok",
		"dialect": string(dialect),
		"dsn":     redactDSN(dsn),
		"latency": latency.String(),
	}
	if jsonOut {
		return writeDBJSON(stdout, stderr, info)
	}
	fmt.Fprintf(stdout, "status:  ok\ndialect: %s\ndsn:     %s\nlatency: %s\n", dialect, redactDSN(dsn), latency)
	return errs.ExitCodeSuccess
}

func dbListTables(ctx context.Context, stdout, stderr io.Writer, db *sql.DB, dialect dbDialect, jsonOut bool) errs.ExitCode {
	var query string
	switch dialect {
	case dialectPostgres:
		query = `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type IN ('BASE TABLE', 'VIEW') ORDER BY table_name`
	case dialectMySQL:
		query = `SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() ORDER BY table_name`
	default:
		query = `SELECT name FROM sqlite_master WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%' ORDER BY name`
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		fmt.Fprintln(stderr, "krew db tables: "+err.Error())
		return errs.ExitCodeFailure
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			fmt.Fprintln(stderr, "krew db tables: "+err.Error())
			return errs.ExitCodeFailure
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		fmt.Fprintln(stderr, "krew db tables: "+err.Error())
		return errs.ExitCodeFailure
	}
	if jsonOut {
		return writeDBJSON(stdout, stderr, map[string]any{"tables": tables})
	}
	if len(tables) == 0 {
		fmt.Fprintln(stdout, "(no tables)")
		return errs.ExitCodeSuccess
	}
	for _, t := range tables {
		fmt.Fprintln(stdout, t)
	}
	return errs.ExitCodeSuccess
}

func dbShowTable(ctx context.Context, stdout, stderr io.Writer, db *sql.DB, dialect dbDialect, table string, fs *flag.FlagSet, jsonOut bool) errs.ExitCode {
	quotedTable, err := quoteTableName(table, dialect)
	if err != nil {
		fmt.Fprintln(stderr, "krew db show: "+err.Error())
		return errs.ExitCodeUsage
	}
	selectExpr := "*"
	if colsRaw := strings.TrimSpace(flagValue(fs, "columns")); colsRaw != "" {
		parts := strings.Split(colsRaw, ",")
		quotedCols := make([]string, 0, len(parts))
		for _, p := range parts {
			col, qerr := quoteIdent(strings.TrimSpace(p), dialect)
			if qerr != nil {
				fmt.Fprintln(stderr, "krew db show: invalid column: "+qerr.Error())
				return errs.ExitCodeUsage
			}
			quotedCols = append(quotedCols, col)
		}
		selectExpr = strings.Join(quotedCols, ", ")
	}
	limit := parsePositiveInt(flagValue(fs, "limit"), 50)
	offset := parseNonNegInt(flagValue(fs, "offset"), 0)

	query := fmt.Sprintf("SELECT %s FROM %s", selectExpr, quotedTable)
	if where := strings.TrimSpace(flagValue(fs, "where")); where != "" {
		query += " WHERE " + where
	}
	if order := strings.TrimSpace(flagValue(fs, "order")); order != "" {
		query += " ORDER BY " + order
	}
	query += fmt.Sprintf(" LIMIT %d OFFSET %d", limit, offset)

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		fmt.Fprintln(stderr, "krew db show: "+err.Error())
		return errs.ExitCodeFailure
	}
	defer rows.Close()
	return renderSQLRows(stdout, stderr, rows, jsonOut)
}

func dbDescribeTable(ctx context.Context, stdout, stderr io.Writer, db *sql.DB, dialect dbDialect, table string, jsonOut bool) errs.ExitCode {
	if _, err := quoteTableName(table, dialect); err != nil {
		fmt.Fprintln(stderr, "krew db schema: "+err.Error())
		return errs.ExitCodeUsage
	}
	type columnInfo struct {
		Name     string `json:"name"`
		Type     string `json:"type"`
		Nullable string `json:"nullable"`
		Default  string `json:"default"`
		PK       bool   `json:"pk"`
	}
	var cols []columnInfo

	switch dialect {
	case dialectPostgres:
		tbl := table
		schema := "public"
		if s, t, ok := strings.Cut(table, "."); ok {
			schema, tbl = s, t
		}
		q := `SELECT c.column_name, c.data_type, c.is_nullable, COALESCE(c.column_default, ''),
		             EXISTS (
		                 SELECT 1 FROM information_schema.table_constraints tc
		                 JOIN information_schema.key_column_usage kcu
		                   ON tc.constraint_name = kcu.constraint_name AND tc.table_schema = kcu.table_schema
		                 WHERE tc.constraint_type = 'PRIMARY KEY' AND tc.table_schema = c.table_schema
		                   AND tc.table_name = c.table_name AND kcu.column_name = c.column_name
		             )
		      FROM information_schema.columns c
		      WHERE c.table_schema = $1 AND c.table_name = $2
		      ORDER BY c.ordinal_position`
		rows, err := db.QueryContext(ctx, q, schema, tbl)
		if err != nil {
			fmt.Fprintln(stderr, "krew db schema: "+err.Error())
			return errs.ExitCodeFailure
		}
		defer rows.Close()
		for rows.Next() {
			var ci columnInfo
			if err := rows.Scan(&ci.Name, &ci.Type, &ci.Nullable, &ci.Default, &ci.PK); err != nil {
				fmt.Fprintln(stderr, "krew db schema: "+err.Error())
				return errs.ExitCodeFailure
			}
			cols = append(cols, ci)
		}
		if err := rows.Err(); err != nil {
			fmt.Fprintln(stderr, "krew db schema: "+err.Error())
			return errs.ExitCodeFailure
		}
	case dialectMySQL:
		q := `SELECT column_name, column_type, is_nullable, COALESCE(column_default, ''), column_key = 'PRI'
		      FROM information_schema.columns
		      WHERE table_schema = DATABASE() AND table_name = ?
		      ORDER BY ordinal_position`
		rows, err := db.QueryContext(ctx, q, table)
		if err != nil {
			fmt.Fprintln(stderr, "krew db schema: "+err.Error())
			return errs.ExitCodeFailure
		}
		defer rows.Close()
		for rows.Next() {
			var ci columnInfo
			if err := rows.Scan(&ci.Name, &ci.Type, &ci.Nullable, &ci.Default, &ci.PK); err != nil {
				fmt.Fprintln(stderr, "krew db schema: "+err.Error())
				return errs.ExitCodeFailure
			}
			cols = append(cols, ci)
		}
		if err := rows.Err(); err != nil {
			fmt.Fprintln(stderr, "krew db schema: "+err.Error())
			return errs.ExitCodeFailure
		}
	default:
		quotedTable, _ := quoteTableName(table, dialect)
		rows, err := db.QueryContext(ctx, "PRAGMA table_info("+quotedTable+")")
		if err != nil {
			fmt.Fprintln(stderr, "krew db schema: "+err.Error())
			return errs.ExitCodeFailure
		}
		defer rows.Close()
		for rows.Next() {
			var cid, notNull, pk int
			var name, typ string
			var dflt sql.NullString
			if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
				fmt.Fprintln(stderr, "krew db schema: "+err.Error())
				return errs.ExitCodeFailure
			}
			nullable := "YES"
			if notNull != 0 {
				nullable = "NO"
			}
			cols = append(cols, columnInfo{
				Name:     name,
				Type:     typ,
				Nullable: nullable,
				Default:  dflt.String,
				PK:       pk > 0,
			})
		}
		if err := rows.Err(); err != nil {
			fmt.Fprintln(stderr, "krew db schema: "+err.Error())
			return errs.ExitCodeFailure
		}
	}

	if jsonOut {
		return writeDBJSON(stdout, stderr, map[string]any{"table": table, "columns": cols})
	}
	if len(cols) == 0 {
		fmt.Fprintf(stdout, "(table %q not found or has no columns)\n", table)
		return errs.ExitCodeFailure
	}
	headers := []string{"COLUMN", "TYPE", "NULLABLE", "DEFAULT", "PK"}
	data := make([][]string, 0, len(cols))
	for _, c := range cols {
		pk := ""
		if c.PK {
			pk = "YES"
		}
		data = append(data, []string{c.Name, c.Type, c.Nullable, c.Default, pk})
	}
	writeDBTable(stdout, headers, data)
	return errs.ExitCodeSuccess
}

func dbCountTable(ctx context.Context, stdout, stderr io.Writer, db *sql.DB, dialect dbDialect, table, where string, jsonOut bool) errs.ExitCode {
	quotedTable, err := quoteTableName(table, dialect)
	if err != nil {
		fmt.Fprintln(stderr, "krew db count: "+err.Error())
		return errs.ExitCodeUsage
	}
	query := "SELECT COUNT(*) FROM " + quotedTable
	if w := strings.TrimSpace(where); w != "" {
		query += " WHERE " + w
	}
	var count int64
	if err := db.QueryRowContext(ctx, query).Scan(&count); err != nil {
		fmt.Fprintln(stderr, "krew db count: "+err.Error())
		return errs.ExitCodeFailure
	}
	if jsonOut {
		return writeDBJSON(stdout, stderr, map[string]any{"table": table, "count": count})
	}
	fmt.Fprintf(stdout, "%d\n", count)
	return errs.ExitCodeSuccess
}

func dbExecQuery(ctx context.Context, stdout, stderr io.Writer, db *sql.DB, stmt string, allowWrite, jsonOut bool) errs.ExitCode {
	stmt = strings.TrimSpace(stmt)
	if stmt == "" {
		fmt.Fprintln(stderr, "krew db query: SQL statement must not be empty")
		return errs.ExitCodeUsage
	}
	readOnly := isReadOnlySQL(stmt)
	if !readOnly && !allowWrite {
		fmt.Fprintln(stderr, "krew db query: mutating SQL blocked (re-run with --write to execute)")
		return errs.ExitCodeUsage
	}
	if readOnly {
		rows, err := db.QueryContext(ctx, stmt)
		if err != nil {
			fmt.Fprintln(stderr, "krew db query: "+err.Error())
			return errs.ExitCodeFailure
		}
		defer rows.Close()
		return renderSQLRows(stdout, stderr, rows, jsonOut)
	}
	res, err := db.ExecContext(ctx, stmt)
	if err != nil {
		fmt.Fprintln(stderr, "krew db query: "+err.Error())
		return errs.ExitCodeFailure
	}
	affected, _ := res.RowsAffected()
	if jsonOut {
		return writeDBJSON(stdout, stderr, map[string]any{"rows_affected": affected})
	}
	fmt.Fprintf(stdout, "rows affected: %d\n", affected)
	return errs.ExitCodeSuccess
}
