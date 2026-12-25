# `app/modules` (`github.com/krewire/krew/app/modules/*`)

## Purpose & Design Role

`app/modules` houses the vertical toolchain packages of the `krew` CLI: command tree wiring, lifecycle commands (`new`, `init`, `dev`, `build`, `test`, `verify`, `audit`, `compact`, `deploy`), configuration/shape detection, dev dashboard, MCP server, `.kiw` component management, and release qualification.

## Architectural Position

- **Layer**: Layer 3 (Unified Developer CLI).
- **Module**: `github.com/krewire/krew` (single root `go.mod`).
- **Dependencies**:
  - Krewire Libraries (`pkg.krewire.com/go/*`): `app`, `async`, `config`, `core`, `data`, `infra`, `mcp`, `runtime`, `security`, `testing`, `tui`, `ui`, `web`.
  - Never imports sibling product repositories (`auth`, `cloud`, `dash`, `course`, `note`).

## Packages

- **`app/modules/cli`**: `BuildApp(name string)` registers command groups, hints, and database drivers.
- **`app/modules/commands`**: CLI command handlers including `new`, `init`, `make`, `migrate`, `seed`, `build`, `bundle`, `serve`, `dev`, `run`, `test`, `verify`, `vet`, `lint`, `fmt`, `audit` (including `--compact`), `compact` (`go-test`, `go-vet`, `git-status`, `git-diff`, `map`, `slice`, `audit`, `stats`, `run`), `log`, `doctor`, `deploy`, `ws`, and `release`.
- **`app/modules/audit`**: Static code health, SRP, dead-code, and security scanner (`audit.Run`, `audit.Rules`, `audit.WriteReport`).
- **`app/config`**, **`app/modules/shape`**, **`app/modules/context`**, **`app/modules/gomod`**, **`app/modules/ecosystem`**: Configuration, workload shape detection, project context linting, and `go.mod`/host inspection.
- **`app/modules/kui`**: Vendored `.kiw` component tracking (`.kui-lock.json`).
- **`app/modules/dashboard`**, **`app/modules/mcp`**: Local development dashboard with SSE telemetry and stdio/HTTP MCP server.
- **`app/modules/buildinfo`**, **`app/modules/multirepo`**, **`app/modules/release`**, **`app/modules/resolver`**, **`app/modules/version`**: Build provenance, multi-repo topology, release qualification, and version metadata.

## Verification

```bash
gofmt -l .
go vet ./...
go test -short ./...
CGO_ENABLED=0 go build ./...
```
