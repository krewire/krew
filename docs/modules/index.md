# Krew (`github.com/krewire/krew`) — Module Reference

Krew is the Layer 3 unified developer toolchain, CLI driver, and Model Context Protocol (MCP) server for the Krewire digital SDLC ecosystem. Following the pure multi-module monorepo invariant, there is no `go.mod` at the repository root; `go.work` coordinates 4 independent Go modules:

## Module Catalog

- [`cli`](cli.md) (`github.com/krewire/krew/cli`) — Minimal `main` composition root that builds and executes the `krew` CLI binary via `core/cli.BuildApp("krew")`.
- [`core`](core.md) (`github.com/krewire/krew/core`) — Toolchain implementation containing 15 cohesive subpackages: CLI wiring, command handlers, zero-configuration conventions config, project context linting, scaffolding, shape detection, dev dashboard, MCP server, benchmarks, release tooling, and `kui` component management.
- [`conformance`](conformance.md) (`github.com/krewire/krew/conformance`) — Platform and build conformance test suite verifying `CGO_ENABLED=0` Go-first builds, cross-compilation (`linux/amd64`, `darwin/arm64`, `windows/amd64`), and bitwise binary reproducibility.
- [`version`](version.md) (`github.com/krewire/krew/version`) — Semantic release version (`0.2.0`) and `EcosystemRequires` compatibility declarations against `pkg.krewire.com/go/core/version`.

## Architectural Invariants

1. **Layer 4 Single Dev-Toolchain Isolation**: `krew` sits at Layer 4 of the 7-Layer Polyglot Pyramid Architecture. It depends strictly downward on Layer 3 (**Krewire App Runtime & Docs** `go/app`, `krewire/`) and Layer 1–2 libraries (`go/*`, `tui/*`, `ui/*`), and foundational domain modules (`go/*`) must never import `krew`.
2. **Zero Peer Coupling**: `krew` never imports lateral peer platforms (`cloud`, `auth`, `dash`).
3. **Go-First (`CGO_ENABLED=0`)**: All 4 modules compile without CGO, verified by `conformance/platform_test.go`.
