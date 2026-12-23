# AGENTS.md — krew

Universal developer CLI and build toolchain (`https://krewire.com`).
Global rules, 7-layer pyramid, and Git invariants live in root `../AGENTS.md` and `../CONVENTIONS.md`.

## Layout (`go.work`, 4 Go modules)

- `cli/`: Binary entrypoint (`main.go`).
- `core/`: Toolchain commands, scaffolding, dev server, builds, MCP devtools server.
- `conformance/`: End-to-end command contract and platform conformance tests.
- `version/`: Version metadata.

## Local Invariants

- **Layer 3 Devtool**: Depends strictly downward on L4/L5 libraries via `go.work`; never import sibling products (`cloud`, `auth`, `dash`).
- **Go-First (`CGO_ENABLED=0`)**: Including `.ts` → `.js` compilation in `krew build`.
- **No Hardcoding**: Derive asset ordering, versions, and UI/TS outputs from `pkg.krewire.com/go/ui/styles`, `pkg.krewire.com/go/ui/ts`, and `pkg.krewire.com/go/web/assets`.

## Local Verification

```bash
gofmt -l .
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod" && go test "$mod" && CGO_ENABLED=0 go build -o /dev/null "$mod"
done
```

## Closing Replies

- End every task reply with a concise, actionable **Next Steps** recommendation (1–3 concrete follow-ups relevant to the completed work).
