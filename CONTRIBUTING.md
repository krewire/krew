# Contributing to Krew

Guidelines for contributing to **Krew** (`github.com/krewire/krew`, [https://krewire.com](https://krewire.com)).

> All code, comments, docstrings, commit messages, and documentation are strictly in **English**.

## Invariants

1. **Single Go Module**: The repository is one module, `github.com/krewire/krew`, declared by the root `go.mod`. There is no `go.work`; do not add nested `go.mod` files or a workspace file. Local `replace` directives resolve `pkg.krewire.com/go/*` to `../go/*` and `github.com/krewire/ui/*` to `../ui/*`, so `krewire/go` and `krewire/ui` must be checked out next to `krew` (see [Local Development](README.md#local-development)).
2. **Go-First**: Always compile with `CGO_ENABLED=0`.
3. **Dependencies**: Database drivers come from the `data` module of [`krewire/go`](https://github.com/krewire/go) (`pkg.krewire.com/go/data/{mysql,postgres,sqlite,redis}`), which keeps verified official drivers in narrowly scoped integration packages ([krewire/go#859](https://github.com/krewire/go/issues/859)). The former `github.com/krewire/hub` repository no longer exists; do not route work to it.

## Quality Gates

Run from the `krew` checkout with `krewire/go` and `krewire/ui` next to it:

```bash
export GOWORK=off
gofmt -l .
go vet ./...
go test -short ./...
CGO_ENABLED=0 go build ./...
```

`TestRunQualification_Success` (`app/modules/release`) runs the cross-repository release qualification whenever it finds a `go.work` (for example the one in `../go`). Several of its boundaries still expect the former workspace layout (such as `../go/css/src`), so it fails in the two-sibling layout above while every other package passes; treat that failure as known until the qualification matrix is updated.
