# Getting Started with Krew

This guide explains how to install, build, and run **Krew** locally as the developer toolchain CLI.

## Prerequisites

- **Go**: Version 1.27.1 or newer.
- **Git**: Configured for your GitHub account.
- **Docker** (optional): For running local containerized Krewire products (`krewire-auth`, `krewire-cloud`, `krewire-dash`, `krewire-web`, `krewire-open`, `krewire-go`).

## Local Setup

`krew/go.mod` replaces the `pkg.krewire.com/go/*` modules with `../go/*` and the `github.com/krewire/ui/*` modules with `../ui/*`, so clone `krewire/go` and `krewire/ui` next to `krew`. No other repository is needed, and the repository has no `go.work`.

1. **Clone the repositories side by side**:
   ```bash
   mkdir krewire && cd krewire
   git clone https://github.com/krewire/go.git
   git clone https://github.com/krewire/ui.git
   git clone https://github.com/krewire/krew.git
   cd krew
   ```

2. **Build the `krew` CLI** (`GOWORK=off` keeps the build on krew's own `go.mod` even inside a directory that has a `go.work`):
   ```bash
   GOWORK=off CGO_ENABLED=0 go build -o bin/krew ./cmd/krew
   ```

3. **Verify the installation**:
   ```bash
   ./bin/krew version
   ```

To install a prebuilt release binary instead, use `curl -fsSL https://krewire.com/scripts/install.sh | sh`; see [Releases](releases.md) for which release that installs.

## Common Workflows

### 1. Scaffold a New Project

```bash
# Create a new web application
./bin/krew new my-app --app

# Create a documentation site
./bin/krew new my-docs --site
```

### 2. Live Development Server

```bash
cd my-app
krew dev
```

### 3. Database Migrations (Fluent Go)

Generate a new typed Go migration:

```bash
krew make migration create_users_table
```

This creates `data/migrations/<timestamp>_create_users_table.go`:

```go
package migrations

import (
	"context"

	"pkg.krewire.com/go/data/migrate"
	"pkg.krewire.com/go/data/schema"
)

func init() {
	migrate.Register(&migrate.Migration{
		Name: "create_users_table",
		Up: func(ctx context.Context, s *schema.Builder) error {
			return s.Create("users", func(t *schema.Blueprint) {
				t.Increments("id")
				t.String("name", 255)
				t.String("email", 255).Unique()
				t.Timestamps()
			})
		},
		Down: func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists("users")
		},
	})
}
```

Apply migrations:

```bash
krew migrate up
```

### 4. Developer Authentication

Authenticate your developer session with Krewire Auth:

```bash
krew auth login --token <token>
krew auth status
krew auth logout
```

### 5. Running as an MCP Server

Start Krew in Model Context Protocol (MCP) server mode over standard input/output (stdio):

```bash
./bin/krew mcp --stdio
```

This command allows modern AI IDEs (Antigravity, Cursor, Claude Desktop) to connect to Krew and consume its tool capabilities.
