# Contributing to Krew

Guidelines for contributing to **Krew** (`github.com/krewire/krew`, [https://krewire.com](https://krewire.com)).

> All code, comments, docstrings, commit messages, and documentation are strictly in **English**.

## Invariants

1. **Pure Multi-Module Monorepo**: Each module has its own `go.mod`. Never add a `go.mod` to the root of the repository.
2. **Go-First**: Always compile with `CGO_ENABLED=0`.
3. **Dependencies**: Database drivers come from the `data` module of [`krewire/go`](https://github.com/krewire/go) (`pkg.krewire.com/go/data/{mysql,postgres,sqlite,redis}`), which keeps verified official drivers in narrowly scoped integration packages ([krewire/go#859](https://github.com/krewire/go/issues/859)). The former `github.com/krewire/hub` repository no longer exists; do not route work to it.

## Quality Gates

```bash
gofmt -l .
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod" && go test "$mod" && CGO_ENABLED=0 go build -o /dev/null "$mod"
done
```
