# `tests/conformance` (`github.com/krewire/krew/tests/conformance`)

## Purpose & Design Role

`tests/conformance` verifies ecosystem-wide build and command-contract invariants for the `krew` CLI binary: `CGO_ENABLED=0` builds, multi-OS/multi-arch cross-compilation, bitwise reproducibility, and command contract guarantees.

## Architectural Position

- **Layer**: Layer 3 (Quality Gate & Conformance Suite within `github.com/krewire/krew`).
- **Module**: `github.com/krewire/krew` (root `go.mod`).

## Running

```bash
# Fast mode
go test -short -v ./tests/conformance

# Full suite (including cross-compilation and reproducibility checks)
go test -v ./tests/conformance
```
