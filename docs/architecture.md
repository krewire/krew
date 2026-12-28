# Krew — Architecture & Subsystems Design

This document details the internal design and package layout of `github.com/krewire/krew`.

## System Overview

Krew is a single Go module (`go.mod`) following the uniform domain-first layout: thin entrypoint in `cmd/krew/`, typed configuration in `app/config/`, vertical toolchain modules in `app/modules/`, and contract tests in `tests/conformance/`.

```text
                                cmd/krew (Composition Root)
                                             │
                                             ▼
                             app/modules/cli (App & Command Groups)
                                             │
       ┌────────────────────────┬────────────┴───────────┬────────────────────────┐
       ▼                        ▼                        ▼                        ▼
app/modules/commands   app/modules/dashboard    app/modules/mcp         app/config
- Command Handlers     - Dev Dashboard Server   - Stdio & HTTP MCP      - Typed Config
- Flags & Validation   - SSE Telemetry Stream   - Tool Policies         - Validation
- audit / compact      - Web Console UI         - Security Options      - Defaults
       │                        │                        │                        │
       └────────────────────────┴────────────┬───────────┴────────────────────────┘
                                             ▼
                              Foundational Krewire Libraries
                              - pkg.krewire.com/go/* (app, core, data, tui, ui, web, ...)
```

## Subsystem Domains

- **`cmd/krew`**: Minimal composition root invoking `app/providers.NewKrew("krew", os.Args[1:])`.
- **`app/config`**: Typed CLI configuration and schema defaults.
- **`app/modules/cli`**: Root command builder and command-group definitions.
- **`app/modules/commands`**: CLI command handlers:
  - **Project & Database**: `init`, `new`, `add`, `remove`, `update`, `make`, `migrate`, `seed`, `ui`, `pkg`, `auth`.
  - **Build & Artifacts**: `build`, `bundle`, `serve`.
  - **Develop & Runtime**: `dev`, `run`, `test`, `verify`, `vet`, `fmt`, `worker`, `dash`, `gateway`, `mcp`.
  - **Inspect & Diagnostics**: `audit` (incl. `--compact`), `compact`, `version`, `info`, `compat`, `context`, `bench`, `tier`, `config`, `doctor`, `self-update`.
  - **Ship & Release**: `deploy`, `ws`, `release`.
- **`app/modules/dashboard`**: Local development dashboard server with SSE telemetry, health checks, and MCP mounting.
- **`app/modules/mcp`**: Model Context Protocol server exposing project, audit, and scaffolding tools.
- **`app/modules/release` & `app/modules/multirepo`**: Ecosystem version qualification, topology checks, and cross-repo verification.
- **`app/modules/shape` & `app/modules/context`**: Workload shape detection and project context loading.

## Architectural Invariants

1. **Layer 3 Isolation**: Krew provides developer toolchain binaries; reusable domain libraries live in `pkg.krewire.com/go/*`.
2. **Go-First (`CGO_ENABLED=0`)**: All command implementations, asset bundling, and file operations compile cleanly without CGO.
3. **Downward-Only Dependencies**: Never import sibling product repositories (`auth`, `cloud`, `dash`, `course`, `note`).
