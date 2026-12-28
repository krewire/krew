# Krew (`github.com/krewire/krew`)

Unified developer toolchain, CLI driver, scaffolding engine, dev server, build orchestrator, and Model Context Protocol (MCP) server for the [Krewire](https://krewire.com) digital SDLC ecosystem.

The repository is a **single Go module** (`github.com/krewire/krew`, root `go.mod`, no `go.work`) built on the platform-agnostic `pkg.krewire.com/go/app` runtime (`TargetCLI`, `AppProvider`, `Plugin`, `Container`, `AppPhase`, and `Runner`) from [`krewire/go`](https://github.com/krewire/go), with UI and TypeScript tooling from [`krewire/ui`](https://github.com/krewire/ui).

Krew is the developer CLI and toolchain only. It is not an AI agent runtime and does not embed one; the Agent assistant is a separate product with its own boundary and is not part of this repository. Releases up to `v0.2.2` were cut from an earlier agent-engine codebase, which is why older package pages (including pkg.go.dev, see [Releases](docs/releases.md)) still describe an "autonomous AI agent".

## Architecture & Modules

```text
krew/
├── go.mod                  # The only module; replace directives point at ../go/* and ../ui/*
├── doc.go                  # Package documentation shown on pkg.go.dev
├── cmd/krew/main.go        # Thin composition root -> app/providers.NewKrew("krew", os.Args[1:])
├── app/
│   ├── config/             # Typed configuration (defaults < krewire.yaml < ENV)
│   ├── providers/          # AppProvider & Plugin assembly on app.New(TargetCLI)
│   └── modules/
│       ├── cli/            # Command group registration & external krew-* plugin dispatch
│       ├── commands/       # CLI subcommands (new, init, dev, build, test, verify, migrate, ws, dash, mcp, etc.)
│       ├── scaffold/       # Project and vertical-slice generators (app, site, book, cli, worker, service, gateway, infra, monorepo)
│       ├── dashboard/      # Embedded HTTP/SSE developer dashboard & /mcp endpoint
│       ├── mcp/            # Model Context Protocol (2024-11-05) stdio & HTTP/SSE devtools server
│       ├── release/        # Ecosystem qualification and release planner
│       ├── version/        # Semantic versioning and toolchain watermark signature
│       └── ...             # audit, bench, context, gomod, kui, multirepo, resolver, shape, ...
├── templates/              # Project scaffolding templates
└── tests/conformance/      # CLI command-contract and cross-platform conformance tests
```

## Features

- **Project Scaffolding**: `krew new` and `krew init` for 8 workload kinds (`app`, `site`, `book`, `cli`, `service`, `worker`, `gateway`, `infra`), plus remote `--template <git-url>`.
- **Live Development**: `krew dev` with Hot Module Reloading (HMR) and in-memory assets.
- **Production Compilation**: `krew build` producing hermetic, CGO-free single static binaries.
- **Database Migrations**: `krew migrate` supporting Go-native migrations and SQL files with automatic WAL driver tuning via `pkg.krewire.com/go/data/*`.
- **Model Context Protocol (MCP)**: `krew mcp` providing IDEs with unified tools for verification, scaffolding, and workspace navigation.

## Binary Identity & Compatibility Alias Policy

- **Canonical Executable**: The canonical CLI executable is named `krew` (built from `github.com/krewire/krew/cmd/krew`).
- **Compatibility Alias**: The command `kiw` is maintained as a permanent compatibility alias. In POSIX environments, `kiw` is symlinked to `krew`.
- **Release Artifacts**: Releases publish `krew-<os>-<arch>` binaries (`linux`/`darwin`, `amd64`/`arm64`) and a `SHA256SUMS` manifest, built by `krew release --dist`; earlier releases used `checksums.txt`, which the installer still accepts. See [Releases](docs/releases.md) for the release ledger and current version ordering.

## Installation

- **Prebuilt binary** (latest stable GitHub release with binaries):
  ```bash
  curl -fsSL https://krewire.com/scripts/install.sh | sh
  ```
- **From source**: see [Local Development](#local-development). `go install github.com/krewire/krew/cmd/krew@<version>` is not supported because `go.mod` uses local `replace` directives.

## Prerequisites

- [Go](https://go.dev/) 1.27.3 or higher (the `go` directive in `go.mod`)
- Git, to check out `krewire/go` and `krewire/ui` next to `krew`

## Local Development

`go.mod` replaces every `pkg.krewire.com/go/*` module with `../go/*` and every `github.com/krewire/ui/*` module with `../ui/*`, so a clean checkout needs those two repositories next to `krew` (the same layout the Krewire sites and Dockerfiles use):

```bash
mkdir krewire && cd krewire
git clone https://github.com/krewire/go.git
git clone https://github.com/krewire/ui.git
git clone https://github.com/krewire/krew.git
cd krew
GOWORK=off CGO_ENABLED=0 go build -o bin/krew ./cmd/krew
./bin/krew version
```

There is no `go.work` in this repository. `GOWORK=off` keeps the build on krew's own `go.mod` even when the checkout sits inside a larger directory that has a `go.work`.

## Quality Gates

Before submitting changes, from the `krew` checkout above:
```bash
gofmt -l .
go vet ./...
go test -short ./...
CGO_ENABLED=0 go build ./...
```

Do not export `GOWORK=off` for these commands: several tests create temporary `go.work` workspaces and fail when it is set. The layout above has no `go.work` above `krew`, so plain `go` commands already use krew's own `go.mod`.

`TestRunQualification_Success` (`app/modules/release`) and `TestRunReleaseQualify` (`app/modules/commands`) run the cross-repository release qualification whenever they find a `go.work` (for example the one in `../go`). Several of its boundaries still expect the former workspace layout (such as `../go/css/src`), so they fail in the two-sibling layout above while every other test passes; treat those two failures as known until the qualification matrix is updated.

## License

This repository is licensed under the [MIT License](LICENSE) (© 2026 Krewire Contributors). The root `LICENSE` file is the authoritative statement of the rights granted for the code in this repository; it changed from a proprietary notice to MIT in commit [`4486acf`](https://github.com/krewire/krew/commit/4486acf2f4083d6c1b03d9e0fa0551a797fdd515) (2026-12-01).

The MIT License applies to this repository only. It is not a license grant for the Krewire ecosystem as a whole: other Krewire repositories carry their own `LICENSE` files, and several are private and proprietary. The Krewire product line, hosted services, and commercial offerings are governed by their own terms, not by this repository's license. See the canonical repository inventory in the [Open-Source Core and Commercial Boundaries policy (GOV-001)](https://github.com/krewire/go/blob/main/docs/foundation/open-source-and-commercial-boundaries.md).
