# `app/modules/version` (`github.com/krewire/krew/app/modules/version`)

## Purpose & Design Role

`app/modules/version` holds the semantic release version and ecosystem compatibility declarations for `krew`, consumed by `krew version`, `krew compat`, and `app/modules/release`.

## Architectural Position

- **Layer**: Layer 3 (Metadata Package within `github.com/krewire/krew`).
- **Module**: `github.com/krewire/krew` (root `go.mod`).
- **Dependencies**: `pkg.krewire.com/go/core/version`.

## Key Declarations (`app/modules/version/version.go`)

- `Version`: Semantic release version (`0.3.0`).
- `EcosystemRequires`: Minimum compatible dependency map (`"krewire": 0.6.0`).
- `VersionString() string`: Returns the active version string (honoring build-time `rawVersion` override when set).

## Verification

```bash
go vet ./app/modules/version
go test -v ./app/modules/version
```
