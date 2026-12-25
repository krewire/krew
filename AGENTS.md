# AGENTS.md — krew

Universal developer CLI and build toolchain (`https://krewire.com`).
Global rules, 6-layer architecture, and Git invariants live in root `../AGENTS.md` and `../CONVENTIONS.md`.

## Layout (single Go module, `go.mod`)

- `cmd/krew/`: Binary entrypoint (`main.go`).
- `app/config/`: Typed CLI configuration.
- `app/modules/`: Vertical domain slices (`cli`, `commands`, `context`, `dashboard`, `ecosystem`, `gomod`, `kui`, `mcp`, `multirepo`, `release`, `resolver`, `shape`, `version`).
- `tests/`: Conformance and integration test suites (`tests/conformance`).
- `templates/`: Project scaffolding templates.

## Local Invariants

- **Layer 3 Devtool**: Depends strictly downward on L4/L5 libraries; never import sibling products (`cloud`, `auth`, `dash`).
- **Go-First (`CGO_ENABLED=0`)**: Including `.ts` → `.js` compilation in `krew build`.
- **No Hardcoding**: Derive asset ordering, versions, and UI/TS outputs from `pkg.krewire.com/go/ui/styles`, `pkg.krewire.com/go/ui/ts`, and `pkg.krewire.com/go/web/assets`.

## Local Verification

```bash
gofmt -l . && go vet ./... && CGO_ENABLED=0 go build ./... && go test -short ./...
```

## Closing Replies

- End every task reply with a concise, actionable **Next Steps** recommendation (1–3 concrete follow-ups relevant to the completed work).
