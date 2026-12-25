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
