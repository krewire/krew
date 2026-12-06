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
- **Pure Go & CGO-Free**: All code must compile cleanly with `CGO_ENABLED=0`.

## Language Standards

- Write all stored artifacts (code, comments, docstrings, docs, and commit messages) strictly in English.
- If the human writes in Indonesian or another language, reply in their language in chat while keeping stored artifacts in English.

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
