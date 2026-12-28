# Krew — Developer & Contributor Documentation

Welcome to the **Krew** repository documentation. This repository (`github.com/krewire/krew`) implements the unified developer toolchain, CLI driver, and Model Context Protocol (MCP) server for the Krewire digital SDLC ecosystem.

## Documentation Index

- [Architecture & Design](architecture.md): Single-module domain-first layout (`cmd/krew`, `app/config`, `app/modules/*`, `tests/conformance`).
- [Getting Started](getting-started.md): Installation, local setup, building the `krew` CLI, project scaffolding, database migrations, and developer authentication.
- [Module Reference](modules/index.md): Technical reference for `github.com/krewire/krew` packages.
- [Releases](releases.md): Release ledger, release order `v0.1.N`–`v0.4.N`, status of `v0.4.3` and `v0.3.0`, next release `v0.4.4`, supported installation, and the release and pkg.go.dev publication path.
- [Contributing Guide](../CONTRIBUTING.md): Contribution guidelines, testing requirements, quality gates, and code standards.

## Module Reference

- [Modules Overview](modules/index.md): Architecture, layering invariants, and package catalog.
- [`cmd/krew`](modules/cli.md): Minimal `main` composition root for the `krew` binary.
- [`app/modules`](modules/core.md): Toolchain packages (`audit`, `buildinfo`, `cli`, `commands`, `context`, `dashboard`, `ecosystem`, `gomod`, `kui`, `mcp`, `multirepo`, `release`, `resolver`, `shape`, `version`).
- [`tests/conformance`](modules/conformance.md): End-to-end command contract and build conformance tests.
- [`app/modules/version`](modules/version.md): Semantic release version and `EcosystemRequires` compatibility map.

## Core Capabilities

- **Unified Developer CLI**: Standard entrypoint across all 8 software workload kinds (`app`, `cli`, `site`, `book`, `worker`, `service`, `gateway`, `infra`).
- **Code Health & Compact Auditing**: `krew audit` (and `krew audit --compact` / `krew compact`) for SRP, security, dead-code checks, and token-efficient command output.
- **Typed Database Migrations**: Go and SQL migrations generated with `krew make migration <name>` and managed via `krew migrate`.
- **Developer Authentication**: Identity session management (`krew auth login`, `krew auth logout`, `krew auth status`).
- **Local Dev Dashboard & MCP**: Development dashboard server (`app/modules/dashboard`) and native stdio/HTTP MCP server (`app/modules/mcp`).
