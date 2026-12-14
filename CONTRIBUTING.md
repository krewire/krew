# Contributing to Krew

Guidelines for contributing to **Krew** (`github.com/krewire/krew`, [https://krewire.com](https://krewire.com)).

> All code, comments, docstrings, commit messages, and documentation are strictly in **English**.

## Invariants

1. **Pure Multi-Module Monorepo**: Each module has its own `go.mod`. Never add a `go.mod` to the root of the repository.
2. **Pure Go**: Always compile with `CGO_ENABLED=0`.
3. **Hub Integration**: Third-party database drivers and frontend compilers are consumed via `github.com/krewire/hub/*`.

## Quality Gates

```bash
gofmt -l .
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod" && go test "$mod" && CGO_ENABLED=0 go build -o /dev/null "$mod"
done
```
