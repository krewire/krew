# AGENTS.md — Krew Developer Toolchain Monorepo

Agent guide for AI agents working inside the `krew` developer toolchain repository ([https://krewire.com](https://krewire.com)).

`krew` is the universal developer CLI and build toolchain for the Krewire ecosystem.

## Monorepo Layout (Pure Multi-Module Monorepo)

Coordinated via `go.work` across 4 independent Go modules:
- `cli`: Binary entrypoint (`main.go`).
- `core`: Toolchain commands, scaffolding, dev server, builds, MCP devtools server.
- `conformance`: End-to-end command contract and platform conformance tests.
- `version`: Version metadata.

## Invariants

- **The Krewire Pyramid (Layer 3 Devtool)**: `krew` depends strictly downward on Layer 2 libraries (`krewire/*`, `hub/*`, `ui/*`, `tui/*`, `agent/*`) linked via `go.work`.
- **Port & Adapter Integration**: External database drivers and frontend compilers are integrated through `github.com/krewire/hub/*`.
- **Zero Peer Coupling**: Sibling platforms (`cloud`, `auth`, `dash`) must never be imported by `krew`.
- **Pure Go & CGO-Free**: All code must compile cleanly with `CGO_ENABLED=0`, including `.ts` → `.js` compilation in `krew build`.
- **No Hardcoding**: Never hardcode URLs, tokens, paths, duplicated asset plans, or parallel `books`/`docs` stylesheets; derive asset ordering, versions, and UI/TS outputs from one SSOT (`go.krewire.com/ui/styles`, `go.krewire.com/ui/ts`, `go.krewire.com/web/assets`).

## Language Standards

- Write all stored artifacts (code, comments, docstrings, docs, and commit messages) strictly in English.
- If the human writes in Indonesian or another language, reply in their language in chat while keeping stored artifacts in English.

## Idiomatic Go Directory Structure Standard

All Go repositories and modules in Krewire must follow idiomatic Go layout conventions:

- **No `src/` Directory**: Never place Go source code under a `src/` directory. Packages belong directly at the module/repository root or in domain-named directories so import paths remain clean and concise.

| Directory | Function & Convention |
|---|---|
| `<domain>/` (at repo/module root) | Public, importable library packages (e.g., `orm/`, `router/`, `sec/`). Keep packages cohesive and independently importable. |
| `cmd/<app>/` | Minimal `main` entrypoints for binaries and CLIs (`main.go`). Delegate domain logic to library or `internal/` packages. |
| `internal/` | Private packages whose visibility is enforced by the Go compiler—cannot be imported by external repositories or modules. |
| `testdata/` | Fixtures and sample data for `go test` (automatically ignored by `go build`). |
| `examples/` | Standalone, runnable example applications demonstrating library usage. |
| `docs/` | Technical documentation, architecture decision records, and guides. |
| `templates/` | Scaffolding blueprints and starter templates. |

In multi-module repositories (such as `krewire/`), each top-level domain directory owns its own `go.mod`, coordinated locally via `go.work` with no root `go.mod`.

## Git Commit & Push Convention

- **Commit per Scope**: Group changes logically and create separate commits per scope/module rather than lumping unrelated changes together.
- **Conventional Commits**: Use `<type>(<scope>): <description>` (e.g., `feat(orm): ...`, `fix(router): ...`, `docs(agents): ...`, `chore(docker): ...`).
- **Auto Commit & Push**: Once a task is complete and verified against quality gates, commit changes per scope and push directly to the remote branch (`git push`).

## Quality Gates

```bash
gofmt -l .
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod" && go test "$mod" && CGO_ENABLED=0 go build -o /dev/null "$mod"
done
```


---

## Krewire MCP (AI-Native Engineering)

All AI coding agents and contributors should use **Krewire MCP** to ground architectural decisions, `.kiw` UI usage, migrations, and documentation lookups in the authoritative ecosystem state:

- **Remote MCP (`https://krewire.com/mcp`)**:
  - **Architecture & Layering**: `get_ecosystem()`, `get_architecture_rules()`, `check_layering_rule(from, to)`
  - **Documentation**: `search_docs(query, locale, limit)`, `get_doc(path, locale)`, `list_docs(locale)`
  - **UI Components**: `list_components(category)`, `get_component(name)`
  - **CLI & Scaffolding**: `get_cli_commands()`, `generate_migration(table_name, migration_name)`, `scaffold_project_config(template, name)`
- **Local Workspace MCP (`krew mcp` / `krew mcp --stdio`)**:
  - `kiw_inspect_project`, `kiw_list_routes`, `kiw_make_scaffold`, `kiw_get_metrics`, `kiw_run_tests`, `kiw_context`, `kiw_verify`, `kiw_ecosystem_topology`, `kiw_check_import`, `kiw_check_docs`, `kiw_ws_sync_check`

### Setup & Installation

#### Option A: Remote MCP Server (Recommended)
Connect any MCP-compatible client (Antigravity, Cursor `.cursor/mcp.json`, Claude Desktop `claude_desktop_config.json`) to the single unified endpoint `https://krewire.com/mcp` (JSON-RPC over POST, SSE over GET):

```json
{
  "mcpServers": {
    "krewire": {
      "url": "https://krewire.com/mcp"
    }
  }
}
```

#### Option B: Local Workspace MCP (`krew mcp --stdio`)
Install `krew` (`curl -fsSL https://krewire.com/scripts/install.sh | sh` or `go install github.com/krewire/krew/cli@latest`) and configure:

```json
{
  "mcpServers": {
    "krewire-local": {
      "command": "krew",
      "args": ["mcp", "--stdio"]
    }
  }
}
```

Full reference: `https://krewire.com/docs/getting-started/mcp-server`
