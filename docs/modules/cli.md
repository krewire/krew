# `cmd/krew` (`github.com/krewire/krew/cmd/krew`)

## Purpose & Design Role

`cmd/krew` is the thin `package main` composition root for the `krew` binary. Keeping `cmd/krew/main.go` minimal decouples the executable entrypoint from the command implementations, scaffolding engines, and servers under `app/modules/`, making the toolchain testable as regular Go packages and fast to cross-compile.

## Architectural Position

- **Layer**: Layer 3 (Unified Developer CLI).
- **Module**: `github.com/krewire/krew` (root `go.mod`).
- **Dependencies**: Standard library `os` and `github.com/krewire/krew/app/modules/cli`.

## Core Flow

- `main()` (`cmd/krew/main.go`):
  1. Calls `cli.BuildApp("krew")` to assemble the command tree, flags, hints, and registered database drivers.
  2. Invokes `app.Run(os.Args[1:])` and passes the exit code to `os.Exit`.

## Database Inspection (`krew db`)

`krew db` inspects and queries SQLite, PostgreSQL (`pgx`), and MySQL/MariaDB databases using `APP_DATABASE_DSN`, `DATABASE_URL`, `krewire.yaml`, or `--dsn`:

- `krew db tables` (`list`, `ls`) — list tables and views
- `krew db show <table>` (`select`, `rows`) — display rows (`--limit`, `--offset`, `--where`, `--order`, `--columns`, `--json`)
- `krew db schema <table>` (`desc`, `describe`) — inspect columns, types, nullability, defaults, and primary keys
- `krew db count <table>` — count rows (supports `--where`, `--json`)
- `krew db query "<sql>"` (`sql`) — run read-only SQL (pass `--write` for mutations)
- `krew db ping` (`status`) — verify connectivity, dialect, and latency (passwords redacted)
- `krew db seed [flags]` — delegate to `krew seed`

Pass `--compact` or `--agent` to any `krew` command:

- `--compact`: concise, low-noise output readable by **both humans and AI context windows** (no box borders, banners, or extra padding; e.g., `krew version --compact` → `krew v0.6.0 · go1.27.3`, `krew db show users --compact` → clean TSV rows).
- `--agent`: deterministic `key=value` output designed specifically for **AI agents and automated parsing** (e.g., `krew version --agent` → `version krewire="..." signature="..." go="..."`).

`krew build` detects project roots with `go.mod`, `krewire.yaml`, `pages/`, `views/pages/`, or `content/`, so static sites using the canonical `views/pages/` layout build directly with `krew build --env production` (output written to `.krewire/build/prod/`).

## Build & Install

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/krew ./cmd/krew
CGO_ENABLED=0 go install ./cmd/krew
krew version
krew audit --compact map .
```

## Verification

```bash
gofmt -l .
go vet ./...
go test -short ./...
CGO_ENABLED=0 go build ./...
```
