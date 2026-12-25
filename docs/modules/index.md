# Krew (`github.com/krewire/krew`) — Module Reference

Krew is the Layer 3 unified developer toolchain, CLI driver, and Model Context Protocol (MCP) server for the Krewire digital SDLC ecosystem. It is a single Go module (`go.mod` at repository root) structured with the uniform domain-first layout:

## Package Catalog

- [`cmd/krew`](cli.md) — Minimal `main` composition root that builds and executes the `krew` CLI binary via `app/modules/cli.BuildApp("krew")`.
- [`app/config`](architecture.md) — Typed CLI configuration loader.
- [`app/modules`](core.md) — Toolchain domain packages (`audit`, `buildinfo`, `cli`, `commands`, `context`, `dashboard`, `ecosystem`, `gomod`, `kui`, `mcp`, `multirepo`, `release`, `resolver`, `shape`, `version`).
- [`tests/conformance`](conformance.md) — Command contract, `CGO_ENABLED=0` build, and cross-platform conformance test suite.
- [`app/modules/version`](version.md) — Semantic release version and `EcosystemRequires` compatibility declarations against `pkg.krewire.com/go/core/version`.

## Architectural Invariants

1. **Layer 3 Single Dev-Toolchain Isolation**: `krew` depends strictly downward on Krewire libraries (`pkg.krewire.com/go/*`); foundational libraries never import `krew`.
2. **Zero Peer Coupling**: `krew` never imports lateral peer products (`cloud`, `auth`, `dash`).
3. **Go-First (`CGO_ENABLED=0`)**: All packages compile without CGO.
