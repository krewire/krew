# Krew (`github.com/krewire/krew`)

Unified developer toolchain, CLI driver, scaffolding engine, dev server, build orchestrator, and Model Context Protocol (MCP) server for the [Krewire](https://krewire.com) digital SDLC ecosystem.

The repository operates as a **Pure Multi-Module Monorepo** comprising **4 independent Go modules** linked via `go.work`, with zero `go.mod` at the repository root.

## Architecture & Modules

```text
krew/
├── go.work       # Go workspace linking 4 local modules and sibling checkouts (go)
├── cli/          # Primary binary entrypoint (main.go -> core/cli.BuildApp("krew"))
├── core/         # Core developer toolchain commands, scaffolding, dev server, builds, MCP (built on pkg.krewire.com/go/tui)
│   ├── cli/      # App builder & command registration (45 registered commands: 43 primary, 2 hidden aliases across 6 groups: agent, inspect, project, develop, build, ship)
│   ├── commands/ # CLI subcommands (init, dev, build, test, verify, migrate, ws, boost, dash, etc.)
│   ├── dashboard/# Embedded HTTP/SSE developer dashboard & /mcp endpoint
│   ├── scaffold/ # Project templates and variants (app, site, book, cli, worker, service, gateway, infra, template)
│   ├── mcp/      # Model Context Protocol (2024-11-05) stdio & HTTP/SSE devtools server
│   └── release/  # Ecosystem qualification and release planner
├── conformance/  # CLI command-contract and cross-platform conformance tests
└── version/      # Semantic versioning and toolchain watermark signature
```

## Features

- **Project Scaffolding**: `krew new` and `krew init` for 8 workload kinds (`app`, `site`, `book`, `cli`, `service`, `worker`, `gateway`, `infra`), plus remote `--template <git-url>`.
- **Live Development**: `krew dev` with Hot Module Reloading (HMR) and in-memory assets.
- **Production Compilation**: `krew build` producing hermetic, CGO-free single static binaries.
- **Database Migrations**: `krew migrate` supporting Go-native migrations and SQL files with automatic WAL driver tuning via `pkg.krewire.com/go/data/*`.
- **Model Context Protocol (MCP)**: `krew mcp` providing IDEs with unified tools for verification, scaffolding, and workspace navigation.

## Binary Identity & Compatibility Alias Policy

- **Canonical Executable**: The canonical CLI executable is named `krew` (built from `github.com/krewire/krew/cli`).
- **Compatibility Alias**: The command `kiw` is maintained as a permanent compatibility alias. In POSIX environments, `kiw` is symlinked to `krew`.
- **Release Artifacts**: All stable, prerelease, and nightly pipelines build and publish canonical `krew-<os>-<arch>` binaries alongside matching `kiw-<os>-<arch>` binaries in both release assets and checksum manifests (`checksums.txt`), ensuring backward compatibility with legacy installation scripts and downstream workflow automation.

## Prerequisites

- [Go](https://go.dev/) 1.27.3 or higher

## Quality Gates

Before submitting changes:
```bash
gofmt -l .
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod" && go test "$mod" && CGO_ENABLED=0 go build -o /dev/null "$mod"
done
```

## License

Private enterprise property of Krewire ID.
